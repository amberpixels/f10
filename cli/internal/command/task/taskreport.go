package task

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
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

	single := len(tokens) == 1 && !cmd.Bool("children")

	// several tasks draw a tree, where a file's row would not say whose it is
	var kept map[string]*taskfiles.File
	if single {
		kept = taskfiles.All().Current(t.Layout.StorageRoot, refs[0].ID)
	}

	extra, err := artifactRows(ctx, cmd, t.Dir, kept)
	if err != nil {
		return err
	}

	if single {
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

type artifactFlag struct {
	name, usage string
	path, many  bool
}

// fileFlags are a flag per kind of task file, in the registry's order. The
// report finds these files itself, and a flag names another in its place.
func fileFlags() []artifactFlag {
	kinds := taskfiles.All()
	out := make([]artifactFlag, len(kinds))

	for i, k := range kinds {
		out[i] = artifactFlag{
			name: k.Word, path: true,
			usage: "the " + strings.ToLower(k.Name) + "'s `PATH`, in place of the one found",
		}
	}

	return out
}

// artifactFlags are the rows only the caller knows, in the order the report
// shows them, after the files'. A path is made absolute, since a terminal
// opens only an absolute path on click.
var artifactFlags = []artifactFlag{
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

// ReportFlags are task report's flags: --children, --branch, a flag per kind
// of task file and one per other artifact row.
func ReportFlags() []cli.Flag {
	flags := []cli.Flag{
		&cli.BoolFlag{
			Name:  "children",
			Usage: "draw the parent with its open subtasks under it, in After: order, each with its title and url",
		},
		&cli.BoolFlag{Name: "branch", Usage: "add a branch row: the branch checked out here"},
	}

	for _, f := range append(fileFlags(), artifactFlags...) {
		if f.many {
			flags = append(flags, &cli.StringSliceFlag{Name: f.name, Usage: f.usage})
		} else {
			flags = append(flags, &cli.StringFlag{Name: f.name, Usage: f.usage})
		}
	}

	return flags
}

// artifactRows are the rows of the files kept for the task and of the flags,
// the branch after the files. An empty flag adds none, so a report never
// prints a placeholder.
func artifactRows(ctx context.Context, cmd *cli.Command, dir string, kept map[string]*taskfiles.File,
) ([][3]string, error) {
	var rows [][3]string

	resolve := func(value string, path bool) string {
		value = strings.TrimSpace(value)
		if value == "" || !path || isURL(value) || filepath.IsAbs(value) {
			return value
		}

		return filepath.Join(dir, value)
	}

	add := func(label, value string, path bool) {
		if value = resolve(value, path); value == "" {
			return
		}

		marker := " "
		if isURL(value) {
			marker = "↗"
		}

		rows = append(rows, [3]string{label + ":", marker, value})
	}

	for _, f := range fileFlags() {
		value := cmd.String(f.name)

		// a file that --report names is printed there alone
		if k := kept[f.name]; k != nil && strings.TrimSpace(value) == "" {
			if at := cmp.Or(k.URL, k.Path); !sameFile(at, resolve(cmd.String("report"), true)) {
				value = at
			}
		}

		add(f.name, value, true)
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

// sameFile says a and b are one url or one file, however each path is written.
func sameFile(a, b string) bool {
	if a == b {
		return true
	}

	one, err := os.Stat(a)
	if err != nil {
		return false
	}

	other, err := os.Stat(b)

	return err == nil && os.SameFile(one, other)
}

func isURL(s string) bool { return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") }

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
