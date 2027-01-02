package day

import (
	"slices"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/calendar"
)

// The calendar is a reading of the one list, and writes nothing: a project
// can turn it on or off and no row changes.

// BackAt is when a task put off to date is back: when that day starts. One
// that has to land before the day starts is back from midnight, or it would
// miss its time. A time given in another zone can be on the date before.
func BackAt(date string, w *f10v1.DayWindow, on calendar.Workday) time.Time {
	start := on.StartOf(date)

	if edge, ok := firstEdge(w); ok && edge.Before(start) {
		return on.Midnight(edge.In(start.Location()).Format(time.DateOnly))
	}

	return start
}

// firstEdge is when a window opens, or closes when it has no start.
func firstEdge(w *f10v1.DayWindow) (time.Time, bool) {
	switch {
	case w.GetStart() != nil:
		return w.GetStart().AsTime(), true
	case w.GetEnd() != nil:
		return w.GetEnd().AsTime(), true
	}

	return time.Time{}, false
}

// windowOver reports a window of an earlier day. One with no end is over
// with the day it opened in.
func windowOver(w *f10v1.DayWindow, on calendar.Workday) bool {
	if w.GetEnd() != nil {
		return !w.GetEnd().AsTime().After(on.Start)
	}

	return w.GetStart() != nil && w.GetStart().AsTime().Before(on.Start)
}

// Back splits what was put off into the tasks that are back at now, the ones
// put off first leading, and the ones still off.
func Back(off []PutOff, on calendar.Workday, now time.Time) ([]Task, []PutOff) {
	var (
		back  []Task
		still []PutOff
	)

	for _, p := range off {
		if p.BackOn == "" || now.Before(BackAt(p.BackOn, p.Window, on)) {
			still = append(still, p)

			continue
		}

		t := p.Held
		t.carry(p, on)
		// putting it off to a day was the person's act, as adding it is
		t.Yours = mark(slices.Clone(t.Yours), YoursAdded)
		slices.Sort(t.Yours)
		back = append(back, t)
	}

	// off is newest first
	slices.Reverse(back)

	return back, still
}

// carry marks a task that is back on the date p put it off to.
func (t *Task) carry(p PutOff, on calendar.Workday) {
	t.JoinedAt, t.JoinedOn = BackAt(p.BackOn, p.Window, on), ""
	t.Carried = &Carried{From: on.DateOf(p.At), Reason: p.Reason, Stage: p.Stage, Next: p.Next}
}

// ReadOn says of each open task what an earlier day left: since when it is
// there, since when it had to be done, and whether its window closed. worked
// is when somebody was at work, as Now.Worked gives it.
func ReadOn(tasks []Task, worked []time.Time, on calendar.Workday) []Task {
	out := slices.Clone(tasks)

	for i := range out {
		t := &out[i]

		// one started or added when it was back already stays one that is back
		if p := t.Was; p != nil && t.Carried == nil && !BackAt(p.BackOn, p.Window, on).After(t.JoinedAt) {
			t.carry(*p, on)
		}

		joined := t.JoinedAt
		// one that is back is left over from the first day somebody worked
		// since, and a day off was none
		if t.Carried != nil {
			at := slices.IndexFunc(worked, func(r time.Time) bool { return !r.Before(t.JoinedAt) })
			if at < 0 {
				joined = time.Time{}
			} else {
				joined = worked[at]
			}
		}

		if date := max(on.DateOf(joined), t.JoinedOn); !joined.IsZero() && date < on.Date {
			t.LeftOver = date
		}

		if date := max(on.DateOf(t.MustAt), t.MustOn); t.Must && !t.MustAt.IsZero() && date < on.Date {
			t.MustSince = date
		}

		t.WindowMissed = t.Window.GetEnd() != nil && windowOver(t.Window, on)
	}

	return out
}

// ChangesAt is when the list reads differently with nothing done: the next
// day starts, a task is back, or a window opens.
func ChangesAt(tasks []Task, off []PutOff, on calendar.Workday, now time.Time) time.Time {
	at := on.End

	sooner := func(t time.Time) {
		if t.After(now) && t.Before(at) {
			at = t
		}
	}

	for _, p := range off {
		if p.BackOn != "" {
			sooner(BackAt(p.BackOn, p.Window, on))
		}
	}

	for _, t := range tasks {
		if t.Window.GetStart() != nil {
			sooner(t.Window.GetStart().AsTime())
		}
	}

	return at
}
