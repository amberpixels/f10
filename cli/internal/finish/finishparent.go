package finish

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
)

// deliveredParent is the parent whose last open subtask this finish ends.
type deliveredParent struct {
	ref      ref.Ref
	subtasks []string // every subtask's id, this task's included
}

// A ParentError asks whether a finish of a parent's last open subtask closes
// the parent too. --close-parent and --keep-parent answer it.
type ParentError struct {
	Task     string
	Parent   string
	Subtasks []string
}

func (e ParentError) Error() string {
	return fmt.Sprintf("%s is the last open subtask of %s (%s): pass --close-parent to close %s too, "+
		"or --keep-parent to leave it open", e.Task, e.Parent, strings.Join(e.Subtasks, ", "), e.Parent)
}

// settleParent finds whether this finish ends the parent's last open
// subtask, before anything lands, so a person is asked with the other
// choices. A read that fails is a note: the parent is a side effect, and the
// finish stands without it.
func settleParent(ctx context.Context, in FinishInput, d *finishDecision) error {
	if in.Parent == nil || in.Subtasks == nil || !leadCloses(ctx, in, *d) {
		return nil
	}

	parent, err := in.Parent(ctx, in.Task)
	if errors.Is(err, tasksource.ErrNoParentLink) || (err == nil && parent.ID == "") {
		return nil
	}

	unknown := func(err error) error {
		d.parentNote = fmt.Sprintf("could not tell whether %s's parent is done: %v", in.Task.ID, err)

		return nil
	}

	if err != nil {
		return unknown(err)
	}

	if in.closedOnTracker(ctx, parent) {
		return nil
	}

	kids, err := in.Subtasks(ctx, parent)
	if err != nil && !errors.Is(err, tasksource.ErrNoParentLink) {
		return unknown(err)
	}

	finishing := finishingIDs(in, *d)
	if !slices.ContainsFunc(kids, func(k stack.ChildRow) bool { return k.ID == in.Task.ID }) {
		return nil
	}

	left, err := unfinishedSubtasks(ctx, in, kids, finishing)
	if err != nil {
		return unknown(err)
	}

	if len(left) > 0 {
		return nil
	}

	ids := make([]string, 0, len(kids))
	for _, k := range kids {
		ids = append(ids, k.ID)
	}

	d.parent = &deliveredParent{ref: parent, subtasks: ids}

	if !in.Caller.asksParent() || in.Flags.CloseParent || in.Flags.KeepParent {
		return nil
	}

	return ParentError{Task: in.Task.ID, Parent: parent.ID, Subtasks: ids}
}

// finishingIDs is the members this finish closes. While the riders question
// is still open every rider counts, so the parent question comes in the same
// round. An answer that leaves a rider out drops it.
func finishingIDs(in FinishInput, d finishDecision) []string {
	out := append([]string{in.Task.ID}, in.Done...)

	switch {
	case in.Close != nil:
		out = append(out, in.Close...)
	case d.close != nil:
		out = append(out, d.close...)
	default:
		out = append(out, in.Task.Riders()...)
	}

	return out
}

// leadCloses says whether the outcome leaves the lead closed, by this finish
// or already. It follows settleTracker's cases, so two outcomes keep the
// task open: a host merge whose body says only Part of #n, and an empty
// branch that never landed.
func leadCloses(ctx context.Context, in FinishInput, d finishDecision) bool {
	if d.absorbed != "" {
		return false
	}

	switch d.kind {
	case landingLeftOpen:
		return false
	case landingWontDo:
		// read before settleWontDo closes every open member, so the tracker
		// would still say open
		return true
	case landingNothing:
		switch {
		case d.landedAt == "":
		case in.HostCloses:
			if landedClosing(ctx, in, d) {
				return true
			}
		default:
			return true
		}
	case landingPull, landingGone:
		if !in.HostCloses || len(bodyCloses(d.pull.Body, in.Task.MemberRefs()[:1])) > 0 {
			return true
		}
	default:
		return true
	}

	return in.closedOnTracker(ctx, in.Task)
}

// unfinishedSubtasks names each subtask not done, skipping the ids in
// finishing: open on the tracker, or closed with a branch still here.
func unfinishedSubtasks(
	ctx context.Context,
	in FinishInput,
	kids []stack.ChildRow,
	finishing []string,
) ([]string, error) {
	var (
		unfinished []string
		x          *stack.BranchIndex // read once, at the first closed subtask
		err        error
	)

	for _, k := range kids {
		if slices.Contains(finishing, k.ID) {
			continue
		}

		// a tracker with no state leaves drive to count an archived plan as
		// finished, so the refusal says only the row disagrees
		if !tasksource.ClosedState(k.State) {
			reason := k.ID + " is open"
			if k.Finished {
				reason += " in the tracker though its plan is archived"
			}

			unfinished = append(unfinished, reason)

			continue
		}

		// a tracking ref the host deleted but this clone never pruned counts too,
		// so the ref is named for the user to prune
		if x == nil {
			if x, err = stack.LoadBranchIndex(ctx, in.Main); err != nil {
				return nil, err
			}
		}

		branch, err := x.Any(ctx, k.ID)
		if err != nil {
			return nil, err
		}

		if branch != "" {
			unfinished = append(unfinished, k.ID+" still has branch "+branch)
		}
	}

	return unfinished, nil
}

// closeDelivered moves a parent its subtasks delivered to its finished
// status, which closes it on the host. A tracker with no finished status
// gets a note naming where to close it.
func closeDelivered(ctx context.Context, in FinishInput, parent ref.Ref, ids []string) (string, error) {
	if in.Move != nil {
		step, done := "marking "+parent.ID+" finished", "marked finished"
		if in.HostCloses {
			step, done = "closing "+parent.ID, "closed"
		}

		in.step(step)

		applied, err := in.Move(ctx, parent, taskstatus.Finished)
		if err != nil {
			return "", fmt.Errorf("%s: %w", in.moving(parent.ID), err)
		}

		if applied {
			return done + ": delivered by " + strings.Join(ids, ", "), nil
		}
	}

	return "every subtask is done (" + strings.Join(
		ids,
		", ",
	) + "), and the tracker has no finished status to write: close " +
		parent.ID + " there", nil
}

// parentOutcome closes the delivered parent on a yes, and otherwise leaves
// it open with a line naming the finish that closes it. The sibling read is
// not repeated after the merge, since a closing keyword closes this task on
// the host only some seconds later. left is the parent left open.
func parentOutcome(ctx context.Context, in FinishInput, d finishDecision) ([]string, string) {
	var notes []string
	if d.parentNote != "" {
		notes = append(notes, d.parentNote)
	}

	p := d.parent
	if p == nil {
		return notes, ""
	}

	if in.Caller.asksParent() && in.Flags.CloseParent {
		note, err := closeDelivered(ctx, in, p.ref, p.subtasks)
		if err == nil {
			return append(notes, p.ref.ID+" "+note), ""
		}

		notes = append(notes, err.Error())
	}

	// a person who kept the parent open expects more subtasks, so only an
	// unattended finish leaves the board a row that says it is ready
	if !in.Caller.asksParent() {
		recordParentDelivered(ctx, in, p)
	}

	return append(notes, ParentLeftOpen(edition.From(ctx), p.ref.ID)), p.ref.ID
}

// ParentLeftOpen is the line a finish that left a delivered parent open
// prints, which drive repeats in its report.
func ParentLeftOpen(ed edition.Edition, parent string) string {
	return parent + ": every subtask is done, `" + nextaction.Finish.For(ed, parent) + "` closes it"
}

// recordParentDelivered puts the parent a batch or the watcher left open in
// the ledger, for the board's next moves. A test swaps it.
var recordParentDelivered = func(ctx context.Context, in FinishInput, p *deliveredParent) {
	by := "batch"
	if in.Caller == CallerWatcher {
		by = "watch"
	}

	e, err := ledger.NewEvent(ledger.ParentDelivered,
		&ledger.ParentDeliveredPayload{Parent: p.ref.ID, Subtasks: p.subtasks, By: by})
	if err != nil {
		return
	}

	place := ledger.Where(ctx, in.Main)
	e.At, e.Session, e.Task, e.Source = time.Now(), state.Session(), p.ref.ID, ledger.Observed
	e.Project, e.ProjectLocal, e.Checkout = place.Project, place.ProjectLocal, place.Checkout
	ledger.Record(ctx, e)
}
