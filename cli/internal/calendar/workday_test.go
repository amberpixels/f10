package calendar

import (
	"testing"
	"time"
)

func TestWeekAt(t *testing.T) {
	t.Parallel()

	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}

	at := func(m time.Month, d, h, minute int) time.Time { return time.Date(2026, m, d, h, minute, 0, 0, berlin) }

	for _, c := range []struct {
		name    string
		starts  time.Duration
		now     time.Time
		date    string
		working bool
		next    string
		hours   float64
	}{
		{"a Tuesday noon", DefaultDayStart, at(12, 29, 12, 0), "2026-12-29", true, "2026-12-30", 24},
		{"a minute before the start", DefaultDayStart, at(12, 29, 4, 59), "2026-12-28", true, "2026-12-29", 24},
		{"the start itself", DefaultDayStart, at(12, 29, 5, 0), "2026-12-29", true, "2026-12-30", 24},
		{"Friday's work on a Saturday", DefaultDayStart, at(12, 26, 2, 0), "2026-12-25", true, "2026-12-28", 24},
		{"a Saturday", DefaultDayStart, at(12, 26, 12, 0), "2026-12-26", false, "2026-12-28", 24},
		{"days that start at midnight", 0, at(12, 29, 0, 0), "2026-12-29", true, "2026-12-30", 24},
		// the clock moves at 02:00 on the 29th and at 03:00 on the 25th
		{"the day an hour is lost", DefaultDayStart, at(3, 28, 12, 0), "2026-03-28", false, "2026-03-30", 23},
		{"the day an hour is won", DefaultDayStart, at(10, 24, 12, 0), "2026-10-24", false, "2026-10-26", 25},
	} {
		d := Week{Days: DefaultWorkdays(), Starts: c.starts}.At(c.now)

		if d.Date != c.date || d.Working != c.working || d.Next() != c.next || d.End.Sub(d.Start).Hours() != c.hours {
			t.Errorf("%s: %s working %v next %s over %v", c.name, d.Date, d.Working, d.Next(), d.End.Sub(d.Start))
		}

		if got := d.DateOf(c.now.UTC()); got != c.date {
			t.Errorf("%s: the same instant in UTC is of %s", c.name, got)
		}
	}
}

func TestParseWorkdaysAndDayStart(t *testing.T) {
	t.Parallel()

	if w, err := ParseWorkdays([]string{"Sun", " mon "}); err != nil || w.String() != "mon, sun" {
		t.Errorf("days = %v, %v", w, err)
	}

	for _, bad := range [][]string{{"monday"}, {}} {
		if _, err := ParseWorkdays(bad); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}

	if at, err := ParseDayStart("06:30"); err != nil || at != 6*time.Hour+30*time.Minute {
		t.Errorf("start = %v, %v", at, err)
	}

	for _, bad := range []string{"", "5", "12:01", "24:00"} {
		if _, err := ParseDayStart(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}
