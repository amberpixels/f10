package pr

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// The catchup step's base and method, decided here so the step, ship's
// guard and the dry run read one answer; settling conflicts stays the step's.
// It sits under pr beside pr base, whose recorded base it shares.
func prCatchupCommand() *cli.Command {
	return &cli.Command{
		Name:     "catchup",
		Hidden:   true,
		Category: command.Plumbing,
		Usage: "print what a catchup of the current branch brings in: the base, how it was found, " +
			"the method and why, and the mark a conflict sets",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "guard",
				Usage: "decide as ship's guard before this `ENTRY`: implement, pr or judge",
			},
			&cli.BoolFlag{Name: "no-fetch", Usage: "read the refs at hand instead of fetching origin first"},
			&cli.StringFlag{
				Name: "mark",
				Usage: "write the mark row a guard printed, `'KEY VALUE'`, on the branch, " +
					"also the one a stopped rebase is rebasing; decides and fetches nothing",
			},
		},
		Action: runCatchupBase,
	}
}

func runCatchupBase(ctx context.Context, cmd *cli.Command) error {
	guard := cmd.String("guard")
	if err := stack.CheckGuard(guard); err != nil {
		return err
	}

	if cmd.IsSet("mark") {
		t, err := target.For(ctx, cmd)
		if err != nil {
			return err
		}

		if guard != "" {
			return errors.New("--mark writes a mark a guard already printed: it takes no --guard")
		}

		main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)

		branch, stored, err := stack.SetMark(ctx, t.Layout.CheckoutRoot, main, cmd.String("mark"))
		if err != nil {
			return err
		}

		_, err = fmt.Fprintf(cmd.Writer, "branch: %s\nmark: %s\n", branch, stored)

		return err
	}

	dir, _, err := target.RootDir(cmd)
	if err != nil {
		return err
	}

	p, warning, err := stack.Guard(ctx, dir, guard, !cmd.Bool("no-fetch"))
	if warning != "" {
		ui.Warnf(cmd.ErrWriter, "%s", warning)
	}

	if err != nil {
		return err
	}

	return p.Write(cmd.Writer)
}
