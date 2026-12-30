package standup

import (
	"strings"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// PutOff is a task the person took off Now in the period and that nothing
// ended since: what the report's next section offers first.
type PutOff struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Reason is the person's, empty when they gave none
	Reason string `json:"reason"`
	// Stage and Next are how ready it was when it was put off: the step it
	// stood in, and its next move
	Stage string    `json:"stage"`
	Next  string    `json:"next"`
	At    time.Time `json:"at"`
	// BackOn is the date it is on the table again, in a project with working
	// days, and DayNamed says the person named it. Back says that date came
	BackOn   string  `json:"back_on,omitempty"`
	DayNamed bool    `json:"day_named,omitempty"`
	Back     bool    `json:"back,omitempty"`
	Window   *Window `json:"window,omitempty"`
}

// A Window is when a task put off should land once it is back, in the zone
// it was given in.
type Window struct {
	Start *time.Time `json:"start,omitempty"`
	End   *time.Time `json:"end,omitempty"`
	Zone  string     `json:"zone"`
}

func windowOf(w *f10v1.DayWindow) *Window {
	if w == nil {
		return nil
	}

	out := &Window{Zone: w.GetZone()}

	if w.GetStart() != nil {
		at := w.GetStart().AsTime()
		out.Start = &at
	}

	if w.GetEnd() != nil {
		at := w.GetEnd().AsTime()
		out.End = &at
	}

	return out
}

// putOffTasks is the tasks put off since the time given and still off Now,
// newest first. One put off earlier stays among the candidates alone, unless
// week gives it a date that is still ahead. One
// the report itself reads as shipped or closed is left out: the standup can
// run before any check of the host recorded that it landed.
func putOffTasks(
	rows []ledger.Event,
	tasks map[string]*Task,
	since time.Time,
	week *calendar.Week,
	now time.Time,
) []PutOff {
	out := []PutOff{}

	var on calendar.Workday
	if week != nil {
		on = week.At(now.In(time.Local))
	}

	for _, p := range day.FoldNow(rows).PutOff {
		dated := week != nil && p.BackOn != ""
		if p.At.Before(since) && (!dated || p.BackOn < on.Date) {
			continue
		}

		title := ""

		if t := taskNamed(tasks, p.Task); t != nil {
			if t.State == StateShipped || t.State == StateClosed {
				continue
			}

			title = t.Title
		}

		off := PutOff{ID: p.Task, Title: title, Reason: p.Reason, Stage: p.Stage, Next: p.Next, At: p.At.UTC()}
		if dated {
			off.BackOn, off.DayNamed, off.Window = p.BackOn, p.DayNamed, windowOf(p.Window)
			off.Back = !now.Before(day.BackAt(p.BackOn, p.Window, on))
		}

		out = append(out, off)
	}

	return out
}

func taskNamed(tasks map[string]*Task, id string) *Task {
	if t := tasks[id]; t != nil {
		return t
	}

	for k, t := range tasks {
		if strings.EqualFold(k, id) {
			return t
		}
	}

	return nil
}
