package finish

import (
	"context"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// settleTracker closes what the outcome finished and nothing else closed:
// the host's issue, else a driver's finished word, else a note naming each
// member still open. A failed close is a note, since the work has landed.
func settleTracker(ctx context.Context, in FinishInput, d finishDecision) []string {
	if d.kind == landingWontDo {
		// landWontDo closed it already, as all there was to do
		if d.place == noBranch {
			return nil
		}

		// the work is gone either way, so a close that failed stays a note
		notes, _ := settleWontDo(ctx, in)

		return notes
	}

	// the work is in another task's branch, so nothing of it is closed yet
	if d.absorbed != "" {
		return []string{absorbedNote(in, d)}
	}

	members, notes := settleTransient(ctx, in, d, closingMembers(in))
	if len(members) == 0 {
		return notes
	}

	viaPR := false

	switch d.kind {
	case landingPull, landingGone:
		viaPR = true

		// a PR declared to deliver part of its task leaves the lead open on
		// every tracker, as a body with no keyword does on the host
		if s, ok := trace.ParseState(d.pull.Body); ok && s.Part {
			notes = append(notes, in.Task.ID+" stays open: its PR delivered part of it")
			members = slices.DeleteFunc(members, func(m ref.Ref) bool { return m.ID == in.Task.ID })

			if in.HostCloses || len(members) == 0 {
				return notes
			}
		}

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

	return append(notes, closeOnTracker(ctx, in, members, viaPR)...)
}

// settleTransient closes and archives each transient member once its work
// landed, and returns the members a tracker holds. No tracker is asked,
// because a transient task was never on one.
func settleTransient(ctx context.Context, in FinishInput, d finishDecision, members []ref.Ref) ([]ref.Ref, []string) {
	var (
		rest  []ref.Ref
		notes []string
	)

	landed := d.kind == landingPull || d.kind == landingGone || d.kind == landingUnpushed ||
		d.kind == landingSpike || (d.kind == landingNothing && d.landedAt != "")

	for _, m := range members {
		if !m.Transient() {
			rest = append(rest, m)

			continue
		}

		if !landed || in.CloseTransient == nil {
			continue
		}

		if err := in.CloseTransient(ctx, m); err != nil {
			notes = append(notes, "closing "+m.ID+" failed: "+err.Error())
		}
	}

	return rest, notes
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

	if in.Move == nil {
		left = open
	} else {
		move := func(ctx context.Context, m ref.Ref, moment taskstatus.Moment) (bool, error) {
			if in.HostCloses {
				in.step("closing " + m.ID)
			}

			return in.Move(ctx, m, moment)
		}

		var (
			moved []ref.Ref
			errs  map[string]error
		)

		moved, left, errs = taskstatus.MoveAll(ctx, open, taskstatus.Finished, move)
		for _, m := range left {
			if err := errs[m.ID]; err != nil {
				notes = append(notes, in.moving(m.ID)+" failed: "+err.Error())
			}
		}

		if len(moved) > 0 {
			notes = append(notes, in.moved(strings.Join(refIDs(moved), ", "))+" on the tracker")
		}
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

// moving and moved name finished in the tracker's terms: the host's issue
// closes, a driver's task takes its finished word.
func (in FinishInput) moving(id string) string {
	if in.HostCloses {
		return "closing " + id
	}

	return "marking " + id + " finished on the tracker"
}

func (in FinishInput) moved(ids string) string {
	if in.HostCloses {
		return "closed " + ids
	}

	return "marked " + ids + " finished"
}
