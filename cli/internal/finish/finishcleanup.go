package finish

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// archiveRiderPlans archives the plan of each rider this finish closes that
// was planned on its own: left live, it would read as a task still planned.
// A rider kept open keeps its plan, since its work did not land. A failure is
// a note, as the lead's images are.
func archiveRiderPlans(in FinishInput, d finishDecision) ([]render.Fact, string) {
	var (
		rows  []render.Fact
		notes []string
	)

	for _, id := range finishingIDs(in, d) {
		if !slices.Contains(in.Task.Riders(), id) || planKept(in.Storage.Plan(id), d.others, time.Time{}) != "" {
			continue
		}

		plan, _, err := archive.ArchivePlan(in.Storage, id)
		switch {
		case err != nil:
			notes = append(notes, err.Error())
		case plan != "":
			rows = append(rows, render.Fact{Label: "plan " + id, Value: plan, Path: true})
		}
	}

	return rows, strings.Join(notes, "; ")
}

// cleanup archives the task's files, prints the report, then removes what
// the task's checkout place holds. The report goes out before anything
// local does, and the workspace closes last.
func cleanup(ctx context.Context, w io.Writer, in FinishInput, d finishDecision, l landing, errs *cleanupErrs) error {
	// a halt the user settled by finishing the task needs nobody any more
	asks.ClearTaskHalts(asks.Dir(ctx), in.Storage.Path(), d.name, in.Task.Members()...)

	in.phase(PhaseCleanup)
	in.step("archiving the plan")

	a, err := archiveTask(in.Storage, in.Task.ID, l.end, planKept(in.Storage.Plan(in.Task.ID), d.others, time.Time{}),
		errs.check)
	if err != nil {
		return err
	}

	if a.planFailed {
		// a branch gone with its plan live reads as no task to a rerun
		errs.keep = d.stays() + ", since the plan is not archived"
	}

	if d.kind == landingWontDo && a.plan != "" {
		if err := markArchivedPlan(a.plan, in, time.Now()); err != nil {
			l.notes = append(l.notes, "the archived plan does not say why it was not built: "+err.Error())
		}
	}

	notes := textx.AppendNote(l.notes, a.missing)
	notes = textx.AppendNote(notes, a.images)
	notes = textx.AppendNote(notes, seriesLore(&in, l.end))

	rows := l.rows

	if a.plan != "" {
		rows = append(rows, render.Fact{Label: "plan", Value: a.plan, Path: true})
	}

	riders, note := archiveRiderPlans(in, d)
	rows, notes = append(rows, riders...), textx.AppendNote(notes, note)

	// the main checkout stays, so only what ran for the task is stopped there
	checkout := ""
	if d.place == inWorktree {
		checkout = d.path
	}

	stopped, stopNotes := StopServices(ctx, in, checkout)
	rows, notes = append(rows, stopped...), append(notes, stopNotes...)

	if a.handoff != "" && l.hand != nil {
		rows = append(rows, render.Fact{Label: "handoff", Value: a.handoff, Path: true})
	}

	if a.reviews != "" {
		rows = append(rows, render.Fact{Label: "reviews", Value: a.reviews})
	}

	// the report is copied out before the worktree goes and moved only after
	// it, so a rerun after a failed removal still finds the spike
	var spikeDst string

	early := d.spike != "" && d.place == inWorktree && gitx.Inside(d.spike, d.path)

	if d.spike != "" {
		spikeDst, err = spikeArchiveName(in.Storage, in.Task.ID)
		if err == nil && early {
			err = copySpike(d.spike, spikeDst)
		}

		if err := errs.check("archiving the spike report", err); err != nil {
			return err
		}

		if err != nil {
			// removing the worktree would delete the report's only copy
			errs.keep = "the worktree and branch stay, since the spike report is not archived"
		} else {
			rows = append(rows, render.Fact{Label: "spike", Value: spikeDst, Path: true})
		}
	}

	archiveLate := func() error {
		if d.spike == "" || early || spikeDst == "" {
			return nil
		}

		return archiveSpike(d.spike, spikeDst)
	}

	switch d.place {
	case inMainCheckout:
		notes = append(notes, fmt.Sprintf("%s is checked out in the main checkout at %s: after this report "+
			"main switches to %s and the branch is deleted; no worktree removed, no workspace closed",
			d.name, in.Main, d.def))
		rows = append(rows, render.Fact{Label: "path", Value: d.path})
	case noWorktree:
		keepForRerun(errs, d)

		if errs.keep != "" {
			notes = append(notes, d.name+" had no worktree left, and "+errs.keep)
		} else {
			notes = append(notes, d.name+" had no worktree left: only the branch is deleted, no workspace closed")
		}
	case noBranch:
		notes = append(notes, in.Task.ID+" has no branch here or on origin, so there was none to remove")
	default:
		if d.ws != nil {
			rows = append(rows, render.Fact{Label: "workspace", Value: d.ws.ID})
		} else {
			notes = append(
				notes,
				"no "+agents.Agents(in.Main).Name()+" workspace shows the worktree, so nothing to close",
			)
		}

		rows = append(rows, render.Fact{Label: "path", Value: d.path})
	}

	if d.self && d.ws != nil {
		notes = append(notes, "this workspace closes after this report")
	}

	if in.Outcome != nil {
		*in.Outcome = outcomeOf(in.Task.ID, rows, errs.removed, d.place == inWorktree)
		in.Outcome.Notes, in.Outcome.Parent = notes, l.parents.asked
		in.Outcome.ParentsClosed, in.Outcome.ParentsHeld = l.parents.closed, l.parents.held
	}

	if err := render.WriteReport(w, rows, notes); err != nil {
		return err
	}

	if err := archive.WriteHandoff(w, l.hand); err != nil {
		return err
	}

	if err := errs.check("", archive.MoveHandoff(a.handoffSrc, a.handoff)); err != nil {
		return fmt.Errorf("%s, but %w", l.ended, err)
	}

	if in.Handoff != nil && l.hand != nil {
		in.Handoff(l.hand)
	}

	keepForRerun(errs, d)

	if errs.keep != "" {
		return errs.done(in.Task.ID, l.ended)
	}

	switch d.place {
	case inMainCheckout:
		if err := errs.check("", switchMain(ctx, in.Main, d.def, d.name, l.kept)); err != nil {
			return fmt.Errorf("%s, but %w", l.ended, err)
		}

		errs.removed = true

		if err := errs.check("archiving the spike report", archiveLate()); err != nil {
			return fmt.Errorf("%s, but archiving the spike report failed: %w", l.ended, err)
		}

		closeAsks(ctx, in, d)
		finishRecords(w, in, d.name)
		in.sweepNow(ctx)

		return errs.done(in.Task.ID, l.ended)
	case noWorktree:
		in.step("deleting " + d.name)

		err := gitx.DeleteBranch(ctx, in.Main, d.name)
		_ = errs.check("deleting branch "+d.name, err)
		errs.deleted = err == nil

		closeAsks(ctx, in, d)
		finishRecords(w, in, d.name)
		in.sweepNow(ctx)

		return errs.done(in.Task.ID, l.ended)
	case noBranch:
		closeAsks(ctx, in, d)
		finishRecords(w, in, d.name)
		in.sweepNow(ctx)

		return errs.done(in.Task.ID, l.ended)
	case inWorktree:
	}

	return removeWorktree(ctx, w, in, d, l, errs, archiveLate)
}

// closeAsks closes the finished tasks' open questions: their agent goes with
// the checkout, and the inbox would list them until a session starts.
func closeAsks(ctx context.Context, in FinishInput, d finishDecision) {
	asks.CloseTasks(asks.Dir(ctx), in.Storage.Path(), finishingIDs(in, d), time.Now())
}

// keepForRerun keeps the branch after a failed step: a rerun finds the task
// only by it.
func keepForRerun(errs *cleanupErrs, d finishDecision) {
	if errs.keep == "" && len(errs.failed) > 0 {
		errs.keep = d.stays() + " for the rerun"
	}
}

// removeWorktree is the last of a worktree's cleanup: removing the checkout
// deletes the branch, and the record with it, and closing the workspace may
// end this process.
func removeWorktree(ctx context.Context, w io.Writer, in FinishInput, d finishDecision, l landing,
	errs *cleanupErrs, archiveLate func() error,
) error {
	in.step("removing worktree")

	err := removeTaskCheckout(ctx, in, d.path, d.name, l.kept, d.dirty, d.kind == landingSpike)
	if err := errs.check("removing the worktree", err); err != nil {
		return err
	}

	errs.removed = err == nil

	if err := errs.check("archiving the spike report", archiveLate()); err != nil {
		return fmt.Errorf("%s, but archiving the spike report failed: %w", l.ended, err)
	}

	if errs.removed {
		closeAsks(ctx, in, d)
	}

	// before the close, which ends the process on the self-close path
	finishRecords(w, in, d.name)
	in.sweepNow(ctx)

	// closing its own workspace would end this process before the error prints
	if d.self && len(errs.failed) > 0 {
		errs.keep = "this workspace stays open"

		return errs.done(in.Task.ID, l.ended)
	}

	// the caller closes its own workspace once it printed the report
	if d.self && in.Caller.deferSelfClose() && d.ws != nil {
		if in.Outcome != nil {
			in.Outcome.CloseWorkspace, in.Outcome.ClosedWorkspace = d.ws.ID, true
			if d.mainWS != nil {
				in.Outcome.FocusWorkspace = d.mainWS.ID
			}
		}

		return errs.done(in.Task.ID, l.ended)
	}

	if d.ws != nil {
		b := agents.Agents(in.Main)

		if d.mainWS != nil {
			err := agents.LeaveWorkspace(ctx, b, d.ws.ID, d.mainWS.ID)
			if err := errs.check("focusing the main workspace", err); err != nil {
				return err
			}
		}

		err := b.Close(ctx, d.ws.ID)
		if err := errs.check("closing workspace "+d.ws.ID, err); err != nil {
			return err
		}

		if err == nil && in.Outcome != nil {
			in.Outcome.ClosedWorkspace = true
		}
	}

	return errs.done(in.Task.ID, l.ended)
}

// outcomeOf reads what a finish did from its report's rows. ClosedWorkspace
// is set by removeWorktree, since a workspace row only says one was found.
func outcomeOf(task string, rows []render.Fact, removed, worktree bool) Finished {
	out := Finished{Task: task, RemovedBranch: removed, RemovedWorktree: worktree}

	for _, r := range rows {
		switch r.Label {
		case "pr":
			out.PR = r.Value
		case "merge":
			out.Commit = r.Value
		}
	}

	return out
}
