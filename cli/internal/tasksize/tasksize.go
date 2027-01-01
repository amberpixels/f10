// Package tasksize is how big a task is: who said so, which of two values
// wins, and when a skill may change it. The tracker keeps the size where it
// can, and a task_size_set ledger row keeps the rest. It is a task's size and
// never the lines its branch changed, which task_sized records.
package tasksize

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// Who can set a size. ByTracker is one found changed there, by a person or
// by another machine, which nothing tells apart.
const (
	ByPerson    = "person"
	ByCapture   = "capture"
	ByPlan      = "plan"
	ByImplement = "implement"
	ByTracker   = "tracker"
)

// Skills are the authors --size-by takes.
var Skills = []string{ByCapture, ByPlan, ByImplement}

// Skill reports an author that is a skill, which changes no person's size.
func Skill(by string) bool { return slices.Contains(Skills, by) }

// A Row is a task's newest recorded size, zero for none.
type Row struct {
	Task, Size, Was, By, Why string
	// Held is the size the tracker held after the write, "" for none
	Held string
	At   time.Time
}

// Known reports a row that holds a size.
func (r Row) Known() bool { return r.Size != "" }

// changedThere reports a tracker that shows another size than the row says it
// held. A tracker with none says nothing, since a driver may leave it out.
func (r Row) changedThere(tracker string) bool { return tracker != "" && tracker != r.Held }

// Settle is the size to show: the tracker's as read at readAt against the
// newest row. A write the tracker dropped keeps its row, because the tracker
// then still shows what the row says it held.
func Settle(tracker string, readAt time.Time, row Row) string {
	if !row.Known() || !row.At.After(readAt) && row.changedThere(tracker) {
		return tracker
	}

	return row.Size
}

// Standing is who set the size no skill may change, "" when a skill may. The
// tracker's value is as read now. One with no row here may be a person's, so
// it stands.
func Standing(tracker string, row Row) string {
	switch {
	case row.Known() && row.By == ByPerson && !row.changedThere(tracker):
		return ByPerson
	case row.Known() && row.By == ByTracker, tracker != "" && !row.Known(), row.Known() && row.changedThere(tracker):
		return ByTracker
	}

	return ""
}

// Event is the ledger's row for r, its place left to who records it.
func Event(r Row) (ledger.Event, error) {
	e, err := ledger.NewEvent(ledger.TaskSizeSet, &ledger.TaskSizeSetPayload{
		Task: r.Task, Size: r.Size, Was: r.Was, By: r.By, Why: r.Why, Held: r.Held,
	})
	if err != nil {
		return ledger.Event{}, err
	}

	e.Task, e.Source = r.Task, ledger.Observed

	return e, nil
}

// Key is how Read keys a task id.
func Key(id string) string { return strings.ToUpper(strings.TrimSpace(id)) }

// Fold is each task's newest row among events, oldest first, by Key. One that
// does not decode, or holds a word outside the vocabulary, is skipped.
func Fold(events []ledger.Event) map[string]Row {
	out := map[string]Row{}

	for _, e := range events {
		if e.Kind != ledger.TaskSizeSet {
			continue
		}

		p, err := ledger.Decode[*ledger.TaskSizeSetPayload](e)
		if err != nil || p.GetTask() == "" || trackerdriver.SizeWord(p.GetSize()) == "" {
			continue
		}

		out[Key(p.GetTask())] = Row{
			Task: p.GetTask(), Size: p.GetSize(), Was: p.GetWas(), By: p.GetBy(), Why: p.GetWhy(),
			Held: p.GetHeld(), At: e.At,
		}
	}

	return out
}

// Read is the newest row of each of a project's tasks, whatever its age, of
// every task with no ids given. A ledger that cannot be read has none.
func Read(ctx context.Context, project string, ids ...string) map[string]Row {
	if project == "" {
		return nil
	}

	events, err := ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
		Project: project, Kind: ledger.TaskSizeSet, Tasks: ids,
	})
	if err != nil {
		return nil
	}

	return Fold(events)
}
