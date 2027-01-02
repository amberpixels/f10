package day

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// The groups read from a task's facts. A proposal that names one of them is
// read as having given no group, because the facts decide these.
const (
	GroupMergeNow    = "merge now"
	GroupSettleFirst = "settle first"
	GroupWaiting     = "waiting"
	GroupInProgress  = "in progress"
)

var groupReasons = map[string]string{
	GroupMergeNow:    "reviewed and green, with nothing to wait for",
	GroupSettleFirst: "an agent can settle what holds it",
	GroupWaiting:     "waits for another person or for a date",
	GroupInProgress:  "still being built or reviewed",
}

// FactGroup reports a group name the facts decide.
func FactGroup(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case GroupMergeNow, GroupSettleFirst, GroupWaiting:
		return true
	}

	return false
}

// NamedGroup reports a group somebody named. FactGroup leaves "in progress"
// out, since a proposal may name that one.
func NamedGroup(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))

	return name != "" && groupReasons[name] == ""
}

// A Fact is what the board knows of a task that the order reads.
type Fact struct {
	// Known is false for a task the board does not hold with a progress:
	// such a task keeps its group and its note as written
	Known bool
	Step  string
	Holds []string
	// Size is how big the task is, one of trackerdriver.Sizes, "" for not known
	Size string
	// Lines is what its change adds and deletes, 0 with no request yet
	Lines int
}

// rank is a task's place by the facts, compared field by field.
type rank struct {
	late    int // 0 for a task that must be done on the date
	by      int64
	waiting int
	step    int
	hold    int
	size    int
	lines   int
}

func (a rank) compare(b rank) int {
	return cmp.Or(
		cmp.Compare(a.late, b.late), cmp.Compare(a.by, b.by), cmp.Compare(a.waiting, b.waiting),
		cmp.Compare(a.step, b.step), cmp.Compare(a.hold, b.hold), cmp.Compare(a.size, b.size),
		cmp.Compare(a.lines, b.lines),
	)
}

// sizeRank is a size's place, smallest first. One not known counts as medium,
// as the page draws it.
func sizeRank(size string) int {
	i, ok := trackerdriver.SizeRank(size)
	if !ok {
		i, _ = trackerdriver.SizeRank("medium")
	}

	return i
}

const never = int64(1<<63 - 1)

// A dueBy is when a task has to land on the date that is planned, and
// whether it has to at all.
type dueBy func(Task) (int64, bool)

// dueOn is the rule of a saved Day, which compares dates.
func dueOn(date string) dueBy { return func(t Task) (int64, bool) { return mustBy(t, date) } }

// dueIn is the rule of a working day, which compares instants: a time before
// the day starts belongs to the day before.
func dueIn(on calendar.Workday) dueBy {
	return func(t Task) (int64, bool) {
		if w := t.Window; w != nil && w.GetStart() == nil && w.GetEnd() != nil {
			if end := w.GetEnd().AsTime(); end.After(on.Start) && !end.After(on.End) {
				return end.Unix(), true
			}
		}

		return never, t.Must
	}
}

// mustBy is when a task that must be done on date has to land. A window
// with no start that closes on the date gives its end. A task the person
// asked for has no time.
func mustBy(t Task, date string) (int64, bool) {
	if w := t.Window; w != nil && w.GetStart() == nil && w.GetEnd() != nil {
		end := w.GetEnd().AsTime()
		if loc, err := time.LoadLocation(w.GetZone()); err == nil {
			end = end.In(loc)
		}

		if end.Format(time.DateOnly) == date {
			return end.Unix(), true
		}
	}

	return never, t.Must
}

// waits reports a task that waits for another person or for a date.
func waits(t Task, f Fact, now time.Time) bool {
	if w := t.Window; w != nil && w.GetStart() != nil && w.GetStart().AsTime().After(now) {
		return true
	}

	return f.Known && lookaround.Waiting(f.Holds)
}

func rankOf(t Task, f Fact, due dueBy, now time.Time) rank {
	r := rank{late: 1, by: never, step: len(lookaround.Steps), size: sizeRank(f.Size), lines: f.Lines}

	if by, must := due(t); must {
		r.late, r.by = 0, by
	}

	if waits(t, f, now) {
		r.waiting = 1
	}

	if at := slices.Index(lookaround.Steps, f.Step); f.Known && at >= 0 {
		// the furthest step has the least work left
		r.step = len(lookaround.Steps) - 1 - at
	}

	switch {
	case lookaround.Settleable(f.Holds):
		r.hold = 2
	case len(f.Holds) > 0:
		r.hold = 1
	}

	return r
}

// pinned reports a task that keeps the place the proposal gave it: one
// with a time to start at, and one that deploys alone.
func pinned(t Task) bool {
	return t.Alone || t.Window != nil && t.Window.GetStart() != nil
}

// Arrange puts a Day's tasks in order by the facts and gives each its
// group, for the date at now. Finished tasks come first as they landed,
// then the planned ones, then the ones closed unmerged. Under a person's
// own order only the groups and the notes are read again.
func Arrange(d *Day, facts map[string]Fact, now time.Time) { arrange(d, facts, dueOn(d.Date), now) }

func arrange(d *Day, facts map[string]Fact, due dueBy, now time.Time) {
	for i := range d.Tasks {
		t := &d.Tasks[i]
		f := facts[key(t.ID)]

		t.MustToday = false
		if _, must := due(*t); must {
			t.MustToday = true
		}

		t.Group = groupOf(*t, f, now)
		t.NoteOutdated = f.Known && len(t.NoteWhile) > 0 && !slices.Contains(t.Yours, YoursNote) &&
			!slices.ContainsFunc(t.NoteWhile, func(h string) bool { return slices.Contains(f.Holds, h) })
	}

	if d.HandOrder {
		// the person's order is among the open tasks: the settled ones still stand apart
		rank := map[string]int{Finished: 0, Planned: 1, Closed: 2}
		slices.SortStableFunc(d.Tasks, func(a, b Task) int { return rank[a.State] - rank[b.State] })
	} else {
		d.Tasks = sorted(d.Tasks, facts, due, now)
	}

	d.Groups = groupsOf(d.Groups, d.Tasks)
	d.Next = nextBy(d.Tasks, facts, now)
}

// groupOf is the task's group. The person's comes first, then waiting by
// the facts, then the proposal's own, then what the facts say.
func groupOf(t Task, f Fact, now time.Time) string {
	if slices.Contains(t.Yours, YoursGroup) || t.State != Planned {
		return t.Group
	}

	if waits(t, f, now) {
		return GroupWaiting
	}

	if !f.Known {
		return t.Group
	}

	if t.Group != "" && !FactGroup(t.Group) {
		return t.Group
	}

	switch {
	case lookaround.Settleable(f.Holds):
		return GroupSettleFirst
	case f.Step == lookaround.StepReady:
		return GroupMergeNow
	}

	return GroupInProgress
}

// groupsOf is the groups the tasks are in, in the order they appear, each
// with the proposal's reason or the built-in one.
func groupsOf(proposed []Group, tasks []Task) []Group {
	var out []Group

	for _, t := range tasks {
		if t.Group == "" || slices.ContainsFunc(out, func(g Group) bool { return g.Name == t.Group }) {
			continue
		}

		g := Group{Name: t.Group, Reason: groupReasons[t.Group]}

		at := slices.IndexFunc(proposed, func(p Group) bool { return p.Name == t.Group })
		if at >= 0 && g.Reason == "" {
			g.Reason = proposed[at].Reason
		}

		out = append(out, g)
	}

	return out
}

//nolint:gocognit // the sort, then the two rules that hold over it, in the order they apply
func sorted(tasks []Task, facts map[string]Fact, due dueBy, now time.Time) []Task {
	var finished, planned, closed []Task

	for _, t := range tasks {
		switch t.State {
		case Finished:
			finished = append(finished, t)
		case Closed:
			closed = append(closed, t)
		default:
			planned = append(planned, t)
		}
	}

	slices.SortStableFunc(finished, func(a, b Task) int { return a.LandedAt.Compare(b.LandedAt) })

	// the place each pinned task had among the planned ones
	type pin struct {
		at   int
		task Task
	}

	var (
		pins []pin
		free []Task
	)

	for i, t := range planned {
		if pinned(t) {
			pins = append(pins, pin{i, t})
		} else {
			free = append(free, t)
		}
	}

	ranks := map[string]rank{}
	for _, t := range free {
		ranks[key(t.ID)] = rankOf(t, facts[key(t.ID)], due, now)
	}

	// a task that must land first is as urgent as what waits on it. Each
	// pass carries a rank one link further, so the count of tasks bounds it
	for range free {
		moved := false

		for _, t := range free {
			for _, a := range t.After {
				before, ok := ranks[key(a)]
				if ok && ranks[key(t.ID)].compare(before) < 0 {
					ranks[key(a)], moved = ranks[key(t.ID)], true
				}
			}
		}

		if !moved {
			break
		}
	}

	slices.SortStableFunc(free, func(a, b Task) int { return ranks[key(a.ID)].compare(ranks[key(b.ID)]) })

	free = afterPass(free, nil)

	fixed := map[string]bool{}

	for _, p := range pins {
		free = slices.Insert(free, min(p.at, len(free)), p.task)
		fixed[key(p.task.ID)] = true
	}

	// once more over the whole list: a free task still gives way to a
	// pinned one it must follow, and comes before a pinned one that follows it
	free = afterPass(free, fixed)

	return slices.Concat(finished, free, closed)
}

// afterPass moves each task that comes before one it must follow to just
// behind it. A task in fixed is never moved: what it must follow is brought
// in front of it instead. Tasks that wait on each other in a circle, and two
// fixed ones, stay where they are.
func afterPass(tasks []Task, fixed map[string]bool) []Task {
	for range len(tasks) * len(tasks) {
		moved := false

		for i, t := range tasks {
			last := -1

			for j := i + 1; j < len(tasks); j++ {
				follows := slices.ContainsFunc(t.After, func(a string) bool { return key(a) == key(tasks[j].ID) })
				// two fixed tasks keep their places, whatever one says of the other
				if follows && (!fixed[key(t.ID)] || !fixed[key(tasks[j].ID)]) {
					last = j
				}
			}

			if last < 0 {
				continue
			}

			if fixed[key(t.ID)] {
				before := tasks[last]
				tasks = slices.Insert(slices.Delete(tasks, last, last+1), i, before)
			} else {
				tasks = slices.Insert(slices.Delete(tasks, i, i+1), last, t)
			}

			moved = true

			break
		}

		if !moved {
			break
		}
	}

	return tasks
}

// nextBy is the first planned task nothing in the Day holds back that does
// not wait, else the first one nothing holds back.
func nextBy(tasks []Task, facts map[string]Fact, now time.Time) string {
	free := nextWhere(tasks, func(t Task) bool { return !waits(t, facts[key(t.ID)], now) })

	return cmp.Or(free, next(tasks))
}

// ByFacts is ids in the order Arrange would give tasks with nothing but
// their facts: what is closest to done first. Their sizes are left out, so
// among equal steps the order of ids stands, which is by priority.
func ByFacts(ids []string, facts map[string]Fact, date string, now time.Time) []string {
	out := slices.Clone(ids)
	due := dueOn(date)

	of := func(id string) rank {
		f := facts[key(id)]
		f.Size = ""

		return rankOf(Task{ID: id}, f, due, now)
	}

	slices.SortStableFunc(out, func(a, b string) int { return of(a).compare(of(b)) })

	return out
}

// Key is how a fact is keyed for a task id.
func Key(task string) string { return key(task) }
