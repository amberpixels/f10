package standup

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

var monFri = calendar.Week{Days: calendar.DefaultWorkdays(), Starts: calendar.DefaultDayStart}

// Work past midnight is the day before's in a project with working days,
// and the date's own in one with none, in the same report.
func TestDaysFollowEachProjectsWeek(t *testing.T) {
	one := func(name string, week *calendar.Week) Report {
		night := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)

		return Report{
			Project: name, Tracker: Tracker{Key: name}, Week: week,
			Tasks: []Task{{ID: "FT-1", Commits: []Commit{{SHA: "a", At: night, Class: ClassWork}}}},
		}
	}

	s := Merge(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), "", []Report{one("job", &monFri), one("home", nil)})
	SetDays(&s, time.UTC)

	if !slices.Equal(s.Days, []string{"2026-12-28", "2026-12-29"}) {
		t.Errorf("the report's days = %v", s.Days)
	}

	for i, want := range []string{"2026-12-28", "2026-12-29"} {
		if got := s.Projects[i].Tasks[0].Days; len(got) != 1 || got[0].Date != want || got[0].Class != ClassWork {
			t.Errorf("%s worked on %v, want %s", s.Projects[i].Name, got, want)
		}
	}
}

func TestPutOffTasksSayWhenTheyAreBack(t *testing.T) {
	loc := time.Local
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, loc) }
	off := func(when time.Time, task, backOn string, w *f10v1.DayWindow) ledger.Event {
		e := ledger.MustEvent(ledger.NowPutOff, &ledger.NowPutOffPayload{Task: task, BackOn: backOn, Window: w})
		e.At = when

		return e
	}
	rows := []ledger.Event{
		off(at(21, 9), "FT-1", "2026-12-22", nil),
		off(at(21, 10), "FT-2", "2027-01-04", nil),
		off(at(28, 17), "FT-3", "2026-12-29", &f10v1.DayWindow{End: timestamppb.New(at(29, 12)), Zone: "UTC"}),
	}
	since, now := at(28, 9), at(29, 9)

	got := putOffTasks(rows, nil, since, &monFri, now)
	if len(got) != 2 || got[0].ID != "FT-3" || !got[0].Back || got[0].Window == nil || got[1].ID != "FT-2" ||
		got[1].Back {
		t.Errorf("with working days = %+v", got)
	}

	got = putOffTasks(rows, nil, since, nil, now)
	if len(got) != 1 || got[0].ID != "FT-3" || got[0].BackOn != "" || got[0].Back {
		t.Errorf("with no calendar = %+v", got)
	}
}
