// Package state is the plumbing verbs behind the badge, the run state: a run's
// phases, its task, its note and its pipeline.
package state

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Command is the state noun, which writes the run state the badge renders. No
// session is a silent no-op; an unwritable directory fails, since the daemon
// waits on signals written here, and a malformed call exits 2.
func Command() *cli.Command {
	verb := func(name, args, usage string, apply func(r *state.Run, a cli.Args) error) *cli.Command {
		kind := "state_" + name

		return &cli.Command{
			Name:      name,
			ArgsUsage: args,
			Usage:     usage,
			// notes and asks are free prose: a leading dash is text, not a flag
			SkipFlagParsing: true,
			Action: func(ctx context.Context, cmd *cli.Command) error {
				// flags are not parsed, so a lone --help would be stored as the text
				if a := cmd.Args(); a.Len() == 1 && (a.First() == "--help" || a.First() == "-h") {
					return cli.ShowSubcommandHelp(cmd)
				}

				return writeState(ctx, cmd, kind, apply)
			},
		}
	}

	return &cli.Command{
		Name:   "state",
		Usage:  "write this session's run state, which the daemon, " + edition.CLI() + " stats and " + edition.CLI() + " status read",
		Hidden: true,
		Commands: []*cli.Command{
			verb("set", "<capture|plan|ship> <status> [<leaf>]", "record a phase's status",
				func(r *state.Run, a cli.Args) error {
					return phased(r, func() error { return r.Set(a.Get(0), a.Get(1), a.Get(2)) })
				}),
			taskVerb(verb("task", "<id> [<url>]", "record the task this run is about", nil)),
			verb("note", "<reason> [<next>]", "why a run stopped, and what unblocks it",
				func(r *state.Run, a cli.Args) error { return r.SetNote(a.Get(0), a.Get(1)) }),
			verb(
				"ask",
				"<text> [<context>]",
				"the question a driven run stopped on, options included, and its background",
				func(r *state.Run, a cli.Args) error { return r.SetAsk(a.Get(0), a.Get(1), time.Now()) },
			),
			verb("step", "<name>", "the part a skill with no phases, such as audit, is at",
				func(r *state.Run, a cli.Args) error { return r.SetStep(a.Get(0)) }),
			verb("wait", "<base-task>", "the base task a driven ship stopped for, its branch without code yet",
				func(r *state.Run, a cli.Args) error { return r.SetWait(a.Get(0)) }),
			verb("stop", "guard", "the kind of stop ship left: guard for its catchup guard",
				func(r *state.Run, a cli.Args) error { return phased(r, func() error { return r.SetStop(a.Get(0)) }) }),
			verb("done", "<step>", "record that a step with no phase of its own (catchup) reported",
				func(r *state.Run, a cli.Args) error { return r.SetDone(a.Get(0), time.Now()) }),
			{
				Name:  "show",
				Usage: "the current run, one line per fact",
				Action: func(ctx context.Context, cmd *cli.Command) error {
					sid := state.Session()
					if sid == "" {
						_, err := fmt.Fprintln(cmd.Writer, "no session id - nothing to show")

						return err
					}

					r, err := state.Load(state.Path(state.Dir(ctx), sid))
					if err != nil {
						_, err = fmt.Fprintln(cmd.Writer, "no state for session", sid)

						return err
					}

					statusview.RunRows(
						cmd.Writer,
						r,
						statusview.RunView{ShowRoot: r.Root != "", Now: time.Now(), Limit: ui.Width(cmd.Writer)},
					)

					return nil
				},
			},
			{
				Name:  "clear",
				Usage: "drop this session's state",
				Action: func(ctx context.Context, _ *cli.Command) error {
					if sid := state.Session(); sid != "" {
						state.Clear(state.Dir(ctx), sid)
					}

					return nil
				},
			},
			{
				Name:  "prune",
				Usage: "drop long-dead sessions' files",
				Action: func(ctx context.Context, _ *cli.Command) error {
					state.Prune(state.Dir(ctx), time.Now())

					return nil
				},
			},
		},
	}
}

// phased applies a write to ship's phase, which a catchup's turn never makes:
// the drive reads that phase to decide what to send next.
func phased(r *state.Run, apply func() error) error {
	if r.Turn != "" {
		// the sentinel is built before main sets the edition, so the command is named here
		return fmt.Errorf("%w: `%s done catchup` ends it", state.ErrPhaselessTurn, edition.CLI()+" state")
	}

	return apply()
}

// stateLockWait is how long f10 state waits on a hook's write of the same
// session before it errors.
const stateLockWait = 5 * time.Second

func writeState(ctx context.Context, cmd *cli.Command, kind string, apply func(r *state.Run, a cli.Args) error) error {
	r, err := write(ctx, kind, cmd.Args().Slice(), func(got *state.Run) error { return apply(got, cmd.Args()) })
	if err != nil {
		return err
	}

	// warned with or without a session, so step prose meets it before a real run
	if kind == "state_ask" {
		for _, warning := range asks.Lint(asks.Parse(r.Ask)) {
			fmt.Fprintln(cmd.ErrWriter, edition.CLI()+"-state: "+warning)
		}
	}

	if r.Session == "" {
		return nil
	}

	// the Stop hook raises the ask once the turn ends, so the notification
	// never shows before this banner is on screen
	if kind == "state_ask" {
		if cwd, err := os.Getwd(); err == nil {
			if a, ok := asknotify.AskFromRun(ctx, r, cwd); ok {
				a.ParseText()

				// the model prints this verbatim, so it never types the ask by hand
				_, _ = io.WriteString(cmd.Writer, asks.Banner(a, ""))
			}
		}
	}

	return nil
}

// taskVerb records the task with the url f10 recorded for its id, looked up
// before the session's lock is taken. A claimed url that differs is dropped
// and named, since a model may have picked it from a link to another task.
func taskVerb(c *cli.Command) *cli.Command {
	c.Action = func(ctx context.Context, cmd *cli.Command) error {
		id, claimed := cmd.Args().Get(0), cmd.Args().Get(1)

		known := ""
		if cwd, err := os.Getwd(); err == nil && id != "" {
			known = stack.KnownURL(ctx, cwd, id, "state")
		}

		err := writeState(ctx, cmd, "state_task", func(r *state.Run, _ cli.Args) error {
			return r.SetTask(id, claimed, known)
		})
		if err == nil && known != "" && claimed != "" && claimed != known {
			// a local, so the scan for plain task id prints still reads this line
			name := edition.CLI()
			fmt.Fprintf(cmd.ErrWriter, "%s-state: %s is not %s's url; kept %s\n", name, claimed, id, known)
		}

		return err
	}

	return c
}

// Write applies one badge write as `f10 state <verb> <args>` would, recorded
// in the ledger under state_<verb>, for a command that moves the badge itself
// (flow next). With no session it checks the call and writes nothing.
func Write(ctx context.Context, verb string, args []string, apply func(r *state.Run) error) (*state.Run, error) {
	return write(ctx, "state_"+verb, args, apply)
}

func write(ctx context.Context, kind string, args []string, apply func(r *state.Run) error) (*state.Run, error) {
	// a typo fails even without a session, or step prose would hide it
	// until the first real run
	var (
		r        *state.Run
		applyErr error
		now      = time.Now()
	)

	change := func(got *state.Run, _ bool) (bool, error) {
		r, applyErr = got, apply(got)

		return applyErr == nil && got.Session != "", nil
	}

	// a hook writing the same session holds the lock for an instant
	var err error
	if session := state.Session(); session == "" {
		_, err = change(state.Fresh(""), false)
	} else {
		err = state.Update(ctx, state.Dir(ctx), session, stateLockWait, now, change)
	}

	if ue, ok := errors.AsType[*state.UsageError](applyErr); ok {
		return nil, ui.Refuse(
			ui.ExitUsage,
			"run `"+edition.CLI()+" state --help` for its usage",
			"state: %s",
			ue.Error(),
		)
	}

	if err := cmp.Or(applyErr, err); err != nil {
		return nil, err
	}

	if r.Session == "" {
		return r, nil
	}

	recordClaim(ctx, r, kind, args, now)

	restarts := r.Task != "" && restarts(kind, args)
	if !restarts && !nudges(kind, args) {
		return r, nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return r, nil //nolint:nilerr // the state is saved, and the rest is best effort
	}

	root := layout.Locate(ctx, cwd).StorageRoot.Path()
	if root == "" {
		return r, nil
	}

	if restarts {
		branch := gitx.CurrentBranch(ctx, cwd)
		riders := strings.Fields(branchmeta.Out(ctx, cwd, branch, branchmeta.Riders))
		asks.ClearTaskHalts(asks.Dir(ctx), root, branch, append(riders, r.Task)...)
	}

	if nudges(kind, args) {
		_ = daemon.Nudge(ctx, daemon.RunDir(), root, cwd, kind, true)
	}

	return r, nil
}

// restarts reports a phase written as running: a halt a batch left on the
// task is over then, even when no batch sent the skill. A catchup writes no
// phase, so it leaves a halt up.
func restarts(kind string, args []string) bool {
	return kind == "state_set" && len(args) > 1 && args[1] == "running"
}

// nudges reports a write the daemon acts on before the turn ends: a run
// stopping or done. An ask waits for the Stop hook's nudge, which follows its
// raise. Polling still covers it when the daemon is away.
func nudges(kind string, args []string) bool {
	switch kind {
	case "state_wait", "state_stop", "state_done":
		return true
	case "state_set":
		return len(args) > 1 && (args[1] == "done" || state.Stopped(args[1]))
	}

	return false
}

// recordClaim puts the call in the ledger as the model made it, beside the
// state it left. Its outcome never reaches the exit code.
func recordClaim(ctx context.Context, r *state.Run, kind string, args []string, now time.Time) {
	cwd, _ := os.Getwd()
	place := ledger.Where(ctx, cwd)

	e, err := ledger.NewEvent(kind, ledger.EncodeClaim(r, args))
	if err != nil {
		return
	}

	e.At, e.Session, e.Task, e.Source = now, r.Session, r.Task, ledger.Claimed
	e.Project, e.ProjectLocal, e.Checkout, e.Branch = place.Project, place.ProjectLocal, place.Checkout, place.Branch
	ledger.Record(ctx, e)
}
