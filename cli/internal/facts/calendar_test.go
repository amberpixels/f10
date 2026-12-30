package facts

import (
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/calendar"
)

func TestTheCalendarIsDeclared(t *testing.T) {
	none := buildWith(t, "---\nvisibility: stealth\n---\n", "")
	if f := factFor(
		t,
		none,
		KeyWorkdays,
	); none.Calendar.Mode != "" || f.Value != "off" ||
		f.Origin.Kind != OriginDefault {
		t.Errorf("nothing declared: %+v, %+v", none.Calendar, f)
	}

	own := buildWith(t, "---\nworkdays: [mon, Tue]\nday_starts: 06:30\n---\n", "")
	if c := own.Calendar; own.Errors() != "" || c.Mode != CalendarDays || c.Days.String() != "mon, tue" ||
		c.Starts != 6*time.Hour+30*time.Minute {
		t.Errorf("its own days: %+v, %s", c, own.Errors())
	}

	// a worktree changes one key and keeps main's other
	off := buildWith(t, "---\nworkdays: on\nday_starts: \"04:00\"\n---\n", "---\nworkdays: off\n---\n")
	if c := off.Calendar; c.Mode != CalendarOff || c.Starts != 4*time.Hour {
		t.Errorf("a worktree turns it off: %+v", c)
	}

	on := buildWith(t, "---\nworkdays: on\n---\n", "")
	if on.Calendar.Mode != CalendarOn || on.Calendar.Starts != calendar.DefaultDayStart {
		t.Errorf("on: %+v", on.Calendar)
	}

	if f := factFor(t, on, KeyDayStarts); f.Value != "05:00" || f.Origin.Kind != OriginDefault {
		t.Errorf("the default start is not shown: %+v", f)
	}

	for front, want := range map[string]string{
		"workdays: [monday]":  "workdays",
		"workdays: []":        "names no day",
		"workdays: [on, mon]": "workdays",
		"day_starts: 13:00":   "day_starts",
		"day_starts: early":   "day_starts",
	} {
		if bad := buildWith(t, "---\n"+front+"\n---\n", ""); !strings.Contains(bad.Errors(), want) {
			t.Errorf("%s: %q, want it to name %q", front, bad.Errors(), want)
		}
	}
}
