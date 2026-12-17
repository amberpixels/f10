package task

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/tasktree"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// `task report` renders the facts block a skill's report opens with, so the
// rows and the tree under a parent are drawn the same every run.

func runTaskReport(ctx context.Context, cmd *cli.Command) error {
	tokens := cmd.Args().Slice()
	if len(tokens) == 0 {
		return ui.Refuse(ui.ExitUsage, "pass one or more task ids, or --children <parent>", "report needs a task id")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	refs := make([]ref.Ref, len(tokens))

	for i, token := range tokens {
		if r, err := t.Reference(ctx, token); err == nil {
			refs[i] = r
		}
	}

	known := statusview.TaskRefsFor(t, ctx, refs, true, false, cmd.ErrWriter)

	extra, err := artifactRows(ctx, cmd, t.Dir)
	if err != nil {
		return err
	}

	if len(tokens) == 1 && !cmd.Bool("children") {
		k := known[refs[0].ID]

		// a ref cached from a row or before drivers gave the address has none,
		// so one task's report asks once and records the answer
		if k.APIURL == "" && k.Title != "" {
			if k.APIURL = tasksource.APIURL(ctx, t, refs[0]); k.APIURL != "" {
				stack.RememberRefsFor(ctx, t, k)
			}
		}

		return writeRows(cmd.Writer, append(taskRows(tokens[0], refs[0].ID, k), extra...))
	}

	// a tree breaks the alignment, so the artifacts follow as a block of their own
	if cmd.Bool("children") {
		err = WriteParentTree(ctx, cmd, t, tokens[0], refs[0], known[refs[0].ID])
	} else {
		nodes := make([]tasktree.Node, len(tokens))
		for i, token := range tokens {
			nodes[i] = reportNode(token, refs[i].ID, known[refs[i].ID].URL)
		}

		err = tasktree.Tree{Align: true}.Write(cmd.Writer, nodes)
	}

	if err != nil || len(extra) == 0 {
		return err
	}

	return writeRows(cmd.Writer, extra)
}

// artifactFlags are the rows a step's artifacts add under the task's, in the
// order the report shows them. A path is made absolute, since a terminal opens
// only an absolute path on click.
var artifactFlags = []struct {
	name, usage string
	path, many  bool
}{
	{name: "plan", usage: "the plan file's `PATH`", path: true},
	{name: "spike", usage: "the spike report's `PATH`", path: true},
	{name: "findings", usage: "the findings file's `PATH`", path: true},
	{name: "verdict", usage: "the verdict file's `PATH`", path: true},
	{name: "handoff", usage: "the handoff file's `PATH`", path: true},
	{name: "base", usage: "the `BASE` a catchup brought in"},
	{name: "commit", usage: "a commit `SHA`; repeat for several", many: true},
	{name: "pr", usage: "the PR's `URL`"},
	{name: "mr", usage: "the MR's `URL` (GitLab)"},
	{name: "status", usage: "a commit status set, as `SHA STATE`"},
	{name: "comment", usage: "a posted comment's `URL`"},
	{name: "checks", usage: "the `STATE` pr checks printed: green, red, pending or none"},
	{name: "env", usage: "the `ENVIRONMENT` deployed to"},
	{name: "report", usage: "a report's `URL` or path", path: true},
}

// ReportFlags are task report's flags: --children, --branch and a flag per
// artifact row.
func ReportFlags() []cli.Flag {
	flags := []cli.Flag{
		&cli.BoolFlag{
			Name:  "children",
			Usage: "draw the parent with its open subtasks under it, in After: order, each with its title and url",
		},
		&cli.BoolFlag{Name: "branch", Usage: "add a branch row: the branch checked out here"},
	}

	for _, f := range artifactFlags {
		if f.many {
			flags = append(flags, &cli.StringSliceFlag{Name: f.name, Usage: f.usage})
		} else {
			flags = append(flags, &cli.StringFlag{Name: f.name, Usage: f.usage})
		}
	}

	return flags
}

// artifactRows are the rows the flags give, the branch after the files. An
// empty flag adds none, so a report never prints a placeholder.
func artifactRows(ctx context.Context, cmd *cli.Command, dir string) ([][3]string, error) {
	var rows [][3]string

	add := func(label, value string, path bool) {
		if value = strings.TrimSpace(value); value == "" {
			return
		}

		marker := " "

		switch {
		case strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://"):
			marker = "↗"
		case path && !filepath.IsAbs(value):
			value = filepath.Join(dir, value)
		}

		rows = append(rows, [3]string{label + ":", marker, value})
	}

	for _, f := range artifactFlags {
		// the branch sits between the files and the commits that are on it
		if f.name == "base" && cmd.Bool("branch") {
			branch := gitx.CurrentBranch(ctx, dir)
			if branch == "" {
				return nil, errors.New("--branch: no branch is checked out here")
			}

			add("branch", branch, false)
		}

		if f.many {
			for _, v := range cmd.StringSlice(f.name) {
				add(f.name, v, f.path)
			}

			continue
		}

		add(f.name, cmd.String(f.name), f.path)
	}

	return rows, nil
}

func reportNode(token, id, url string) tasktree.Node {
	if id == "" || url == "" {
		return tasktree.Node{Cells: []tasktree.Cell{{Text: cmp.Or(id, token)}}}
	}

	return tasktree.Node{Cells: []tasktree.Cell{{Text: id + ":"}, {Text: "↗ " + url}}}
}

// WriteParentTree hangs a parent's open subtasks under it in After: order, so
// a split reads as one block. Each url goes on the line under its title. A
// parent the tracker cannot link prints as one task's facts.
func WriteParentTree(ctx context.Context, cmd *cli.Command, t *target.Target, token string, r ref.Ref,
	k ledger.TaskRef,
) error {
	if r.ID == "" {
		return writeTaskFacts(cmd, token, "", k)
	}

	kids, err := stack.TrackerFor(t).Children(ctx, r)
	switch {
	case errors.Is(err, tasksource.ErrNoParentLink):
		ui.Warnf(cmd.ErrWriter, "%s: %v: no subtasks to list", r.ID, err)
	case err != nil:
		return err
	}

	kids = OpenRows(kids)
	if len(kids) == 0 {
		return writeTaskFacts(cmd, token, r.ID, k)
	}

	nodes := tasksource.SubtaskNodes(
		childTreeRows(kids),
		tasksource.TreeOpts{Head: &tasksource.TreeRow{ID: r.ID, Title: k.Title, URL: k.URL}, URL: true},
	)

	stack.RememberRefsFor(ctx, t, stack.ChildRefs(kids)...)

	return tasktree.Tree{Align: true}.Write(cmd.Writer, nodes)
}

func writeTaskFacts(cmd *cli.Command, token, id string, k ledger.TaskRef) error {
	return writeRows(cmd.Writer, taskRows(token, id, k))
}

// taskRows are the task's own rows: its id, and the title, url and api url
// f10 read.
func taskRows(token, id string, k ledger.TaskRef) [][3]string {
	rows := [][3]string{{"task:", " ", cmp.Or(id, token)}}
	if k.Title != "" {
		rows = append(rows, [3]string{"title:", " ", k.Title})
	}

	if k.URL != "" {
		rows = append(rows, [3]string{"url:", "↗", k.URL})
	}

	// the address the tracker's API takes, so an agent updates it with no search
	if k.APIURL != "" && k.APIURL != k.URL {
		rows = append(rows, [3]string{"api:", "↗", k.APIURL})
	}

	return rows
}

// writeRows aligns a block's labels to its widest, then the marker cell.
func writeRows(w io.Writer, rows [][3]string) error {
	width := 0
	for _, r := range rows {
		width = max(width, len(r[0]))
	}

	for _, r := range rows {
		if _, err := fmt.Fprintf(w, "%-*s %s %s\n", width, r[0], r[1], r[2]); err != nil {
			return fmt.Errorf("writing the report: %w", err)
		}
	}

	return nil
}
