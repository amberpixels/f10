package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// leaveRuns runs on every way out of the loop, drained and failed included:
// an interrupted drive leaves no finish record claiming it still runs, and
// no catchup verify running in its own process group.
func (in *DriveInput) leaveRuns(ctx context.Context, runs []*DriveRun) {
	for _, r := range runs {
		if r.active() {
			in.parkFinish(ctx, r)
		}

		in.finishWork(ctx, r, workLeft)
		in.hideWork(r)

		in.dropHanding(ctx, r)

		if r.Job != nil {
			r.Job.halt()
		}
	}
}

// end prints the result now, so a halt or an ask is on screen when it
// happens, and puts a halt in the ledger for status to read after the exit.
func (in *DriveInput) end(ctx context.Context, r *DriveRun, res driveResult) {
	r.End = &res

	// a cancelled or halted run takes its catchup's verify with it
	if r.Job != nil {
		r.Job.stop()
	}

	how := workLeft
	if res.Code == ui.ExitHalted && !res.Drives {
		how = workFailed
	}

	in.finishWork(ctx, r, how)

	// a finished task's branch took the record with it
	if res.Row != drivectl.RowFinished {
		in.parkFinish(ctx, r)
		in.dropHanding(ctx, r)
	}

	in.saveTask(r, func(t *drivestore.Task) {
		t.Skill, t.Queued, t.Phase, t.Outcome = "", false, drivestore.PhaseEnded, &drivestore.Outcome{
			Row:  res.Row,
			Code: res.Code,
			Base: res.Base,
			At:   in.Now(),
		}
	})
	// an asking task stays leased until the drive exits, since the drive
	// runs on and resumes for its answer; another drive must not claim it
	if res.Code != ui.ExitAsk {
		in.unlease(r, in.Runs)
	}

	if res.Code == ui.ExitAsk && res.ask != "" {
		in.raise(ctx, r, strings.TrimPrefix(res.Row, "asked at "), res.ask, res.askAt)
	}

	switch {
	case res.Code != ui.ExitHalted:
	case !res.fromRun && !res.Drives:
		in.recordHalt(ctx, r, res)
	default:
		in.tellHalt(ctx, r, res)
	}

	// a finished task's lines are its handoff, which finish's report just
	// printed; they wait for the drive's report
	if len(res.Lines) == 0 || res.Row == drivectl.RowFinished {
		fmt.Fprintf(in.Out, "%s: %s\n", in.id(r.Task.Ref.ID), res.Row)

		return
	}

	for _, l := range res.Lines {
		fmt.Fprintln(in.Out, l)
	}
}

func halted(id, skill, reason string) driveResult {
	return driveResult{
		Row:    "halted at " + skill,
		Code:   ui.ExitHalted,
		Lines:  []string{fmt.Sprintf("%s halted at %s: %s", id, skill, reason)},
		Skill:  skill,
		Reason: reason,
	}
}

// tellHalt shows and notifies a halt that writes no ledger row, which the
// daemon's router would otherwise hear of only at the batch's end: one the
// run itself reported, or an end this drive gave the task. A batch the user
// stopped is no halt to tell.
func (in *DriveInput) tellHalt(ctx context.Context, r *DriveRun, res driveResult) {
	if in.Rec == nil || in.Rec.Cancelled != nil || res.Row == rowCancelled || os.Getenv(daemon.NumberFileEnv) == "" {
		return
	}

	id := r.Task.Ref.ID

	if err := asks.NoticeHalt(in.InboxDir, in.Root, in.Rec.Number, r.row(), r.row()+" halted"); err != nil {
		fmt.Fprintf(in.Out, "  showing %s's halt: %v\n", in.id(id), err)
	}

	if in.Tell == nil {
		return
	}

	ev := asknotify.Event{Task: id, What: asknotify.Halted, Text: cmp.Or(res.Reason, res.Row)}
	if err := in.Tell(ctx, ev); err != nil {
		fmt.Fprintf(in.Out, "  notifying %s's halt: %v\n", in.id(id), err)
	}
}

// rowCancelled is the row of a task ended by the user's stop.
const rowCancelled = "cancelled"

// recordHalt puts a halt drive found itself in the ledger, placed in the
// task's worktree when it has one.
func (in *DriveInput) recordHalt(ctx context.Context, r *DriveRun, res driveResult) {
	if in.Record == nil {
		return
	}

	p := haltPayload(res)
	if in.Rec != nil {
		p.Batch, p.Root, p.Main = int32(in.Rec.Number), in.Root, in.Main //nolint:gosec // a batch number
	}

	e := ledger.MustEvent(ledger.TaskHalted, p)
	e.At, e.Task, e.Source = in.Now(), r.Task.Ref.ID, ledger.Observed
	in.Record(ctx, cmp.Or(r.O.Path, in.Main), e)
}

// haltPayload is a halt's ledger payload: the attempts it counted, if any.
func haltPayload(res driveResult) *ledger.TaskHaltedPayload {
	p := &ledger.TaskHaltedPayload{Skill: res.Skill, Reason: res.Reason}

	for _, a := range res.Attempts {
		p.Attempts = append(p.Attempts, a.Reason)
	}

	return p
}

func RecordAt(ctx context.Context, dir string, e ledger.Event) {
	place := ledger.Where(ctx, dir)
	e.Project, e.ProjectLocal, e.Checkout, e.Branch = place.Project, place.ProjectLocal, place.Checkout, place.Branch

	ledger.Record(ctx, e)
}

// baseHead is the base branch's head, "none" for no branch, or why git
// could not read it.
func (in *DriveInput) baseHead(ctx context.Context, b *waitBase) (string, string) {
	head, err := gitx.Ref(ctx, in.Main, b.ref())
	if err != nil {
		return "", "reading " + b.ID + "'s branch: " + err.Error()
	}

	return cmp.Or(head, "none"), ""
}

// A taskEndError carries a task's end up its path instead of applying it
// where it was found; onTask applies it at each per-task entry of the tick.
type taskEndError struct{ res driveResult }

func (e *taskEndError) Error() string { return e.res.Row + ": " + e.res.Reason }

func endWith(res driveResult) error { return &taskEndError{res: res} }

// halt ends the task halted at skill for reason.
func halt(id, skill, reason string) error { return endWith(halted(id, skill, reason)) }

// endOf is the end err carries, if it is one.
func endOf(err error) (driveResult, bool) {
	if e, ok := errors.AsType[*taskEndError](err); ok {
		return e.res, true
	}

	return driveResult{}, false
}

// onTask applies an end r's path returned; any other error goes on up.
func (in *DriveInput) onTask(ctx context.Context, r *DriveRun, err error) error {
	if res, ok := endOf(err); ok {
		in.end(ctx, r, res)

		return nil
	}

	return err
}
