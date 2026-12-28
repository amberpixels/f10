package task

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ready"
	"github.com/amberpixels/f10/cli/internal/regression"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

func regressionCommand() *cli.Command {
	return &cli.Command{
		Name:     "regression",
		Hidden:   true,
		Category: command.Plumbing,
		Usage: "record a bug task's origin: the task whose commit introduced it and how its review let it " +
			"through, printed as `<origin> (<class>, <confidence>)`; or, with --claimed, the origin its text names",
		ArgsUsage: "<task-id>",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "commit",
				Usage: "the commit that introduced the fault; leave out when none was found",
			},
			&cli.StringSliceFlag{
				Name:  "lines",
				Usage: "`path:start-end` of the faulty lines at --base; repeat for several",
			},
			&cli.StringFlag{Name: "base", Usage: "the revision --lines is numbered in", Value: "HEAD"},
			&cli.StringFlag{
				Name:  "found-by",
				Usage: "one of " + strings.Join(regression.FoundBy, ", "),
				Value: "blame",
			},
			&cli.StringFlag{Name: "confidence", Usage: "one of " + strings.Join(regression.Confidences, ", ")},
			&cli.StringFlag{
				Name:  "repro",
				Usage: "the debug pass's outcome: one of " + strings.Join(regression.Repros, ", "),
			},
			&cli.StringFlag{
				Name:  "class",
				Usage: "out-of-reach, when reading the code shows no diff review could see it",
			},
			&cli.StringFlag{
				Name:  "type",
				Usage: "what was wrong: one of " + regression.Meanings(regression.FaultTypes),
			},
			&cli.StringFlag{
				Name:  "qualifier",
				Usage: "one of " + regression.Meanings(regression.FaultQualifiers),
			},
			&cli.StringFlag{
				Name: "trigger",
				Usage: "what would have exposed the fault, a review trigger when a review could have seen it, " +
					"else a test one; " + regression.TriggerMeanings(),
			},
			&cli.StringFlag{
				Name:  "question",
				Usage: "one line: the question a reviewer would have had to ask to catch the fault",
			},
			&cli.StringFlag{
				Name: "unreviewed",
				Usage: "why no review saw the lines, used only when the ledger and git cannot tell: one of " +
					regression.Meanings(regression.UnreviewedReasons),
			},
			&cli.BoolFlag{
				Name: "backfill",
				Usage: "add the pattern, and the reason for an unreviewed fault, to a regression recorded before " +
					"they existed, read from the task's debug brief; with no task, list the ones to do",
			},
			&cli.StringFlag{Name: "claimed", Usage: "the task id the task's own text names as its origin"},
			&cli.StringFlag{Name: "text", Usage: "with --claimed: the phrase that names it"},
		},
		Action: runTaskRegression,
	}
}

func runTaskRegression(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	if cmd.Bool("backfill") {
		return runBackfill(ctx, cmd, t)
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return err
	}

	task := r.Head().ID

	if origin := cmd.String("claimed"); origin != "" {
		e, err := ledger.NewEvent(ledger.RegressionClaimed,
			&ledger.RegressionClaimedPayload{OriginTask: origin, Text: cmd.String("text")})
		if err != nil {
			return err
		}

		record(ctx, t, task, e)

		return nil
	}

	in, err := regressionInput(cmd)
	if err != nil {
		return err
	}

	in.Dir, in.StorageRoot, in.Prefix = t.Dir, t.Layout.StorageRoot.Path(), t.Effective.IDPrefix
	in.Flow = originFlow(t.Dir, in.Commit)

	p := regression.Attribute(ctx, in)

	e, err := ledger.NewEvent(ledger.RegressionFound, p)
	if err != nil {
		return err
	}

	record(ctx, t, task, e)

	// the brief carries the line to the plan, so no step copies it by hand
	if b, ok := ready.ReadBrief(t.Layout.StorageRoot, task); ok && p.GetOriginTask() != "" {
		if err := ready.SetHeader(b.Path, "regression of", regression.Line(p)); err != nil {
			ui.Warnf(cmd.ErrWriter, "the debug brief was not updated: %v", err)
		}
	}

	_, err = fmt.Fprintln(cmd.Writer, regression.Line(p))

	return err
}

func regressionInput(cmd *cli.Command) (regression.Input, error) {
	in := regression.Input{
		Base:       cmd.String("base"),
		Commit:     cmd.String("commit"),
		FoundBy:    cmd.String("found-by"),
		Confidence: cmd.String("confidence"),
		Repro:      cmd.String("repro"),
		Class:      cmd.String("class"),

		FaultType:      cmd.String("type"),
		FaultQualifier: cmd.String("qualifier"),
		FaultTrigger:   cmd.String("trigger"),
		Question:       cmd.String("question"),

		UnreviewedReason: cmd.String("unreviewed"),
	}

	// with no commit there is nothing to be sure of, so the outcome alone records
	if in.Commit == "" && in.Confidence == "" {
		in.Confidence = regression.Unclear
	}

	for flag, ok := range map[string]bool{
		"--found-by":   slices.Contains(regression.FoundBy, in.FoundBy),
		"--confidence": slices.Contains(regression.Confidences, in.Confidence),
		"--repro":      slices.Contains(regression.Repros, in.Repro),
		"--class":      in.Class == "" || in.Class == regression.OutOfReach,
	} {
		if !ok {
			return in, unknownValue(flag)
		}
	}

	if err := checkPattern(in); err != nil {
		return in, err
	}

	for _, s := range cmd.StringSlice("lines") {
		rg, err := regression.ParseRange(s)
		if err != nil {
			return in, fmt.Errorf("--lines %w", err)
		}

		in.Lines = append(in.Lines, rg)
	}

	if in.Commit != "" && len(in.Lines) == 0 {
		return in, ui.Refuse(
			ui.ExitUsage,
			"pass --lines path:start-end with --commit",
			"--commit needs --lines: the faulty lines it introduced",
		)
	}

	return in, nil
}

func unknownValue(flag string) error {
	return fmt.Errorf("%s: unknown value; see "+edition.CLI()+" task regression --help", flag)
}

// checkPattern checks the fault pattern's words and the stated reason
// against their lists, and the trigger against in's class.
func checkPattern(in regression.Input) error {
	for flag, ok := range map[string]bool{
		"--type":      in.FaultType == "" || regression.Has(regression.FaultTypes, in.FaultType),
		"--qualifier": in.FaultQualifier == "" || regression.Has(regression.FaultQualifiers, in.FaultQualifier),
		"--trigger":   in.FaultTrigger == "" || regression.TriggerGroupOf(in.FaultTrigger) != "",
		"--unreviewed": in.UnreviewedReason == "" ||
			regression.Has(regression.UnreviewedReasons, in.UnreviewedReason),
	} {
		if !ok {
			return unknownValue(flag)
		}
	}

	// no review could see an out-of-reach fault, so a review trigger contradicts the class
	if in.Class == regression.OutOfReach && regression.TriggerGroupOf(in.FaultTrigger) == "review" {
		return ui.Refuse(
			ui.ExitUsage,
			"pass a unit-test, function-test or system-test trigger with --class out-of-reach",
			"--trigger %s is a review trigger, and --class out-of-reach says no review could see the fault",
			in.FaultTrigger,
		)
	}

	return nil
}

// flowKinds are the rows a run's flow leaves, and a review's round.
var flowKinds = []string{
	ledger.StateSet, ledger.StateTask, ledger.StateNote, ledger.StateAsk, ledger.StateWait, ledger.StateStop,
	ledger.StateDone, ledger.StateFinal, ledger.StatePipeline, ledger.StateUnit, ledger.ReviewRoundOpened,
}

// originFlow reads how the ledger saw a task run, up to the commit it
// shipped. It reads what ran then, where project.md says only what the flow
// is today, and a later run of the same task says nothing about this commit.
func originFlow(dir, commit string) func(context.Context, string) (regression.FlowFacts, bool) {
	return func(ctx context.Context, task string) (regression.FlowFacts, bool) {
		path, project := ledger.Path(ctx), ledger.Where(ctx, dir).Project

		events, err := ledger.ReadEvents(ctx, path, ledger.Filter{Project: project, Task: task, Kinds: flowKinds})
		if err != nil {
			return regression.FlowFacts{}, false
		}

		made, err := time.Parse(time.RFC3339, gitx.Out(ctx, dir, "show", "-s", "--format=%cI", commit, "--"))
		dated := err == nil

		var (
			ff          regression.FlowFacts
			with, plain bool // a run with a review, and a recorded flow without one
		)

		for _, e := range events {
			// a round is kept whatever its date: it only stops review-not-run
			if e.Kind == ledger.ReviewRoundOpened {
				ff.Round = true

				continue
			}

			c, err := ledger.Decode[*ledger.ClaimPayload](e)
			if err != nil || dated && e.At.After(made) {
				continue
			}

			// rows older than the pipeline carry only the leaf the run reached
			steps := append([]string{c.GetLeaf()}, c.GetPipeline()...)
			if !slices.ContainsFunc(steps, func(s string) bool { return s != "" }) {
				continue
			}

			ff.Ran = true

			reviewed := slices.ContainsFunc(steps, func(s string) bool { return strings.HasPrefix(s, "review") })
			with = with || reviewed

			if len(c.GetPipeline()) > 0 {
				ff.Entries = c.GetPipeline()
				plain = plain || !reviewed
			}
		}

		ff.Review, ff.Mixed = with, with && plain
		if ff.Ran {
			return ff, true
		}

		first, ok, err := ledger.ReadFirst(ctx, path, ledger.Filter{Project: project})
		if err != nil {
			return ff, false
		}

		ff.Covered = ok && dated && !first.At.After(made)

		return ff, true
	}
}

// record puts e on the ledger as the agent's claim about task.
func record(ctx context.Context, t *target.Target, task string, e ledger.Event) {
	recordAs(ctx, t, task, ledger.Claimed, e)
}

// recordAs puts e on the ledger about task, from source.
func recordAs(ctx context.Context, t *target.Target, task, source string, e ledger.Event) {
	place := ledger.Where(ctx, t.Dir)

	e.At, e.Session, e.Task, e.Source = time.Now(), state.Session(), task, source
	e.Project, e.ProjectLocal, e.Checkout = place.Project, place.ProjectLocal, place.Checkout
	e.Branch = gitx.CurrentBranch(ctx, t.Dir)
	ledger.Record(ctx, e)
}
