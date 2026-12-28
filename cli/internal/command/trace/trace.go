// Package trace is the f10 trace command: the commit trailers and the PR state
// block a step writes.
package trace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/trace"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Command is the trace noun, which renders what a step leaves on the host for a reader of the
// history, so no step hand-writes the format. With traces off both verbs do
// nothing and exit 0, so every step calls them the same way and the prose
// carries no switch.
func Command() *cli.Command {
	return &cli.Command{
		Name:     "trace",
		Hidden:   true,
		Category: command.Plumbing,
		Usage:    "the trailers a step's commit carries, rendered from the project's traces switch",
		Commands: []*cli.Command{
			{
				Name:  "trailers",
				Usage: "print the Task:, Step: and Review: trailer lines for a commit; nothing with traces off",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:     "step",
						Usage:    "the `STEP` whose work the commit carries: implement, resolve, judge, catchup, or a project-defined step",
						Required: true,
					},
					&cli.StringFlag{
						Name:  "task",
						Usage: "the task `ID`, or a bundle (id+id); the branch's task and riders when absent",
					},
					&cli.IntFlag{Name: "round", Usage: "a resolve fix commit: the review round it settled"},
					&cli.IntFlag{Name: "fixed", Usage: "a resolve fix commit: findings fixed"},
					&cli.IntFlag{Name: "skipped", Usage: "a resolve fix commit: findings skipped"},
				},
				Action: runTraceTrailers,
			},
			{
				Name:  "state",
				Usage: "rewrite the hidden state block in the branch's open PR body; nothing with traces off",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:     "step",
						Usage:    "the `STEP` that is writing the block: pr, review, resolve, judge, or a project-defined step",
						Required: true,
					},
					&cli.StringFlag{
						Name:  "task",
						Usage: "the task `ID`, or a bundle (id+id); the branch's task and riders when absent",
					},
					&cli.IntFlag{Name: "round", Usage: "the review round the counts describe; unset keeps the block's"},
					&cli.IntFlag{Name: "open", Usage: "findings awaiting a verdict; unset keeps the block's, 0 clears"},
					&cli.IntFlag{
						Name:  "asks",
						Usage: "questions waiting on a person; unset keeps the block's, 0 clears",
					},
					&cli.StringFlag{
						Name:  "body-file",
						Usage: "put the block into this drafted body `FILE` instead of editing the PR; the counts still carry from the PR's block",
					},
					&cli.BoolFlag{
						Name:  "over-edits",
						Usage: "with --text: record the text even where it reads as edited by hand, because a skill just wrote it",
					},
					&cli.BoolFlag{
						Name:  "text",
						Usage: "with --step pr on the open PR: record the title and body it holds as the text last written, after opening it or after a skill wrote them",
					},
				},
				Action: runTraceState,
			},
		},
	}
}

// describingStep is the one step that writes a PR's title and body for its
// head, so the only one whose block names the head they cover.
const describingStep = "pr"

func runTraceTrailers(ctx context.Context, cmd *cli.Command) error {
	out, err := renderTrailers(ctx, cmd)
	if err != nil {
		return err
	}

	fmt.Fprint(cmd.Writer, out)

	return nil
}

// renderTrailers is the trailer block for the command's --step, --task and
// review counts. It is "" with traces off.
func renderTrailers(ctx context.Context, cmd *cli.Command) (string, error) {
	counts, hasReview, err := reviewCounts(cmd)
	if err != nil {
		return "", err
	}

	var review *trace.Review
	if hasReview {
		review = &counts
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return "", err
	}

	if !t.Effective.Traces {
		return "", nil
	}

	tasks, err := traceTasks(ctx, cmd, t, "Step: written alone")
	if err != nil {
		return "", err
	}

	out, err := trace.Render(trace.Trailers{Tasks: tasks, Step: cmd.String("step"), Review: review})
	if err != nil {
		return "", err
	}

	if len(tasks) > 0 {
		out += stack.ChangeTrailer(tasks[0], archive.ChangeOf(t.Layout.StorageRoot.Reviews(tasks[0])))
	}

	return out, nil
}

// traceTasks never reads the session's task, since a branch naming no task
// carries none; that case is nil and a stderr line.
func traceTasks(ctx context.Context, cmd *cli.Command, t *target.Target, alone string) ([]string, error) {
	r, err := t.BranchReference(ctx, cmd.String("task"))

	switch {
	case err == nil:
		return r.Members(), nil
	case errors.Is(err, ref.ErrNoReference) && strings.TrimSpace(cmd.String("task")) == "":
		ui.Warnf(errWriter(cmd), "no task on this branch: %s", alone)

		return nil, nil
	default:
		return nil, err
	}
}

// runTraceState: no PR yet, one no longer open, or one someone else opened
// is a note and exit 0, so every step calls it the same way; an edited
// description is the author's. With traces off a draft still takes over the
// block the body holds, so the switch turned off never drops the last state.
func runTraceState(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	file := cmd.String("body-file")

	if cmd.Bool("text") && (cmd.String("step") != describingStep || file != "") {
		return ui.Refuse(ui.ExitUsage, "pass --text with --step pr and no --body-file",
			"--text records the text the open PR holds, which only the pr step writes; pr edit records a draft's")
	}

	if !t.Effective.Traces && file == "" {
		return nil
	}

	branch := gitx.CurrentBranch(ctx, t.Dir)
	if branch == "" {
		return errors.New("no branch is checked out: the state block belongs to a branch's PR")
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return err
	}

	p, err := h.BranchPR(ctx, branch)

	switch {
	case errors.Is(err, forge.ErrNotFound):
		ui.Warnf(errWriter(cmd), "no PR for %s yet: no state to write", branch)

		return nil
	case err != nil:
		return err
	case p.Status != forge.Open:
		ui.Warnf(errWriter(cmd), "%s is %s: its body is left alone", p.URL, p.Status)

		return nil
	}

	owner, err := h.Owner(ctx, p)
	if err != nil {
		return err
	}

	switch owner {
	case forge.OwnerOther:
		ui.Warnf(errWriter(cmd), "%s was opened by %s: its body is left alone", p.URL, p.Author)

		return nil
	case forge.OwnerUnknown:
		ui.Warnf(errWriter(cmd), "%s names no author: its body is left alone", p.URL)

		return nil
	case forge.OwnerMine:
	}

	if !t.Effective.Traces {
		return carryStateToFile(file, p.Body)
	}

	tasks, err := traceTasks(ctx, cmd, t, "the block names none")
	if err != nil {
		return err
	}

	u := trace.Update{
		Step:  cmd.String("step"),
		After: branchmeta.Out(ctx, t.Dir, branch, branchmeta.After),
		Round: countFlag(cmd, "round"),
		Open:  countFlag(cmd, "open"),
		Asks:  countFlag(cmd, "asks"),
	}

	if len(tasks) > 0 {
		u.Task, u.Riders = tasks[0], tasks[1:]
	}

	// the step pushes before it writes, so the local tip is the head the
	// text covers; the host's own head can lag a push by a moment
	if u.Step == describingStep {
		if u.Head, err = gitx.Ref(ctx, t.Dir, "HEAD"); err != nil {
			return err
		}
	}

	if file != "" {
		return putStateInFile(file, p.Body, u)
	}

	out, err := trace.Rewrite(p.Body, u)
	if err != nil {
		return err
	}

	if cmd.Bool("text") {
		// a person's edit recorded as the text last written would let the
		// next refresh write over it unasked
		if held, ok := trace.ParseState(p.Body); ok && held.Edited(p.Title, p.Body) && !cmd.Bool("over-edits") {
			return ui.Refuse(
				ui.ExitDeclined,
				"leave --text out to keep the text reading as edited, or pass --over-edits when a skill just wrote this title and body",
				"%s: its title or body was changed by hand since it was last written, so it is not recorded as written",
				p.URL,
			)
		}

		if out, err = trace.StampText(p.Title, out); err != nil {
			return err
		}
	}

	if out == p.Body {
		return nil
	}

	return h.EditPull(ctx, branch, "", out)
}

// putStateInFile carries the counts from the body the host holds, so a step
// rewriting the description from scratch never copies the block by hand.
func putStateInFile(file, hostBody string, u trace.Update) error {
	file = filepath.Clean(file)

	draft, err := os.ReadFile(file)
	if err != nil {
		return err
	}

	prev, _ := trace.ParseState(hostBody)

	out, err := trace.PutState(string(draft), trace.Merge(prev, u))
	if err != nil {
		return err
	}

	return os.WriteFile(file, []byte(out), 0o600) //nolint:gosec // the step's own draft, named on the command line
}

func carryStateToFile(file, hostBody string) error {
	file = filepath.Clean(file)

	draft, err := os.ReadFile(file)
	if err != nil {
		return err
	}

	out := trace.CarryState(string(draft), hostBody)
	if out == string(draft) {
		return nil
	}

	return os.WriteFile(file, []byte(out), 0o600) //nolint:gosec // the step's own draft, named on the command line
}

// countFlag is an int flag the user passed, or nil for one left unset:
// the block keeps its count on nil and clears it on an explicit 0.
func countFlag(cmd *cli.Command, name string) *int {
	if !cmd.IsSet(name) {
		return nil
	}

	n := cmd.Int(name)

	return &n
}

// reviewCounts reads the three review flags: all or none, since a Review:
// line with a count missing would read as zero. The bool is false without them.
func reviewCounts(cmd *cli.Command) (trace.Review, bool, error) {
	set := 0
	for _, name := range []string{"round", "fixed", "skipped"} {
		if cmd.IsSet(name) {
			set++
		}
	}

	switch set {
	case 0:
		return trace.Review{}, false, nil
	case 3:
		return trace.Review{Round: cmd.Int("round"), Fixed: cmd.Int("fixed"), Skipped: cmd.Int("skipped")}, true, nil
	default:
		return trace.Review{}, false,
			errors.New("--round, --fixed and --skipped go together: a Review: line carries all three counts")
	}
}

func errWriter(cmd *cli.Command) io.Writer {
	if w := cmd.Root().ErrWriter; w != nil {
		return w
	}

	return os.Stderr
}
