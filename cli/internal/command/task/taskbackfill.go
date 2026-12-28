package task

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/regression"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// found is a bug task's newest regression_found row.
type found struct {
	event   ledger.Event
	payload *ledger.RegressionFoundPayload
}

// latestFound is the project's newest regression_found row per bug task,
// in the order the bugs were first found.
func latestFound(ctx context.Context, dir string) ([]found, error) {
	events, err := ledger.ReadEvents(ctx, ledger.Path(ctx),
		ledger.Filter{Project: ledger.Where(ctx, dir).Project, Kind: ledger.RegressionFound})
	if err != nil {
		return nil, err
	}

	var out []found

	for _, e := range events {
		p, err := ledger.Decode[*ledger.RegressionFoundPayload](e)
		if err != nil || e.Task == "" {
			continue
		}

		f := found{event: e, payload: p}

		at := slices.IndexFunc(out, func(o found) bool { return strings.EqualFold(o.event.Task, e.Task) })
		if at < 0 {
			out = append(out, f)
		} else {
			out[at] = f
		}
	}

	return out, nil
}

// runBackfill adds what later versions record to a bug task's regression,
// read from its debug brief. With no task it lists the project's work.
func runBackfill(ctx context.Context, cmd *cli.Command, t *target.Target) error {
	rows, err := latestFound(ctx, t.Dir)
	if err != nil {
		return err
	}

	if cmd.Args().First() == "" {
		return listBackfill(cmd, t, rows)
	}

	// the row's facts are copied, so restating one could only contradict it
	for _, flag := range []string{
		"commit", "lines", "base", "found-by", "confidence", "repro", "class", "claimed", "text",
	} {
		if cmd.IsSet(flag) {
			return ui.Refuse(ui.ExitUsage, "drop --"+flag,
				"--backfill copies the recorded row, and takes only the pattern and --unreviewed")
		}
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return err
	}

	task := r.Head().ID

	at := slices.IndexFunc(rows, func(f found) bool { return strings.EqualFold(f.event.Task, task) })
	if at < 0 {
		return ui.Refuse(ui.ExitUsage, "run "+edition.CLI()+" task regression --backfill for the tasks that have one",
			"%s has no recorded regression to backfill", task)
	}

	old := rows[at]

	if old.payload.GetFaultType() != "" {
		return ui.Refuse(ui.ExitUsage, "nothing to do", "%s already carries a fault pattern", task)
	}

	if _, ok := archive.FindBrief(t.Layout.StorageRoot, old.event.Task); !ok {
		return ui.Refuse(ui.ExitUsage, "leave it as it is: it counts as unclassified",
			"%s has no debug brief to read a pattern from", task)
	}

	in := regression.Input{
		Class: old.payload.GetClass(),

		FaultType:      cmd.String("type"),
		FaultQualifier: cmd.String("qualifier"),
		FaultTrigger:   cmd.String("trigger"),
		Question:       cmd.String("question"),

		UnreviewedReason: cmd.String("unreviewed"),
	}

	if in.FaultType == "" {
		return ui.Refuse(ui.ExitUsage, "pass --type, read from the task's debug brief", "--backfill needs --type")
	}

	if err := checkPattern(in); err != nil {
		return err
	}

	in.Dir, in.StorageRoot, in.Prefix = t.Dir, t.Layout.StorageRoot.Path(), t.Effective.IDPrefix
	in.Flow = originFlow(t.Dir, old.payload.GetCommit())

	p := regression.Backfill(ctx, in, old.payload, worktreeCut(ctx, old.event))

	e, err := ledger.NewEvent(ledger.RegressionFound, p)
	if err != nil {
		return err
	}

	// the old row's place, so a reader scoped to its checkout takes this one as the newest
	e.At, e.Session, e.Task, e.Source = time.Now(), state.Session(), old.event.Task, ledger.Claimed
	e.Project, e.ProjectLocal = old.event.Project, old.event.ProjectLocal
	e.Checkout, e.Branch = old.event.Checkout, old.event.Branch
	ledger.Record(ctx, e)

	line := regression.Line(p) + ", " + strings.Join(
		slices.DeleteFunc([]string{p.GetFaultType(), p.GetFaultQualifier(), p.GetFaultTrigger()},
			func(s string) bool { return s == "" }), " ")
	if reason := p.GetUnreviewedReason(); reason != "" {
		line += ", " + reason
	}

	_, err = fmt.Fprintln(cmd.Writer, line)

	return err
}

// worktreeCut is when the bug's worktree was made: its checkout's oldest
// row for the task, since the row's lines were numbered in that tree.
func worktreeCut(ctx context.Context, row ledger.Event) time.Time {
	first, ok, err := ledger.ReadFirst(ctx, ledger.Path(ctx),
		ledger.Filter{Project: row.Project, Task: row.Task, Checkout: row.Checkout})
	if err != nil || !ok || first.At.After(row.At) {
		return row.At
	}

	return first.At
}

// listBackfill prints each bug task still to backfill with its brief and
// its command, then what is left out and why.
func listBackfill(cmd *cli.Command, t *target.Target, rows []found) error {
	var out strings.Builder

	todo, done, unclassified := 0, 0, 0

	for _, f := range rows {
		if f.payload.GetFaultType() != "" {
			done++

			continue
		}

		b, ok := archive.FindBrief(t.Layout.StorageRoot, f.event.Task)
		if !ok {
			unclassified++

			continue
		}

		todo++

		run := edition.CLI() + " task regression " + f.event.Task +
			` --backfill --type <type> --qualifier <qualifier> --trigger <trigger> --question "<question>"`
		if f.payload.GetClass() == regression.Unreviewed {
			run += " --unreviewed <reason>"
		}

		fmt.Fprintf(&out, "%s (%s)\n  brief: %s\n  $ %s\n", f.event.Task, regression.Line(f.payload), b.Path, run)
	}

	if todo > 0 {
		fmt.Fprintf(&out, "\nRead each brief, then run its command; --help gives every value and its meaning.\n")
	}

	fmt.Fprintf(
		&out,
		"to backfill: %d, with a pattern: %d, unclassified (no debug brief): %d\n",
		todo,
		done,
		unclassified,
	)

	_, err := fmt.Fprint(cmd.Writer, out.String())

	return err
}
