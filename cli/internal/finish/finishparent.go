package finish

import (
	"cmp"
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
	"github.com/amberpixels/f10/cli/internal/trace"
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
//
// Only a person is asked. An unattended finish settles its parents after the
// landing (climbParents), when a finish beside it can no longer be missed.
func settleParent(ctx context.Context, in FinishInput, d *finishDecision) error {
	if !in.Caller.asksParent() || in.Parent == nil || in.Subtasks == nil || !leadCloses(ctx, in, *d) {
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

	if len(left.all()) > 0 {
		return nil
	}

	if d.kind == landingWontDo && allDropped(ctx, in, kids, finishing) {
		d.parentNote = parent.ID + " stays open: every subtask was closed as won't do, so nothing was delivered"

		return nil
	}

	ids := childIDs(kids)

	d.parent = &deliveredParent{ref: parent, subtasks: ids}

	if in.Flags.CloseParent || in.Flags.KeepParent {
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
		// settleTracker leaves such a task open on every tracker
		if s, ok := trace.ParseState(d.pull.Body); ok && s.Part {
			break
		}

		if !in.HostCloses || len(bodyCloses(d.pull.Body, in.Task.MemberRefs()[:1])) > 0 {
			return true
		}
	default:
		return true
	}

	return in.closedOnTracker(ctx, in.Task)
}

// A leftover is the subtasks not done, a line each: the ones the tracker has
// open, and the closed ones that still have a branch.
type leftover struct{ open, branched []string }

func (l leftover) all() []string { return slices.Concat(l.open, l.branched) }

// unfinishedSubtasks finds each subtask not done, skipping the ids in
// finishing.
func unfinishedSubtasks(
	ctx context.Context,
	in FinishInput,
	kids []stack.ChildRow,
	finishing []string,
) (leftover, error) {
	var (
		left leftover
		x    *stack.BranchIndex // read once, at the first closed subtask
		err  error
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

			left.open = append(left.open, reason)

			continue
		}

		// a tracking ref the host deleted but this clone never pruned counts too,
		// so the ref is named for the user to prune
		if x == nil {
			if x, err = stack.LoadBranchIndex(ctx, in.Main); err != nil {
				return leftover{}, err
			}
		}

		branch, err := x.Any(ctx, k.ID)
		if err != nil {
			return leftover{}, err
		}

		if branch != "" {
			left.branched = append(left.branched, k.ID+" still has branch "+branch)
		}
	}

	return left, nil
}

// closeDelivered moves a parent its subtasks delivered to its finished
// status, which closes it on the host, and reports whether it did. A tracker
// with no finished status gets a note naming where to close it.
func closeDelivered(ctx context.Context, in FinishInput, parent ref.Ref, ids []string) (string, bool, error) {
	if in.Move != nil {
		step, done := "marking "+parent.ID+" finished", "marked finished"
		if in.HostCloses {
			step, done = "closing "+parent.ID, "closed"
		}

		in.step(step)

		applied, err := in.Move(ctx, parent, taskstatus.Finished)
		if err != nil {
			return "", false, fmt.Errorf("%s: %w", in.moving(parent.ID), err)
		}

		if applied {
			return done + ": delivered by " + strings.Join(ids, ", "), true, nil
		}
	}

	return "every subtask is done (" + strings.Join(
		ids,
		", ",
	) + "), and the tracker has no finished status to write: close " +
		parent.ID + " there", false, nil
}

// A parentReport is what a finish did about the parents of its tasks.
type parentReport struct {
	notes  []string
	asked  string   // the parent a person's finish left open, "" for none
	closed []string // the parents an unattended finish closed
	held   []string // a line per parent it left open with every subtask closed
}

// parentOutcome closes the delivered parent on a person's yes, and otherwise
// leaves it open with a line naming the finish that closes it. A person was
// asked before the landing, so the subtasks are not read again. An unattended
// finish decides here instead.
func parentOutcome(ctx context.Context, in FinishInput, d finishDecision, closes func() bool) parentReport {
	if !in.Caller.asksParent() {
		return climbParents(ctx, in, closedMembers(in, d, closes()))
	}

	var out parentReport
	if d.parentNote != "" {
		out.notes = append(out.notes, d.parentNote)
	}

	p := d.parent
	if p == nil {
		return out
	}

	if in.Flags.CloseParent {
		note, done, err := closeAsked(ctx, in, p)
		if err != nil {
			note = err.Error()
		}

		out.notes = append(out.notes, note)

		if done {
			// after closeAsked let the lock go
			out.notes = append(out.notes, parentsAbove(ctx, in, p.ref)...)

			return out
		}
	} else {
		// a person who keeps the parent open expects more subtasks, so the
		// janitor must not close it on an older row
		recordParentDelivered(ctx, in, p, ledger.ParentKept)
	}

	out.asked = p.ref.ID
	out.notes = append(out.notes, ParentLeftOpen(edition.From(ctx), p.ref.ID))

	return out
}

// closedMembers is the members this finish closed. lead says whether the lead
// is one: a request that delivers part of it still closes the riders it lands.
func closedMembers(in FinishInput, d finishDecision, lead bool) []ref.Ref {
	if !lead && (d.absorbed != "" || !d.kind.landed()) {
		return nil
	}

	return slices.DeleteFunc(closingMembers(in), func(m ref.Ref) bool { return !lead && m.ID == in.Task.ID })
}

// closeAsked closes the parent a person said yes to, unless a finish beside
// this one closed it since the question.
func closeAsked(ctx context.Context, in FinishInput, p *deliveredParent) (string, bool, error) {
	release, err := lockParents(in)
	if err != nil {
		return "", false, err
	}
	defer release()

	if in.closedOnTracker(ctx, p.ref) {
		return p.ref.ID + " is closed already", true, nil
	}

	note, done, err := closeDelivered(ctx, in, p.ref, p.subtasks)
	if err != nil {
		return "", false, err
	}

	if done {
		recordFinished(ctx, in.Main, FinishedEvent(p.ref.ID, in.Caller.by(), time.Now()))
	}

	return p.ref.ID + " " + note, done, nil
}

// ParentLeftOpen is the line a finish that left a delivered parent open
// prints, which drive repeats in its report.
func ParentLeftOpen(ed edition.Edition, parent string) string {
	return parent + ": every subtask is done, `" + nextaction.Finish.For(ed, parent) + "` closes it"
}

// recordParentDelivered puts what became of a parent in the ledger, where its
// newest row holds. A test swaps it.
var recordParentDelivered = func(ctx context.Context, in FinishInput, p *deliveredParent, outcome string) {
	by := cmp.Or(in.Caller.by(), "batch")

	e, err := ledger.NewEvent(ledger.ParentDelivered, &ledger.ParentDeliveredPayload{
		Parent: p.ref.ID, Subtasks: p.subtasks, By: by, Outcome: outcome, Root: in.Root,
	})
	if err != nil {
		return
	}

	place := ledger.Where(ctx, in.Main)
	e.At, e.Session, e.Task, e.Source = time.Now(), state.Session(), p.ref.ID, ledger.Observed
	e.Project, e.ProjectLocal, e.Checkout = place.Project, place.ProjectLocal, place.Checkout
	ledger.Record(ctx, e)
}

func childIDs(kids []stack.ChildRow) []string {
	ids := make([]string, 0, len(kids))
	for _, k := range kids {
		ids = append(ids, k.ID)
	}

	return ids
}
