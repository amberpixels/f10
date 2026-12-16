package config

import (
	"context"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command/flownext"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/target"
)

func flowNextCommand() *cli.Command {
	return &cli.Command{
		Name:  "next",
		Usage: "print the next unit of ship's flow: its step, overlay and procedure; move the badge to it",
		Description: "The first call names the flow with --start and declares the badge's pipeline. Each later call " +
			"moves past the unit printed last, reading the PR's checks and running the catchup guard's check where an " +
			"entry needs them, and prints `flow: done` after the last. A ship stopped failed, partial or blocked is " +
			"never moved on. --again and --show print without moving.",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "start",
				Usage: "start the flow `NAME`: declare the pipeline and print its first unit",
			},
			runplan.PaceFlag(),
			&cli.StringFlag{Name: "task", Usage: "the task `ID` the run ships, else the one the run records"},
			&cli.StringFlag{
				Name:  "kind",
				Usage: "the task's `KIND` when no saved plan records it, such as spike for a planless run's inline plan",
			},
			&cli.StringFlag{Name: "resume-at", Usage: "with --start, begin at `ENTRY`, the daemon's resume steering"},
			&cli.IntFlag{Name: "entry", Usage: "with --resume-at, the `N`th entry, where the flow names it twice"},
			&cli.BoolFlag{Name: "driven", Usage: "the procedures for a driven run: questions become asks"},
			&cli.BoolFlag{Name: "again", Usage: "print the current unit again, moving nothing"},
			&cli.StringFlag{
				Name:  "show",
				Usage: "print one of ship's units by `NAME` (catchup, ci, judge...), moving nothing",
			},
			&cli.StringFlag{Name: "root", Usage: "the plugin root, else F10_PLUGIN_ROOT or CLAUDE_PLUGIN_ROOT"},
		},
		Action: runFlowNext,
	}
}

func runFlowNext(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	return flownext.Run(ctx, cmd.Root().Writer, t, flownext.Options{
		Root:     cmd.String("root"),
		Start:    cmd.String("start"),
		Pace:     cmd.String("pace"),
		Task:     cmd.String("task"),
		Kind:     cmd.String("kind"),
		ResumeAt: cmd.String("resume-at"),
		Entry:    cmd.Int("entry"),
		Driven:   cmd.Bool("driven"),
		Again:    cmd.Bool("again"),
		Show:     cmd.String("show"),
	})
}
