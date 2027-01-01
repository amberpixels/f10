package follow

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// How often a followed project is read, and how a failing source backs off.
const (
	// Hold is how long a project stays followed after a page last said it is
	// open. Several times a page's own interval, so a throttled tab's late
	// call does not stop the reads.
	Hold = 75 * time.Second
	// RequestsEvery is short enough that a merge reaches an open page well
	// inside a minute.
	RequestsEvery = 20 * time.Second
	// BoardEvery is the slower read of the board's requests outside
	// Now, used only where one query names few requests and the board
	// holds more than that.
	BoardEvery = 3 * time.Minute
	// TrackerEvery is the read of what changed in the tracker, and
	// TrackerSlowEvery the whole list, for a tracker that cannot say what changed.
	TrackerEvery     = time.Minute
	TrackerSlowEvery = 5 * time.Minute

	// trackerOverlap is how far before its last answer the tracker is asked from
	trackerOverlap = 2 * time.Minute

	failCap  = 5 * time.Minute
	limitMin = time.Minute
	limitCap = 15 * time.Minute

	readTimeout = time.Minute
)

// ErrNoChanges is a tracker that cannot list what changed since a time. The
// poller then reads its whole list, less often.
var ErrNoChanges = errors.New("the tracker cannot list changes")

// A Target is a request to read, with the task it joins.
type Target struct {
	PR   int
	Task string
}

// A Project is what the poller needs of one followed project, bound anew by
// each call that follows or checks it. Every func must read under the context
// it is given: the caller's while its call waits on the read, else the newest
// caller's without its cancel. Both carry the poller's read timeout.
type Project struct {
	// Recorder is the project's recorder reading under ctx.
	Recorder func(ctx context.Context) Recorder

	// Requests lists what to read: the unfinished requests of Now, and the
	// board's other open ones.
	Requests func(ctx context.Context, now time.Time) (day, board []Target, err error)
	// States reads where requests stand in one batch. What it read before
	// failing is still returned.
	States func(ctx context.Context, numbers []int) (map[int]forge.PullState, error)
	// Chunk is how many requests one host query names. A board holding more
	// than that outside Now is read at BoardEvery where SlowBoard is set.
	Chunk     int
	SlowBoard bool
	// Reset is when the host's rate limit resets, zero where it does not say.
	Reset func(ctx context.Context) time.Time
	// Landed is told every read, for Now's own record of what landed.
	Landed func(ctx context.Context, now time.Time, states map[int]forge.PullState) error

	// Changed lists the tasks the tracker changed since a time, or is
	// ErrNoChanges. List is every task it lists, read in its place. With
	// both nil the project has no tracker to read.
	Changed func(ctx context.Context, since time.Time) ([]TaskStatus, error)
	List    func(ctx context.Context) ([]TaskStatus, error)

	// Closed says whether the tracker states that a task is closed. A task
	// gone from List was closed or only pushed off its first page, and this
	// tells the two apart. Nil, or stated false, records nothing.
	Closed func(ctx context.Context, id string) (closed, stated bool)

	// Nudge wakes whoever acts on a request that merged, closed or turned
	// red. Nil wakes nobody.
	Nudge func(event string)
}

// A Source is how fresh one source's facts are for a followed project.
type Source struct {
	Name         string
	Answered     time.Time // when it last answered, zero for never
	Error        string    // why the last read failed, "" when it answered
	LimitedUntil time.Time // set while a rate limit holds every read
}

// A Status is a followed project's sources and what the host last said.
type Status struct {
	Host, Tracker Source
	States        map[int]forge.PullState
}

type source struct {
	next     time.Time
	fails    int
	answered time.Time
	err      string
	limited  time.Time
	limits   int
}

func (s *source) status(name string) Source {
	return Source{Name: name, Answered: s.answered, Error: s.err, LimitedUntil: s.limited}
}

// ok records an answer and puts the next read one interval on.
func (s *source) ok(now time.Time, every time.Duration) {
	s.next, s.fails, s.limits, s.answered, s.err, s.limited = now.Add(every), 0, 0, now, "", time.Time{}
}

// failed backs the next read off: twice the interval per failure in a row,
// up to failCap.
func (s *source) failed(now time.Time, every time.Duration, err error) {
	s.fails++
	s.err, s.limited = err.Error(), time.Time{}
	s.next = now.Add(min(every<<min(s.fails, 8), failCap))
}

// limit holds every read until reset, or with no reset named, for a wait
// that doubles per limit in a row up to limitCap.
func (s *source) limit(now, reset time.Time, err error) {
	s.limits++
	s.err = err.Error()

	until := now.Add(min(limitMin<<min(s.limits-1, 8), limitCap))
	if reset.After(now) {
		until = reset
	}

	s.limited, s.next = until, until
}

type followed struct {
	//nolint:containedctx // the newest caller's context without its cancel, for the loop's reads after its call ends
	ctx     context.Context
	project Project
	until   time.Time

	busy sync.Mutex // one read of the project at a time

	host, tracker source
	boardNext     time.Time // the slower read of the board's requests
	since         time.Time // the tracker's last answer, which the next read asks from
	slow          bool      // the tracker cannot list changes
	states        map[int]forge.PullState
}

// A Poller reads the host and the tracker for the projects a page follows,
// and for no other. Its loop runs only while a project is followed.
type Poller struct {
	// Now is the clock, time.Now when nil. Tick is how often the loop looks
	// for a read that is due, a second when zero.
	Now  func() time.Time
	Tick time.Duration
	// Work marks a read as work in flight until the func it returns runs,
	// so whoever hosts the poller waits for a read before it stops. Nil marks nothing.
	Work func() (done func())

	mu       sync.Mutex
	projects map[string]*followed
	running  bool
}

// Follow marks the project at key followed for Hold. It reads the requests
// at once when a read is due, so a page opened after a merge shows it, and
// starts the loop. That first read ends with the call. The loop's reads
// outlive it: they run under ctx without its cancel.
func (p *Poller) Follow(ctx context.Context, key string, proj Project) Status {
	now := p.now()
	f := p.bound(ctx, key, proj, now.Add(Hold))

	p.read(ctx, f, now, true, false)
	p.start()

	return p.statusOf(f)
}

// Check reads the requests of Now once, when a read is due at now, and
// follows nothing. The board's other requests are left to a followed
// project, so `f10 now` with no page open asks about Now alone.
func (p *Poller) Check(ctx context.Context, key string, proj Project, now time.Time) Status {
	f := p.bound(ctx, key, proj, time.Time{})

	p.read(ctx, f, now, false, false)

	return p.statusOf(f)
}

// StatusOf is what the last reads of the project at key left, zero for one
// never read.
func (p *Poller) StatusOf(key string) Status {
	p.mu.Lock()
	f := p.projects[key]
	p.mu.Unlock()

	if f == nil {
		return Status{}
	}

	return p.statusOf(f)
}

// Following is how many projects a page follows now.
func (p *Poller) Following() int {
	now := p.now()

	p.mu.Lock()
	defer p.mu.Unlock()

	n := 0

	for _, f := range p.projects {
		if f.until.After(now) {
			n++
		}
	}

	return n
}

// Running reports whether the loop runs, for a test of its end.
func (p *Poller) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.running
}

// Pass makes every read due at now for the followed projects, and reports
// whether any project is still followed. The loop ends on false.
func (p *Poller) Pass(now time.Time) bool {
	p.mu.Lock()

	var (
		live []*followed
		ctxs []context.Context
	)

	for _, f := range p.projects {
		if f.until.After(now) {
			live, ctxs = append(live, f), append(ctxs, f.ctx)
		}
	}

	if len(live) == 0 {
		p.running = false
	}

	p.mu.Unlock()

	for i, f := range live {
		p.read(ctxs[i], f, now, true, true)
	}

	return len(live) > 0
}

func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}

	return time.Now()
}

func (p *Poller) statusOf(f *followed) Status {
	p.mu.Lock()
	defer p.mu.Unlock()

	return Status{Host: f.host.status("host"), Tracker: f.tracker.status("tracker"), States: f.states}
}

// bound is the project at key with the newest caller's binding, edition and
// session environment, followed until the given time when it is not zero.
func (p *Poller) bound(ctx context.Context, key string, proj Project, until time.Time) *followed {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.projects == nil {
		p.projects = map[string]*followed{}
	}

	f := p.projects[key]
	if f == nil {
		f = &followed{}
		p.projects[key] = f
	}

	f.ctx, f.project = context.WithoutCancel(ctx), proj

	if !until.IsZero() {
		f.until = until
	}

	return f
}

// start runs the loop until no project is followed. With none followed
// there is no loop, no timer and no read.
func (p *Poller) start() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.running {
		return
	}

	p.running = true

	tick := p.Tick
	if tick <= 0 {
		tick = time.Second
	}

	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()

		for range t.C {
			if !p.Pass(p.now()) {
				return
			}
		}
	}()
}

// read makes the project's reads that are due at now, under caller. A
// caller that finds a read in flight leaves at once, so pages opening
// together ask once and none waits on a slow host.
func (p *Poller) read(caller context.Context, f *followed, now time.Time, board, tracker bool) {
	if !f.busy.TryLock() {
		return
	}
	defer f.busy.Unlock()

	p.mu.Lock()
	proj := f.project
	hostDue := proj.Requests != nil && !now.Before(f.host.next)
	trackerDue := tracker && !now.Before(f.tracker.next) && (proj.Changed != nil || proj.List != nil)
	p.mu.Unlock()

	if !hostDue && !trackerDue {
		return
	}

	if p.Work != nil {
		defer p.Work()()
	}

	ctx, cancel := context.WithTimeout(caller, readTimeout)
	defer cancel()

	// A caller that left is told by its context, never by the error: a host
	// command killed by its context fails like any other. Such a read is not
	// the source failing, so it stays due.
	gone := func() bool { return caller.Err() != nil }

	if hostDue {
		p.readRequests(ctx, f, proj, now, board, gone)
	}

	if trackerDue {
		p.readTracker(ctx, f, proj, now, gone)
	}
}

func numbersOf(targets ...[]Target) ([]int, map[int]string) {
	var numbers []int

	tasks := map[int]string{}

	for _, list := range targets {
		for _, t := range list {
			if t.PR <= 0 {
				continue
			}

			if !slices.Contains(numbers, t.PR) {
				numbers = append(numbers, t.PR)
			}

			if tasks[t.PR] == "" {
				tasks[t.PR] = t.Task
			}
		}
	}

	return numbers, tasks
}

func (p *Poller) readRequests(
	ctx context.Context, f *followed, proj Project, now time.Time, withBoard bool, gone func() bool,
) {
	day, board, err := proj.Requests(ctx, now)
	if err != nil {
		if gone() {
			return
		}

		p.mu.Lock()
		f.host.failed(now, RequestsEvery, err)
		p.mu.Unlock()

		return
	}

	// a board too large for one query, on a host whose query is small, is
	// read less often than the requests of Now
	if withBoard && proj.SlowBoard && proj.Chunk > 0 && len(board) > proj.Chunk {
		p.mu.Lock()
		if withBoard = !now.Before(f.boardNext); withBoard {
			f.boardNext = now.Add(BoardEvery)
		}
		p.mu.Unlock()
	}

	if !withBoard {
		board = nil
	}

	numbers, tasks := numbersOf(day, board)
	if len(numbers) == 0 {
		p.mu.Lock()
		f.host.ok(now, RequestsEvery)
		p.mu.Unlock()

		return
	}

	states, err := proj.States(ctx, numbers)

	standings := make([]Standing, 0, len(states))

	for _, n := range numbers {
		if st, ok := states[n]; ok {
			standings = append(standings, OfState(n, tasks[n], st))
		}
	}

	changes, rerr := proj.Recorder(ctx).Requests(standings)
	err = errors.Join(err, rerr)

	if proj.Landed != nil && len(states) > 0 {
		err = errors.Join(err, proj.Landed(ctx, now, states))
	}

	if proj.Nudge != nil {
		for _, c := range changes {
			if event := nudgeFor(c); event != "" {
				proj.Nudge(event)

				break
			}
		}
	}

	var reset time.Time
	if errors.Is(err, forge.ErrRateLimited) && proj.Reset != nil {
		reset = proj.Reset(ctx)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if len(states) > 0 {
		merged := make(map[int]forge.PullState, len(f.states)+len(states))
		maps.Copy(merged, f.states)
		maps.Copy(merged, states)

		f.states = merged
	}

	switch {
	case err != nil && gone():
	case errors.Is(err, forge.ErrRateLimited):
		f.host.limit(now, reset, err)
	case err != nil:
		f.host.failed(now, RequestsEvery, err)
	default:
		f.host.ok(now, RequestsEvery)
	}
}

// nudgeFor names the change a watcher acts on: a request that merged or
// closed, or checks that turned red. "" is a change it does nothing about.
func nudgeFor(c Change) string {
	switch {
	case c.Moved(FactState) && c.State == forge.Merged:
		return "merged"
	case c.Moved(FactState) && c.State == forge.Closed:
		return "closed"
	case c.Moved(FactChecks) && c.Checks == forge.Red:
		return "red"
	default:
		return ""
	}
}

func (p *Poller) readTracker(ctx context.Context, f *followed, proj Project, now time.Time, gone func() bool) {
	p.mu.Lock()
	slow, since := f.slow || proj.Changed == nil, f.since
	p.mu.Unlock()

	var (
		tasks []TaskStatus
		err   error
	)

	// the first read has no time to ask from: it only marks where to start
	if !slow && !since.IsZero() {
		// asked from a little earlier: a tracker can list a change late, and
		// its clock can trail this machine's. A status already recorded
		// writes no second row
		tasks, err = proj.Changed(ctx, since.Add(-trackerOverlap))
		if errors.Is(err, ErrNoChanges) {
			slow, err = true, nil
		}
	}

	every := TrackerEvery

	if slow {
		every = TrackerSlowEvery

		if proj.List == nil {
			err = ErrNoChanges
		} else {
			tasks, err = p.listed(ctx, proj)
		}
	}

	if err == nil {
		rec := proj.Recorder(ctx)

		_, err = rec.Tasks(tasks)
		err = errors.Join(err, rec.TaskSizes(tasks, now))
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	f.slow = slow

	if err != nil {
		if !gone() {
			f.tracker.failed(now, every, err)
		}

		return
	}

	f.since = now
	f.tracker.ok(now, every)
}

// goneMax bounds how many tasks gone from the list one read asks about.
const goneMax = 10

// listed is the tracker's whole list as statuses. A task gone from it is
// added as closed only when the tracker states so. Leaving the list proves
// no close, because the list is its first page.
func (p *Poller) listed(ctx context.Context, proj Project) ([]TaskStatus, error) {
	tasks, err := proj.List(ctx)
	if err != nil {
		return nil, err
	}

	named := map[string]bool{}
	for _, t := range tasks {
		named[upper(t.ID)] = true
	}

	if proj.Closed == nil {
		return tasks, nil
	}

	asked := 0

	for _, t := range proj.Recorder(ctx).saved().Tasks {
		if named[upper(t.ID)] || t.Status == "" || lookaround.ClosedStatus(t.Status) || asked >= goneMax {
			continue
		}

		asked++

		if closed, stated := proj.Closed(ctx, t.ID); stated && closed {
			tasks = append(tasks, TaskStatus{ID: t.ID, Status: Closed, Title: t.Title, URL: t.URL})
		}
	}

	return tasks, nil
}
