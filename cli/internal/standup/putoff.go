package standup

import (
	"strings"
	"time"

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
}

// putOffTasks is the tasks put off since the time given and still off Now,
// newest first. One put off earlier stays among the candidates alone. One
// the report itself reads as shipped or closed is left out: the standup can
// run before any check of the host recorded that it landed.
func putOffTasks(rows []ledger.Event, tasks map[string]*Task, since time.Time) []PutOff {
	out := []PutOff{}

	for _, p := range day.FoldNow(rows).PutOff {
		if p.At.Before(since) {
			continue
		}

		title := ""

		if t := taskNamed(tasks, p.Task); t != nil {
			if t.State == StateShipped || t.State == StateClosed {
				continue
			}

			title = t.Title
		}

		out = append(out, PutOff{
			ID: p.Task, Title: title, Reason: p.Reason, Stage: p.Stage, Next: p.Next, At: p.At.UTC(),
		})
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
