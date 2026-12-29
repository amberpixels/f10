package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// poolTask is a tracker task of the saved pool.
func poolTask(id, status string) lookaround.PoolTask {
	return lookaround.PoolTask{ID: id, Title: "Task " + id, Status: status}
}

// withPool gives src a saved pool and the person's marks over the test
// ledger. The pool is read through the pointer, so a test can change it.
func withPool(t *testing.T, src daySources, pool *[]lookaround.PoolTask) daySources {
	t.Helper()

	src.pool = func() (board.SavedPool, bool) {
		return board.SavedPool{Tasks: *pool, ReadAt: monday}, true
	}
	src.marks = func() ([]ledger.Event, error) {
		return ledger.ReadEvents(t.Context(), ledger.Path(t.Context()),
			ledger.Filter{Project: src.place.Project, Kinds: []string{ledger.CandidateMarked}})
	}

	return src
}

func poolIDs(v poolView) string {
	ids := make([]string, 0, len(v.pool.All))
	for _, c := range v.pool.All {
		ids = append(ids, c.ID)
	}

	return strings.Join(ids, " ")
}

func mustPool(t *testing.T, s *dayService, src daySources) poolView {
	t.Helper()

	v, _, err := s.todayPool(src, src.today())
	if err != nil {
		t.Fatal(err)
	}

	return v
}

// A backlog task the board never listed is found in the pool and goes into
// the Day with no id typed. It stays there after a proposal that does not
// name it.
func TestABacklogTaskJoinsTheDayAndStays(t *testing.T) {
	pool := []lookaround.PoolTask{
		poolTask("FT-40", "Todo"), poolTask("FT-41", "Backlog"), poolTask("FT-42", "In progress"),
	}
	pool[1].Mentions = []string{"FT-1"}

	src, _ := daySrc(t, monday, factRow("FT-1", 11, lookaround.StepReviewed))
	src = withPool(t, src, &pool)
	s := &dayService{}

	v := mustPool(t, s, src)
	if poolIDs(v) != "FT-1 FT-40 FT-41" {
		t.Fatalf("pool = %s", poolIDs(v))
	}

	if c, _ := v.pool.Holds("FT-41"); c.Why != "follow-up of Task FT-1" || c.Related != "FT-1" {
		t.Errorf("the deeper task = %+v", c)
	}

	add := &f10v1.DayEdited{Task: "FT-40", Change: &f10v1.DayEdited_Added{Added: &f10v1.DayItem{Must: true}}}
	if _, err := edit(src, add); err != nil {
		t.Fatalf("a backlog task the board does not list: %v", err)
	}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	d := mustDay(t, s, src, src.today())
	if dayIDs(d) != "FT-40 FT-1" || !d.GetTasks()[0].GetMust() {
		t.Errorf("day = %s, first %v", dayIDs(d), d.GetTasks()[0])
	}

	// both are in the Day now, so neither is a candidate. The deeper one
	// stays, tied to a task that is planned
	if got := candidateIDs(d); got != "FT-41" {
		t.Errorf("candidates = %s", got)
	}

	if why := d.GetCandidates()[0].GetWhy(); why.GetRule() != "related" || why.GetRelated().GetId() != "FT-1" {
		t.Errorf("why = %v", why)
	}
}

// A hidden task stays hidden over a new read and a new proposal, comes
// back when the person says so, and comes back by itself when its priority
// changes.
func TestAHiddenTaskStaysHiddenUntilSomethingChanges(t *testing.T) {
	pool := []lookaround.PoolTask{poolTask("FT-40", "Todo"), poolTask("FT-43", "Todo")}

	src, _ := daySrc(t, monday, factRow("FT-1", 11, lookaround.StepReviewed))
	src = withPool(t, src, &pool)
	s := &dayService{}

	if err := s.mark(src, "FT-99", true); err == nil {
		t.Error("a task the pool does not hold was marked")
	}

	if err := s.mark(src, "FT-40", true); err != nil {
		t.Fatal(err)
	}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		v := mustPool(t, s, src)
		if poolIDs(v) != "FT-43" || len(v.pool.Hidden) != 1 || v.pool.Hidden[0].ID != "FT-40" {
			t.Fatalf("pool = %s, hidden = %+v", poolIDs(v), v.pool.Hidden)
		}

		// a search still finds it, marked
		if found := v.pool.Find("ft-40", v.title); len(found) != 1 || !found[0].Hidden {
			t.Errorf("found = %+v", found)
		}
	}

	// a proposal cannot bring it in, whatever it was made from
	if _, err := propose(src, proposal("FT-1", "FT-40")); err == nil ||
		!strings.Contains(err.Error(), "not a candidate") {
		t.Errorf("a proposal naming a hidden task: %v", err)
	}

	if err := s.mark(src, "FT-40", false); err != nil {
		t.Fatal(err)
	}

	if v := mustPool(t, s, src); poolIDs(v) != "FT-40 FT-43" {
		t.Errorf("brought back: %s", poolIDs(v))
	}

	if err := s.mark(src, "FT-40", true); err != nil {
		t.Fatal(err)
	}

	pool[0].Priority = "urgent"

	if v := mustPool(t, s, src); poolIDs(v) != "FT-40 FT-43" || len(v.pool.Hidden) != 0 {
		t.Errorf("after its priority rose: %s, hidden = %+v", poolIDs(v), v.pool.Hidden)
	}
}

// A task moves to the date the person names, and is carried into that Day.
func TestATaskMovesToANamedDate(t *testing.T) {
	src, _ := daySrc(t, monday, factRow("FT-1", 11, lookaround.StepReviewed), factRow("FT-2", 12, lookaround.StepBuilt))

	if _, err := propose(src, proposal("FT-1", "FT-2")); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{"2026-12-28", "2026-12-01", "friday"} {
		if _, _, err := move(src, &f10v1.MoveTaskRequest{Task: "FT-2", To: bad}); err == nil {
			t.Errorf("a move to %s was taken", bad)
		}
	}

	_, to, err := move(src, &f10v1.MoveTaskRequest{Task: "FT-2", To: "2026-12-31", Reason: "after the release"})
	if err != nil || to != "2026-12-31" {
		t.Fatalf("to = %s, %v", to, err)
	}

	s := &dayService{}
	if d := mustDay(t, s, src, src.today()); dayIDs(d) != "FT-1" || len(d.GetMoved()) != 1 {
		t.Errorf("the Day it left = %s, moved %v", dayIDs(d), d.GetMoved())
	}

	// not the next day's, and the named day's
	next := at(src, monday.AddDate(0, 0, 1))
	if d := mustDay(t, s, next, next.today()); strings.Contains(dayIDs(d), "FT-2") {
		t.Errorf("the next day = %s", dayIDs(d))
	}

	named := at(src, monday.AddDate(0, 0, 3))
	if d := mustDay(t, s, named, named.today()); !strings.Contains(dayIDs(d), "FT-2") {
		t.Errorf("the named day = %s", dayIDs(d))
	}
}

// bigPool is a board of rows and a pool of tasks the size a tracker with
// several hundred open tasks leaves.
func bigPool(rows, tasks int) ([]lookaround.Row, []lookaround.PoolTask) {
	out := make([]lookaround.Row, rows)
	for i := range out {
		out[i] = factRow(fmt.Sprintf("FT-%d", i+1), 1000+i, lookaround.Steps[1+i%4])
	}

	pool := make([]lookaround.PoolTask, tasks)
	for i := range pool {
		pool[i] = poolTask(fmt.Sprintf("FT-%d", 2000+i), []string{"Todo", "Backlog", "In progress"}[i%3])
		pool[i].Priority = []string{"", "high", "low"}[i%3]
		pool[i].Mentions = []string{fmt.Sprintf("FT-%d", 1+i%rows)}
	}

	return out, pool
}

// The pool of a tracker with several hundred open tasks is built from saved
// data well inside the second a page has to open in, and asks no host.
func TestThePoolOfALargeTrackerIsBuiltFromSavedData(t *testing.T) {
	rows, pool := bigPool(100, 500)

	src, host := daySrc(t, monday, rows...)
	src = withPool(t, src, &pool)
	s := &dayService{}

	start := time.Now()
	v := mustPool(t, s, src)
	took := time.Since(start)

	if len(v.pool.Listed) != 50 || v.pool.More == 0 {
		t.Errorf("listed %d, %d more", len(v.pool.Listed), v.pool.More)
	}

	if len(host.asked) != 0 {
		t.Errorf("the host was asked %v", host.asked)
	}

	if took > 200*time.Millisecond {
		t.Errorf("building the pool took %s", took)
	}
}

func BenchmarkPool(b *testing.B) {
	rows, pool := bigPool(100, 500)

	src := daySources{
		now:    monday,
		saved:  func() (lookaround.Board, bool) { return lookaround.Board{Rows: rows}, true },
		pool:   func() (board.SavedPool, bool) { return board.SavedPool{Tasks: pool}, true },
		events: func() ([]ledger.Event, error) { return nil, nil },
	}
	s := &dayService{}

	for b.Loop() {
		if _, _, err := s.todayPool(src, src.today()); err != nil {
			b.Fatal(err)
		}
	}
}

// On a tracker with no statuses the backlog is the tasks assigned to the
// reader, whether or not the board lists them. A listed task nobody holds
// is no more a backlog task than one past the board's first page.
func TestBacklogByAssigneeDoesNotDependOnTheBoardsPage(t *testing.T) {
	pool := []lookaround.PoolTask{
		poolTask("FT-7", "OPEN"), poolTask("FT-60", "OPEN"), poolTask("FT-61", "OPEN"), poolTask("FT-62", "OPEN"),
	}
	pool[2].Assignee, pool[3].Assignee = "me", "ana"

	src, _ := daySrc(t, monday, factRow("FT-7", 0, lookaround.StepIdea))
	src.own = func() (map[string]bool, bool) { return map[string]bool{}, true }
	src.pool = func() (board.SavedPool, bool) {
		return board.SavedPool{Tasks: pool, Known: true, Own: func(a string) bool { return a == "me" }}, true
	}

	if v := mustPool(t, &dayService{}, src); poolIDs(v) != "FT-61" {
		t.Errorf("pool = %s", poolIDs(v))
	}
}
