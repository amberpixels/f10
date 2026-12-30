package scope_test

import (
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func TestCalendarOf(t *testing.T) {
	home := testkit.IsolateEnv(t)
	testkit.WriteUserFile(t, home, scope.StandupConfigFile, "---\nworkdays: [sun, mon]\n---\n")

	own, err := calendar.ParseWorkdays([]string{"tue"})
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name     string
		declared facts.Calendar
		savedDay bool
		want     string
	}{
		{"nothing said", facts.Calendar{}, false, ""},
		{"a project that saved a Day", facts.Calendar{}, true, "mon, sun"},
		{"off, whatever was saved", facts.Calendar{Mode: facts.CalendarOff}, true, ""},
		{"on", facts.Calendar{Mode: facts.CalendarOn}, false, "mon, sun"},
		{"its own days", facts.Calendar{Mode: facts.CalendarDays, Days: own, Starts: time.Hour}, false, "tue"},
	} {
		week, err := scope.CalendarOf(c.declared, c.savedDay)
		if err != nil {
			t.Fatal(err)
		}

		got := ""
		if week != nil {
			got = week.Days.String()
		}

		if got != c.want || week != nil && week.Starts != c.declared.Starts {
			t.Errorf("%s: %v, want %q", c.name, week, c.want)
		}
	}

	// a broken file stops only a project on the machine's days
	testkit.WriteUserFile(t, home, scope.StandupConfigFile, "---\nworkdays: [monday]\n---\n")

	if _, err := scope.CalendarOf(facts.Calendar{Mode: facts.CalendarDays, Days: own}, true); err != nil {
		t.Errorf("its own days read the machine's: %v", err)
	}

	if _, err := scope.CalendarOf(facts.Calendar{Mode: facts.CalendarOn}, false); err == nil ||
		!strings.Contains(err.Error(), scope.StandupConfigFile) {
		t.Errorf("a broken file is not named: %v", err)
	}
}
