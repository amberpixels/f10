package settings_test

import (
	"slices"
	"strings"
	"testing"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The view says a project that saved a Day is on working days, so the
// command and the page agree, and another device may read it.
func TestTheViewHasTheWorkingDaysInForce(t *testing.T) {
	testkit.IsolateEnv(t)

	repo := testkit.MkRepo(t)

	load := func() *settings.View {
		tgt, err := target.At(t.Context(), repo, true, "config")
		if err != nil {
			t.Fatal(err)
		}

		return settings.Of(t.Context(), tgt)
	}

	days := func(v *settings.View) settings.Setting {
		at := slices.IndexFunc(v.Facts, func(s settings.Setting) bool { return s.Key == facts.KeyWorkdays })
		if at < 0 {
			t.Fatal("the view has no workdays")
		}

		return v.Facts[at]
	}

	if v := load(); v.Calendar != nil || days(v).Value != "off" {
		t.Errorf("no Day saved: %+v, %+v", v.Calendar, days(v))
	}

	e := ledger.MustEvent(ledger.DayProposed, &ledger.DayProposedPayload{
		Day: "2026-12-28", Tasks: []*f10v1.DayItem{{Task: "FT-1"}},
	})
	e.Project = ledger.Where(t.Context(), repo).Project
	ledger.Record(t.Context(), e)

	v := load()
	if v.Calendar == nil || v.Calendar.DayStarts != "05:00" || days(v).Origin.Kind != facts.OriginSavedDay {
		t.Errorf("a Day saved: %+v, %+v", v.Calendar, days(v))
	}

	if s := days(v.ForDevice()); s.Withheld || !strings.HasPrefix(s.Value, "on, ") || s.About == "" {
		t.Errorf("another device reads %+v", s)
	}
}
