// Package day folds a project's day_* ledger rows into the Day of a date,
// which is the plan for that date. A Day holds its groups, its tasks in
// order, what was left out and what was put off. Nothing stores a Day whole,
// so every reader folds the same rows and every change stays on record.
//
// Nothing writes a Day any more. Now replaced it: the tasks on the table,
// with no date, folded from the now_* rows and starting from the last Day.
package day

import (
	"slices"
	"strings"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// Kinds are the ledger kinds a Day is folded from.
var Kinds = []string{ledger.DayProposed, ledger.DayEdited, ledger.DayTaskMoved, ledger.DayTaskLanded}

// The states of a task in a Day.
const (
	Planned  = "planned"
	Finished = "finished" // its request merged
	Closed   = "closed"   // its request closed unmerged
)

// How a request landed, as day_task_landed stores it.
const (
	Merged       = "merged"
	ClosedLanded = "closed"
	// FinishedLanded and DroppedLanded are a member of a bundle that ended
	// with no request, the second closed as won't do
	FinishedLanded = "finished"
	DroppedLanded  = "dropped"
)

// What a person can set on a task, as Task.Yours names it.
const (
	YoursGroup  = "group"
	YoursNote   = "note"
	YoursAfter  = "after"
	YoursWindow = "window"
	YoursAdded  = "added"
	YoursMust   = "must"
)

// A Group is a short label tasks share, with one line of why.
type Group struct {
	Name   string
	Reason string
}

// A Task is one task of a Day.
type Task struct {
	ID string
	// Label is the proposal's short name for the timeline, empty with none
	Label     string
	Group     string
	Note      string
	After     []string
	Window    *f10v1.DayWindow
	PR        int
	Additions int
	Deletions int
	State     string
	LandedAt  time.Time
	// Carried is set for a task put off from an earlier Day
	Carried *Carried
	// Yours names the fields a person set, which no proposal overwrites
	Yours []string
	// Must is the person's word that the task is for this date, and Alone
	// marks a change that deploys by itself
	Must  bool
	Alone bool
	// NoteWhile are the holds the note is about, none for a timeless one
	NoteWhile []string
	// MustToday and NoteOutdated are set by Arrange, with a facts group
	MustToday    bool
	NoteOutdated bool
	// JoinedAt is when the task joined Now, zero in a Day
	JoinedAt time.Time
}

// Carried is where a carried task came from and how ready it was then.
type Carried struct {
	From   string
	Reason string
	Stage  string
	Next   string
}

// An Out is a task left out of the Day. Yours marks one a person removed.
type Out struct {
	Task   string
	Reason string
	Yours  bool
}

// A Moved is a task put off from the Day From to the working day To.
type Moved struct {
	Task   string
	From   string
	To     string
	Reason string
	Window *f10v1.DayWindow
	Stage  string
	Next   string
	At     time.Time
}

// A Day is a project's plan for one date.
type Day struct {
	Date string
	Zone string
	// Saved is false for a date with no proposal and no change: such a Day
	// holds only what was carried into it
	Saved   bool
	Groups  []Group
	Tasks   []Task
	LeftOut []Out
	Moved   []Moved
	// HandOrder says a person's order stands
	HandOrder bool
	// Next is the first planned task nothing in the Day holds back
	Next string
	// Earlier and Later are the nearest saved Days around this one
	Earlier string
	Later   string
}

// A Pending is a task whose request the host may still merge: a planned
// one, or one whose request closed unmerged, which can be reopened.
type Pending struct {
	Day   string
	Task  string
	PR    int
	State string
}

type row struct {
	at       time.Time
	proposed *ledger.DayProposedPayload
	edited   *ledger.DayEditedPayload
	moved    *ledger.DayTaskMovedPayload
	landed   *ledger.DayTaskLandedPayload
}

func (r row) day() string {
	switch {
	case r.proposed != nil:
		return r.proposed.GetDay()
	case r.edited != nil:
		return r.edited.GetDay()
	case r.moved != nil:
		return r.moved.GetDay()
	default:
		return r.landed.GetDay()
	}
}

// A Log is one project's day rows, oldest first.
type Log struct{ rows []row }

// Read decodes events, oldest first, into a Log. A row that does not decode,
// or of another kind, is skipped: one bad row must not empty every Day.
func Read(events []ledger.Event) Log {
	var l Log

	for _, e := range events {
		r := row{at: e.At}

		var err error

		switch e.Kind {
		case ledger.DayProposed:
			r.proposed, err = ledger.Decode[*ledger.DayProposedPayload](e)
		case ledger.DayEdited:
			r.edited, err = ledger.Decode[*ledger.DayEditedPayload](e)
		case ledger.DayTaskMoved:
			r.moved, err = ledger.Decode[*ledger.DayTaskMovedPayload](e)
		case ledger.DayTaskLanded:
			r.landed, err = ledger.Decode[*ledger.DayTaskLandedPayload](e)
		default:
			continue
		}

		if err != nil || !ValidDate(r.day()) {
			continue
		}

		l.rows = append(l.rows, r)
	}

	return l
}

// ValidDate reports whether s is a date as a Day spells it.
func ValidDate(s string) bool {
	_, err := time.Parse(time.DateOnly, s)

	return err == nil
}

func key(task string) string { return strings.ToUpper(strings.TrimSpace(task)) }

// Saved is every date with a proposal or a person's change, in order.
func (l Log) Saved() []string {
	var out []string

	for _, r := range l.rows {
		if r.proposed != nil || r.edited != nil {
			out = append(out, r.day())
		}
	}

	slices.Sort(out)

	return slices.Compact(out)
}

// person is what a person set on one task of a Day, by the row that set it.
type person struct {
	group, note *string
	must        *bool
	after       *[]string
	window      *f10v1.DayWindow
	windowAt    int
	added       *f10v1.DayItem
	addedAt     int
	removed     *string
	removedAt   int
}

func (p *person) in() bool  { return p != nil && p.added != nil && p.addedAt > p.removedAt }
func (p *person) out() bool { return p != nil && p.removed != nil && p.removedAt > p.addedAt }

// Day is the Day of date.
//
//nolint:gocognit,cyclop,funlen // one pass over the rows, then the rules in the order they apply
func (l Log) Day(date string) Day {
	d := Day{Date: date}

	var (
		prop    *ledger.DayProposedPayload
		order   []string
		people  = map[string]*person{}
		movedAt = map[string]int{} // the newest move out of this Day, by row
		landed  = map[string]*ledger.DayTaskLandedPayload{}
	)

	who := func(task string) *person {
		k := key(task)
		if people[k] == nil {
			people[k] = &person{}
		}

		return people[k]
	}

	for i, r := range l.rows {
		if r.day() != date {
			continue
		}

		n := i + 1

		switch {
		case r.proposed != nil:
			prop, d.Saved = r.proposed, true
		case r.edited != nil:
			d.Saved = true
			e := r.edited

			switch c := e.GetChange().(type) {
			case *f10v1.DayEdited_Order:
				// an order that names no task gives the order back to the facts
				order = c.Order.GetTasks()
			case *f10v1.DayEdited_Must:
				who(e.GetTask()).must = &c.Must
			case *f10v1.DayEdited_Group:
				who(e.GetTask()).group = &c.Group
			case *f10v1.DayEdited_Note:
				who(e.GetTask()).note = &c.Note
			case *f10v1.DayEdited_After:
				after := c.After.GetTasks()
				who(e.GetTask()).after = &after
			case *f10v1.DayEdited_Window:
				p := who(e.GetTask())
				p.window, p.windowAt = c.Window, n
			case *f10v1.DayEdited_Added:
				p := who(cmpTask(e.GetTask(), c.Added.GetTask()))
				p.added, p.addedAt = c.Added, n
			case *f10v1.DayEdited_Removed:
				p := who(e.GetTask())
				p.removed, p.removedAt = &c.Removed, n
			}
		case r.moved != nil:
			movedAt[key(r.moved.GetTask())] = n
		case r.landed != nil:
			landed[key(r.landed.GetTask())] = r.landed
		}
	}

	d.Zone = prop.GetZone()

	for _, g := range prop.GetGroups() {
		d.Groups = append(d.Groups, Group{Name: g.GetName(), Reason: g.GetReason()})
	}

	// gone: the person put it off from this Day and did not add it back since
	gone := func(task string) bool {
		at, ok := movedAt[key(task)]

		if !ok {
			return false
		}

		back := people[key(task)]

		return !back.in() || back.addedAt <= at
	}

	have := map[string]bool{}

	add := func(it *f10v1.DayItem, front bool) {
		t := itemTask(it)

		have[key(t.ID)] = true

		if front {
			d.Tasks = slices.Insert(d.Tasks, 0, t)
		} else {
			d.Tasks = append(d.Tasks, t)
		}
	}

	for _, it := range prop.GetTasks() {
		k := key(it.GetTask())
		if k == "" || have[k] || people[k].out() || gone(k) {
			continue
		}

		add(it, false)
	}

	// what a person added, in the order they added it
	var added []*person

	for k, p := range people {
		if p.in() && !have[k] && !gone(k) {
			added = append(added, p)
		}
	}

	slices.SortFunc(added, func(a, b *person) int { return a.addedAt - b.addedAt })

	for _, p := range added {
		add(p.added, false)
	}

	// carried tasks come in by their move alone, whatever the proposal says
	carried := l.carriedInto(date)
	front := 0

	for _, m := range carried {
		k := key(m.GetTask())
		if people[k].out() || gone(k) {
			continue
		}

		if !have[k] {
			it := l.lastItem(m.GetTask())
			it.Window = nil
			add(it, false)
			// carried tasks lead the Day, in the order they were put off
			last := d.Tasks[len(d.Tasks)-1]
			d.Tasks = slices.Insert(d.Tasks[:len(d.Tasks)-1], front, last)
			front++
		}

		t := taskOf(d.Tasks, k)
		t.Carried = &Carried{From: m.GetDay(), Reason: m.GetReason(), Stage: m.GetStage(), Next: m.GetNext()}

		// what the person set on it the day it left is still theirs here
		was := l.setOn(m.GetDay(), k)
		if was.group != nil {
			t.Group = *was.group
			t.Yours = append(t.Yours, YoursGroup)
		}

		if was.note != nil {
			t.Note = *was.note
			t.Yours = append(t.Yours, YoursNote)
		}

		if was.after != nil {
			t.After = *was.after
			t.Yours = append(t.Yours, YoursAfter)
		}

		if w := window(m.GetWindow()); w != nil {
			t.Window = w
			t.Yours = append(t.Yours, YoursWindow)
		}
	}

	for i := range d.Tasks {
		t := &d.Tasks[i]

		p := people[key(t.ID)]
		if p == nil {
			continue
		}

		if p.in() {
			t.Yours = append(t.Yours, YoursAdded)
		}

		if p.group != nil {
			t.Group = *p.group
			t.Yours = mark(t.Yours, YoursGroup)
		}

		if p.note != nil {
			t.Note = *p.note
			t.Yours = mark(t.Yours, YoursNote)
		}

		if p.must != nil {
			t.Must = *p.must
			t.Yours = mark(t.Yours, YoursMust)
		}

		if p.after != nil {
			t.After = *p.after
			t.Yours = mark(t.Yours, YoursAfter)
		}

		if p.window != nil {
			t.Window = window(p.window)
			t.Yours = mark(t.Yours, YoursWindow)
		}

		slices.Sort(t.Yours)
	}

	if len(order) > 0 {
		d.Tasks, d.HandOrder = ordered(d.Tasks, order), true
	}

	for i := range d.Tasks {
		t := &d.Tasks[i]

		if ld := landed[key(t.ID)]; ld != nil {
			t.State = Finished
			if ld.GetState() == ClosedLanded {
				t.State = Closed
			}

			t.LandedAt = ld.GetAt().AsTime()
			if t.PR == 0 {
				t.PR = int(ld.GetPr())
			}
		}

		if t.Group != "" && !slices.ContainsFunc(d.Groups, func(g Group) bool { return g.Name == t.Group }) {
			d.Groups = append(d.Groups, Group{Name: t.Group})
		}
	}

	d.Next = next(d.Tasks)

	// left out is what the person removed. A proposal's own list is not
	// read, because the candidates stand in its place
	var removed []string

	for k, p := range people {
		if p.out() && !gone(k) {
			removed = append(removed, k)
		}
	}

	slices.SortFunc(removed, func(a, b string) int { return people[a].removedAt - people[b].removedAt })

	for _, k := range removed {
		d.LeftOut = append(d.LeftOut, Out{Task: l.spelt(k), Reason: *people[k].removed, Yours: true})
	}

	for i, r := range l.rows {
		if r.moved == nil || r.day() != date || movedAt[key(r.moved.GetTask())] != i+1 || !gone(r.moved.GetTask()) {
			continue
		}

		d.Moved = append(d.Moved, movedOf(r))
	}

	saved := l.Saved()
	at, _ := slices.BinarySearch(saved, date)

	if at > 0 {
		d.Earlier = saved[at-1]
	}

	for _, s := range saved[at:] {
		if s > date {
			d.Later = s

			break
		}
	}

	return d
}

// mark adds field to the fields a person set, once.
func mark(yours []string, field string) []string {
	if slices.Contains(yours, field) {
		return yours
	}

	return append(yours, field)
}

func cmpTask(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func movedOf(r row) Moved {
	m := r.moved

	return Moved{
		Task: m.GetTask(), From: m.GetDay(), To: m.GetTo(), Reason: m.GetReason(),
		Window: window(m.GetWindow()), Stage: m.GetStage(), Next: m.GetNext(), At: r.at,
	}
}

// window is w, nil when it sets neither end: an empty window clears one.
func window(w *f10v1.DayWindow) *f10v1.DayWindow {
	if w.GetStart() == nil && w.GetEnd() == nil {
		return nil
	}

	return w
}

func taskOf(tasks []Task, k string) *Task {
	for i := range tasks {
		if key(tasks[i].ID) == k {
			return &tasks[i]
		}
	}

	return nil
}

// merged reports a row saying the request of task k merged. A request closed
// unmerged settles nothing: it can be reopened and merged after.
func merged(r row, k string) bool {
	return r.landed != nil && key(r.landed.GetTask()) == k && r.landed.GetState() == Merged
}

// ordered is tasks in the person's order. A task the order does not name
// goes after the last task it must follow, else to the end.
func ordered(tasks []Task, order []string) []Task {
	place := map[string]int{}
	for i, id := range order {
		place[key(id)] = i + 1
	}

	out := make([]Task, 0, len(tasks))

	var rest []Task

	for _, t := range tasks {
		if place[key(t.ID)] > 0 {
			out = append(out, t)
		} else {
			rest = append(rest, t)
		}
	}

	slices.SortStableFunc(out, func(a, b Task) int { return place[key(a.ID)] - place[key(b.ID)] })

	for _, t := range rest {
		at := len(out)

		for i, placed := range slices.Backward(out) {
			if slices.ContainsFunc(t.After, func(a string) bool { return key(a) == key(placed.ID) }) {
				at = i + 1

				break
			}
		}

		out = slices.Insert(out, at, t)
	}

	return out
}

// next is the first planned task whose "must land before" tasks in the Day
// are all finished. A task outside the Day never holds one back, and tasks
// that wait on each other in a circle are never next.
func next(tasks []Task) string {
	return nextWhere(tasks, func(Task) bool { return true })
}

// nextWhere is next among the tasks ok takes. What holds a task back is
// still read from every task, so one ok refuses holds the tasks behind it.
func nextWhere(tasks []Task, ok func(Task) bool) string {
	state := map[string]string{}
	for _, t := range tasks {
		state[key(t.ID)] = t.State
	}

	for _, t := range tasks {
		if t.State != Planned || !ok(t) {
			continue
		}

		held := slices.ContainsFunc(t.After, func(a string) bool {
			s, in := state[key(a)]

			return in && s != Finished
		})
		if !held {
			return t.ID
		}
	}

	return ""
}

// Pending is the tasks the host has not settled: every unfinished task of
// today, and those of the saved Days in the days before it. A request stays
// asked about only that long, so the read never grows with the history.
func (l Log) Pending(today string, days int) []Pending {
	t, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return nil
	}

	from := t.AddDate(0, 0, -days).Format(time.DateOnly)
	dates := []string{}

	for _, s := range l.Saved() {
		if s >= from && s < today {
			dates = append(dates, s)
		}
	}

	var out []Pending

	for _, date := range append(dates, today) {
		for _, task := range l.Day(date).Tasks {
			if task.State != Finished && (task.PR > 0 || date == today) {
				out = append(out, Pending{Day: date, Task: task.ID, PR: task.PR, State: task.State})
			}
		}
	}

	return out
}

// MovedOpen is the tasks put off and not settled since, by their newest
// move, oldest first: what a status report names as still to do.
func (l Log) MovedOpen() []Moved {
	newest := map[string]int{}

	for i, r := range l.rows {
		if r.moved != nil {
			newest[key(r.moved.GetTask())] = i
		}
	}

	var at []int

	for k, i := range newest {
		open := true

		for _, r := range l.rows[i+1:] {
			back := r.edited.GetAdded() != nil && r.day() == l.rows[i].day() &&
				key(cmpTask(r.edited.GetTask(), r.edited.GetAdded().GetTask())) == k
			if back || merged(r, k) {
				open = false
			}
		}

		if open {
			at = append(at, i)
		}
	}

	slices.Sort(at)

	out := make([]Moved, 0, len(at))
	for _, i := range at {
		out = append(out, movedOf(l.rows[i]))
	}

	return out
}

// carriedInto is the moves that carry a task into date, oldest first. A
// task is carried into the first saved Day at or after the date its newest
// earlier move names. Until one is saved, it is carried into whichever of
// those dates is read. One whose request merged in an earlier Day is not.
func (l Log) carriedInto(date string) []*ledger.DayTaskMovedPayload {
	newest := map[string]int{}

	for i, r := range l.rows {
		if r.moved != nil && r.day() < date {
			newest[key(r.moved.GetTask())] = i
		}
	}

	saved := l.Saved()

	var at []int

	for k, i := range newest {
		m := l.rows[i].moved
		if m.GetTo() > date {
			continue
		}

		// the person added it back to the Day it left, so it never moved
		if l.setOn(m.GetDay(), k).addedAt > i {
			continue
		}

		// a saved Day between its target and date already took it in
		if slices.ContainsFunc(saved, func(s string) bool { return s >= m.GetTo() && s < date }) {
			continue
		}

		settled := false

		for _, r := range l.rows[i+1:] {
			if merged(r, k) && r.day() < date {
				settled = true
			}
		}

		if !settled {
			at = append(at, i)
		}
	}

	slices.Sort(at)

	out := make([]*ledger.DayTaskMovedPayload, 0, len(at))
	for _, i := range at {
		out = append(out, l.rows[i].moved)
	}

	return out
}

// lastItem is task as the newest proposal or addition that names it placed
// it, so a carried task keeps its group, note and request. It is a copy.
func (l Log) lastItem(task string) *f10v1.DayItem {
	k := key(task)
	out := &f10v1.DayItem{Task: task}

	for _, r := range l.rows {
		var items []*f10v1.DayItem

		switch {
		case r.proposed != nil:
			items = r.proposed.GetTasks()
		case r.edited.GetAdded() != nil:
			items = []*f10v1.DayItem{r.edited.GetAdded()}
		}

		for _, it := range items {
			if key(it.GetTask()) == k {
				out = &f10v1.DayItem{
					Task: it.GetTask(), Label: it.GetLabel(), Group: it.GetGroup(), Note: it.GetNote(),
					After: it.GetAfter(), Pr: it.GetPr(), Additions: it.GetAdditions(), Deletions: it.GetDeletions(),
					Alone: it.GetAlone(), NoteWhile: it.GetNoteWhile(),
				}
			}
		}
	}

	return out
}

// spelt is the task k as a row first wrote it.
func (l Log) spelt(k string) string {
	for _, r := range l.rows {
		var names []string

		switch {
		case r.proposed != nil:
			for _, it := range r.proposed.GetTasks() {
				names = append(names, it.GetTask())
			}

			for _, o := range r.proposed.GetLeftOut() {
				names = append(names, o.GetTask())
			}
		case r.edited != nil:
			names = []string{r.edited.GetTask(), r.edited.GetAdded().GetTask()}
		case r.moved != nil:
			names = []string{r.moved.GetTask()}
		}

		for _, n := range names {
			if key(n) == k {
				return strings.TrimSpace(n)
			}
		}
	}

	return k
}

// setOn is the group, note and "must land before" list a person set on task
// k in the Day of date, each nil when they set none. It also holds the row
// of the last time they added the task, by its place in the log.
func (l Log) setOn(date, k string) person {
	var p person

	for i, r := range l.rows {
		if r.edited == nil || r.day() != date || key(cmpTask(r.edited.GetTask(), r.edited.GetAdded().GetTask())) != k {
			continue
		}

		switch c := r.edited.GetChange().(type) {
		case *f10v1.DayEdited_Added:
			p.added, p.addedAt = c.Added, i
		case *f10v1.DayEdited_Group:
			p.group = &c.Group
		case *f10v1.DayEdited_Note:
			p.note = &c.Note
		case *f10v1.DayEdited_After:
			after := c.After.GetTasks()
			p.after = &after
		}
	}

	return p
}
