package explain

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// subjectFlags say what an explain is about. The rest of its header, such as
// the commit and the session, is read here, since an agent may get it wrong.
func subjectFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "subject", Usage: "what is explained, as one line of `TEXT`"},
		&cli.StringFlag{Name: "asked", Usage: "the `WORDS` around the subject that framed the question"},
		&cli.StringFlag{Name: "task", Usage: "the task the explain is about, as an `ID`"},
		&cli.StringSliceFlag{
			Name:  "path",
			Usage: "a file or folder the subject is made of, as a `PATH`; pass it again for each",
		},
		&cli.StringFlag{
			Name:  "change",
			Usage: "the `PR` or task id explained, whose branch and commit are saved; without it, this checkout's",
		},
	}
}

func saveCommand() *cli.Command {
	return &cli.Command{
		Name:     "save",
		Hidden:   true,
		Category: command.Plumbing,
		Usage: "save an explain read on stdin, its beats under ## 1, ## 2 and so on, and print `record: <path>`; " +
			"--draft saves a paced draft instead",
		ArgsUsage: " ",
		Flags: append(subjectFlags(),
			&cli.StringFlag{Name: "draft", Usage: "end a paced run in chat: save this draft `FILE` and delete it"},
			&cli.IntFlag{Name: "read", Usage: "with --draft, how many beats were shown, as `N`"},
		),
		Action: runSave,
	}
}

func draftCommand() *cli.Command {
	return &cli.Command{
		Name:     "draft",
		Hidden:   true,
		Category: command.Plumbing,
		Usage: "save a paced explain read on stdin as the draft its reader opens, and print `draft: <path>`; " +
			"drafts abandoned for a week become records",
		ArgsUsage: " ",
		Flags:     subjectFlags(),
		Action:    runDraft,
	}
}

func runSave(ctx context.Context, cmd *cli.Command) error {
	if cmd.String("draft") != "" {
		return saveDraft(cmd)
	}

	dir, d, err := incoming(ctx, cmd, explain.ModePlain)
	if err != nil {
		return err
	}

	path, err := explain.Save(dir, d)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, "record: "+path)

	return err
}

// saveDraft ends a paced run read in chat, whose draft the agent kept up to
// date with the questions.
func saveDraft(cmd *cli.Command) error {
	path, err := filepath.Abs(cmd.String("draft"))
	if err != nil {
		return err
	}

	if _, err := explain.KeyOf(path); err != nil {
		return ui.Refuse(ui.ExitUsage, "pass the path explain draft printed", "explain save: %v", err)
	}

	text, err := os.ReadFile(path)
	if err != nil {
		return ui.Refuse(ui.ExitUsage, "pass the path explain draft printed", "explain save: %v", err)
	}

	d := explain.Parse(string(text))
	if len(d.Beats) == 0 {
		return noBeats("save")
	}

	read := cmd.Int("read")
	if !cmd.IsSet("read") || read < 0 || read > len(d.Beats) {
		return ui.Refuse(ui.ExitUsage, fmt.Sprintf("pass --read as a number from 0 to %d", len(d.Beats)),
			"explain save: --draft needs how many of its beats were shown")
	}

	d.Meta.Read, d.Meta.Total = read, len(d.Beats)

	record, err := explain.Finish(path, d)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, "record: "+record)

	return err
}

func runDraft(ctx context.Context, cmd *cli.Command) error {
	dir, d, err := incoming(ctx, cmd, explain.ModePaced)
	if err != nil {
		return err
	}

	// an old draft that cannot be saved must not stop a new run
	if err := explain.Sweep(dir, time.Now()); err != nil {
		ui.Warnf(cmd.ErrWriter, "an abandoned draft was left as it is: %v", err)
	}

	path, err := explain.Reserve(dir, d)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, "draft: "+path)

	return err
}

func noBeats(verb string) error {
	return ui.Refuse(ui.ExitUsage, "put each part of the explanation under a heading: ## 1, ## 2 and so on",
		"explain %s: the text has no beats", verb)
}

// incoming is the explain on stdin with its header filled in, and the folder
// it is saved to.
func incoming(ctx context.Context, cmd *cli.Command, mode string) (string, explain.Draft, error) {
	var none explain.Draft

	if cmd.Args().Len() > 0 {
		return "", none, ui.Refuse(ui.ExitUsage, "pass the text on stdin and the subject with --subject",
			"explain %s takes no argument", cmd.Name)
	}

	subject := strings.TrimSpace(cmd.String("subject"))
	if subject == "" {
		return "", none, ui.Refuse(ui.ExitUsage, "name what is explained", "explain %s: pass --subject", cmd.Name)
	}

	text, err := io.ReadAll(cmd.Root().Reader)
	if err != nil {
		return "", none, fmt.Errorf("reading the explanation: %w", err)
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return "", none, err
	}

	// an explain may be the first thing f10 writes in a repository, and an
	// untracked folder there is one `git add -A` away from a commit
	if !t.OutOfTree() && t.Effective.Visibility == "stealth" {
		_, _ = archive.ExcludeF10(ctx, t.Layout.CheckoutRoot)
	}

	d := explain.ParseBody(string(text))
	if len(d.Beats) == 0 {
		return "", none, noBeats(cmd.Name)
	}

	if d.Title == "" {
		d.Title = subject
	}

	d.Meta = explain.Meta{
		Subject: subject,
		Asked:   cmd.String("asked"),
		Written: time.Now(),
		Session: state.Session(),
		Agent:   agenthost.Here().Slot,
		Mode:    mode,
	}

	// the id it is listed by, however it was typed. An empty one would be looked
	// up as the branch's task, which the explain may not be about
	if task := strings.TrimSpace(cmd.String("task")); task != "" {
		d.Meta.Task = t.IDOf(ctx)(task)
	}

	for _, p := range cmd.StringSlice("path") {
		if rel, ok := repoPath(ctx, t.Dir, p); ok {
			d.Meta.Paths = append(d.Meta.Paths, rel)
		} else {
			ui.Warnf(cmd.ErrWriter, "%s is no file of this repository, so its commits are not followed", p)
		}
	}

	// the explanation is worth keeping even where its commit cannot be read
	if err := locate(ctx, t, cmd.String("change"), &d.Meta); err != nil {
		ui.Warnf(cmd.ErrWriter, "saved without the commit it was written at: %v", err)
	}

	return t.Layout.StorageRoot.Explains(), d, nil
}

// repoPath is p from the repository's root, as git names it. p is read from
// dir, else from the root, since an agent's shell may stand in a subfolder.
// One that is in neither is refused: no commit would ever touch it, and its
// explain would read as current for good.
func repoPath(ctx context.Context, dir, p string) (string, bool) {
	top, err := gitx.Toplevel(ctx, dir)
	if err != nil {
		return "", false
	}

	from := []string{filepath.Join(dir, p), filepath.Join(top, p)}
	if filepath.IsAbs(p) {
		from = []string{p}
	}

	for _, full := range from {
		if !fsx.Exists(full) || !gitx.Inside(full, top) {
			continue
		}

		rel, err := filepath.Rel(gitx.Resolved(top), gitx.Resolved(full))

		return filepath.ToSlash(rel), err == nil
	}

	return "", false
}

// locate fills in the branch and the commit the explain was written at: the
// named change's, else this checkout's.
func locate(ctx context.Context, t *target.Target, change string, m *explain.Meta) error {
	if strings.TrimSpace(change) == "" {
		return locateHere(ctx, t.Dir, m)
	}

	s, err := reviews.ResolvePRSubject(ctx, t, change)
	if err != nil {
		return err
	}

	if s.Task != nil && m.Task == "" {
		m.Task = s.Task.ID
	}

	if s.Here {
		return locateHere(ctx, t.Dir, m)
	}

	m.Branch = s.Branch

	sha, err := gitx.Ref(ctx, s.Main, s.HeadRef())
	if err != nil {
		return err
	}

	// the request's own head where the clone has no ref, or one left behind
	m.Commit = cmp.Or(s.HeadSHA, sha)

	if records.NewMover(ctx, s.Main).HasBranch(s.Branch) || s.Number == 0 {
		return nil
	}

	// a merged or closed request's branch was deleted, and an open one's, such
	// as a fork's, was never here
	h, err := hostops.HostOf(t)
	if err != nil {
		return err
	}

	p, err := h.PR(ctx, strconv.Itoa(s.Number))
	if err != nil {
		return err
	}

	if p.Status == forge.Open {
		m.BranchRef = explain.RefNone
	}

	return nil
}

func locateHere(ctx context.Context, dir string, m *explain.Meta) error {
	sha, err := gitx.Ref(ctx, dir, "HEAD")
	if err != nil {
		return err
	}

	m.Branch, m.Commit = gitx.CurrentBranch(ctx, dir), sha

	changed, err := gitx.Status(ctx, dir)
	m.Uncommitted = len(changed) > 0

	return err
}
