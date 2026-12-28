package drive

import (
	"fmt"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// newRun is a task's run as a batch first holds it. A task taken back is
// reset to it, so a field DriveRun gains later starts over there too.
func (in *DriveInput) newRun(t DriveTask) *DriveRun {
	return &DriveRun{Task: t, LastCatchup: in.savedCatchup(t), Guarded: in.savedGuard(t)}
}

// rowNames are the ids a record may keep t under: as typed, then its lead's.
func rowNames(t DriveTask) []string {
	return []string{t.Ref.Label() + worktree.SuffixOf(t.Suffix), t.Ref.ID + worktree.SuffixOf(t.Suffix)}
}

// row is the row kept under one of names in the batch's record as last
// read, nil with no record.
func (in *DriveInput) row(names []string) *drivestore.Task {
	if in.Rec == nil {
		return nil
	}

	for _, id := range names {
		if rt := in.Rec.Task(id); rt != nil {
			return rt
		}
	}

	return nil
}

// takeBackNow reads the record once more as the batch is about to leave,
// for a resume written since the tick's read, and reports a task taken back.
func (in *DriveInput) takeBackNow(runs []*DriveRun) bool {
	if in.Rec == nil || in.Rec.Cancelled != nil || in.Draining.Load() {
		return false
	}

	in.refreshRecord()

	return in.Rec.Cancelled == nil && in.takeBack(runs)
}

// takeBack puts each halted task a resume asked for back in play, with the
// tasks that ended only because of it, and reports whether any came back.
// The start pass then opens them under the cap, from where their branches
// stand. Every request is cleared, taken or not.
func (in *DriveInput) takeBack(runs []*DriveRun) bool {
	back := map[*DriveRun]bool{}

	for _, r := range runs {
		if rt := in.row(rowNames(r.Task)); rt == nil || !rt.Resume {
			continue
		}

		in.saveTask(r, func(t *drivestore.Task) { t.Resume = false })

		// a task halted on its base comes back with that base, never alone
		if r.End == nil || r.End.Code != ui.ExitHalted || r.End.Base != "" {
			continue
		}

		if in.reopen(r, "") {
			back[r] = true
		}
	}

	for again := len(back) > 0; again; {
		again = false

		for _, r := range runs {
			b := r.endedOn()
			if b == nil || !back[b] {
				continue
			}

			if in.reopen(r, b.Task.Ref.ID) {
				back[r], again = true, true
			}
		}
	}

	return len(back) > 0
}

// endedOn is the listed base whose halt ended r, nil when r has not ended
// that way.
func (r *DriveRun) endedOn() *DriveRun {
	if r.End == nil || r.End.Base == "" {
		return nil
	}

	for _, b := range append([]*DriveRun{r.Base}, r.Join...) {
		if b != nil && b.Task.Ref.ID == r.End.Base {
			return b
		}
	}

	return nil
}

// reopen resets a halted run to a new one in place, since its dependents
// point at it, and takes its lease again. base names the base it comes
// back with. A lease held elsewhere by now leaves it ended. A hand-back
// mark on the branch stays: the pane that resumed the task set it since.
func (in *DriveInput) reopen(r *DriveRun, base string) bool {
	id := r.Task.Ref.ID
	ended := r.End
	r.End = nil

	if why, ok := in.lease(r); !ok {
		r.End = ended
		fmt.Fprintf(in.Out, "%s: not resumed, %s\n", in.id(id), why)

		return false
	}

	// what a batch started now would read off the branch: the cap finds its
	// checkout by it, and a base the branch records is not passed again,
	// which would move its recorded tip
	task := r.Task
	if branch := r.O.Branch; branch != "" {
		task.Branch = branch

		if task.source != baseFlag && (task.Base != "" || len(task.Join) > 0) {
			task.source = baseBranch
		}
	}

	fresh := in.newRun(task)
	fresh.Base, fresh.Join, fresh.backOn = r.Base, r.Join, r.O.Branch
	*r = *fresh

	in.saveTask(r, func(t *drivestore.Task) {
		t.Outcome, t.Phase, t.Queued, t.Skill, t.Held, t.Resent = nil, drivestore.PhasePending, false, "", "", ""
	})

	if in.Rec != nil {
		asks.ClearTaskNotice(in.InboxDir, in.Root, in.Rec.Number, id)
	}

	if base != "" {
		fmt.Fprintf(in.Out, "%s: resumed with its base %s\n", in.id(id), in.id(base))
	} else {
		fmt.Fprintf(in.Out, "%s: resumed, from where its branch stands\n", in.id(id))
	}

	return true
}

// resumeAskedBack reports a resume written after the batch last read its
// record, for which the batch must run again: the new process resumes the
// task from its branch. Outside the daemon it names the command instead.
func (in *DriveInput) resumeAskedBack() bool {
	if in.Rec == nil || in.Draining.Load() || in.Rec.Cancelled != nil {
		return false
	}

	rec, err := drivestore.Read(in.Root, in.Rec.Number)
	if err != nil || rec.Cancelled != nil {
		return false
	}

	for _, t := range rec.Tasks {
		if !t.Resume {
			continue
		}

		if !in.DaemonRun {
			fmt.Fprintf(in.Out, "%s was resumed as this batch stopped: %s takes it back\n",
				in.id(t.ID), nextaction.Resume.For(in.edition(), t.ID))

			return false
		}

		fmt.Fprintf(in.Out, "%s was resumed as this batch stopped: batch %d resumes for it\n", in.id(t.ID), rec.Number)

		return true
	}

	return false
}
