// Package pane is the f10 pane noun: a long command, such as a dev server
// or a test run, in a labeled pane beside the agent, where the user sees it
// and the agent waits on its exit code or a ready line.
package pane

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/panerun"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// ExitTimedOut is wait giving up on a command still running, the code
// timeout(1) uses, so an agent under a tool's time cap waits again.
const ExitTimedOut = 124

// DefaultTimeout keeps one wait under a 10-minute tool cap.
const DefaultTimeout = 9 * time.Minute

// inPlace is the fix for every way a pane cannot be had here.
const inPlace = "run the command in place"

// Command is the pane noun.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "pane",
		Usage: "run a long command in a labeled pane beside the agent, wait on it, read it, close it",
		Commands: []*cli.Command{
			{
				Name:      "run",
				Usage:     "start a command in a pane split beside the agent (exit 3: no pane here, run it in place)",
				ArgsUsage: "-- <command> [args...]",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "label", Required: true, Usage: "the `name` wait, read and close take"},
					&cli.BoolFlag{Name: "below", Usage: "split below the agent instead of to its right"},
					&cli.BoolFlag{Name: "replace", Usage: "close a pane still running under this label first"},
				},
				Action: runRun,
			},
			{
				Name: "wait",
				Usage: "wait for the command to exit and exit with its code; with --until, until its output matches " +
					"(exit 124: still running at the timeout, wait again)",
				ArgsUsage: "<label>",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:  "until",
						Usage: "return once the output matches this `regex`, such as a server's ready line",
					},
					&cli.DurationFlag{Name: "timeout", Value: DefaultTimeout, Usage: "give up after this long"},
				},
				Action: runWait,
			},
			{
				Name:      "read",
				Usage:     "print the pane's recent output",
				ArgsUsage: "<label>",
				Flags:     []cli.Flag{&cli.IntFlag{Name: "lines", Value: 200, Usage: "how many `lines`"}},
				Action:    runRead,
			},
			{
				Name:      "close",
				Usage:     "close the pane and forget the label",
				ArgsUsage: "<label>",
				Action:    runClose,
			},
			{
				Name:   "list",
				Usage:  "the labels beside this agent and their state",
				Action: runList,
			},
			{
				Name:      "exec",
				Hidden:    true,
				Category:  command.Plumbing,
				Usage:     "run a pane's command and record its exit code",
				ArgsUsage: "<spec.json>",
				Action:    runExec,
			},
		},
	}
}

// env is what every verb but exec needs: the host's panes, where the agent
// sits, and the registry.
type env struct {
	panes agentctl.CommandPanes
	here  agentctl.Place
	reg   panerun.Registry
	dir   string
}

func load(ctx context.Context, cmd *cli.Command, verb string) (env, error) {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return env{}, err
	}

	// the project's choice reads as no pane here, so callers run it in place
	if t.Effective.PaneCommands == facts.PaneBackground {
		return env{}, ui.Refuse(ui.ExitDeclined, inPlace, "pane %s: project.md sets panes.commands: %s",
			verb, facts.PaneBackground)
	}

	host := agents.Agents(t.Dir)

	panes, ok := host.(agentctl.CommandPanes)
	if !ok {
		return env{}, ui.Refuse(ui.ExitDeclined, inPlace, "pane %s: %s has no command panes", verb, host.Name())
	}

	here := host.Here()
	if here.Slot == "" {
		return env{}, ui.Refuse(ui.ExitDeclined, inPlace, "pane %s: no agent pane here to open beside", verb)
	}

	return env{panes: panes, here: here, reg: panerun.Registry{Dir: t.Layout.StorageRoot.Panes()}, dir: t.Dir}, nil
}

// loadLabeled is load for a verb that takes one label, checked first so a
// usage error reads the same inside a host and out.
func loadLabeled(ctx context.Context, cmd *cli.Command, verb string) (env, panerun.Run, error) {
	if cmd.Args().Len() != 1 {
		return env{}, panerun.Run{}, ui.Refuse(ui.ExitUsage, "name one label", "pane %s: pass one <label>", verb)
	}

	e, err := load(ctx, cmd, verb)
	if err != nil {
		return env{}, panerun.Run{}, err
	}

	run, err := e.find(cmd.Args().First(), verb)

	return e, run, err
}

// find is the run label names, refused when it names none.
func (e env) find(label, verb string) (panerun.Run, error) {
	run, ok, err := e.reg.Find(e.here, label)
	if err != nil {
		return panerun.Run{}, err
	}

	if !ok {
		return panerun.Run{}, ui.Refuse(ui.ExitUsage, edition.CLI()+" pane list shows the labels beside this agent",
			"pane %s: no pane labeled %q beside this agent", verb, label)
	}

	return run, nil
}

func runRun(ctx context.Context, cmd *cli.Command) error {
	label := cmd.String("label")
	if err := panerun.CheckLabel(label); err != nil {
		return ui.Refuse(ui.ExitUsage, "pick another label", "pane run: %v", err)
	}

	argv := cmd.Args().Slice()
	if len(argv) == 0 {
		return ui.Refuse(ui.ExitUsage, "pass the command after --", "pane run: no command")
	}

	e, err := load(ctx, cmd, "run")
	if err != nil {
		return err
	}

	if old, ok, err := e.reg.Find(e.here, label); err != nil {
		return err
	} else if ok {
		if err := e.retire(ctx, old, cmd.Bool("replace")); err != nil {
			return err
		}
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	run, err := panerun.NewRun(label, argv, e.dir, e.here)
	if err != nil {
		return err
	}

	// the spec is written first: the pane's wrapper reads it as it starts
	if err := e.reg.Save(run); err != nil {
		return err
	}

	direction := "right"
	if cmd.Bool("below") {
		direction = "down"
	}

	ref, err := e.panes.RunPane(ctx, agentctl.CommandPane{
		Label: label, Target: e.here.Slot, Direction: direction, Dir: e.dir, Line: e.reg.Line(self, run),
	})
	if err != nil {
		_ = e.reg.Forget(run)

		return ui.Refuse(ui.ExitDeclined, inPlace, "pane run: %v", err)
	}

	run.Kept.Pane, run.Terminal = ref.ID, ref.Terminal
	if err := e.reg.Save(run); err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.Writer, "%s: running in pane %s\n", label, run.Kept.Pane)

	return err
}

// retire clears a label for a new run, refusing one still running unless
// replace says to close it.
func (e env) retire(ctx context.Context, old panerun.Run, replace bool) error {
	err := panerun.Retire(ctx, e.panes, e.reg, old, replace)
	if errors.Is(err, panerun.ErrStillRunning) {
		return ui.Refuse(ui.ExitUsage, "pass --replace to close it, or pick another label",
			"pane run: %q is still running in pane %s", old.Label, old.Kept.Pane)
	}

	return err
}

func runWait(ctx context.Context, cmd *cli.Command) error {
	var until *regexp.Regexp

	if raw := cmd.String("until"); raw != "" {
		re, err := regexp.Compile(raw)
		if err != nil {
			return ui.Refuse(ui.ExitUsage, "pass a Go regular expression", "pane wait: --until: %v", err)
		}

		until = re
	}

	e, run, err := loadLabeled(ctx, cmd, "wait")
	if err != nil {
		return err
	}

	timeout := cmd.Duration("timeout")

	outcome, code, err := panerun.Wait(ctx, e.panes, e.reg, run, panerun.WaitOpts{Until: until, Timeout: timeout})
	if err != nil {
		return fmt.Errorf("pane wait: %s: %w", run.Label, err)
	}

	switch outcome {
	case panerun.Ready:
		_, err := fmt.Fprintf(cmd.Writer, "%s: ready\n", run.Label)

		return err
	case panerun.TimedOut:
		fmt.Fprintf(cmd.Writer, "%s: still running after %s\n", run.Label, timeout)

		return cli.Exit("", ExitTimedOut)
	default:
		fmt.Fprintf(cmd.Writer, "%s: exit %d\n", run.Label, code)

		if code != 0 {
			return cli.Exit("", code)
		}

		return nil
	}
}

func runRead(ctx context.Context, cmd *cli.Command) error {
	e, run, err := loadLabeled(ctx, cmd, "read")
	if err != nil {
		return err
	}

	// a pane id the user's close freed may name another pane by now
	if open, err := panerun.Open(ctx, e.panes, run); err != nil {
		return err
	} else if !open {
		return fmt.Errorf("pane read: %s: %w", run.Label, panerun.ErrPaneGone)
	}

	out, err := e.panes.ReadPane(ctx, run.Kept.Pane, cmd.Int("lines"))
	if err != nil {
		return fmt.Errorf("pane read: %s: %w", run.Label, err)
	}

	_, err = fmt.Fprint(cmd.Writer, panerun.After(out, run.ID))

	return err
}

func runClose(ctx context.Context, cmd *cli.Command) error {
	e, run, err := loadLabeled(ctx, cmd, "close")
	if err != nil {
		return err
	}

	if err := e.retire(ctx, run, true); err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.Writer, "%s: closed\n", run.Label)

	return err
}

func runList(ctx context.Context, cmd *cli.Command) error {
	e, err := load(ctx, cmd, "list")
	if err != nil {
		return err
	}

	runs, err := e.reg.List(e.here)
	if err != nil {
		return err
	}

	for _, run := range runs {
		state := "running"

		if code, done, _ := e.reg.Status(run.ID); done {
			state = fmt.Sprintf("exit %d", code)
		} else if open, err := panerun.Open(ctx, e.panes, run); err == nil && !open {
			state = "gone"
		}

		fmt.Fprintf(cmd.Writer, "%-12s %-8s %s\n", run.Label, state, run.Kept.Pane)
	}

	return nil
}

func runExec(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass the spec path", "pane exec: name one <spec.json>")
	}

	code, err := panerun.Exec(ctx, cmd.Args().First(), os.Stdin, os.Stdout, os.Stderr)
	if err != nil {
		return err
	}

	if code != 0 {
		return cli.Exit("", code)
	}

	return nil
}
