package facts

import (
	"fmt"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/calendar"
)

// What workdays declares: the project's own days, the machine's, or none.
// Empty is a project that does not say.
const (
	CalendarDays = "days"
	CalendarOn   = "on"
	CalendarOff  = "off"
)

// Calendar is a project's working days as declared.
type Calendar struct {
	Mode   string            `json:"mode,omitempty"`
	Days   calendar.Workdays `json:"days,omitzero"` // set for CalendarDays alone
	Starts time.Duration     `json:"starts,omitempty"`
}

// newCalendar reads workdays and day_starts, each empty when not declared.
func newCalendar(days Labels, starts string) (Calendar, error) {
	c := Calendar{Starts: calendar.DefaultDayStart}

	if starts != "" {
		at, err := calendar.ParseDayStart(starts)
		if err != nil {
			return Calendar{}, err
		}

		c.Starts = at
	}

	if days == nil {
		return c, nil
	}

	if len(days) == 1 && (days[0] == CalendarOn || days[0] == CalendarOff) {
		c.Mode = days[0]

		return c, nil
	}

	w, err := calendar.ParseWorkdays(days)
	if err != nil {
		return Calendar{}, err
	}

	c.Mode, c.Days = CalendarDays, w

	return c, nil
}

// StartsText is day_starts as the frontmatter spells it.
func (c Calendar) StartsText() string {
	return fmt.Sprintf("%02d:%02d", int(c.Starts/time.Hour), int(c.Starts%time.Hour/time.Minute))
}

// The facts' keys, which f10 config fills in where a saved Day decides.
const (
	KeyWorkdays  = "workdays"
	KeyDayStarts = "day_starts"
)

// resolveCalendar records workdays always, and day_starts where it can
// matter. A bad value is a problem already, and leaves the calendar off.
func (e *Effective) resolveCalendar(fm *layered) {
	starts := fm.DayStarts

	c, err := newCalendar(fm.Workdays, starts)
	if err != nil {
		c = Calendar{Mode: CalendarOff, Starts: calendar.DefaultDayStart}
	}

	e.Calendar = c

	value, origin := CalendarOff, OriginOf(OriginDefault)
	if fm.Workdays != nil {
		value, origin = strings.Join(fm.Workdays, ", "), DeclaredFrontmatter(fm.origin[KeyWorkdays])
	}

	e.Facts = append(e.Facts, Fact{Key: KeyWorkdays, Value: value, Origin: origin})

	switch {
	case starts != "":
		e.Facts = append(e.Facts, Fact{
			Key: KeyDayStarts, Value: starts, Origin: DeclaredFrontmatter(fm.origin[KeyDayStarts]),
		})
	case value != CalendarOff:
		e.Facts = append(e.Facts, Fact{Key: KeyDayStarts, Value: c.StartsText(), Origin: OriginOf(OriginDefault)})
	}
}
