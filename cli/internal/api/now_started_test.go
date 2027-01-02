package api

import (
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/start"
)

// started records a start of the tasks as a bundle, typed at src's time.
func started(t *testing.T, src daySources, ids ...string) {
	t.Helper()

	p := &f10v1.NowStarted{Task: ids[0], StartedAt: timestamppb.New(src.now)}
	if len(ids) > 1 {
		p.Members = ids
	}

	if err := src.write(ledger.NowStarted, ledger.Observed, ids[0], p); err != nil {
		t.Fatal(err)
	}
}

// A start shows at once, before the board has seen its worktree: a task the
// board does not hold, and a teammate's.
func TestNowShowsAStartedTaskBeforeTheBoardIsRead(t *testing.T) {
	src := mixedNow(t, factRow("FT-2", 12, lookaround.StepReady))
	started(t, src, "FT-77")
	started(t, src, "FT-1")
	started(t, src, "FT-2")

	n := mustNow(t, &dayService{}, src)
	if got := nowIDs(n); !strings.Contains(got, "FT-77") || !strings.Contains(got, "FT-2") || teammates(n) != "" {
		t.Errorf("Now = %s, teammates %q", got, teammates(n))
	}

	// a proposal that leaves them out takes neither off
	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	if n := mustNow(t, &dayService{}, src); len(n.GetTasks()) != 3 {
		t.Errorf("after a proposal = %s", nowIDs(n))
	}

	later := at(src, src.now.Add(time.Hour))
	if err := putOff(later, "FT-1", ""); err != nil {
		t.Fatal(err)
	}

	if err := propose(later, proposal("FT-1")); err == nil || !strings.Contains(err.Error(), "put off FT-1") {
		t.Errorf("a proposal of a started task put off: %v", err)
	}
}

// Now can hold a bundle by several entries, such as a member proposed before
// the lead did. Taking the bundle off takes every one.
func TestTakingABundleOffTakesAllOfIt(t *testing.T) {
	for name, off := range map[string]func(daySources) error{
		"put off": func(src daySources) error { return putOff(src, "FT-1", "") },
		"sent back": func(src daySources) error {
			return edit(src, &f10v1.NowEdited{Task: "FT-1", Change: &f10v1.NowEdited_Removed{}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			src, _ := daySrc(t, monday, bundleRows("")...)
			planned(t, src, "FT-1", "FT-2", "FT-9")
			started(t, src, "FT-1", "FT-2")

			if err := off(at(src, src.now.Add(time.Hour))); err != nil {
				t.Fatal(err)
			}

			// the run that is going on says its start again
			started(t, src, "FT-1", "FT-2")

			n := mustNow(t, &dayService{}, src)
			if nowIDs(n) != "FT-9" || heldIDs(n) != "FT-1" {
				t.Errorf("Now = %s, held %s", nowIDs(n), heldIDs(n))
			}
		})
	}
}

// A bundle put off again is back on the new date, though a member of it was
// still off until an earlier one.
func TestABundlePutOffTwiceIsBackOnTheSecondDate(t *testing.T) {
	src, _ := daySrc(t, dayAt(t, 21, 10), bundleRows("")...)
	src = withWeek(src, "mon", "tue", "wed", "thu", "fri")
	planned(t, src, "FT-1", "FT-2")

	until := func(src daySources, date string) {
		_, _, err := takeOff(src, &f10v1.PutOffRequest{Task: "FT-1", To: date})
		changed(t, err)
	}

	until(at(src, dayAt(t, 21, 11)), "2026-12-22")
	changed(t, edit(at(src, dayAt(t, 21, 12)), &f10v1.NowEdited{
		Task: "FT-1", Change: &f10v1.NowEdited_Added{Added: &f10v1.DayItem{}},
	}))
	until(at(src, dayAt(t, 21, 13)), "2026-12-24")

	s := &dayService{}
	if n := mustNow(t, s, at(src, dayAt(t, 22, 12))); nowIDs(n) != "" || heldIDs(n) != "FT-1" {
		t.Errorf("on the first date: Now = %s, held %s", nowIDs(n), heldIDs(n))
	}

	if n := mustNow(t, s, at(src, dayAt(t, 24, 12))); nowIDs(n) != "FT-1" {
		t.Errorf("on the second date: Now = %s", nowIDs(n))
	}
}

// Two starts at once each append a row, so neither is lost.
func TestTwoStartsAtOnceAreBothInNow(t *testing.T) {
	src, _ := daySrc(t, monday)

	const project = "github.com/acme/two-starts"

	var wg sync.WaitGroup

	for _, id := range []string{"FT-1", "FT-2"} {
		wg.Go(func() {
			e := start.NowStarted(ref.Ref{ID: id}, src.now, src.now, 1)
			e.Project = project
			ledger.Record(t.Context(), e)
		})
	}

	wg.Wait()

	events, err := ledger.ReadEvents(t.Context(), ledger.Path(t.Context()), ledger.Filter{
		Project: project, Kinds: day.NowKinds,
	})
	if err != nil || len(day.FoldNow(events).Tasks) != 2 {
		t.Fatalf("rows = %d, %v; want both tasks in Now", len(events), err)
	}
}
