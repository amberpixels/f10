package day

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// NowKinds are the ledger kinds Now is folded from: its own, the Day's it
// starts from, and the two that end a task with no merged request.
var NowKinds = slices.Concat(Kinds, []string{
	ledger.NowProposed, ledger.NowEdited, ledger.NowPutOff, ledger.NowLanded, ledger.NowStarted,
	ledger.TaskFinished, ledger.TaskStatusChanged,
})

// Now is the tasks on a project's table. No clock and no zone is read to
// fold it, so the same rows give the same list at any time and place.
type Now struct {
	Groups []Group
	// Tasks are the open ones, in the base order Arrange settles ties by
	Tasks     []Task
	HandOrder bool
	// Hand is the person's order, by task id, empty with none
	Hand []string
	// PutOff are the tasks a person put off, newest first, and SentBack the
	// ones they sent back, oldest first
	PutOff   []PutOff
	SentBack []SentBack
	// Settled are the tasks that landed, were finished or were closed on the
	// tracker, as they last stood. The board can show one of them open again
	Settled []Settled
	// Landed is every landing since the first saved Day, oldest first. A
	// bundle's is one, by its lead
	Landed []Landing
	// read holds each task's requests whose merge is recorded
	read map[string]bool
	// Since is when the newest proposal was saved, zero with none
	Since time.Time
	// LastDay is the date of the newest saved Day, "" with none
	LastDay string
	// Worked is when the person, or an agent they asked, changed the list,
	// oldest first. The daemon records a landing or a tracker's status with
	// nobody there, so those rows are not in it
	Worked []time.Time
	// Finishes are the finish rows of every task by key, on Now or not: a
	// bundle's finish names its lead, which Now may hold by a member alone
	Finishes map[string]Finish
}

// A PutOff is a task a person put off.
type PutOff struct {
	Task   string
	Reason string
	Stage  string
	Next   string
	PR     int
	At     time.Time
	// BackOn is the date it is back on the table where the project has working
	// days, "" for one put off with no date. DayNamed says the person named it
	BackOn   string
	DayNamed bool
	Window   *f10v1.DayWindow
	// Held is the task as it stood, for when it is back
	Held Task
}

// A SentBack is a task a person sent back to the candidates.
type SentBack struct {
	Task   string
	Reason string
	At     time.Time
}

// A Settled is a task that ended, and how.
type Settled struct {
	Task

	// PutOff and SentBack are set for a task that was off the table when it
	// ended, so one the board shows open again goes back there
	PutOff   *PutOff
	SentBack *SentBack
	// Tracker says only the tracker's status ended it
	Tracker bool
	// Unread says no merged request was recorded for it yet
	Unread bool
	At     time.Time
}

// A Landing is one task that landed. PR is 0 for one finished with no request.
type Landing struct {
	Task string
	PR   int
	At   time.Time
	// HeldBy is what the request still waited in, "" for one delivered
	HeldBy string
}

// A Finish is a task's newest finish row.
type Finish struct {
	At     time.Time
	WontDo bool
}

// standing is one task while Now is folded.
type standing struct {
	task Task
	in   bool
	// at is the row that last put the task on the table, by its place, and
	// since when it was written
	at      int
	since   time.Time
	putOff  *PutOff
	back    *SentBack
	settled *Settled
	// unread is the place in Landed, from 1, of a finish with no request
	// recorded for it yet
	unread int
	// group, note and after are what a person set
	group, note *string
	after       *[]string
	must        *bool
	// window is nil for one the person did not set, and empty for one they cleared
	window *f10v1.DayWindow
}

// reopen starts a settled task's next round, with nothing the person set in
// the last one.
func (s *standing) reopen() {
	s.group, s.note, s.after, s.must, s.window = nil, nil, nil, nil, nil
	s.task.Yours, s.task.State, s.task.LandedAt = nil, Planned, time.Time{}
	s.task.Must, s.task.MustAt, s.task.MustOn, s.task.Window = false, time.Time{}, "", nil
	s.settled, s.unread, s.task.Was = nil, 0, nil
}

// resume takes a person's change to a settled task as proof that it was on
// the table: the board showed a part of it still open, and only a task the
// list holds can be changed.
func (s *standing) resume(place int, at time.Time) {
	if s.settled == nil {
		return
	}

	s.settled, s.unread = nil, 0
	s.in, s.at, s.since = true, place, at
	// its merged request is the earlier part's
	s.task.PR, s.task.State, s.task.LandedAt = 0, Planned, time.Time{}
}

// current is the task with what the person set over the proposal's word.
func (s *standing) current() Task {
	t := s.task

	if s.group != nil {
		t.Group = *s.group
		t.Yours = mark(slices.Clone(t.Yours), YoursGroup)
	}

	if s.note != nil {
		t.Note = *s.note
		t.Yours = mark(slices.Clone(t.Yours), YoursNote)
	}

	if s.after != nil {
		t.After = *s.after
		t.Yours = mark(slices.Clone(t.Yours), YoursAfter)
	}

	if s.must != nil {
		t.Must = *s.must
		t.Yours = mark(slices.Clone(t.Yours), YoursMust)
	}

	if s.window != nil {
		t.Window = window(s.window)
		t.Yours = mark(slices.Clone(t.Yours), YoursWindow)
	}

	slices.Sort(t.Yours)

	return t
}

// folding is Now while its rows are read.
type folding struct {
	now   Now
	tasks map[string]*standing
	order []string // every task seen, by key, in the base order
	hand  []string
	// closed is each task's newest tracker status row: its place, and
	// whether it says the task is closed
	closed map[string]status
}

type status struct {
	place  int
	closed bool
	at     time.Time
}

func (f *folding) of(id string) *standing {
	k := key(id)
	if f.tasks[k] == nil {
		f.tasks[k] = &standing{task: Task{ID: strings.TrimSpace(id), State: Planned}}
		f.order = append(f.order, k)
	}

	return f.tasks[k]
}

// Known reports whether the merge of task's request pr is recorded.
func (n Now) Known(task string, pr int) bool { return n.read[readKey(task, pr)] }

func readKey(task string, pr int) string { return key(task) + "#" + strconv.Itoa(pr) }

// land adds a landing once. The rows of a bundle's members each name it.
func (f *folding) land(l Landing) {
	if !slices.ContainsFunc(f.now.Landed, func(o Landing) bool {
		return key(o.Task) == key(l.Task) && o.PR == l.PR && (l.PR > 0 || o.At.Equal(l.At))
	}) {
		f.now.Landed = append(f.now.Landed, l)
	}
}

// FoldNow is Now from events of NowKinds, oldest first. It starts from the
// Day's rows older than the first row of Now's own. A row that does not
// decode, or of another kind, is skipped.
//
//nolint:lostfield // a fold of the rows, not a conversion of one
func FoldNow(events []ledger.Event) Now {
	f := &folding{tasks: map[string]*standing{}, closed: map[string]status{}}
	f.now.Finishes, f.now.read = map[string]Finish{}, map[string]bool{}

	first := slices.IndexFunc(events, func(e ledger.Event) bool {
		switch e.Kind {
		case ledger.NowProposed, ledger.NowEdited, ledger.NowPutOff, ledger.NowLanded, ledger.NowStarted:
			return true
		}

		return false
	})
	if first < 0 {
		first = len(events)
	}

	f.seed(events[:first])

	for i, e := range events {
		switch e.Kind {
		case ledger.NowProposed, ledger.NowEdited, ledger.NowPutOff:
			f.now.Worked = append(f.now.Worked, e.At)
		}

		f.read(i+1, e)
	}

	// a start counts from when it was typed, which is before its row
	slices.SortStableFunc(f.now.Worked, time.Time.Compare)

	if slices.ContainsFunc(events, proposedOldStart) {
		f.renameStart()
	}

	return f.done()
}

// oldStart is what proposals called the group of tasks to begin with while
// the list was about one date, and toStart what they call it now.
const (
	oldStart = "start today"
	toStart  = "to start"
)

func isOldStart(group string) bool { return strings.EqualFold(strings.TrimSpace(group), oldStart) }

// proposedOldStart reports whether e is a proposal, for Now or for a Day,
// that used the old name.
func proposedOldStart(e ledger.Event) bool {
	var (
		groups []*f10v1.DayGroup
		tasks  []*f10v1.DayItem
	)

	switch e.Kind {
	case ledger.NowProposed:
		if p, err := ledger.Decode[*ledger.NowProposedPayload](e); err == nil {
			groups, tasks = p.GetGroups(), p.GetTasks()
		}
	case ledger.DayProposed:
		if p, err := ledger.Decode[*ledger.DayProposedPayload](e); err == nil {
			groups, tasks = p.GetGroups(), p.GetTasks()
		}
	}

	return slices.ContainsFunc(groups, func(g *f10v1.DayGroup) bool { return isOldStart(g.GetName()) }) ||
		slices.ContainsFunc(tasks, func(t *f10v1.DayItem) bool { return isOldStart(t.GetGroup()) })
}

// renameStart gives the group its new name. A person who has it picked it
// from a proposal's groups, so theirs is renamed too. With no proposal that
// used the name it is a word they typed, and stays.
func (f *folding) renameStart() {
	for _, s := range f.tasks {
		if isOldStart(s.task.Group) {
			s.task.Group = toStart
		}

		if s.group != nil && isOldStart(*s.group) {
			name := toStart
			s.group = &name
		}
	}

	newer := slices.ContainsFunc(f.now.Groups, func(g Group) bool { return g.Name == toStart })

	f.now.Groups = slices.Clone(f.now.Groups)
	if newer {
		f.now.Groups = slices.DeleteFunc(f.now.Groups, func(g Group) bool { return isOldStart(g.Name) })
	}

	for i := range f.now.Groups {
		if isOldStart(f.now.Groups[i].Name) {
			f.now.Groups[i].Name = toStart
		}
	}
}

// read takes one row that is not the Day's. place is its place among them
// all, counted from 1.
//
//nolint:gocognit,cyclop // one case per kind of row
func (f *folding) read(place int, e ledger.Event) {
	switch e.Kind {
	case ledger.NowProposed:
		if p, err := ledger.Decode[*ledger.NowProposedPayload](e); err == nil {
			f.propose(place, e.At, p)
		}
	case ledger.NowEdited:
		if p, err := ledger.Decode[*ledger.NowEditedPayload](e); err == nil {
			f.edit(place, e.At, p)
		}
	case ledger.NowPutOff:
		p, err := ledger.Decode[*ledger.NowPutOffPayload](e)
		if err != nil || key(p.GetTask()) == "" {
			return
		}

		s := f.of(p.GetTask())
		s.resume(place, e.At)
		s.in, s.back = false, nil
		s.putOff = &PutOff{
			Task: s.task.ID, Reason: p.GetReason(), Stage: p.GetStage(), Next: p.GetNext(), PR: s.task.PR, At: e.At,
			BackOn: p.GetBackOn(), DayNamed: p.GetDayNamed(), Window: window(p.GetWindow()),
		}
		// what had to be done that day does not any more
		s.must, s.task.Must, s.task.MustAt, s.task.MustOn = nil, false, time.Time{}, ""
		s.window, s.task.Window = window(p.GetWindow()), nil
	case ledger.NowStarted:
		if p, err := ledger.Decode[*ledger.NowStartedPayload](e); err == nil && key(p.GetTask()) != "" {
			f.started(place, e.At, p)
		}
	case ledger.NowLanded:
		if p, err := ledger.Decode[*ledger.NowLandedPayload](e); err == nil && key(p.GetTask()) != "" {
			f.landed(p, e.At)
		}
	case ledger.TaskFinished:
		p, err := ledger.Decode[*ledger.TaskFinishedPayload](e)
		if err != nil {
			return
		}

		f.finished(place, e.FinishedTask(), Finish{At: e.At, WontDo: p.GetWontDo() != ""})
	case ledger.TaskStatusChanged:
		p, err := ledger.Decode[*ledger.TaskStatusChangedPayload](e)
		if err != nil || p.GetStatus() == "" {
			return
		}

		f.closed[key(p.GetTask())] = status{place, forge.ClosedWord(p.GetStatus()), e.At}
	}
}

func (f *folding) propose(place int, at time.Time, p *ledger.NowProposedPayload) {
	f.now.Since = at

	for _, g := range p.GetGroups() {
		named := Group{Name: g.GetName(), Reason: g.GetReason()}

		if i := slices.IndexFunc(f.now.Groups, func(o Group) bool { return o.Name == named.Name }); i >= 0 {
			f.now.Groups[i] = named
		} else {
			f.now.Groups = append(f.now.Groups, named)
		}
	}

	var named []string

	for _, it := range p.GetTasks() {
		k := key(it.GetTask())
		if k == "" || slices.Contains(named, k) {
			continue
		}

		s := f.of(it.GetTask())
		named = append(named, k)

		// what ended stays ended under a proposal made before anybody knew,
		// unless it names another request than the one that ended it
		if s.settled != nil && slices.ContainsFunc(p.GetReopened(), func(id string) bool { return key(id) == k }) {
			s.reopen()
		}

		if s.settled != nil {
			if it.GetPr() == 0 || s.task.PR == 0 || int(it.GetPr()) == s.task.PR {
				f.place(s, it, at)

				continue
			}

			s.reopen()
		}

		f.place(s, it, at)

		if s.in || s.putOff != nil || s.back != nil {
			continue
		}

		s.in, s.at, s.since, s.task.JoinedAt = true, place, at, at
	}

	// a task the proposal leaves out follows the ones it names
	rest := slices.DeleteFunc(f.order, func(k string) bool { return slices.Contains(named, k) })
	f.order = slices.Concat(named, rest)
}

// place gives a task a proposal's or an addition's word on it.
func (f *folding) place(s *standing, it *f10v1.DayItem, at time.Time) {
	was := s.task

	s.task = itemTask(it)
	s.task.ID, s.task.Yours, s.task.JoinedAt, s.task.JoinedOn = was.ID, was.Yours, was.JoinedAt, was.JoinedOn
	s.task.Was = was.Was

	// the same request keeps how it was last read
	if s.task.PR == 0 || s.task.PR == was.PR {
		s.task.PR, s.task.State, s.task.LandedAt = was.PR, was.State, was.LandedAt
	}

	// a later proposal that says nothing of a must or a window takes neither
	// away: only the person, a landing or a put-off does
	if s.task.Window == nil {
		s.task.Window = was.Window
	}

	if s.must == nil && s.task.Must && !was.Must {
		s.task.MustAt = at
	} else {
		s.task.Must = s.task.Must || was.Must
		s.task.MustAt, s.task.MustOn = was.MustAt, was.MustOn
	}
}

//nolint:cyclop // one case per kind of change
func (f *folding) edit(place int, at time.Time, e *ledger.NowEditedPayload) {
	if c, ok := e.GetChange().(*f10v1.NowEdited_Order); ok {
		// an order that names no task gives the order back to the facts
		f.hand = c.Order.GetTasks()

		return
	}

	task := cmpTask(e.GetTask(), e.GetAdded().GetTask())
	if key(task) == "" {
		return
	}

	s := f.of(task)
	if e.GetAdded() == nil {
		s.resume(place, at)
	}

	switch c := e.GetChange().(type) {
	case *f10v1.NowEdited_Group:
		s.group = &c.Group
	case *f10v1.NowEdited_Note:
		s.note = &c.Note
	case *f10v1.NowEdited_After:
		after := c.After.GetTasks()
		s.after = &after
	case *f10v1.NowEdited_Must:
		s.must, s.task.MustAt, s.task.MustOn = &c.Must, at, ""
	case *f10v1.NowEdited_Window:
		if s.window = c.Window; s.window == nil {
			s.window = &f10v1.DayWindow{}
		}
	case *f10v1.NowEdited_Added:
		f.join(s, place, at, c.Added)

		if c.Added.GetMust() {
			must := true
			s.must, s.task.MustAt, s.task.MustOn = &must, at, ""
		}

		if w := window(c.Added.GetWindow()); w != nil {
			s.window = w
		}
	case *f10v1.NowEdited_Removed:
		s.in, s.putOff = false, nil
		s.back = &SentBack{Task: s.task.ID, Reason: c.Removed, At: at}
		s.task.Yours = slices.DeleteFunc(slices.Clone(s.task.Yours), func(y string) bool { return y == YoursAdded })
	}
}

// join puts a task on the table by a person's word, an addition or a start.
func (f *folding) join(s *standing, place int, at time.Time, it *f10v1.DayItem) {
	// a task put back keeps what was last said of it
	if s.at == 0 || s.settled != nil {
		s.reopen()
		f.place(s, it, at)
	} else if pr := int(it.GetPr()); pr > 0 && pr != s.task.PR {
		s.task.PR, s.task.State = pr, Planned
		s.task.Additions, s.task.Deletions = int(it.GetAdditions()), int(it.GetDeletions())
	}

	if !s.in {
		s.task.JoinedAt, s.task.JoinedOn, s.task.Was = at, "", nil
		if s.putOff != nil && s.putOff.BackOn != "" {
			s.task.Was = s.putOff
		}
	}

	s.in, s.at, s.since, s.putOff, s.back = true, place, at, nil, nil
	s.task.Yours = mark(slices.Clone(s.task.Yours), YoursAdded)
}

// started puts a task on the table because somebody started it. A start typed
// before the task left the table is ignored, because its run can go on and
// write the row after the person took the task off.
func (f *folding) started(place int, at time.Time, p *ledger.NowStartedPayload) {
	typed := at
	if p.GetStartedAt() != nil {
		typed = p.GetStartedAt().AsTime()
	}

	f.now.Worked = append(f.now.Worked, typed)

	lead := key(p.GetTask())
	stand := lead

	for _, id := range p.GetMembers() {
		s := f.tasks[key(id)]
		if s == nil || key(id) == lead {
			continue
		}

		// Now can hold a bundle by a member alone, so taking that one off took
		// the bundle off. Its entry stands on, with what a person set on it
		if !typed.After(s.takenOff()) {
			return
		}

		if f.stands(lead) {
			continue
		}

		if s.in && !f.tasks[stand].onTable() || s.putOff != nil && stand == lead {
			stand = key(id)
		}
	}

	if !typed.After(f.leftAt(lead)) {
		return
	}

	for _, id := range append([]string{lead}, p.GetMembers()...) {
		if s := f.tasks[key(id)]; s != nil && key(id) != stand {
			s.putOff, s.back = nil, nil
		}
	}

	if stand == lead {
		stand = p.GetTask()
	}

	s := f.of(stand)
	if s.settled != nil {
		// its merged request is the earlier part's
		s.task.PR = 0
	}

	f.join(s, place, at, &f10v1.DayItem{Task: s.task.ID})
}

// onTable reports a task that is there now.
func (s *standing) onTable() bool { return s != nil && s.in }

// stands reports whether Now holds task k by an entry of its own, which is
// on the table or put off.
func (f *folding) stands(k string) bool {
	s := f.tasks[k]

	return s != nil && (s.in || s.putOff != nil)
}

// takenOff is when a person took the task off the table, zero for one they
// did not.
func (s *standing) takenOff() time.Time {
	switch {
	case s.putOff != nil:
		return s.putOff.At
	case s.back != nil:
		return s.back.At
	}

	return time.Time{}
}

// leftAt is when task k last left the table or ended, zero for one on it.
func (f *folding) leftAt(k string) time.Time {
	var (
		last time.Time
		at   int
	)

	s := f.tasks[k]
	if s != nil {
		last, at = s.takenOff(), s.at
		if s.settled != nil {
			last = s.settled.At
		}
	}

	if st := f.closed[k]; st.closed && st.place > at && st.at.After(last) {
		last = st.at
	}

	if fin := f.now.Finishes[k]; (s == nil || !s.in) && fin.At.After(last) {
		last = fin.At
	}

	return last
}

// landed takes the host's word on a task's request.
func (f *folding) landed(p *ledger.NowLandedPayload, at time.Time) {
	s := f.of(p.GetTask())

	when := at
	if p.GetAt() != nil {
		when = p.GetAt().AsTime()
	}

	lead := cmpTask(p.GetBundle(), s.task.ID)

	// the task's bundle ended with no request
	if p.GetState() == FinishedLanded || p.GetState() == DroppedLanded {
		s.settle(when)
		s.settled.Unread = false

		if p.GetState() == FinishedLanded {
			f.land(Landing{Task: lead, At: when})
		}

		return
	}

	// only a merge settles a task: a request closed unmerged can be reopened
	if p.GetState() != Merged {
		if s.settled == nil {
			s.task.PR, s.task.State, s.task.LandedAt = int(p.GetPr()), Closed, when
		}

		return
	}

	pr := int(p.GetPr())

	// a finish was recorded first, and the host's time is the merge's
	if s.unread > 0 {
		f.now.Landed[s.unread-1].Task, s.unread = "", 0
	}

	f.land(Landing{Task: lead, PR: pr, At: when, HeldBy: p.GetHeldBy()})
	f.now.read[readKey(s.task.ID, pr)] = true

	s.settle(when)
	s.settled.Unread, s.settled.At = false, when
	s.task.PR = pr
}

// settle takes a task off the table for good. One settled already keeps how
// it ended.
func (s *standing) settle(at time.Time) {
	if s.settled == nil {
		s.settled = &Settled{PutOff: s.putOff, SentBack: s.back, Unread: true, At: at}
	}

	s.in, s.putOff, s.back = false, nil, nil
}

// finished takes a finish row, which ends a task with or without a request.
func (f *folding) finished(place int, task string, fin Finish) {
	k := key(task)
	if k == "" {
		return
	}

	f.now.Finishes[k] = fin

	// a finish from before the task was last put on the table ended other
	// work. One swept up later is dated at its merge, so the time counts too
	s := f.tasks[k]
	if s == nil || s.settled != nil || s.at > place || fin.At.Before(s.since) ||
		!s.in && s.putOff == nil && s.back == nil {
		return
	}

	s.settle(fin.At)

	if !fin.WontDo {
		f.now.Landed = append(f.now.Landed, Landing{Task: s.task.ID, At: fin.At})
		s.unread = len(f.now.Landed)
	}
}

// held is the task as it goes back on the table. A merge that ended an
// earlier part of it says nothing of this one.
func (s *standing) held() Task {
	t := s.current()
	if s.settled != nil {
		t.State, t.LandedAt = Planned, time.Time{}
	}

	return t
}

func (f *folding) done() Now {
	n := f.now

	for k, st := range f.closed {
		s := f.tasks[k]
		if s == nil || !st.closed || s.settled != nil || s.at > st.place {
			continue
		}

		s.settle(st.at)
		s.settled.Tracker = true
	}

	for _, k := range f.order {
		s := f.tasks[k]

		switch {
		case s.settled != nil:
			s.settled.Task = s.current()
			s.settled.State, s.settled.LandedAt = Finished, s.settled.At

			if s.settled.PutOff != nil {
				s.settled.PutOff.Held = s.held()
			}
			n.Settled = append(n.Settled, *s.settled)
		case s.in:
			n.Tasks = append(n.Tasks, s.current())
		case s.putOff != nil:
			s.putOff.Held = s.held()
			n.PutOff = append(n.PutOff, *s.putOff)
		case s.back != nil:
			n.SentBack = append(n.SentBack, *s.back)
		}
	}

	n.Hand, n.HandOrder = f.hand, len(f.hand) > 0
	n.Tasks = n.InHand(n.Tasks)

	slices.SortStableFunc(n.PutOff, func(a, b PutOff) int { return b.At.Compare(a.At) })
	slices.SortStableFunc(n.SentBack, func(a, b SentBack) int { return a.At.Compare(b.At) })
	n.Landed = slices.DeleteFunc(n.Landed, func(l Landing) bool { return l.Task == "" })
	slices.SortStableFunc(n.Landed, func(a, b Landing) int { return a.At.Compare(b.At) })

	return n
}

// InHand is tasks in the person's order, as they are with none.
func (n Now) InHand(tasks []Task) []Task {
	if !n.HandOrder {
		return tasks
	}

	return ordered(tasks, n.Hand)
}

// seed starts Now from the Day's rows in events: the unfinished tasks of the
// latest Day and of every Day saved for a later date, and each task put off
// and not landed since. The rows stay as they are.
//
//nolint:gocognit // the three lists, in the order one takes a task from the next
func (f *folding) seed(events []ledger.Event) {
	l, places := readPlaced(events)

	f.landedInDays(l)

	saved := l.Saved()
	if len(saved) == 0 {
		return
	}

	f.now.LastDay = saved[len(saved)-1]

	dates := saved[l.latest(saved):]

	for i, date := range dates {
		d := l.Day(date)

		if i == 0 {
			f.now.Groups = d.Groups

			if d.HandOrder {
				for _, t := range d.Tasks {
					f.hand = append(f.hand, t.ID)
				}
			}
		}

		for _, t := range d.Tasks {
			first, last := l.placed(t.ID)
			if t.State == Finished || f.tasks[key(t.ID)] != nil || l.mergedAfter(key(t.ID), last) {
				continue
			}

			s := f.of(t.ID)
			s.in, s.at, s.since = true, places[last], l.rows[last].at

			// putting it off to a Day was the person's act, as adding it is
			if t.Carried != nil {
				t.Yours = mark(t.Yours, YoursAdded)
			}

			t.Carried, t.JoinedAt, t.JoinedOn, t.MustOn = nil, l.rows[first].at, l.rows[first].day(), date
			f.person(s, t)
		}
	}

	for _, date := range dates {
		for _, o := range l.Day(date).LeftOut {
			if f.tasks[key(o.Task)] != nil {
				continue
			}

			s := f.of(o.Task)
			s.task = l.lastTask(o.Task)
			_, last := l.placed(o.Task)
			s.at, s.since = places[last], l.rows[last].at
			s.back = &SentBack{Task: s.task.ID, Reason: o.Reason, At: l.rows[last].at}
		}
	}

	for _, m := range l.MovedOpen() {
		if f.tasks[key(m.Task)] != nil {
			continue
		}

		s := f.of(m.Task)
		s.task = l.lastTask(m.Task)
		_, last := l.placed(m.Task)
		s.at, s.since = places[last], l.rows[last].at
		was := l.setOn(m.From, key(m.Task))
		s.group, s.note, s.after, s.window = was.group, was.note, was.after, window(m.Window)
		s.task.Must = false
		s.putOff = &PutOff{
			Task: s.task.ID, Reason: m.Reason, Stage: m.Stage, Next: m.Next, PR: s.task.PR, At: m.At, Window: m.Window,
		}

		// a Day saved on that date or after it took the task in, and left it
		if m.To > f.now.LastDay {
			s.putOff.BackOn, s.putOff.DayNamed = m.To, true
		}
	}

	for _, r := range l.rows {
		if r.proposed != nil {
			f.now.Since = r.at
		}
	}
}

// person splits a Day's task into the proposal's word and what the person
// set, so a later proposal refreshes the first alone.
func (f *folding) person(s *standing, t Task) {
	if slices.Contains(t.Yours, YoursGroup) {
		s.group = &t.Group
	}

	if slices.Contains(t.Yours, YoursNote) {
		s.note = &t.Note
	}

	if slices.Contains(t.Yours, YoursAfter) {
		s.after = &t.After
	}

	if slices.Contains(t.Yours, YoursMust) {
		s.must = &t.Must
	}

	if slices.Contains(t.Yours, YoursWindow) {
		if s.window = t.Window; s.window == nil {
			s.window = &f10v1.DayWindow{}
		}
	}

	if t.Must {
		t.MustAt = s.since
	}

	s.task = t
	s.task.Yours = slices.DeleteFunc(slices.Clone(t.Yours), func(y string) bool { return y != YoursAdded })
}

// landedInDays takes each merge the Days recorded, once: a task carried from
// one Day to the next can have a row in both.
func (f *folding) landedInDays(l Log) {
	for _, r := range l.rows {
		if r.landed == nil || r.landed.GetState() != Merged {
			continue
		}

		ld := Landing{Task: r.landed.GetTask(), PR: int(r.landed.GetPr()), At: r.landed.GetAt().AsTime()}
		f.land(ld)
		f.now.read[readKey(ld.Task, ld.PR)] = true
	}
}

// readPlaced is Read with each kept row's place among events, from 1.
func readPlaced(events []ledger.Event) (Log, []int) {
	var (
		l      Log
		places []int
	)

	for i, e := range events {
		one := Read([]ledger.Event{e})
		for range one.rows {
			places = append(places, i+1)
		}

		l.rows = append(l.rows, one.rows...)
	}

	return l, places
}

// latest is the place among saved of the latest Day: the newest one dated on
// or before the time the Days were last changed. That time is read in the
// zone the compared Day was saved in, never the reader's, so every reader
// starts from the same Day. With only Days for later dates it is the first.
func (l Log) latest(saved []string) int {
	var last time.Time

	for _, r := range l.rows {
		// a landing is recorded days after, and changes no plan
		if r.landed == nil {
			last = r.at
		}
	}

	for i, date := range slices.Backward(saved) {
		zone := time.UTC

		for _, r := range l.rows {
			if r.proposed != nil && r.day() == date {
				if loc, err := time.LoadLocation(cmp.Or(r.proposed.GetZone(), "UTC")); err == nil {
					zone = loc
				}
			}
		}

		if date <= last.In(zone).Format(time.DateOnly) {
			return i
		}
	}

	return 0
}

// placed is the first and the last row that placed or changed task, by its
// place in the log.
func (l Log) placed(task string) (int, int) {
	k := key(task)
	first, last := -1, 0

	for i, r := range l.rows {
		var here bool

		switch {
		case r.proposed != nil:
			here = slices.ContainsFunc(
				r.proposed.GetTasks(),
				func(it *f10v1.DayItem) bool { return key(it.GetTask()) == k },
			)
		case r.edited != nil:
			here = key(cmpTask(r.edited.GetTask(), r.edited.GetAdded().GetTask())) == k
		case r.moved != nil:
			here = key(r.moved.GetTask()) == k
		}

		if here {
			last = i
			if first < 0 {
				first = i
			}
		}
	}

	return max(first, 0), last
}

// mergedAfter reports a merge of task k recorded after the row at place.
func (l Log) mergedAfter(k string, place int) bool {
	return slices.ContainsFunc(l.rows[place:], func(r row) bool { return merged(r, k) })
}

// lastTask is task as a row last placed it.
func (l Log) lastTask(task string) Task {
	it := l.lastItem(task)
	it.Task = l.spelt(key(task))

	return itemTask(it)
}

// itemTask is a placed task as the folds hold it.
func itemTask(it *f10v1.DayItem) Task {
	return Task{
		ID: strings.TrimSpace(it.GetTask()), Label: it.GetLabel(), Group: it.GetGroup(), Note: it.GetNote(),
		After: it.GetAfter(), Window: window(it.GetWindow()), PR: int(it.GetPr()),
		Additions: int(it.GetAdditions()), Deletions: int(it.GetDeletions()), State: Planned,
		Must: it.GetMust(), Alone: it.GetAlone(), NoteWhile: it.GetNoteWhile(),
	}
}

// ArrangeNow puts Now's tasks in order by the facts, as Arrange does a
// Day's. on is the working day, and now a time in it. With none, a window
// and a must are not read: both need a date.
func ArrangeNow(
	tasks []Task, groups []Group, hand bool, facts map[string]Fact, on *calendar.Workday, now time.Time,
) Day {
	d := Day{Tasks: slices.Clone(tasks), Groups: groups, HandOrder: hand}

	if on == nil {
		for i := range d.Tasks {
			t := &d.Tasks[i]
			t.Window, t.Must = nil, false
			t.Yours = slices.DeleteFunc(slices.Clone(t.Yours), func(y string) bool {
				return y == YoursMust || y == YoursWindow
			})
		}

		// with no window there is nothing a time could change
		Arrange(&d, facts, time.Time{})

		return d
	}

	missed := map[string]*f10v1.DayWindow{}

	for i := range d.Tasks {
		t := &d.Tasks[i]
		if t.WindowMissed {
			missed[key(t.ID)] = t.Window
		}

		// one that is over holds no place and asks for nothing
		if windowOver(t.Window, *on) {
			t.Window = nil
		}
	}

	arrange(&d, facts, dueIn(*on), now)

	for i := range d.Tasks {
		if w := missed[key(d.Tasks[i].ID)]; w != nil {
			d.Tasks[i].Window = w
		}
	}

	return d
}
