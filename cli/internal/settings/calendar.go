package settings

import (
	"context"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/target"
)

// Calendar is the working days in force, whichever way they were settled.
type Calendar struct {
	Workdays  []string `json:"workdays"`
	DayStarts string   `json:"dayStarts"`
}

// withCalendar settles what the frontmatter alone cannot: the machine's own
// days, and a project that is on them because it saved a Day.
func (v *View) withCalendar(ctx context.Context, t *target.Target) {
	c := t.Effective.Calendar
	fact := func(key string) *Setting {
		at := slices.IndexFunc(v.Facts, func(s Setting) bool { return s.Key == key })
		if at < 0 {
			at = len(v.Facts)
			v.Facts = append(
				v.Facts,
				setting("", facts.Fact{Key: key, Origin: facts.OriginOf(facts.OriginDefault)}, v.Layers),
			)
		}

		return &v.Facts[at]
	}

	week, err := scope.CalendarOf(c, c.Mode == "" && savedDay(ctx, t))
	if err != nil {
		v.Problems = append(
			slices.Clone(v.Problems),
			facts.Problem{Message: err.Error(), File: scope.StandupConfigFile},
		)

		return
	}

	if week == nil {
		return
	}

	v.Calendar = &Calendar{Workdays: strings.Split(week.Days.String(), ", "), DayStarts: c.StartsText()}

	if c.Mode == facts.CalendarDays {
		return
	}

	f := fact(facts.KeyWorkdays)
	f.Value = "on, this machine's days: " + week.Days.String()

	if c.Mode == "" {
		f.Origin = facts.OriginOf(facts.OriginSavedDay)
		f.Value += ". A Day was saved here, so the project keeps working days until `workdays` is declared"
	}

	if starts := fact(facts.KeyDayStarts); starts.Value == "" {
		starts.Value = c.StartsText()
	}
}

// savedDay reports a Day saved in the project before Now replaced it.
func savedDay(ctx context.Context, t *target.Target) bool {
	path := ledger.Path(ctx)
	main := t.Layout.MainRoot

	if main == "" {
		main = t.Layout.CheckoutRoot
	}

	events, err := ledger.ReadEvents(ctx, path, ledger.Filter{
		Project: ledger.Where(ctx, main).Project, Kinds: day.NowKinds,
	})

	return err == nil && day.FoldNow(events).LastDay != ""
}
