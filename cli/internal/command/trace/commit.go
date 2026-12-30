package trace

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/transient"
)

// CommitCommand is `f10 commit`, which appends the step's trailers to a git
// commit or, with --merge, a git merge. So no step builds that call by hand.
// A failed trailers lookup commits nothing. The findings the commit fixed get
// its sha here, because only now does it exist.
func CommitCommand() *cli.Command {
	return &cli.Command{
		Name:   "commit",
		Hidden: true,
		// a message is prose, so a comma in it never splits the flag
		DisableSliceFlagSeparator: true,
		Category:                  command.Plumbing,
		Usage:                     "git commit, or git merge with --merge, with the step's trailers appended",
		Flags: []cli.Flag{
			&cli.StringSliceFlag{
				Name:     "message",
				Aliases:  []string{"m"},
				Usage:    "a paragraph of the message, the subject first; repeat for the body",
				Required: true,
			},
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
			&cli.StringFlag{
				Name:  "merge",
				Usage: "merge this `BASE` into the branch with --no-edit instead of committing; a conflict exits as git does, and a later commit through this command concludes it",
			},
			&cli.BoolFlag{
				Name:    "all",
				Aliases: []string{"a"},
				Usage:   "stage every tracked change first, as git commit -a",
			},
		},
		Action: runCommit,
	}
}

func runCommit(ctx context.Context, cmd *cli.Command) error {
	var paragraphs []string

	for _, m := range cmd.StringSlice("message") {
		if m = strings.TrimSpace(m); m != "" {
			paragraphs = append(paragraphs, m)
		}
	}

	paragraphs, cut := stripAttribution(paragraphs)
	if cut > 0 {
		fmt.Fprintf(errWriter(cmd), "%s commit: left out %d AI attribution %s; a commit names its author only\n",
			edition.CLI(), cut, map[bool]string{true: "line", false: "lines"}[cut == 1])
	}

	if len(paragraphs) == 0 {
		return errors.New("commit needs a subject: -m <subject>")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	// the trailers may name a transient task, and the message people read may not
	if err := transient.Refuse(t.Effective.IDPrefix, "the commit message", paragraphs...); err != nil {
		return err
	}

	trailers, err := renderTrailers(ctx, cmd)
	if err != nil {
		return err
	}

	if trailers = strings.TrimSpace(trailers); trailers != "" {
		paragraphs = append(paragraphs, trailers)
	}

	before := revParse(ctx, t.Dir, "HEAD")

	if err := runGit(ctx, cmd, t.Dir, gitArgs(cmd.String("merge"), cmd.Bool("all"), paragraphs)); err != nil {
		return err
	}

	recordCommit(ctx, t.Dir, before)

	if revParse(ctx, t.Dir, "HEAD") != before {
		recordFixes(ctx, t, cmd.String("task"), cmd.String("step"), cmd.Int("round"), errWriter(cmd))
	}

	return nil
}

// recordCommit records the commit git just made, so the ledger holds it
// however the caller cut this command's output. Gated, as the hook's
// commits are: outside an f10 run it records nothing.
func recordCommit(ctx context.Context, dir, before string) {
	session := state.Session()

	sha := revParse(ctx, dir, "--short", "HEAD")
	if session == "" || sha == "" || revParse(ctx, dir, "HEAD") == before {
		return
	}

	e, err := ledger.NewEvent(ledger.Committed, &ledger.CommittedPayload{
		Branch:  revParse(ctx, dir, "--abbrev-ref", "HEAD"),
		Sha:     sha,
		Subject: gitOut(ctx, dir, "log", "-1", "--format=%s", "HEAD"),
	})
	if err != nil {
		return
	}

	place := ledger.Where(ctx, dir)
	e.At, e.Session, e.Source = time.Now(), session, ledger.Observed
	e.Project, e.ProjectLocal, e.Checkout, e.Branch = place.Project, place.ProjectLocal, place.Checkout, place.Branch

	if r, err := state.Load(state.Path(state.Dir(ctx), session)); err == nil {
		e.Task = r.Task
	}

	ledger.RecordGated(ctx, e)
}

func revParse(ctx context.Context, dir string, args ...string) string {
	return gitOut(ctx, dir, append([]string{"rev-parse", "--verify", "-q"}, args...)...)
}

func gitOut(ctx context.Context, dir string, args ...string) string {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir = dir

	out, err := c.Output()
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}

// gitArgs is the git call: a merge when base is set, else a commit. Each
// paragraph is one -m, which git joins with a blank line.
func gitArgs(base string, all bool, paragraphs []string) []string {
	args := []string{"commit"}

	switch {
	case base != "":
		args = []string{"merge", "--no-edit", base}
	case all:
		args = append(args, "--all")
	}

	for _, p := range paragraphs {
		args = append(args, "-m", p)
	}

	return args
}

// runGit passes git's output through untouched, since the hook reads the
// commit line from it, and exits with git's code.
func runGit(ctx context.Context, cmd *cli.Command, dir string, args []string) error {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir, c.Stdout, c.Stderr = dir, cmd.Writer, errWriter(cmd)

	err := c.Run()

	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return cli.Exit("", exit.ExitCode())
	}

	return err
}

// attribution matches a message line that credits an AI tool. A co-author
// trailer matches only from a no-reply or bot address, so a person named
// like a tool or writing from a vendor's domain stays. A tool's "generated
// with" footer matches only as a whole line, so a sentence of the body stays.
var attribution = regexp.MustCompile(`(?i)^\s*(` +
	`co-authored-by:\s*(claude|github copilot|copilot|chatgpt|openai codex|codex|gemini|cursor agent)\b[^<]*` +
	`<[^>]*(no-?reply|\[bot\])[^>]*>\s*$` +
	`|co-authored-by:.*<[^>@]*no-?reply[^>@]*@(anthropic\.com|openai\.com|cursor\.com)>\s*$` +
	`|claude-session:` +
	`|\W*generated (with|by) \[?(claude code|github copilot|chatgpt|gemini|codex|cursor)\]?(\([^)]*\))?\W*$` +
	`)`)

// stripAttribution drops the AI attribution lines from a message's
// paragraphs, and a paragraph left empty, and counts the lines dropped.
// Every commit f10 makes goes through here, so no step repeats the rule.
func stripAttribution(paragraphs []string) ([]string, int) {
	var (
		out []string
		cut int
	)

	for _, p := range paragraphs {
		var kept []string

		for line := range strings.SplitSeq(p, "\n") {
			if attribution.MatchString(line) {
				cut++

				continue
			}

			kept = append(kept, line)
		}

		if p = strings.TrimSpace(strings.Join(kept, "\n")); p != "" {
			out = append(out, p)
		}
	}

	return out, cut
}
