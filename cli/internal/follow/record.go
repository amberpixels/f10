package follow

import (
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/tasksize"
)

// A Recorder writes what a read found moved, for one project.
type Recorder struct {
	Place ledger.Place
	// Saved is the saved board of the caller's checkout and edition. A
	// project has one per checkout and edition, and only the caller knows
	// which it reads. Nil, or false, is none saved.
	Saved func() (lookaround.Facts, bool)
	// Events is the project's rows of Kinds within Known, oldest first,
	// what was just written included.
	Events func() ([]ledger.Event, error)
	Write  func(events ...ledger.Event)
	// Sizes is the newest recorded size of each task, by tasksize.Key,
	// whatever its age. Nil is none.
	Sizes func() map[string]tasksize.Row
}

// A Change is one row Requests wrote.
type Change struct {
	Standing

	// Changed names the facts that moved. It is empty for a baseline: the
	// first read of a request nothing was known about.
	Changed []string
	// Was is how the request stood before, zero for a baseline.
	Was Standing
}

// Moved reports whether fact is among the ones that moved.
func (c Change) Moved(fact string) bool {
	return slices.Contains(c.Changed, fact)
}

// Requests writes a row for each standing with a fact that moved since the
// newest row, else since the saved board. A request neither knows gets a
// baseline row with nothing in changed, so the next read has something to
// compare with. With the rows unreadable it writes nothing, because a
// blind write could record one change twice.
func (r Recorder) Requests(standings []Standing) ([]Change, error) {
	if len(standings) == 0 {
		return nil, nil
	}

	events, err := r.Events()
	if err != nil {
		return nil, err
	}

	log := Read(events)
	board := map[int]Standing{}

	for _, p := range r.saved().PRs {
		board[p.Number] = ofSaved(p.PR)
	}

	var (
		out  []Change
		rows []ledger.Event
	)

	for _, next := range standings {
		if next.PR == 0 {
			continue
		}

		c := Change{}

		prev, known := Standing{}, false
		if seen, ok := log.Requests[next.PR]; ok {
			prev, known = seen.Standing, true
		} else if b, ok := board[next.PR]; ok {
			prev, known = b, true
		}

		c.Standing, c.Changed = Diff(prev, next)

		switch {
		case !known:
			c.Changed = nil
		case len(c.Changed) == 0:
			continue
		default:
			c.Was = prev
		}

		e, err := ledger.NewEvent(ledger.RequestChanged, c.payload(c.Changed))
		if err != nil {
			return out, err
		}

		rows = append(rows, r.placed(e, c.Task))
		out = append(out, c)
		log.Requests[next.PR] = Seen{Standing: c.Standing}
	}

	if len(rows) > 0 {
		r.Write(rows...)
	}

	return out, nil
}

// Tasks writes one task_status_changed row for each task whose status is
// not the one last known, by the newest row, else by the saved board. A
// task neither knows is first seen, and its row says so with an empty was.
// It returns the tasks written.
func (r Recorder) Tasks(tasks []TaskStatus) ([]TaskStatus, error) {
	if len(tasks) == 0 {
		return nil, nil
	}

	events, err := r.Events()
	if err != nil {
		return nil, err
	}

	log := Read(events)
	board := map[string]string{}

	for _, t := range r.saved().Tasks {
		board[strings.ToUpper(t.ID)] = t.Status
	}

	var (
		out  []TaskStatus
		rows []ledger.Event
	)

	for _, t := range tasks {
		if t.ID == "" || t.Status == "" {
			continue
		}

		key := strings.ToUpper(t.ID)

		was, known := "", false
		if seen, ok := log.Tasks[key]; ok {
			was, known = seen.Status, true
		} else if st, ok := board[key]; ok {
			was, known = st, true
		}

		if known && strings.EqualFold(was, t.Status) {
			continue
		}

		e, err := ledger.NewEvent(ledger.TaskStatusChanged, &ledger.TaskStatusChangedPayload{
			Task: t.ID, Status: t.Status, Was: was, Title: t.Title, Url: t.URL,
		})
		if err != nil {
			return out, err
		}

		rows = append(rows, r.placed(e, t.ID))
		out = append(out, t)
		// a task named twice in one read is compared with what was just written
		log.Tasks[key] = t
	}

	if len(rows) > 0 {
		r.Write(rows...)
	}

	return out, nil
}

// sizeLag is how late a tracker's list may still show the size a write
// replaced. It is under trackerOverlap, so a change skipped for it is listed
// again by the next read.
const sizeLag = time.Minute

// TaskSizes writes one task_size_set row for each task whose size on the
// tracker is neither the one last known to be there nor the one it has. began
// is when the read started: a size set after that, or just before it, is newer
// than what the read shows. A task with no size listed says nothing, and one
// only this read knows is left to the next full read.
func (r Recorder) TaskSizes(tasks []TaskStatus, began time.Time) error {
	if !slices.ContainsFunc(tasks, func(t TaskStatus) bool { return t.Size != "" }) {
		return nil
	}

	var known map[string]tasksize.Row
	if r.Sizes != nil {
		known = r.Sizes()
	}

	board := map[string]string{}
	saved := r.saved()

	for _, t := range saved.Pool {
		board[tasksize.Key(t.ID)] = t.Size
	}

	for _, t := range saved.Tasks {
		board[tasksize.Key(t.ID)] = t.Size
	}

	var rows []ledger.Event

	for _, t := range tasks {
		key := tasksize.Key(t.ID)
		row := known[key]
		shown, listed := board[key]

		was, held := row.Size, row.Held
		if !row.Known() {
			was, held = shown, shown
		}

		if t.Size == "" || t.Size == held || !row.Known() && !listed || row.At.Add(sizeLag).After(began) {
			continue
		}

		e, err := tasksize.Event(tasksize.Row{
			Task: t.ID, Size: t.Size, Was: was, By: tasksize.ByTracker, Held: t.Size,
		})
		if err != nil {
			return err
		}

		rows = append(rows, r.placed(e, t.ID))
	}

	if len(rows) > 0 {
		r.Write(rows...)
	}

	return nil
}

func (r Recorder) saved() lookaround.Facts {
	if r.Saved == nil {
		return lookaround.Facts{}
	}

	f, _ := r.Saved()

	return f
}

func (r Recorder) placed(e ledger.Event, task string) ledger.Event {
	e.Project, e.ProjectLocal, e.Checkout = r.Place.Project, r.Place.ProjectLocal, r.Place.Checkout
	e.Task, e.Source = task, ledger.Observed

	return e
}

// Closed is the status recorded for a task that left the tracker's list of
// open tasks and that the tracker states as closed.
const Closed = "closed"

func upper(id string) string { return strings.ToUpper(id) }
