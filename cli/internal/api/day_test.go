package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/target"
)

// monday is a working day at ten, local.
var monday = time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local)

// dayHost stands in for the host: what it answers and what it was asked.
type dayHost struct {
	states map[int]forge.PullState
	err    error
	asked  [][]int
}

func dayRow(id, title string, pr int) lookaround.Row {
	r := lookaround.Row{
		Key: id, Task: &lookaround.Task{ID: id, Title: title}, Stage: "in review",
		Next: lookaround.Next{Text: "waiting on review"},
	}
	if pr > 0 {
		r.Where.PR = &lookaround.PRRef{Number: pr, Title: title, State: "open", Checks: "green"}
	}

	return r
}

// daySrc is a Day's sources over the test ledger, for a project of the
// test's own, with rows as its saved board.
func daySrc(t *testing.T, now time.Time, rows ...lookaround.Row) (daySources, *dayHost) {
	t.Helper()

	host := &dayHost{states: map[int]forge.PullState{}}
	place := ledger.Place{Project: "example.com/" + t.Name()}

	return daySources{
		place: place,
		now:   now,
		zone:  "Europe/Berlin",
		// the saved board follows what the host was last read to say, as the
		// recorded changes laid over the file make it
		saved: func() (lookaround.Board, bool) {
			out := make([]lookaround.Row, len(rows))

			for i, r := range rows {
				out[i] = r

				if pr := r.Where.PR; pr != nil && len(host.asked) > 0 && host.states[pr.Number].Status != "" {
					now := *pr
					now.State = host.states[pr.Number].Status
					out[i].Where.PR = &now
				}
			}

			return lookaround.Board{Rows: out}, true
		},
		refs: func(ids []string) map[string]ledger.TaskRef {
			out := map[string]ledger.TaskRef{}

			for _, id := range ids {
				if id == "FT-50" {
					out[id] = ledger.TaskRef{ID: id, Title: "Finished long ago"}
				}
			}

			return out
		},
		states: func(numbers []int) (map[int]forge.PullState, error) {
			host.asked = append(host.asked, numbers)

			return host.states, host.err
		},
		workdays: func() (calendar.Workdays, error) { return calendar.DefaultWorkdays(), nil },
		events: func() ([]ledger.Event, error) {
			return ledger.ReadEvents(t.Context(), ledger.Path(t.Context()),
				ledger.Filter{Project: place.Project, Kinds: day.Kinds})
		},
		record: func(events ...ledger.Event) { ledger.Record(t.Context(), events...) },
		changes: func() ([]ledger.Event, error) {
			return ledger.ReadEvents(t.Context(), ledger.Path(t.Context()),
				ledger.Filter{Project: place.Project, Kinds: follow.Kinds})
		},
	}, host
}

func proposal(tasks ...string) *f10v1.DayProposed {
	p := &f10v1.DayProposed{Groups: []*f10v1.DayGroup{{Name: "merge now", Reason: "green"}}}
	for _, id := range tasks {
		p.Tasks = append(p.Tasks, &f10v1.DayItem{Task: id, Group: "merge now"})
	}

	return p
}

func mustDay(t *testing.T, s *dayService, src daySources, date string) *f10v1.Day {
	t.Helper()

	d, err := s.day(src, date)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

func dayIDs(d *f10v1.Day) string {
	ids := make([]string, 0, len(d.GetTasks()))
	for _, task := range d.GetTasks() {
		ids = append(ids, task.GetTask().GetId())
	}

	return strings.Join(ids, " ")
}

func landedRows(t *testing.T, src daySources) int {
	t.Helper()

	events, err := src.events()
	if err != nil {
		t.Fatal(err)
	}

	n := 0

	for _, e := range events {
		if e.Kind == ledger.DayTaskLanded {
			n++
		}
	}

	return n
}

// A proposal, a change and a move are read back, by this service and by one
// started after it, which holds nothing but the ledger.
func TestDayWritesAreReadBackAfterARestart(t *testing.T) {
	src, host := daySrc(
		t,
		monday,
		dayRow("FT-1", "First", 11),
		dayRow("FT-2", "Second", 12),
		dayRow("FT-3", "Third", 0),
	)
	host.states[11] = forge.PullState{Status: forge.Open, Additions: 40, Deletions: 2}

	if _, err := propose(src, proposal("FT-1", "FT-2", "FT-50")); err != nil {
		t.Fatal(err)
	}

	for _, e := range []*f10v1.DayEdited{
		{Task: "FT-2", Change: &f10v1.DayEdited_Note{Note: "touches billing"}},
		{Change: &f10v1.DayEdited_Order{Order: &f10v1.DayOrder{Tasks: []string{"FT-2", "FT-1"}}}},
		{Task: "FT-3", Change: &f10v1.DayEdited_Added{Added: &f10v1.DayItem{Group: "waiting"}}},
	} {
		if _, err := edit(src, e); err != nil {
			t.Fatal(err)
		}
	}

	end := timestamppb.New(time.Date(2026, 12, 29, 5, 0, 0, 0, time.UTC))

	date, to, err := move(src, &f10v1.MoveTaskRequest{
		Task: "ft-1", Reason: "users are on", Window: &f10v1.DayWindow{End: end},
	})
	if err != nil || date != "2026-12-28" || to != "2026-12-29" {
		t.Fatalf("move = %s, %s, %v", date, to, err)
	}

	for name, s := range map[string]*dayService{"the same": {}, "a restarted": {}} {
		d := mustDay(t, s, src, "2026-12-28")
		if !d.GetSaved() || !d.GetEditable() || dayIDs(d) != "FT-2 FT-50 FT-3" || d.GetNext() != "FT-2" {
			t.Errorf("%s service: day = %s, next %q", name, dayIDs(d), d.GetNext())
		}

		two := d.GetTasks()[0]
		if two.GetTask().GetTitle() != "Second" || two.GetNote() != "touches billing" ||
			two.GetPr().GetNumber() != 12 || two.GetPr().GetChecks() != "green" ||
			two.GetStage() != "in review" || two.GetNext().GetText() == "" {
			t.Errorf("%s service: FT-2 = %v", name, two)
		}

		// a title the board lacks comes from the ledger's refs
		if d.GetTasks()[1].GetTask().GetTitle() != "Finished long ago" {
			t.Errorf("%s service: FT-50 = %v", name, d.GetTasks()[1])
		}

		mv := d.GetMoved()
		if len(mv) != 1 || mv[0].GetTask().GetTitle() != "First" || mv[0].GetTo() != "2026-12-29" ||
			mv[0].GetStage() != "in review" || mv[0].GetNext() != "waiting on review" {
			t.Errorf("%s service: moved = %v", name, mv)
		}

		// the next working day holds it, with why, when and how ready it was
		next := mustDay(t, s, at(src, monday.AddDate(0, 0, 1)), "2026-12-29")
		if dayIDs(next) != "FT-1" || next.GetSaved() {
			t.Fatalf("%s service: tuesday = %s", name, dayIDs(next))
		}

		one := next.GetTasks()[0]
		if c := one.GetCarried(); c.GetFrom() != "2026-12-28" || c.GetReason() != "users are on" ||
			c.GetStage() != "in review" || one.GetWindow().GetZone() != "Europe/Berlin" ||
			!one.GetWindow().GetEnd().AsTime().Equal(end.AsTime()) || one.GetAdditions() != 40 {
			t.Errorf("%s service: carried = %v", name, one)
		}
	}
}

// A request the host says merged turns its task finished, recorded once,
// and every request of the Day is asked about in one read.
func TestDayCheckRecordsAMergeOnce(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12))
	s := &dayService{}

	if _, err := propose(src, proposal("FT-1", "FT-2")); err != nil {
		t.Fatal(err)
	}

	host.asked = nil
	merged := monday.Add(5 * time.Minute)
	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: merged, Title: "First", Additions: 9}
	host.states[12] = forge.PullState{Status: forge.Open, Additions: 70, Deletions: 30}

	s.check(t.Context(), src)

	// inside the interval the host is not asked again
	s.check(t.Context(), at(src, monday.Add(dayCheckEvery/2)))

	if len(host.asked) != 1 || len(host.asked[0]) != 2 {
		t.Fatalf("host asked %v, want one read of both requests", host.asked)
	}

	s.check(t.Context(), at(src, monday.Add(2*dayCheckEvery)))

	if len(host.asked) != 2 || len(host.asked[1]) != 1 || host.asked[1][0] != 12 {
		t.Errorf("host asked %v, want the second read to ask about the open request alone", host.asked)
	}

	if n := landedRows(t, src); n != 1 {
		t.Errorf("%d landed rows, want the merge recorded once", n)
	}

	d := mustDay(t, s, src, "2026-12-28")
	one, two := d.GetTasks()[0], d.GetTasks()[1]

	if one.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED || !one.GetLandedAt().AsTime().Equal(merged) ||
		one.GetPr().GetState() != forge.Merged || d.GetNext() != "FT-2" || d.GetCheckedAt() == nil {
		t.Errorf("FT-1 = %v, next %q", one, d.GetNext())
	}

	// the size is the host's latest, not the proposal's
	if two.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED || two.GetAdditions() != 70 ||
		two.GetDeletions() != 30 {
		t.Errorf("FT-2 = %v", two)
	}
}

// A host that fails leaves the Day as folded and says why.
func TestDayCheckSurvivesAFailedHost(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11))
	s := &dayService{}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	host.err = errors.New("HTTP 502")
	s.check(t.Context(), src)

	d := mustDay(t, s, src, "2026-12-28")
	if d.GetCheckError() != "HTTP 502" || dayIDs(d) != "FT-1" ||
		d.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Errorf("day = %v", d)
	}

	host.err = nil
	s.check(t.Context(), at(src, monday.Add(2*dayCheckEvery)))

	if d := mustDay(t, s, src, "2026-12-28"); d.GetCheckError() != "" {
		t.Errorf("check error after a good read = %q", d.GetCheckError())
	}
}

// A request merged after its day's last check finishes its task in that
// past Day at the next day's check. One closed unmerged is recorded once and
// still asked about, and a Day past the bound is not asked about at all.
func TestDayCheckSettlesEarlierDays(t *testing.T) {
	old := monday.AddDate(0, 0, -dayCheckDays-7)
	src, host := daySrc(t, old, dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12))
	s := &dayService{}

	// a task long off the board, whose request the old Day names
	gone := proposal("FT-50")
	gone.Tasks[0].Pr = 19

	if _, err := propose(src, gone); err != nil {
		t.Fatal(err)
	}

	if _, err := propose(at(src, monday), proposal("FT-1", "FT-2")); err != nil {
		t.Fatal(err)
	}

	tuesday := at(src, monday.AddDate(0, 0, 1))
	host.asked = nil
	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(10 * time.Hour)}
	host.states[12] = forge.PullState{Status: forge.Closed, ClosedAt: monday.Add(11 * time.Hour)}
	host.states[19] = forge.PullState{Status: forge.Merged, MergedAt: monday}

	s.check(t.Context(), tuesday)

	if len(host.asked) != 1 || len(host.asked[0]) != 2 {
		t.Fatalf("host asked %v, want Monday's two requests and not the old Day's", host.asked)
	}

	d := mustDay(t, s, tuesday, "2026-12-28")
	if d.GetEditable() || d.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED ||
		d.GetTasks()[1].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_CLOSED ||
		d.GetTasks()[1].GetPr().GetState() != forge.Closed {
		t.Errorf("monday, read on tuesday = %v", d.GetTasks())
	}

	// the closed request is asked about again, since it can be reopened, and
	// is not recorded as closed a second time
	later := at(src, monday.AddDate(0, 0, 1).Add(2*dayCheckEvery))
	s.check(t.Context(), later)

	if len(host.asked) != 2 || len(host.asked[1]) != 1 || host.asked[1][0] != 12 || landedRows(t, src) != 2 {
		t.Errorf(
			"host asked %v with %d landed rows, want the closed request asked alone",
			host.asked,
			landedRows(t, src),
		)
	}

	// reopened and merged, it finishes its task
	host.states[12] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(30 * time.Hour)}
	s.check(t.Context(), at(src, later.now.Add(2*dayCheckEvery)))

	if two := mustDay(t, s, later, "2026-12-28").GetTasks()[1]; two.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED {
		t.Errorf("a reopened and merged request: %v", two)
	}
}

func TestDayRefusals(t *testing.T) {
	src, _ := daySrc(t, monday, dayRow("FT-1", "First", 11))

	start := timestamppb.New(monday)
	end := timestamppb.New(monday.Add(-time.Hour))

	refused := func(what string, err error, want string) {
		t.Helper()

		var ce *connect.Error
		if !errors.As(err, &ce) || ce.Code() != connect.CodeInvalidArgument || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want an invalid argument naming %q", what, err, want)
		}
	}

	_, err := propose(src, proposal("FT-1", "FT-404"))
	refused("an unknown task", err, "FT-404")

	_, err = propose(src, proposal("FT-1", "ft-1"))
	refused("a task twice", err, "tasks[1]")

	long := proposal("FT-1")
	long.Tasks[0].Label = strings.Repeat("a", labelMax+1)
	_, err = propose(src, long)
	refused("a label too long", err, "longer than")

	broken := proposal("FT-1")
	broken.Tasks[0].Label = "two\nlines"
	_, err = propose(src, broken)
	refused("a label of two lines", err, "line break")

	same := proposal("FT-1", "FT-2")
	same.Tasks[0].Label, same.Tasks[1].Label = "Theme", " theme "
	_, err = propose(src, same)
	refused("a label twice", err, "tasks[0] FT-1")

	past := proposal("FT-1")
	past.Day = "2026-12-24"
	_, err = propose(src, past)
	refused("a past date", err, "past")

	bad := proposal("FT-1")
	bad.Day = "tomorrow"
	_, err = propose(src, bad)
	refused("a date that is none", err, "tomorrow")

	window := proposal("FT-1")
	window.Tasks[0].Window = &f10v1.DayWindow{Start: start, End: end}
	_, err = propose(src, window)
	refused("a window that ends first", err, "tasks[0] FT-1")

	zone := proposal("FT-1")
	zone.Tasks[0].Window = &f10v1.DayWindow{End: start, Zone: "Mars/Olympus"}
	_, err = propose(src, zone)
	refused("an unknown zone", err, "Mars/Olympus")

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	_, err = edit(src, &f10v1.DayEdited{Task: "FT-7", Change: &f10v1.DayEdited_Note{Note: "x"}})
	refused("a note on a task outside the Day", err, "FT-7")

	_, err = edit(src, &f10v1.DayEdited{Task: "FT-1"})
	refused("no change", err, "change")

	_, err = edit(src, &f10v1.DayEdited{Task: "FT-404", Change: &f10v1.DayEdited_Added{}})
	refused("adding an unknown task", err, "FT-404")

	_, _, err = move(src, &f10v1.MoveTaskRequest{Task: "FT-7"})
	refused("moving a task outside the Day", err, "FT-7")

	_, _, err = move(src, &f10v1.MoveTaskRequest{Task: "FT-1", EndClock: "7am"})
	refused("a time that is none", err, "7am")

	_, _, err = move(src, &f10v1.MoveTaskRequest{Task: "FT-1", StartClock: "07:00", EndClock: "06:00"})
	refused("times that end first", err, "ends after")

	if err := src.write(ledger.DayTaskLanded, ledger.Observed, "FT-1", &ledger.DayTaskLandedPayload{
		Day: "2026-12-28", Task: "FT-1", Pr: 11, State: day.Merged,
	}); err != nil {
		t.Fatal(err)
	}

	_, _, err = move(src, &f10v1.MoveTaskRequest{Task: "FT-1"})
	refused("moving a finished task", err, "finished")

	tuesday := at(src, monday.AddDate(0, 0, 1))

	_, err = edit(tuesday, &f10v1.DayEdited{Day: "2026-12-28", Task: "FT-1", Change: &f10v1.DayEdited_Note{Note: "x"}})
	refused("a change to a past Day", err, "past")

	_, _, err = move(tuesday, &f10v1.MoveTaskRequest{Date: "2026-12-28", Task: "FT-1"})
	refused("a move from a past Day", err, "past")

	if _, err := src.dateOf("28.12"); err == nil {
		t.Error("a date that is none was read")
	}
}

// A task proposed before it had a request takes the one the board found.
func TestDayTaskTakesItsRequestFromTheBoard(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 0))
	s := &dayService{}

	labelled := proposal("FT-1")
	labelled.Tasks[0].Label = " first thing "

	if _, err := propose(src, labelled); err != nil {
		t.Fatal(err)
	}

	if got := mustDay(t, s, src, "2026-12-28").GetTasks()[0].GetLabel(); got != "first thing" {
		t.Errorf("label = %q, want it trimmed and read back", got)
	}

	if d := mustDay(t, s, src, "2026-12-28"); d.GetTasks()[0].GetPr() != nil {
		t.Errorf("a task with no request got %v", d.GetTasks()[0].GetPr())
	}

	src.saved = func() (lookaround.Board, bool) {
		return lookaround.Board{Rows: []lookaround.Row{dayRow("FT-1", "First", 31)}}, true
	}
	host.states[31] = forge.PullState{Status: forge.Merged, MergedAt: monday}

	s.check(t.Context(), src)

	d := mustDay(t, s, src, "2026-12-28")
	if one := d.GetTasks()[0]; one.GetPr().GetNumber() != 31 ||
		one.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED {
		t.Errorf("FT-1 = %v", one)
	}
}

// A task whose request had merged before it was put in the Day, proposed or
// added by an edit, is finished by the first check.
func TestDayFinishesATaskMergedBeforeItWasAdded(t *testing.T) {
	merged := func(id string, pr int) lookaround.Row {
		r := dayRow(id, id, pr)
		r.Stage, r.Where.PR.State = "done", forge.Merged

		return r
	}

	src, host := daySrc(t, monday, merged("FT-1", 31), merged("FT-2", 32))
	host.states[31] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(-time.Hour)}
	host.states[32] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(-time.Hour)}
	s := &dayService{}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	added := &f10v1.DayEdited{Task: "FT-2", Change: &f10v1.DayEdited_Added{Added: &f10v1.DayItem{Group: "merge now"}}}
	if _, err := edit(src, added); err != nil {
		t.Fatal(err)
	}

	s.check(t.Context(), src)

	d := mustDay(t, s, src, "2026-12-28")
	if len(d.GetTasks()) != 2 {
		t.Fatalf("the Day = %v", d)
	}

	for _, task := range d.GetTasks() {
		if task.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED || task.GetLandedAt() == nil {
			t.Errorf("%s = %v", task.GetTask().GetId(), task)
		}
	}
}

// A finished task is off the tracker's list, so its board row has a key and
// no task: the Day still finds its request and finishes it.
func TestDayFinishesAMergedTaskTheTrackerNoLongerLists(t *testing.T) {
	merged := func(id string, pr int) lookaround.Row {
		r := dayRow(id, id, pr)
		r.Task, r.Stage, r.Where.PR.State = nil, "done", forge.Merged

		return r
	}

	src, host := daySrc(t, monday, merged("FT-1", 31), merged("FT-2", 32))
	host.states[31] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(-time.Hour)}
	host.states[32] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(-time.Hour)}
	s := &dayService{}

	// the ledger saw both tasks while they were open
	src.refs = func(ids []string) map[string]ledger.TaskRef {
		out := map[string]ledger.TaskRef{}
		for _, id := range ids {
			out[id] = ledger.TaskRef{ID: id, Title: "Seen " + id}
		}

		return out
	}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	added := &f10v1.DayEdited{Task: "FT-2", Change: &f10v1.DayEdited_Added{Added: &f10v1.DayItem{Group: "merge now"}}}
	if _, err := edit(src, added); err != nil {
		t.Fatal(err)
	}

	s.check(t.Context(), src)

	d := mustDay(t, s, src, "2026-12-28")
	if len(d.GetTasks()) != 2 {
		t.Fatalf("the Day = %v", d)
	}

	for _, task := range d.GetTasks() {
		if task.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED || task.GetPr().GetNumber() == 0 ||
			task.GetTask().GetTitle() != "Seen "+task.GetTask().GetId() {
			t.Errorf("%s = %v", task.GetTask().GetId(), task)
		}
	}
}

// A window given as times of day is read on the day the task moves to.
func TestMoveReadsClockTimesOnTheTargetDay(t *testing.T) {
	src, _ := daySrc(t, monday, dayRow("FT-1", "First", 11))
	s := &dayService{}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	if _, _, err := move(
		src,
		&f10v1.MoveTaskRequest{Task: "FT-1", StartClock: "06:00", EndClock: "07:00"},
	); err != nil {
		t.Fatal(err)
	}

	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone data on this machine")
	}

	w := mustDay(t, s, src, "2026-12-28").GetMoved()[0].GetWindow()
	if !w.GetStart().AsTime().Equal(time.Date(2026, 12, 29, 6, 0, 0, 0, loc)) ||
		!w.GetEnd().AsTime().Equal(time.Date(2026, 12, 29, 7, 0, 0, 0, loc)) || w.GetZone() != "Europe/Berlin" {
		t.Errorf("window = %v", w)
	}
}

// A Day read while a check of the same project runs shares no memory with it.
func TestDayReadsWhileACheckRuns(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11))
	s := &dayService{}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	host.states[11] = forge.PullState{Status: forge.Open, Additions: 3}

	done := make(chan struct{})

	go func() {
		defer close(done)

		for i := range 20 {
			s.check(t.Context(), at(src, monday.Add(time.Duration(i)*2*dayCheckEvery)))
		}
	}()

	for range 20 {
		if _, err := s.day(src, "2026-12-28"); err != nil {
			t.Error(err)
		}
	}

	<-done

	// the time shown is when the host answered, never a read still running
	if d := mustDay(t, s, src, "2026-12-28"); d.GetCheckedAt() == nil || d.GetTasks()[0].GetAdditions() != 3 {
		t.Errorf("day = %v", d)
	}
}

// The service is called over the wire as a browser calls it, for a project
// named by its checkout's path. A proposal, a change and a move are read
// back. A read with a check asks the host through the project's own target.
func TestDayServiceOverTheWire(t *testing.T) {
	dir := t.TempDir()
	gitxtest.Init(t, dir, "main").Commit("2026-12-28T10:00:00", "a.txt", "a", "first")

	project := ledger.Where(t.Context(), dir).Project
	ledger.RememberRefs(t.Context(), project,
		ledger.TaskRef{ID: "FT-1", Title: "First"}, ledger.TaskRef{ID: "FT-2", Title: "Second"})

	var asked [][]int

	seam.Swap(t, &dayStates, func(_ context.Context, _ *target.Target, numbers []int) (map[int]forge.PullState, error) {
		asked = append(asked, numbers)

		return map[int]forge.PullState{11: {Status: forge.Merged, MergedAt: time.Now(), Additions: 12}}, nil
	})

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewDayServiceClient(srv.Client(), srv.URL)

	p := proposal("FT-1", "FT-2")
	p.Tasks[0].Pr = 11

	if _, err := c.ProposeDay(
		t.Context(),
		connect.NewRequest(&f10v1.ProposeDayRequest{Project: dir, Proposal: p}),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := c.EditDay(t.Context(), connect.NewRequest(&f10v1.EditDayRequest{
		Project: dir, Edit: &f10v1.DayEdited{Task: "FT-2", Change: &f10v1.DayEdited_Note{Note: "after the backfill"}},
	})); err != nil {
		t.Fatal(err)
	}

	moved, err := c.MoveTask(t.Context(), connect.NewRequest(&f10v1.MoveTaskRequest{
		Project: dir, Task: "FT-2", Reason: "users are on", EndClock: "07:00",
	}))
	if err != nil || moved.Msg.GetTo() == "" || len(moved.Msg.GetDay().GetMoved()) != 1 {
		t.Fatalf("move = %v, %v", moved, err)
	}

	res, err := c.GetDay(t.Context(), connect.NewRequest(&f10v1.GetDayRequest{Project: dir, Check: true}))
	if err != nil {
		t.Fatal(err)
	}

	d := res.Msg.GetDay()
	if dayIDs(d) != "FT-1" || d.GetTasks()[0].GetTask().GetTitle() != "First" ||
		d.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED ||
		d.GetTasks()[0].GetAdditions() != 12 || d.GetCheckedAt() == nil || !d.GetEditable() {
		t.Errorf("day = %v", d)
	}

	// the proposal's sizes, then the check's one read
	if len(asked) != 2 || len(asked[1]) != 1 || asked[1][0] != 11 {
		t.Errorf("host asked %v", asked)
	}

	next, err := c.GetDay(t.Context(), connect.NewRequest(&f10v1.GetDayRequest{Project: dir, Date: moved.Msg.GetTo()}))
	if err != nil {
		t.Fatal(err)
	}

	two := next.Msg.GetDay().GetTasks()
	if len(two) != 1 || two[0].GetCarried().GetReason() != "users are on" || two[0].GetNote() != "after the backfill" ||
		two[0].GetWindow().GetEnd() == nil || two[0].GetWindow().GetZone() == "" {
		t.Errorf("the next working day = %v", two)
	}

	if _, err := c.GetDay(
		t.Context(),
		connect.NewRequest(&f10v1.GetDayRequest{Project: dir, Date: "soon"}),
	); err == nil {
		t.Error("a date that is none was read")
	}
}

// A label is a proposal's alone: a task added by an edit carries none, so
// no label reaches the Day unchecked.
func TestAnAddedTaskCarriesNoLabel(t *testing.T) {
	src, _ := daySrc(t, monday, dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12))
	s := &dayService{}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	added := &f10v1.DayItem{Task: "FT-2", Label: strings.Repeat("a", labelMax+1)}
	if _, err := edit(src, &f10v1.DayEdited{Task: "FT-2", Change: &f10v1.DayEdited_Added{Added: added}}); err != nil {
		t.Fatal(err)
	}

	d := mustDay(t, s, src, "2026-12-28")
	if len(d.GetTasks()) != 2 || d.GetTasks()[1].GetLabel() != "" {
		t.Errorf("tasks = %v, want FT-2 added with no label", d.GetTasks())
	}
}
