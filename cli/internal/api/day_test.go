package api

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// savedDay writes a Day as an earlier version saved it.
func savedDay(t *testing.T, src daySources, date string, tasks ...*f10v1.DayItem) {
	t.Helper()

	if err := src.write(ledger.DayProposed, ledger.Claimed, "", &f10v1.DayProposed{
		Day: date, Zone: "Europe/Berlin", Tasks: tasks,
		Groups: []*f10v1.DayGroup{{Name: "merge now", Reason: "green"}},
	}); err != nil {
		t.Fatal(err)
	}
}

// A saved Day reads as its rows left it, whatever the board says now: in
// its own order, with its groups, no bundle folded and a teammate's task in.
func TestASavedDayReadsAsItStood(t *testing.T) {
	rows := bundleRows("")
	rows[3].Who.Person, rows[3].Theirs = "ben", true
	rows[3].Progress = &lookaround.Progress{Step: lookaround.StepReady}

	src, _ := daySrc(t, monday, rows...)
	src.own = func() (map[string]bool, bool) { return map[string]bool{}, true }

	savedDay(t, src, "2026-12-28",
		&f10v1.DayItem{Task: "FT-3", Group: "waiting", Must: true},
		&f10v1.DayItem{Task: "FT-2", Group: "merge now"},
		&f10v1.DayItem{Task: "FT-9"},
		&f10v1.DayItem{Task: "FT-50", Pr: 5})

	if err := src.write(ledger.DayTaskMoved, ledger.Observed, "FT-2", &f10v1.DayTaskMoved{
		Day: "2026-12-28", Task: "FT-2", To: "2026-12-29", Reason: "users are on",
	}); err != nil {
		t.Fatal(err)
	}

	if err := src.write(ledger.DayTaskLanded, ledger.Observed, "FT-50", &f10v1.DayTaskLanded{
		Day: "2026-12-28", Task: "FT-50", Pr: 5, State: day.Merged, At: timestamppb.New(monday),
	}); err != nil {
		t.Fatal(err)
	}

	s := &dayService{}

	// what Now does with its tasks changes nothing in it
	if err := edit(
		src,
		&f10v1.NowEdited{Task: "FT-9", Change: &f10v1.NowEdited_Removed{Removed: "not mine"}},
	); err != nil {
		t.Fatal(err)
	}

	for _, now := range []time.Time{monday, monday.AddDate(0, 0, 1), monday.AddDate(0, 2, 0)} {
		d, err := s.day(at(src, now), "2026-12-28")
		if err != nil {
			t.Fatal(err)
		}

		var ids []string
		for _, task := range d.GetTasks() {
			ids = append(ids, task.GetTask().GetId())
		}

		if strings.Join(ids, " ") != "FT-3 FT-9 FT-50" || d.GetTasks()[0].GetGroup() != "waiting" || d.GetEditable() ||
			!d.GetSaved() || len(d.GetCandidates())+len(d.GetTeammates()) != 0 {
			t.Errorf("read at %s: %s, %v", now, ids, d)
		}

		if d.GetTasks()[2].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED ||
			len(d.GetMoved()) != 1 || d.GetMoved()[0].GetTo() != "2026-12-29" {
			t.Errorf("read at %s: finished %v, moved %v", now, d.GetTasks()[2], d.GetMoved())
		}
	}
}

// A client from before Now is told what replaced the Day, on every read of
// today and every write, and leaves no row. A new one reads a saved Day of
// any date, today's too.
func TestAnOlderClientIsToldTheDayIsGone(t *testing.T) {
	dir := t.TempDir()
	gitxtest.Init(t, dir, "main").Commit("2026-12-28T10:00:00", "a.txt", "a", "first")

	place := ledger.Where(t.Context(), dir)
	src := daySources{place: place, now: time.Now(), record: func(events ...ledger.Event) {
		ledger.Record(t.Context(), events...)
	}}
	today := src.today()
	tomorrow := src.now.AddDate(0, 0, 1).Format(time.DateOnly)
	yesterday := src.now.AddDate(0, 0, -1).Format(time.DateOnly)

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewDayServiceClient(srv.Client(), srv.URL)
	ctx := t.Context()

	get := func(date string, asSaved bool) (*f10v1.Day, error) {
		res, err := c.GetDay(ctx, connect.NewRequest(&f10v1.GetDayRequest{Project: dir, Date: date, AsSaved: asSaved}))
		if err != nil {
			return nil, err
		}

		return res.Msg.GetDay(), nil
	}

	refusals := func(when string) {
		t.Helper()

		errs := map[string]error{}
		_, errs["a read of today"] = get("", false)
		_, errs["a read of a later date"] = get(tomorrow, false)
		//nolint:staticcheck // an older client still calls it
		_, errs["a proposal"] = c.ProposeDay(ctx, connect.NewRequest(&f10v1.ProposeDayRequest{
			Project: dir, Proposal: &f10v1.DayProposed{Tasks: []*f10v1.DayItem{{Task: "FT-1"}}},
		}))
		//nolint:staticcheck // an older client still calls it
		_, errs["an edit"] = c.EditDay(ctx, connect.NewRequest(&f10v1.EditDayRequest{
			Project: dir, Edit: &f10v1.DayEdited{Task: "FT-1", Change: &f10v1.DayEdited_Note{Note: "x"}},
		}))
		//nolint:staticcheck // an older client still calls it
		_, errs["a move"] = c.MoveTask(ctx, connect.NewRequest(&f10v1.MoveTaskRequest{Project: dir, Task: "FT-1"}))

		for what, err := range errs {
			if connect.CodeOf(err) != connect.CodeFailedPrecondition ||
				!strings.Contains(err.Error(), "replaced by Now") ||
				!strings.Contains(err.Error(), "fix: ") {
				t.Errorf("%s, %s: %v", when, what, err)
			}
		}
	}

	refusals("with nothing saved")

	savedDay(t, src, yesterday, &f10v1.DayItem{Task: "FT-1"})
	savedDay(t, src, today, &f10v1.DayItem{Task: "FT-2"})

	refusals("with today's Day saved")

	if d, err := get(yesterday, false); err != nil || len(d.GetTasks()) != 1 {
		t.Errorf("a past Day = %v, %v", d, err)
	}

	d, err := get(today, true)
	if err != nil || len(d.GetTasks()) != 1 || d.GetTasks()[0].GetTask().GetId() != "FT-2" || d.GetEditable() {
		t.Errorf("today's as saved = %v, %v", d, err)
	}

	events, err := ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{Project: place.Project, Kinds: day.NowKinds})
	if err != nil || len(events) != 2 {
		t.Errorf("%d rows, %v: want the two Days alone", len(events), err)
	}

	if _, err := get("soon", false); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a date that is none: %v", err)
	}
}
