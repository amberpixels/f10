package calendar

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// dayNames is each weekday as a config file spells it, by time.Weekday.
var dayNames = [7]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// ParseWorkdays reads weekday names, such as mon and Tue.
func ParseWorkdays(names []string) (Workdays, error) {
	var w Workdays

	for _, name := range names {
		known := false

		for d := range w {
			if strings.EqualFold(strings.TrimSpace(name), dayNames[d]) {
				w[d], known = true, true
			}
		}

		if !known {
			return Workdays{}, fmt.Errorf("%q is not a day (mon, tue, wed, thu, fri, sat, sun)", name)
		}
	}

	if w == (Workdays{}) {
		return Workdays{}, errors.New("names no day")
	}

	return w, nil
}

// String is the days from Monday on, such as "mon, tue".
func (w Workdays) String() string {
	var out []string

	for i := range 7 {
		if d := (i + 1) % 7; w[d] {
			out = append(out, dayNames[d])
		}
	}

	return strings.Join(out, ", ")
}

// DefaultDayStart is after most late work and before most early starts.
const DefaultDayStart = 5 * time.Hour

// ParseDayStart reads the time of day a working day starts at.
func ParseDayStart(value string) (time.Duration, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("%q is not a time like 05:00", value)
	}

	at := time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
	if at > 12*time.Hour {
		return 0, fmt.Errorf("%q is after 12:00: a day starts between 00:00 and 12:00", value)
	}

	return at, nil
}

// A Week is a project's working days, and the time of day each day starts
// at: work before it belongs to the day before.
type Week struct {
	Days   Workdays
	Starts time.Duration
}

// A Workday is the day work at some time belongs to, a day off included.
type Workday struct {
	Date string
	// Start is on Date and End is the start of the day after, so a clock
	// change makes the day shorter or longer
	Start, End time.Time
	// Working is false on a day off
	Working bool

	week Week
}

// At is the day that now belongs to, in now's zone.
func (w Week) At(now time.Time) Workday {
	day := midnight(now)
	if now.Before(w.startOf(day)) {
		day = midnight(day.AddDate(0, 0, -1))
	}

	return w.of(day)
}

// startOf is when the day whose midnight is given starts.
func (w Week) startOf(day time.Time) time.Time {
	y, m, d := day.Date()

	return time.Date(y, m, d, int(w.Starts/time.Hour), int(w.Starts%time.Hour/time.Minute), 0, 0, day.Location())
}

func (w Week) of(day time.Time) Workday {
	return Workday{
		Date: day.Format(time.DateOnly), Start: w.startOf(day), End: w.startOf(day.AddDate(0, 0, 1)),
		Working: w.Days[day.Weekday()], week: w,
	}
}

// DateOf is the date of the day that t belongs to, in the zone of d.
func (d Workday) DateOf(t time.Time) string { return d.week.At(t.In(d.Start.Location())).Date }

// Next is the date of the first working day after d.
func (d Workday) Next() string {
	return NextWorkday(d.Start, d.week.Days).Format(time.DateOnly)
}

// StartOf is when the day of date starts, and Midnight the first instant of
// date. Both are zero for text that is no date.
func (d Workday) StartOf(date string) time.Time {
	day := d.Midnight(date)
	if day.IsZero() {
		return day
	}

	return d.week.startOf(day)
}

func (d Workday) Midnight(date string) time.Time {
	day, err := time.ParseInLocation(time.DateOnly, date, d.Start.Location())
	if err != nil {
		return time.Time{}
	}

	return day
}
