package api

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// dayAt is a time in Berlin, whose zone the test sources are in.
func dayAt(t *testing.T, d, h int) time.Time {
	t.Helper()

	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone data on this machine")
	}

	return time.Date(2026, 12, d, h, 0, 0, 0, loc)
}

func withWeek(src daySources, days ...string) daySources {
	w, err := calendar.ParseWorkdays(days)
	if err != nil {
		panic(err)
	}

	src.week = func(bool) (*calendar.Week, error) {
		return &calendar.Week{Days: w, Starts: calendar.DefaultDayStart}, nil
	}

	return src
}

func changed(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func taskNamed(t *testing.T, n *f10v1.Now, id string) *f10v1.DayTask {
	t.Helper()

	for _, task := range n.GetTasks() {
		if task.GetTask().GetId() == id {
			return task
		}
	}

	t.Fatalf("%s is not on the table: %s", id, nowIDs(n))

	return nil
}

// Two projects on one machine have different weeks, one of them none.
func TestNowIsReadOnTheProjectsOwnDays(t *testing.T) {
	s := &dayService{}
	rows := []lookaround.Row{dayRow("FT-1", "One", 11), dayRow("FT-2", "Two", 12)}
	base, _ := daySrc(t, dayAt(t, 24, 12), rows...)

	named := func(name string) daySources {
		src := base
		src.place.Project += "/" + name
		place := src.place
		src.events = eventsOf(t, place)

		return src
	}

	job, home := withWeek(named("job"), "mon", "tue", "wed", "thu"), named("home")

	for _, src := range []daySources{job, home} {
		changed(t, propose(src, proposal("FT-1", "FT-2")))
		changed(t, putOff(src, "FT-1", "users are on"))
	}

	n := mustNow(t, s, job)
	if c := n.GetCalendar(); c.GetDate() != "2026-12-24" || !c.GetWorking() || c.GetZone() != "Europe/Berlin" ||
		!c.GetChangesAt().AsTime().Equal(dayAt(t, 25, 5)) {
		t.Errorf("the job's day = %v", c)
	}

	if h := n.GetHeld()[0]; h.GetBackOn() != "2026-12-28" || h.GetDayNamed() {
		t.Errorf("the job skips its own Friday off: %v", h)
	}

	if c := n.GetCandidates()[0]; c.GetBackOn() != "2026-12-28" {
		t.Errorf("a candidate does not say when it is back: %v", c)
	}

	// Friday is off for the job
	if n := mustNow(t, s, at(job, dayAt(t, 25, 12))); n.GetCalendar().GetWorking() || nowIDs(n) != "FT-2" {
		t.Errorf("a day off: %v", n)
	}

	n = mustNow(t, s, at(job, dayAt(t, 28, 9)))
	if len(n.GetHeld()) != 0 || taskNamed(t, n, "FT-2").GetLeftOverSince() != "2026-12-24" {
		t.Errorf("Monday: %v", n)
	}

	if c := taskNamed(t, n, "FT-1").GetCarried(); c.GetFrom() != "2026-12-24" || c.GetReason() != "users are on" {
		t.Errorf("what is back = %v", c)
	}

	// the project with no calendar knows no day
	n = mustNow(t, s, at(home, dayAt(t, 28, 9)))
	if n.GetCalendar() != nil || nowIDs(n) != "FT-2" || n.GetHeld()[0].GetBackOn() != "" ||
		n.GetTasks()[0].GetLeftOverSince() != "" {
		t.Errorf("no calendar: %v", n)
	}
}

func TestPutOffOnAWorkingDay(t *testing.T) {
	s := &dayService{}
	base, _ := daySrc(t, dayAt(t, 28, 12), dayRow("FT-1", "One", 11), dayRow("FT-2", "Two", 12))
	src := withWeek(base, "mon", "tue", "wed", "thu", "fri")

	changed(t, propose(src, proposal("FT-1", "FT-2")))

	night := at(src, dayAt(t, 29, 2)) // still Monday's work

	for name, m := range map[string]*f10v1.PutOffRequest{
		"is not after 2026-12-28": {Task: "FT-1", To: "2026-12-28"},
		"is not a date":           {Task: "FT-1", To: "tomorrow"},
		"is not a time":           {Task: "FT-1", EndClock: "7"},
		"is not a zone":           {Task: "FT-1", EndClock: "07:00", Zone: "Mars/Base"},
		"back at once":            {Task: "FT-1", EndClock: "03:00"},
	} {
		if _, _, err := takeOff(night, m); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%v: %v, want it to say %q", m, err, name)
		}
	}

	backOn, named, err := takeOff(night, &f10v1.PutOffRequest{Task: "FT-1", StartClock: "10:00"})
	if err != nil || backOn != "2026-12-29" || named {
		t.Fatalf("put off at night = %s, %v, %v", backOn, named, err)
	}

	if n := mustNow(t, s, at(src, dayAt(t, 29, 4))); nowIDs(n) != "FT-2" {
		t.Errorf("it came back before its day: %s", nowIDs(n))
	}

	morning := at(src, dayAt(t, 29, 6))
	n := mustNow(t, s, morning)

	if task := taskNamed(t, n, "FT-1"); task.GetWindow().GetStart() == nil || task.GetGroup() != "waiting" {
		t.Errorf("it waits for its time: %v", task)
	}

	if !n.GetCalendar().GetChangesAt().AsTime().Equal(dayAt(t, 29, 10)) {
		t.Errorf("the list changes when the window opens: %v", n.GetCalendar())
	}

	// it is the person's, so a proposal can place it and take nothing away
	changed(t, propose(morning, proposal("FT-1")))

	if _, _, err := takeOff(morning, &f10v1.PutOffRequest{Task: "FT-1", To: "2027-01-04"}); err != nil {
		t.Fatal(err)
	}

	if h := mustNow(t, s, morning).GetHeld()[0]; h.GetBackOn() != "2027-01-04" || !h.GetDayNamed() ||
		h.GetWindow() != nil {
		t.Errorf("put off again = %v", h)
	}
}

func TestMustAndWindowNeedWorkingDays(t *testing.T) {
	s := &dayService{}
	none, _ := daySrc(t, dayAt(t, 28, 12), dayRow("FT-1", "One", 11), dayRow("FT-2", "Two", 12))

	changed(t, propose(none, proposal("FT-1", "FT-2")))

	must := &f10v1.NowEdited{Task: "FT-2", Change: &f10v1.NowEdited_Must{Must: true}}
	window := &f10v1.NowEdited{Task: "FT-2", Change: &f10v1.NowEdited_Window{Window: &f10v1.DayWindow{
		End: berlinStamp(t, 28, 18),
	}}}

	_, _, dated := takeOff(none, &f10v1.PutOffRequest{Task: "FT-1", To: "2026-12-30"})
	_, _, timed := takeOff(none, &f10v1.PutOffRequest{Task: "FT-1", EndClock: "07:00"})

	for name, err := range map[string]error{
		"must": edit(none, must), "window": edit(none, window), "a date": dated, "a time": timed,
	} {
		if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "`workdays`") {
			t.Errorf("%s with no calendar: %v", name, err)
		}
	}

	src := withWeek(none, "mon", "tue")
	changed(t, edit(src, must))

	if n := mustNow(t, s, src); nowIDs(n) != "FT-2 FT-1" || !n.GetTasks()[0].GetMust() {
		t.Errorf("what must be done leads: %v", n.GetTasks())
	}

	changed(t, edit(src, window))

	if task := taskNamed(t, mustNow(t, s, at(src, dayAt(t, 29, 9))), "FT-2"); !task.GetWindowMissed() ||
		task.GetMustSince() != "2026-12-28" {
		t.Errorf("the day after = %v", task)
	}

	changed(t, putOff(src, "FT-1", ""))

	for _, h := range mustNow(t, s, none).GetHeld() {
		if h.GetBackOn() != "" {
			t.Errorf("with the calendar off a task says when it is back: %v", h)
		}
	}

	if c := mustNow(t, s, none).GetCandidates()[0]; !c.GetPutOff() || c.GetBackOn() != "" {
		t.Errorf("with the calendar off a candidate says when it is back: %v", c)
	}

	// turned off again, the rows stay and nothing shows a day
	if task := taskNamed(t, mustNow(t, s, none), "FT-2"); task.GetMust() || task.GetWindow() != nil ||
		len(task.GetYours()) != 0 {
		t.Errorf("with the calendar off = %v", task)
	}
}

// A merge past midnight counts for the day it was worked on, whatever range
// or zone is asked for.
func TestFinishedIsCountedByTheWorkingDay(t *testing.T) {
	s := &dayService{}
	base, _ := daySrc(t, dayAt(t, 28, 12), dayRow("FT-1", "One", 11), dayRow("FT-2", "Two", 12))
	src := withWeek(base, "mon", "tue", "wed", "thu", "fri")

	changed(t, propose(src, proposal("FT-1", "FT-2")))
	changed(t, src.write(ledger.NowLanded, ledger.Observed, "FT-1", &f10v1.NowLanded{
		Task: "FT-1", Pr: 11, State: "merged", At: berlinStamp(t, 29, 1),
	}))

	night := at(src, dayAt(t, 29, 2))

	if n := mustNow(t, s, night); n.GetFinishedCount() != 1 {
		t.Errorf("finished on the day = %d", n.GetFinishedCount())
	}

	if n := mustNow(t, s, at(src, dayAt(t, 29, 9))); n.GetFinishedCount() != 0 {
		t.Errorf("finished on the day after = %d", n.GetFinishedCount())
	}

	for _, c := range []struct {
		src            daySources
		from, to, zone string
		want           int
	}{
		{night, "", "", "", 1},
		{night, "2026-12-28", "", "Pacific/Kiritimati", 1},
		{night, "2026-12-29", "2026-12-30", "", 0},
		{at(src, dayAt(t, 29, 9)), "", "", "", 0},
	} {
		got, err := finished(c.src, c.from, c.to, c.zone)
		if err != nil || len(got.GetTasks()) != c.want {
			t.Errorf("%s to %s: %v, %v", c.from, c.to, got, err)

			continue
		}

		if c.want == 1 && (got.GetTasks()[0].GetDate() != "2026-12-28" || got.GetZone() != "Europe/Berlin") {
			t.Errorf("it counts for %v", got)
		}
	}
}

func eventsOf(t *testing.T, place ledger.Place) func() ([]ledger.Event, error) {
	return func() ([]ledger.Event, error) {
		return ledger.ReadEvents(t.Context(), ledger.Path(t.Context()),
			ledger.Filter{Project: place.Project, Kinds: day.NowKinds})
	}
}

func berlinStamp(t *testing.T, d, h int) *timestamppb.Timestamp {
	return timestamppb.New(dayAt(t, d, h))
}

// A task whose first part merged while it was put off is put off still, and
// back on its date.
func TestALaterPartPutOffIsBackOnItsDate(t *testing.T) {
	s := &dayService{}
	base, _ := daySrc(t, dayAt(t, 28, 12), dayRow("FT-1", "One", 11))
	src := withWeek(base, "mon", "tue", "wed", "thu", "fri")

	changed(t, propose(src, proposal("FT-1")))
	changed(t, putOff(src, "FT-1", ""))
	changed(t, src.write(ledger.NowLanded, ledger.Observed, "FT-1", &f10v1.NowLanded{
		Task: "FT-1", Pr: 11, State: "merged", At: berlinStamp(t, 28, 13),
	}))

	row := dayRow("FT-1", "One", 0)
	row.Progress = &lookaround.Progress{Step: lookaround.StepPlanned, Part: 2}
	src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{row}}, true }

	if n := mustNow(t, s, at(src, dayAt(t, 28, 14))); nowIDs(n) != "" || heldIDs(n) != "FT-1" {
		t.Errorf("before its date: %s, held %s", nowIDs(n), heldIDs(n))
	}

	n := mustNow(t, s, at(src, dayAt(t, 29, 9)))
	if task := taskNamed(
		t,
		n,
		"FT-1",
	); task.GetPr() != nil ||
		task.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Errorf("on its date = %v", task)
	}
}
