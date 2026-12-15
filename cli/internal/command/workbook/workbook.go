// Package workbook is `f10 workbook`: the mechanical procedure for a skill
// or a step, filled in from this repo's facts.
package workbook

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/workbook"
)

func Command() *cli.Command {
	return &cli.Command{
		Name:      "workbook",
		Usage:     "the commands a skill or step runs, in order, filled in for this repo; no name lists the names",
		ArgsUsage: "[<skill> | <step> | step:<name>]",
		Description: "A bare name that is both a skill and a step (plan, capture, review) is the skill; " +
			workbook.StepPrefix + "<name> picks the step. Judgment stays in the skills: this prints only what a program could check.",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "task", Usage: "fill in this task `ID`"},
			&cli.StringFlag{Name: "kind", Usage: "the task's `KIND`: " + strings.Join(workbook.Kinds, ", ")},
			&cli.BoolFlag{Name: "driven", Usage: "the procedure for a driven run: questions become asks"},
			&cli.StringFlag{Name: "flow", Usage: "the flow `NAME` ship runs"},
			&cli.StringFlag{Name: "pace", Usage: "the pace `NAME` ship runs the flow at"},
			ui.JSONFlag("emit the procedure as JSON"),
		},
		Action: run,
	}
}

func run(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() > 1 {
		return ui.Refuse(ui.ExitUsage, "run `"+edition.CLI()+" workbook` for the names", "workbook takes one name")
	}

	if k := cmd.String("kind"); k != "" && !slices.Contains(workbook.Kinds, k) {
		return ui.Refuse(ui.ExitUsage, "pass one of "+strings.Join(workbook.Kinds, ", "), "workbook: no kind %s", k)
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	f := workbook.FromEffective(edition.Process(), t.Effective, t.Layout.StorageRoot.Path())

	name := cmd.Args().First()
	if name == "" {
		return list(cmd, f)
	}

	// a flow the project does not declare would only fail later, at the start
	if flow := cmd.String("flow"); flow != "" {
		if _, err := runplan.PacedFlow(t.Effective, "", flow); err != nil {
			return ui.Refuse(ui.ExitUsage, "run `"+edition.CLI()+" flow` for the flows this project declares",
				"workbook: %v", err)
		}
	}

	p, err := workbook.Lookup(name, f, workbook.Args{
		Task:   cmd.String("task"),
		Kind:   cmd.String("kind"),
		Driven: cmd.Bool("driven"),
		Flow:   cmd.String("flow"),
		Pace:   cmd.String("pace"),
	})

	if unknown, ok := errors.AsType[workbook.UnknownError](err); ok {
		return ui.Refuse(ui.ExitUsage, "pass one of "+strings.Join(unknown.Names, ", "), "workbook: %v", unknown)
	}

	if err != nil {
		return err
	}

	if cmd.Bool("json") {
		return ui.JSON(cmd.Root().Writer, struct {
			workbook.Procedure

			Facts workbook.Facts `json:"facts"`
		}{p, f})
	}

	_, err = fmt.Fprint(cmd.Root().Writer, workbook.Render(p, f))

	return err
}

func list(cmd *cli.Command, f workbook.Facts) error {
	names := workbook.Names(f.Edition)

	if cmd.Bool("json") {
		return ui.JSON(cmd.Root().Writer, names)
	}

	w := cmd.Root().Writer
	fmt.Fprintf(w, "%s workbook <name>: the procedure for a skill or a step\n\n", f.Edition.CLI())

	for _, n := range names {
		fmt.Fprintln(w, "  "+n)
	}

	return nil
}
