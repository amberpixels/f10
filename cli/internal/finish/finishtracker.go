package finish

import (
	"context"
	"io"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
)

// settleTracker closes what the outcome finished and nothing else closed:
// the host's issue, else a driver's finished word, else a note naming each
// member still open. A failed close is a note, since the work has landed.
func settleTracker(ctx context.Context, in FinishInput, d finishDecision) []string {
	members := closingMembers(in)
	viaPR := false

	switch d.kind {
	case landingPull, landingGone:
		viaPR = true

		if in.HostCloses {
			// settleRiders already settled the riders. The lead's keyword fires
			// only on the default branch, so the lead is closed here only when
			// the PR merged elsewhere. A body with no keyword (Part of #n)
			// delivers part of the task, which stays open
			lead := members[:1]
			if d.pull.Base == "" || d.pull.Base == d.def || len(bodyCloses(d.pull.Body, lead)) == 0 {
				return nil
			}

			members = lead
		}
	case landingUnpushed:
		// the closing line closes it once the default branch reaches origin, as
		// landUnpushed says. Closing it before then is not finish's to do
		if in.HostCloses {
			return nil
		}
	case landingNothing:
		// a task that never landed is not finished work, and landNothing names
		// what stays open. An earlier landing may have been partial, so on the
		// host its issue is named to close, never closed here
		if d.landedAt == "" || (in.HostCloses && landedClosing(ctx, in, d)) {
			return nil
		}

		if in.HostCloses {
			return []string{"no PR closes " + strings.Join(refIDs(members), ", ") + ": close it on the tracker"}
		}
	case landingSpike:
	default:
		return nil
	}

	return closeOnTracker(ctx, in, members, viaPR)
}

// closeOnTracker closes each member the tracker does not state closed.
func closeOnTracker(ctx context.Context, in FinishInput, members []ref.Ref, viaPR bool) []string {
	open := slices.DeleteFunc(slices.Clone(members), func(m ref.Ref) bool { return in.closedOnTracker(ctx, m) })
	if len(open) == 0 {
		return nil
	}

	var (
		notes []string
		left  []ref.Ref
	)

	switch {
	case in.HostCloses && in.CloseTask != nil:
		var closed []string

		for _, m := range open {
			in.step("closing " + m.ID)

			if err := in.CloseTask(ctx, m); err != nil {
				notes = append(notes, "closing "+m.ID+" failed: "+err.Error())
				left = append(left, m)

				continue
			}

			closed = append(closed, m.ID)
		}

		if len(closed) > 0 {
			notes = append(notes, "closed "+strings.Join(closed, ", ")+" on the tracker")
		}
	case in.Finished != nil:
		var moved []string

		for _, m := range open {
			if err := in.Finished(ctx, m); err != nil {
				notes = append(notes, "marking "+m.ID+" finished on the tracker failed: "+err.Error())
				left = append(left, m)

				continue
			}

			moved = append(moved, m.ID)
		}

		if len(moved) > 0 {
			notes = append(notes, "marked "+strings.Join(moved, ", ")+" finished on the tracker")
		}
	default:
		left = open
	}

	if len(left) == 0 {
		return notes
	}

	ids := strings.Join(refIDs(left), ", ")
	if viaPR {
		return append(notes, "the tracker is not closed by the merge: close "+ids+" there")
	}

	return append(notes, "no PR closes "+ids+": close it on the tracker")
}

// closingMembers is the lead and the riders --close chose.
func closingMembers(in FinishInput) []ref.Ref {
	var out []ref.Ref

	for _, m := range in.Task.MemberRefs() {
		if m.ID == in.Task.ID || slices.Contains(in.Close, m.ID) {
			out = append(out, m)
		}
	}

	return out
}

// FinishedMove sets a task to tracker.status's finished word, or is nil when
// none is declared, as start.StartedMove does for started.
func FinishedMove(t *target.Target) func(context.Context, ref.Ref) error {
	word := t.Effective.TrackerStatus["finished"]
	if word == "" {
		return nil
	}

	return func(ctx context.Context, task ref.Ref) error {
		return tasksource.TasksFor(t).Update(ctx, io.Discard, task, hostops.Props{Status: word})
	}
}
