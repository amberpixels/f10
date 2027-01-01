package follow

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/tasksize"
)

var t0 = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

// book is a ledger in memory: what a recorder writes it reads back.
type book struct {
	now    time.Time
	events []ledger.Event
	fail   error
}

func (b *book) recorder(project string, saved *lookaround.Facts) Recorder {
	r := Recorder{
		Place: ledger.Place{Project: project},
		Events: func() ([]ledger.Event, error) {
			if b.fail != nil {
				return nil, b.fail
			}

			var out []ledger.Event

			for _, e := range b.events {
				if e.Project == project {
					out = append(out, e)
				}
			}

			return out, nil
		},
		Write: func(events ...ledger.Event) {
			for _, e := range events {
				e.At = b.now
				b.events = append(b.events, e)
			}
		},
	}

	if saved != nil {
		r.Saved = func() (lookaround.Facts, bool) { return *saved, true }
	}

	return r
}

func (b *book) rows(kind string) []ledger.Event {
	var out []ledger.Event

	for _, e := range b.events {
		if e.Kind == kind {
			out = append(out, e)
		}
	}

	return out
}

func changedOf(t *testing.T, e ledger.Event) []string {
	t.Helper()

	p, err := ledger.Decode[*ledger.RequestChangedPayload](e)
	if err != nil {
		t.Fatal(err)
	}

	return p.GetChanged()
}

func open(n int) lookaround.PR {
	return lookaround.NewPR(forge.PR{
		Number: n, Status: forge.Open, HeadSHA: "a1", Checks: forge.Green, Mergeable: forge.Clean,
	})
}

func standing(n int) Standing {
	return Standing{PR: n, State: forge.Open, Draft: No, Head: "a1", Checks: forge.Green, Mergeable: forge.Clean}
}

// Each fact that moves is named, alone or with another, and a fact the new
// read leaves empty neither moves nor is lost.
func TestDiffNamesWhatMoved(t *testing.T) {
	prev := standing(4)
	review := t0.Add(time.Minute)

	for _, c := range []struct {
		name string
		edit func(*Standing)
		want []string
	}{
		{"nothing", func(*Standing) {}, nil},
		{"state", func(s *Standing) { s.State = forge.Merged }, []string{FactState}},
		{"head", func(s *Standing) { s.Head = "b2" }, []string{FactHead}},
		{"checks", func(s *Standing) { s.Checks = forge.Red }, []string{FactChecks}},
		{"mergeable", func(s *Standing) { s.Mergeable = forge.Conflicts }, []string{FactMergeable}},
		{"draft", func(s *Standing) { s.Draft = Yes }, []string{FactDraft}},
		{"a decision", func(s *Standing) { s.Decision = forge.Approved }, []string{FactReview}},
		{"a review", func(s *Standing) { s.ReviewBy, s.ReviewAt = "ann", review }, []string{FactReview}},
		{"a decision and its review", func(s *Standing) {
			s.Decision, s.ReviewBy, s.ReviewAt = forge.Approved, "ann", review
		}, []string{FactReview}},
		{"two at once", func(s *Standing) { s.Head, s.Checks = "b2", forge.Pending }, []string{FactChecks, FactHead}},
		{"an empty fact", func(s *Standing) { s.Checks, s.Mergeable, s.Head = "", "", "" }, nil},
	} {
		next := prev
		c.edit(&next)

		got, changed := Diff(prev, next)
		if !reflect.DeepEqual(changed, c.want) {
			t.Errorf("%s: changed = %v, want %v", c.name, changed, c.want)
		}

		if got.Checks == "" || got.Mergeable == "" || got.Head == "" {
			t.Errorf("%s: a known fact was lost: %+v", c.name, got)
		}
	}
}

// A request the board holds and that did not move gets no row, so the first
// read of a project records nothing. One that moved gets one row, once.
func TestRequestsRecordsAChangeOnce(t *testing.T) {
	b := &book{now: t0}
	saved := &lookaround.Facts{PRs: []lookaround.PR{open(4), open(7)}}
	r := b.recorder("p", saved)

	if got, err := r.Requests([]Standing{standing(4), standing(7)}); err != nil || len(got) != 0 {
		t.Fatalf("a first read of known requests wrote %v, %v", got, err)
	}

	merged := standing(4)
	merged.State, merged.MergedAt = forge.Merged, t0

	for range 3 {
		if _, err := r.Requests([]Standing{merged, standing(7)}); err != nil {
			t.Fatal(err)
		}
	}

	rows := b.rows(ledger.RequestChanged)
	if len(rows) != 1 || !reflect.DeepEqual(changedOf(t, rows[0]), []string{FactState}) {
		t.Fatalf("rows = %d, want the one merge", len(rows))
	}

	if rows[0].Source != ledger.Observed || rows[0].Project != "p" {
		t.Errorf("row = %+v", rows[0])
	}
}

// A request neither a row nor the board knows gets a baseline with nothing
// in changed, and the next read then has something to compare with.
func TestRequestsWritesABaselineForAnUnknownRequest(t *testing.T) {
	b := &book{now: t0}
	r := b.recorder("p", &lookaround.Facts{})

	first := standing(9)
	first.Task = "FT-9"

	got, err := r.Requests([]Standing{first})
	if err != nil || len(got) != 1 || len(got[0].Changed) != 0 {
		t.Fatalf("baseline = %+v, %v", got, err)
	}

	if _, err := r.Requests([]Standing{first}); err != nil || len(b.events) != 1 {
		t.Fatalf("an unmoved request was recorded again: %d rows, %v", len(b.events), err)
	}

	red := first
	red.Checks = forge.Red

	got, _ = r.Requests([]Standing{red})
	if len(got) != 1 || !got[0].Moved(FactChecks) || got[0].Was.Checks != forge.Green {
		t.Fatalf("change after the baseline = %+v", got)
	}

	if rows := b.rows(ledger.RequestChanged); len(rows) != 2 || rows[1].Task != "FT-9" {
		t.Errorf("rows = %+v", rows)
	}
}

// The watcher's read knows the state and the head and not the checks. Read
// after the poller's on the same head, it records nothing, and the checks
// the poller read stay known.
func TestRequestsTakesChecksFromOneReader(t *testing.T) {
	b := &book{now: t0}
	r := b.recorder("p", &lookaround.Facts{PRs: []lookaround.PR{open(4)}})

	red := standing(4)
	red.Checks = forge.Red

	if got, _ := r.Requests([]Standing{red}); len(got) != 1 {
		t.Fatalf("the poller's red = %v", got)
	}

	// the watcher's read gives no draft mark, so its false is not a fact
	watcher := OfRequest("", forge.PR{Number: 4, Status: forge.Open, HeadSHA: "a1", Checks: forge.Green})
	if watcher.Checks != "" || watcher.Draft != "" || watcher.Whole {
		t.Fatalf("the watcher's standing carries checks or a draft mark: %+v", watcher)
	}

	for range 2 {
		if got, _ := r.Requests([]Standing{watcher}); len(got) != 0 {
			t.Fatalf("the watcher's read of the same head recorded %v", got)
		}

		if got, _ := r.Requests([]Standing{red}); len(got) != 0 {
			t.Fatalf("the poller's next read recorded %v", got)
		}
	}

	if got := Read(b.events).Requests[4]; got.Checks != forge.Red {
		t.Errorf("checks = %q after the watcher's read", got.Checks)
	}
}

// A closed request reopened and merged is two changes, and its close time
// does not outlive the reopening.
func TestRequestsFollowsAReopenedRequest(t *testing.T) {
	b := &book{now: t0}
	r := b.recorder("p", &lookaround.Facts{PRs: []lookaround.PR{open(4)}})

	closed := standing(4)
	closed.State, closed.ClosedAt = forge.Closed, t0

	reopened := standing(4)

	for _, s := range []Standing{closed, reopened} {
		if got, _ := r.Requests([]Standing{s}); len(got) != 1 || !got[0].Moved(FactState) {
			t.Fatalf("%s recorded %v", s.State, got)
		}
	}

	if got := Read(b.events).Requests[4]; got.State != forge.Open || !got.ClosedAt.IsZero() {
		t.Errorf("reopened = %+v", got.Standing)
	}
}

// Each caller's board is its own, and another project's rows stay out.
func TestRequestsReadsItsOwnBoardAndProject(t *testing.T) {
	b := &book{now: t0}
	main := b.recorder("p", &lookaround.Facts{PRs: []lookaround.PR{open(4)}})
	other := b.recorder("q", &lookaround.Facts{})

	if got, _ := other.Requests([]Standing{standing(4)}); len(got) != 1 || len(got[0].Changed) != 0 {
		t.Fatalf("another project's first read = %v", got)
	}

	if got, _ := main.Requests([]Standing{standing(4)}); len(got) != 0 {
		t.Fatalf("the board's request was recorded from another project's row: %v", got)
	}
}

// With the rows unreadable nothing is written, since a blind write could
// record one change twice.
func TestRequestsWritesNothingBlind(t *testing.T) {
	b := &book{now: t0, fail: errors.New("locked")}

	if _, err := b.recorder("p", nil).Requests([]Standing{standing(4)}); err == nil || len(b.events) != 0 {
		t.Fatalf("err = %v, rows = %d", err, len(b.events))
	}
}

func TestTasksRecordsAStatusOnce(t *testing.T) {
	b := &book{now: t0}
	saved := &lookaround.Facts{Tasks: []lookaround.Task{{ID: "FT-1", Status: "Todo"}}}
	r := b.recorder("p", saved)

	for range 2 {
		_, err := r.Tasks([]TaskStatus{
			{ID: "ft-1", Status: "In Progress"},
			{ID: "FT-2", Status: "Todo"},
			{ID: "FT-2", Status: "todo"},
			{ID: "FT-3"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	rows := b.rows(ledger.TaskStatusChanged)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want a change and a task first seen", len(rows))
	}

	moved, _ := ledger.Decode[*ledger.TaskStatusChangedPayload](rows[0])
	seen, _ := ledger.Decode[*ledger.TaskStatusChangedPayload](rows[1])

	if moved.GetStatus() != "In Progress" || moved.GetWas() != "Todo" || rows[0].Task != "ft-1" {
		t.Errorf("moved = %v", moved)
	}

	if seen.GetTask() != "FT-2" || seen.GetWas() != "" {
		t.Errorf("first seen = %v", seen)
	}
}

// A row older than the board's read is the board's already. A newer one is
// laid over it, and the board is then as of that row.
func TestOverlayAppliesOnlyNewerRows(t *testing.T) {
	read := t0
	b := &book{now: read.Add(-time.Minute)}
	saved := &lookaround.Facts{
		PRs:   []lookaround.PR{open(4), open(7)},
		Tasks: []lookaround.Task{{ID: "FT-1", Status: "Todo"}},
	}
	r := b.recorder("p", saved)

	stale := standing(7)
	stale.Checks = forge.Red
	_, _ = r.Requests([]Standing{stale})

	b.now = read.Add(time.Minute)
	merged := standing(4)
	merged.State, merged.MergedAt = forge.Merged, read.Add(30*time.Second)
	_, _ = r.Requests([]Standing{merged})
	_, _ = r.Tasks([]TaskStatus{{ID: "FT-1", Status: "Done"}})

	f := *saved
	newest := Read(b.events).Overlay(&f, read, read)

	if !newest.Equal(read.Add(time.Minute)) {
		t.Errorf("newest = %v", newest)
	}

	if f.PRs[0].Status != forge.Merged || f.PRs[0].MergedAt.IsZero() || f.PRs[0].MergedAt.After(newest) {
		t.Errorf("request 4 = %+v", f.PRs[0].PR)
	}

	if f.PRs[1].Checks != forge.Green {
		t.Errorf("a row older than the read was applied: %+v", f.PRs[1].PR)
	}

	if f.Tasks[0].Status != "Done" {
		t.Errorf("task = %+v", f.Tasks[0])
	}

	if saved.PRs[0].Status != forge.Open || saved.Tasks[0].Status != "Todo" {
		t.Error("the overlay wrote into the shared facts")
	}
}

// fakeHost answers the poller's reads and counts them.
type fakeHost struct {
	states  map[int]forge.PullState
	err     error
	reads   [][]int
	reset   time.Time
	tracker []TaskStatus
	trErr   error
	changes []time.Time
	lists   int
	nudges  []string
	landed  int
	closed  map[string]bool // what the tracker states of a task, absent for one it says nothing of
}

func (h *fakeHost) project(b *book, saved *lookaround.Facts, day, board []Target) Project {
	return Project{
		Recorder: func(context.Context) Recorder { return b.recorder("p", saved) },
		Requests: func(context.Context, time.Time) ([]Target, []Target, error) { return day, board, nil },
		States: func(_ context.Context, numbers []int) (map[int]forge.PullState, error) {
			h.reads = append(h.reads, numbers)

			out := map[int]forge.PullState{}

			for _, n := range numbers {
				if st, ok := h.states[n]; ok && h.err == nil {
					out[n] = st
				}
			}

			return out, h.err
		},
		Reset:  func(context.Context) time.Time { return h.reset },
		Landed: func(context.Context, time.Time, map[int]forge.PullState) error { h.landed++; return nil },
		Changed: func(_ context.Context, since time.Time) ([]TaskStatus, error) {
			h.changes = append(h.changes, since)

			return h.tracker, h.trErr
		},
		List: func(context.Context) ([]TaskStatus, error) {
			h.lists++

			return h.tracker, nil
		},
		Closed: func(_ context.Context, id string) (bool, bool) {
			closed, stated := h.closed[id]

			return closed, stated
		},
		Nudge: func(event string) { h.nudges = append(h.nudges, event) },
	}
}

func openState() forge.PullState {
	return forge.PullState{Status: forge.Open, HeadSHA: "a1", Checks: forge.Green, Mergeable: forge.Clean}
}

type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

func follow(t *testing.T, p *Poller, proj Project) Status {
	t.Helper()

	return p.Follow(t.Context(), "p", proj)
}

// run moves the clock on in seconds and makes each pass, as the loop does.
func run(p *Poller, c *clock, b *book, d time.Duration) {
	for end := c.at.Add(d); c.at.Before(end); {
		c.at = c.at.Add(time.Second)
		b.now = c.at
		p.Pass(c.at)
	}
}

// With no project followed nothing is asked, and once the last page's call
// ages out the reads stop.
func TestPollerAsksNothingWithNoPageOpen(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}}
	saved := &lookaround.Facts{PRs: []lookaround.PR{open(4)}}
	p := &Poller{Now: c.now}

	run(p, c, b, 10*time.Minute)

	if len(h.reads) != 0 || len(h.changes) != 0 || h.lists != 0 {
		t.Fatalf("asked with no page open: %v", h.reads)
	}

	follow(t, p, h.project(b, saved, nil, []Target{{PR: 4}}))
	run(p, c, b, Hold+time.Second)

	asked := len(h.reads)
	if asked == 0 {
		t.Fatal("a followed project was not read")
	}

	if p.Following() != 0 {
		t.Fatal("still followed after the hold")
	}

	changes := len(h.changes)

	run(p, c, b, 10*time.Minute)

	if len(h.reads) != asked || len(h.changes) != changes {
		t.Errorf("asked after the page went: %d reads, then %d", asked, len(h.reads))
	}
}

// One read names every request, the board's beside the Day's, at the one
// interval, so a request on the home turns merged inside a minute.
func TestPollerReadsTheBoardWithTheDay(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState(), 7: openState()}}
	saved := &lookaround.Facts{PRs: []lookaround.PR{open(4), open(7)}}
	p := &Poller{Now: c.now}
	proj := h.project(b, saved, []Target{{PR: 4, Task: "FT-4"}}, []Target{{PR: 7}, {PR: 4}})

	follow(t, p, proj)

	if len(h.reads) != 1 || !reflect.DeepEqual(h.reads[0], []int{4, 7}) {
		t.Fatalf("the first call read %v", h.reads)
	}

	st := h.states[7]
	st.Status, st.MergedAt = forge.Merged, c.at
	h.states[7] = st

	start := c.at

	for len(b.rows(ledger.RequestChanged)) == 0 && c.at.Sub(start) < 2*time.Minute {
		follow(t, p, proj)
		run(p, c, b, 5*time.Second)
	}

	if took := c.at.Sub(start); took > RequestsEvery+5*time.Second {
		t.Errorf("a merge outside the Day took %s to record", took)
	}

	run(p, c, b, time.Minute)

	if rows := b.rows(ledger.RequestChanged); len(rows) != 1 {
		t.Errorf("the merge was recorded %d times", len(rows))
	}

	if !reflect.DeepEqual(h.nudges, []string{"merged"}) {
		t.Errorf("nudges = %v", h.nudges)
	}

	if h.landed == 0 {
		t.Error("the Day was not told of the read")
	}
}

// A push is recorded and wakes nobody.
func TestPollerDoesNotNudgeForAPush(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}}
	p := &Poller{Now: c.now}
	proj := h.project(b, &lookaround.Facts{PRs: []lookaround.PR{open(4)}}, nil, []Target{{PR: 4}})

	follow(t, p, proj)

	st := h.states[4]
	st.HeadSHA = "b2"
	h.states[4] = st

	run(p, c, b, RequestsEvery+time.Second)

	if len(b.rows(ledger.RequestChanged)) != 1 || len(h.nudges) != 0 {
		t.Errorf("rows = %d, nudges = %v", len(b.rows(ledger.RequestChanged)), h.nudges)
	}
}

// Where one query names few requests, a board past one query's worth is
// read at the slower interval, and the Day's requests at the fast one.
func TestPollerReadsALargeBoardSlowlyOnASmallQuery(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{}}
	p := &Poller{Now: c.now}

	var board []Target
	for n := 10; n < 13; n++ {
		board = append(board, Target{PR: n})
	}

	proj := h.project(b, nil, []Target{{PR: 4}}, board)
	proj.Chunk, proj.SlowBoard = 2, true

	follow(t, p, proj)

	for range 4 {
		follow(t, p, proj)
		run(p, c, b, RequestsEvery)
	}

	with, without := 0, 0

	for _, r := range h.reads {
		if len(r) == 4 {
			with++
		} else if reflect.DeepEqual(r, []int{4}) {
			without++
		}
	}

	if with != 1 || without < 3 {
		t.Errorf("reads = %v: the board %d times, the Day alone %d", h.reads, with, without)
	}
}

// A failed read doubles the wait and the first answer puts it back.
func TestPollerBacksOffAndRecovers(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}, err: errors.New("boom")}
	p := &Poller{Now: c.now}
	proj := h.project(b, nil, nil, []Target{{PR: 4}})

	keep := func(d time.Duration) {
		for end := c.at.Add(d); c.at.Before(end); {
			follow(t, p, proj)
			run(p, c, b, 10*time.Second)
		}
	}

	if st := follow(t, p, proj); st.Host.Error == "" || !st.Host.Answered.IsZero() {
		t.Fatalf("status after a failure = %+v", st.Host)
	}

	keep(2 * time.Minute)

	// 20s doubled: reads at 0, 40s and 120s, where every 20s would be seven
	if n := len(h.reads); n != 3 {
		t.Fatalf("a failing host was read %d times in two minutes", n)
	}

	h.err = nil

	keep(3 * time.Minute)

	st := p.StatusOf("p")
	if st.Host.Error != "" || st.Host.Answered.IsZero() {
		t.Fatalf("status after recovery = %+v", st.Host)
	}

	before := len(h.reads)

	keep(time.Minute)

	if got := len(h.reads) - before; got < 2 {
		t.Errorf("after recovery the host was read %d times in a minute", got)
	}
}

// A rate limit holds every host read until the reset the host names, and
// the tracker is still read.
func TestPollerHoldsAtARateLimit(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{
		states: map[int]forge.PullState{4: openState()},
		err:    &forge.Error{Host: "gh", Stderr: "API rate limit exceeded"},
		reset:  t0.Add(10 * time.Minute),
	}
	h.err = errors.Join(h.err, forge.ErrRateLimited)
	p := &Poller{Now: c.now}
	proj := h.project(b, nil, nil, []Target{{PR: 4}})

	st := follow(t, p, proj)
	if !st.Host.LimitedUntil.Equal(h.reset) {
		t.Fatalf("limited until %v, want %v", st.Host.LimitedUntil, h.reset)
	}

	for c.at.Before(h.reset.Add(-15 * time.Second)) {
		follow(t, p, proj)
		run(p, c, b, 10*time.Second)
	}

	if len(h.reads) != 1 {
		t.Fatalf("the host was read %d times while limited", len(h.reads))
	}

	if len(h.changes) < 5 {
		t.Errorf("the tracker was read %d times while the host was limited", len(h.changes))
	}

	h.err = nil

	follow(t, p, proj)
	run(p, c, b, 30*time.Second)

	if st := p.StatusOf("p"); len(h.reads) < 2 || !st.Host.LimitedUntil.IsZero() || st.Host.Error != "" {
		t.Errorf("after the reset: %d reads, %+v", len(h.reads), st.Host)
	}
}

// With no reset named, as on GitLab, the hold doubles per limit in a row.
func TestPollerDoublesAHoldWithNoReset(t *testing.T) {
	var s source

	err := forge.ErrRateLimited

	s.limit(t0, time.Time{}, err)
	first := s.limited.Sub(t0)
	s.limit(t0, time.Time{}, err)

	if second := s.limited.Sub(t0); first != limitMin || second != 2*limitMin {
		t.Errorf("holds = %s, %s", first, second)
	}

	for range 20 {
		s.limit(t0, time.Time{}, err)
	}

	if got := s.limited.Sub(t0); got != limitCap {
		t.Errorf("hold = %s, want the cap", got)
	}
}

// The tracker is asked what changed since its last answer. One that cannot
// say is read whole, less often. A task gone from its list is closed only
// where the tracker states so: one it states as open, or says nothing of,
// only left the list's first page.
func TestPollerReadsTheTracker(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{tracker: []TaskStatus{{ID: "FT-1", Status: "In Progress"}}}
	h.closed = map[string]bool{"FT-2": true, "FT-5": false}
	saved := &lookaround.Facts{Tasks: []lookaround.Task{
		{ID: "FT-1", Status: "Todo"},
		{ID: "FT-2", Status: "Todo"},
		{ID: "FT-3", Status: "Done"},
		{ID: "FT-5", Status: "Todo"},
		{ID: "FT-6", Status: "Todo"},
	}}
	p := &Poller{Now: c.now}
	proj := h.project(b, saved, nil, nil)

	keep := func(d time.Duration) {
		for end := c.at.Add(d); c.at.Before(end); {
			follow(t, p, proj)
			run(p, c, b, 10*time.Second)
		}
	}

	keep(3 * time.Minute)

	if n := len(h.changes); n < 2 || n > 3 || h.lists != 0 {
		t.Fatalf("changes asked %d times, the list %d", n, h.lists)
	}

	if !h.changes[1].After(h.changes[0]) {
		t.Errorf("each read asks from the last answer: %v", h.changes)
	}

	// asked from a little before the last answer, so a change listed late is not lost
	if gap := c.at.Sub(h.changes[len(h.changes)-1]); gap < trackerOverlap {
		t.Errorf("the last read asked from %s ago, inside the overlap", gap)
	}

	rows := b.rows(ledger.TaskStatusChanged)
	if len(rows) != 1 || rows[0].Task != "FT-1" {
		t.Fatalf("rows = %+v", rows)
	}

	h.trErr = ErrNoChanges
	h.tracker = []TaskStatus{{ID: "FT-1", Status: "In Progress"}, {ID: "FT-4", Status: "Todo"}}

	keep(11 * time.Minute)

	if h.lists < 2 || h.lists > 3 {
		t.Errorf("the whole list was read %d times in eleven minutes", h.lists)
	}

	var got []string

	for _, e := range b.rows(ledger.TaskStatusChanged)[1:] {
		p, _ := ledger.Decode[*ledger.TaskStatusChangedPayload](e)
		got = append(got, p.GetTask()+"="+p.GetStatus())
	}

	if want := "FT-4=Todo FT-2=closed"; strings.Join(got, " ") != want {
		t.Errorf("the slow read recorded %v, want %s", got, want)
	}
}

// Two projects keep their own state, and the loop ends with the last one.
func TestPollerLoopEndsWhenNothingIsFollowed(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}}
	p := &Poller{Now: c.now, Tick: time.Millisecond}

	follow(t, p, h.project(b, nil, nil, []Target{{PR: 4}}))

	// a check of another project follows nothing
	p.Check(t.Context(), "q", Project{}, c.at)

	if !p.Running() || p.Following() != 1 {
		t.Fatalf("running %v, following %d", p.Running(), p.Following())
	}

	c.at = c.at.Add(Hold + time.Second)

	for end := time.Now().Add(5 * time.Second); p.Running() && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}

	if p.Running() {
		t.Fatal("the loop outlived the last followed project")
	}
}

// A check reads once when due and follows nothing.
func TestPollerCheckDoesNotFollow(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}}
	p := &Poller{Now: c.now}
	proj := h.project(b, nil, []Target{{PR: 4}}, nil)

	for range 3 {
		p.Check(t.Context(), "p", proj, c.at)
	}

	if len(h.reads) != 1 || p.Following() != 0 || p.Running() {
		t.Fatalf("reads %d, following %d, running %v", len(h.reads), p.Following(), p.Running())
	}

	c.at = c.at.Add(RequestsEvery)

	st := p.Check(t.Context(), "p", proj, c.at)
	if len(h.reads) != 2 || st.States[4].Status != forge.Open || st.Host.Answered.IsZero() {
		t.Errorf("reads %d, status %+v", len(h.reads), st)
	}
}

// A draft the batched read recorded stays a draft under the watcher's read,
// which does not ask for the mark.
func TestRequestsKeepsADraftUnderTheWatchersRead(t *testing.T) {
	b := &book{now: t0}
	r := b.recorder("p", &lookaround.Facts{PRs: []lookaround.PR{open(4)}})

	draft := OfState(4, "", forge.PullState{Status: forge.Open, Draft: true, HeadSHA: "a1", Checks: forge.Green})
	if got, _ := r.Requests([]Standing{draft}); len(got) != 1 || !got[0].Moved(FactDraft) {
		t.Fatalf("the draft = %v", got)
	}

	if got, _ := r.Requests(
		[]Standing{OfRequest("", forge.PR{Number: 4, Status: forge.Open, HeadSHA: "a1"})},
	); len(
		got,
	) != 0 {
		t.Fatalf("the watcher's read recorded %+v", got)
	}

	if got := Read(b.events).Requests[4]; got.Draft != Yes {
		t.Errorf("draft = %q after the watcher's read", got.Draft)
	}
}

// A whole read that gives no checks or no decision says they cleared: a new
// head does not keep the old head's green, nor a withdrawn approval. A read
// that asked for less clears nothing, and the mergeability is never cleared.
func TestDiffClearsWhatAWholeReadNoLongerGives(t *testing.T) {
	prev := standing(4)
	prev.Decision = forge.Approved

	pushed := OfState(4, "", forge.PullState{Status: forge.Open, HeadSHA: "b2"})

	got, changed := Diff(prev, pushed)
	if !reflect.DeepEqual(changed, []string{FactChecks, FactHead, FactReview}) || got.Checks != "" ||
		got.Decision != "" || got.Mergeable != forge.Clean {
		t.Errorf("a push = %+v, changed %v", got, changed)
	}

	if _, again := Diff(got, pushed); len(again) != 0 {
		t.Errorf("the same read again changed %v", again)
	}

	part := OfRequest("", forge.PR{Number: 4, Status: forge.Open, HeadSHA: "a1"})
	if got, changed := Diff(
		prev,
		part,
	); len(changed) != 0 || got.Checks != forge.Green ||
		got.Decision != forge.Approved {
		t.Errorf("a partial read = %+v, changed %v", got, changed)
	}
}

// Checks recorded as cleared are laid over the board as none, and stay so
// under a later row that says nothing of them, until a row gives a value.
func TestOverlayLaysClearedChecksOverTheBoard(t *testing.T) {
	b := &book{now: t0.Add(time.Minute)}
	saved := &lookaround.Facts{PRs: []lookaround.PR{open(4)}}
	r := b.recorder("p", saved)

	_, _ = r.Requests([]Standing{OfState(4, "", forge.PullState{Status: forge.Open, HeadSHA: "b2"})})
	_, _ = r.Requests([]Standing{OfRequest("", forge.PR{Number: 4, Status: forge.Open, HeadSHA: "c3"})})

	f := *saved
	Read(b.events).Overlay(&f, t0, t0)

	if f.PRs[0].Checks != "" || f.PRs[0].HeadSHA != "c3" {
		t.Fatalf("after a push with no checks yet: %+v", f.PRs[0].PR)
	}

	_, _ = r.Requests(
		[]Standing{OfState(4, "", forge.PullState{Status: forge.Open, HeadSHA: "c3", Checks: forge.Pending})},
	)

	f = *saved
	Read(b.events).Overlay(&f, t0, t0)

	if f.PRs[0].Checks != forge.Pending {
		t.Errorf("once checks start: %+v", f.PRs[0].PR)
	}
}

// A check asks about the Day's requests alone, so a read someone asked for
// with no page open never reads the whole board.
func TestPollerCheckReadsTheDayAlone(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState(), 7: openState()}}
	p := &Poller{Now: c.now}
	proj := h.project(b, nil, []Target{{PR: 4}}, []Target{{PR: 7}})

	p.Check(t.Context(), "p", proj, c.at)

	if len(h.reads) != 1 || !reflect.DeepEqual(h.reads[0], []int{4}) {
		t.Fatalf("a check read %v", h.reads)
	}

	// with no request in the Day it asks nothing
	c.at = c.at.Add(time.Minute)
	p.Check(t.Context(), "p", h.project(b, nil, nil, []Target{{PR: 7}}), c.at)

	if len(h.reads) != 1 {
		t.Errorf("a check with an empty Day read %v", h.reads[1:])
	}
}

// A failure after a rate limit no longer reads as limited.
func TestSourceFailureEndsALimit(t *testing.T) {
	var s source

	s.limit(t0, t0.Add(time.Minute), forge.ErrRateLimited)
	s.failed(t0.Add(2*time.Minute), RequestsEvery, errors.New("boom"))

	if st := s.status("host"); !st.LimitedUntil.IsZero() || st.Error != "boom" {
		t.Errorf("status = %+v", st)
	}
}

// A caller that finds a read in flight leaves at once with what was last
// read: pages opening together ask the host once, and none waits on it.
func TestPollerNeverWaitsOnAReadInFlight(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}}
	p := &Poller{Now: c.now}
	proj := h.project(b, nil, nil, []Target{{PR: 4}})

	started, release := make(chan struct{}), make(chan struct{})
	slow := proj
	slow.States = func(ctx context.Context, numbers []int) (map[int]forge.PullState, error) {
		close(started)
		<-release

		return proj.States(ctx, numbers)
	}

	done := make(chan struct{})

	go func() {
		defer close(done)

		p.Follow(t.Context(), "p", slow)
	}()

	<-started

	// the second page's call returns while the first read is still out
	if st := p.Follow(t.Context(), "p", proj); !st.Host.Answered.IsZero() {
		t.Errorf("status while the first read runs = %+v", st.Host)
	}

	if len(h.reads) != 0 {
		t.Errorf("a second read was made beside the one in flight: %v", h.reads)
	}

	close(release)
	<-done

	if st := p.StatusOf("p"); len(h.reads) != 1 || st.Host.Answered.IsZero() {
		t.Errorf("after the read: %d reads, %+v", len(h.reads), st.Host)
	}
}

// A caller that leaves mid-read kills the host command, which then fails
// with no context error. That is no word on the host: the source shows no
// error and is read again at once.
func TestPollerCancelledReadIsNotAFailure(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}}
	p := &Poller{Now: c.now}
	proj := h.project(b, nil, nil, []Target{{PR: 4}})

	ctx, leave := context.WithCancel(t.Context())

	killed := proj
	killed.States = func(context.Context, []int) (map[int]forge.PullState, error) {
		leave()

		return nil, errors.New("signal: killed")
	}

	if st := p.Follow(ctx, "p", killed); st.Host.Error != "" || !st.Host.Answered.IsZero() {
		t.Fatalf("a cancelled read left %+v", st.Host)
	}

	if st := follow(t, p, proj); len(h.reads) != 1 || st.Host.Answered.IsZero() || st.Host.Error != "" {
		t.Errorf("the next read: %d reads, %+v", len(h.reads), st.Host)
	}
}

// The loop's reads outlive the call that followed the project: they run
// under a context that is not done and carries the read's timeout.
func TestPollerReadsOnAfterItsCallerLeft(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}}
	p := &Poller{Now: c.now}
	proj := h.project(b, nil, nil, []Target{{PR: 4}})

	// what each read's context said while the read ran
	var live, timed []bool

	requests := proj.Requests
	proj.Requests = func(ctx context.Context, now time.Time) ([]Target, []Target, error) {
		_, deadline := ctx.Deadline()
		live, timed = append(live, ctx.Err() == nil), append(timed, deadline)

		return requests(ctx, now)
	}

	ctx, leave := context.WithCancel(t.Context())
	p.Follow(ctx, "p", proj)
	leave()

	c.at = c.at.Add(RequestsEvery)
	p.Pass(c.at)

	if len(live) != 2 || !live[1] || !timed[1] {
		t.Fatalf("the reads' contexts: live %v, with a deadline %v", live, timed)
	}

	st := p.StatusOf("p")
	if st.Host.Error != "" || st.Tracker.Error != "" || st.Tracker.Answered.IsZero() || len(h.reads) != 2 {
		t.Errorf("after the caller left: %d reads, host %+v, tracker %+v", len(h.reads), st.Host, st.Tracker)
	}
}

// A read that timed out while its caller still waits is the source failing.
func TestPollerTimedOutReadIsAFailure(t *testing.T) {
	c, b := &clock{at: t0}, &book{now: t0}
	h := &fakeHost{states: map[int]forge.PullState{4: openState()}, err: context.DeadlineExceeded}
	p := &Poller{Now: c.now}

	st := follow(t, p, h.project(b, nil, nil, []Target{{PR: 4}}))
	if st.Host.Error == "" {
		t.Errorf("a timed out read left %+v", st.Host)
	}
}

// A status recorded after the read moves a pool task's status. A listed
// task that changed joins the pool with its assignee, and one the list
// does not hold waits for the next read.
func TestOverlayKeepsThePoolLive(t *testing.T) {
	read := t0
	b := &book{now: read.Add(time.Minute)}
	saved := &lookaround.Facts{
		PoolRead: true,
		Tasks:    []lookaround.Task{{ID: "FT-2", Title: "Listed", Status: "In progress", Assignee: "ana"}},
		Pool:     []lookaround.PoolTask{{ID: "FT-1", Status: "Backlog", Parent: "FT-9"}},
	}
	r := b.recorder("p", saved)

	_, _ = r.Tasks([]TaskStatus{
		{ID: "FT-1", Status: "Todo"},
		{ID: "FT-2", Status: "Todo"},
		{ID: "FT-3", Status: "Done"},
		{ID: "FT-4", Status: "Todo", Title: "Never listed"},
	})

	f := *saved
	Read(b.events).Overlay(&f, read, read)

	if len(f.Pool) != 2 || f.Pool[0].Status != "Todo" || f.Pool[0].Parent != "FT-9" {
		t.Fatalf("pool = %+v", f.Pool)
	}

	if two := f.Pool[1]; two.ID != "FT-2" || two.Title != "Listed" || two.Status != "Todo" || two.Assignee != "ana" {
		t.Errorf("the listed task = %+v", two)
	}

	if saved.Pool[0].Status != "Backlog" || len(saved.Pool) != 1 {
		t.Error("the overlay wrote into the shared facts")
	}

	// a board with no pool read gains none
	bare := lookaround.Facts{}
	Read(b.events).Overlay(&bare, read, read)

	if len(bare.Pool) != 0 {
		t.Errorf("a pool appeared: %+v", bare.Pool)
	}
}

// A size the tracker shows is a change only when it is not the one a row says
// the tracker held, whoever's write was dropped.
func TestTaskSizesRecordsWhatChangedThere(t *testing.T) {
	old := t0.Add(-time.Hour)
	known := map[string]tasksize.Row{
		"FT-1": {Size: "large", By: tasksize.ByPlan, Held: "large", At: old},
		"FT-2": {Size: "large", By: tasksize.ByPlan, Held: "small", At: old},
		"FT-3": {Size: "large", By: tasksize.ByPerson, Held: "small", At: old},
		"FT-4": {Size: "large", By: tasksize.ByPlan, Held: "large", At: t0.Add(time.Second)},
		"FT-5": {Size: "large", By: tasksize.ByPlan, Held: "large", At: t0.Add(-time.Second)},
		"FT-6": {Size: "large", By: tasksize.ByPlan, Held: "large", At: old},
	}
	b := &book{now: t0}
	r := b.recorder("p", &lookaround.Facts{Tasks: []lookaround.Task{{ID: "FT-7"}, {ID: "FT-8", Size: "small"}}})
	r.Sizes = func() map[string]tasksize.Row { return known }

	err := r.TaskSizes([]TaskStatus{
		{ID: "FT-1", Size: "small"}, // changed there
		{ID: "FT-2", Size: "small"}, // a skill's write it dropped
		{ID: "FT-3", Size: "small"}, // a person's write it dropped
		{ID: "FT-4", Size: "small"}, // set after the read began
		{ID: "FT-5", Size: "small"}, // set just before, which a list can trail
		{ID: "FT-6"},                // not said
		{ID: "FT-7", Size: "small"}, // new to a task the board holds
		{ID: "FT-8", Size: "small"}, // what the board has
		{ID: "FT-9", Size: "small"}, // a task nothing here knows
	}, t0)
	if err != nil {
		t.Fatal(err)
	}

	got := tasksize.Fold(b.rows(ledger.TaskSizeSet))
	if len(got) != 2 || got["FT-1"].Was != "large" || got["FT-7"].Size != "small" {
		t.Fatalf("rows = %+v", got)
	}

	if one := got["FT-1"]; one.By != tasksize.ByTracker || one.Size != "small" || one.Held != "small" {
		t.Errorf("row = %+v", one)
	}
}
