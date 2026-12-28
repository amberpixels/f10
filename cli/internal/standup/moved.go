package standup

import (
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// A Window is when a moved task should land, in the zone it was given in.
type Window struct {
	Start *time.Time `json:"start,omitempty"`
	End   *time.Time `json:"end,omitempty"`
	Zone  string     `json:"zone"`
}

// Moved is a task put off from one Day to the next working day and not
// landed since: what the report's next section names first.
type Moved struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	From  string `json:"from"` // the date it left, YYYY-MM-DD
	To    string `json:"to"`   // the working day it goes to
	// Reason is the person's, empty when they gave none
	Reason string  `json:"reason"`
	Window *Window `json:"window,omitempty"`
	// Stage and Next are how ready it was when it was moved: the board's
	// word for where it stood, and its next move
	Stage string    `json:"stage"`
	Next  string    `json:"next"`
	At    time.Time `json:"at"`
}

// movedTasks is the tasks the project's Days put off and nothing settled
// since, moved in the period or still due. One the report itself reads as
// shipped or closed is left out: the standup can run before any check of
// the host recorded that it landed.
func movedTasks(days []ledger.Event, tasks map[string]*Task, since, until time.Time) []Moved {
	out := []Moved{}
	today := until.In(time.Local).Format(time.DateOnly)

	for _, m := range day.Read(days).MovedOpen() {
		if m.At.Before(since) && m.To < today {
			continue
		}

		title := ""

		if t := taskNamed(tasks, m.Task); t != nil {
			if t.State == StateShipped || t.State == StateClosed {
				continue
			}

			title = t.Title
		}

		mv := Moved{
			ID: m.Task, Title: title, From: m.From, To: m.To, Reason: m.Reason,
			Stage: m.Stage, Next: m.Next, At: m.At.UTC(),
		}

		if w := m.Window; w != nil {
			mv.Window = &Window{Zone: w.GetZone()}

			if w.GetStart() != nil {
				at := w.GetStart().AsTime()
				mv.Window.Start = &at
			}

			if w.GetEnd() != nil {
				at := w.GetEnd().AsTime()
				mv.Window.End = &at
			}
		}

		out = append(out, mv)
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
