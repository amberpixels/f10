package day

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// startedNow is task's start, typed hour hours after noon on Monday.
func startedNow(hour int, task string, riders ...string) ledger.Event {
	p := &ledger.NowStartedPayload{
		Task: task, StartedAt: timestamppb.New(monNoon.Add(time.Duration(hour) * time.Hour)), Batch: 1,
	}
	if len(riders) > 0 {
		p.Members = append([]string{task}, riders...)
	}

	return ledger.MustEvent(ledger.NowStarted, p)
}

// A start puts a task in Now, and a run that began before the task left the
// table never brings it back. Each row is an hour after the one before it,
// the first at hour 0.
func TestNowTakesAStartedTask(t *testing.T) {
	a := pr("A-1", 11)

	for _, c := range []struct {
		name   string
		events []ledger.Event
		want   string
	}{
		{"from empty", []ledger.Event{startedNow(0, "A-1")}, "A-1"},
		{"two at once", []ledger.Event{startedNow(0, "A-1"), startedNow(0, "A-2")}, "A-1 A-2"},
		{"put off, the same run", []ledger.Event{startedNow(0, "A-1"), putOff("A-1", ""), startedNow(0, "A-1")}, "; off A-1"},
		{"put off, started again", []ledger.Event{startedNow(0, "A-1"), putOff("A-1", ""), startedNow(2, "A-1")}, "A-1"},
		{"sent back, the same run", []ledger.Event{startedNow(0, "A-1"), removedNow("A-1", ""), startedNow(0, "A-1")}, "; back A-1"},
		{"sent back, started again", []ledger.Event{startedNow(0, "A-1"), removedNow("A-1", ""), startedNow(2, "A-1")}, "A-1"},
		{
			"finished, the same run",
			[]ledger.Event{startedNow(0, "A-1"), finish("A-1", ""), startedNow(0, "A-1")},
			"; settled A-1; landed A-1#0",
		},
		{
			"finished, started again",
			[]ledger.Event{startedNow(0, "A-1"), finish("A-1", ""), startedNow(2, "A-1")},
			"A-1; landed A-1#0",
		},
		{"finished before it was ever there", []ledger.Event{finish("A-1", ""), startedNow(-1, "A-1")}, ""},
		{"closed on the tracker, the same run", []ledger.Event{startedNow(0, "A-1"), tracked("A-1", "closed"), startedNow(0, "A-1")}, "; settled A-1"},
		{"closed on the tracker, started again", []ledger.Event{startedNow(0, "A-1"), tracked("A-1", "closed"), startedNow(2, "A-1")}, "A-1"},
		{
			"its next part ends it again",
			[]ledger.Event{proposedNow(a), landedNow("A-1", 11, Merged), startedNow(2, "A-1"), landedNow("A-1", 12, Merged)},
			"; settled A-1; landed A-1#11 A-1#12",
		},
		{"a proposal drops nothing", []ledger.Event{startedNow(0, "A-1"), proposedNow(pr("A-2", 12))}, "A-2 A-1"},
		{
			"a bundle's member put off, the same run",
			[]ledger.Event{proposedNow(pr("A-2", 12)), putOff("A-2", ""), startedNow(0, "A-1", "A-2")},
			"; off A-2",
		},
		{
			"a bundle's member put off, started again",
			[]ledger.Event{proposedNow(pr("A-2", 12)), putOff("A-2", ""), startedNow(2, "A-1", "A-2")},
			"A-2",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := shown(FoldNow(timed(c.events...))); got != c.want {
				t.Errorf("Now = %q, want %q", got, c.want)
			}
		})
	}
}

// A start is the person's word, as an addition is, and one that changes
// nothing keeps when the task joined.
func TestAStartedTaskIsThePersons(t *testing.T) {
	n := FoldNow(timed(startedNow(0, "A-1"), notedNow("A-1", "mine"), startedNow(2, "A-1")))

	one := n.Tasks[0]
	if !slices.Contains(one.Yours, YoursAdded) || one.Note != "mine" || !one.JoinedAt.Equal(monNoon) {
		t.Errorf("task = %+v, want it added, noted and joined at noon", one)
	}

	// the row of a second part names no request: the merged one is the first's
	n = FoldNow(timed(proposedNow(pr("A-1", 11)), landedNow("A-1", 11, Merged), startedNow(2, "A-1")))
	if got := n.Tasks[0].PR; got != 0 {
		t.Errorf("its request = %d, want none", got)
	}
}

// What was set on the member a bundle stands by is not hidden by its start.
func TestAStartedBundleKeepsTheMemberThatStandsForIt(t *testing.T) {
	n := FoldNow(timed(
		proposedNow(pr("A-2", 12)), notedNow("A-2", "mine"),
		editedNow("A-2", func(e *f10v1.NowEdited) { e.Change = &f10v1.NowEdited_Must{Must: true} }),
		startedNow(3, "A-1", "A-2"),
	))

	if len(n.Tasks) != 1 || n.Tasks[0].ID != "A-2" || n.Tasks[0].Note != "mine" || !n.Tasks[0].Must {
		t.Errorf("tasks = %+v, want the member's entry alone, as it was set", n.Tasks)
	}
}

// A project with saved Days and nothing of Now's yet starts from them.
func TestAStartTakesUpTheLastDay(t *testing.T) {
	first := ledger.MustEvent(ledger.DayProposed, &ledger.DayProposedPayload{
		Day: "2026-12-28", Zone: "UTC", Tasks: []*f10v1.DayItem{pr("A-2", 12)},
	})

	if got := shown(FoldNow(timed(first, startedNow(1, "A-1")))); got != "A-2 A-1" {
		t.Errorf("Now = %q, want the Day's task and the started one", got)
	}
}

// With working days a started task is left over and comes back as an added
// one does. One that opens at night was worked on when it was typed.
func TestAStartedTaskIsReadByTheDay(t *testing.T) {
	for name, join := range map[string]ledger.Event{
		"started": ledger.MustEvent(ledger.NowStarted, &ledger.NowStartedPayload{
			Task: "A-1", StartedAt: timestamppb.New(dec(21, 10)),
		}),
		"added": addedNow("A-1"),
	} {
		rows := []ledger.Event{on(dec(21, 10), join)}

		if got := readAt(rows, dec(22, 12), nil); got != "A-1 left:21" {
			t.Errorf("%s: the next day = %q", name, got)
		}

		rows = append(rows, on(dec(21, 12), offUntil("A-1", "2026-12-22", nil)))

		if got := readAt(rows, dec(22, 12), nil); !strings.HasPrefix(got, "A-1 from:21") {
			t.Errorf("%s: put off = %q, want it back on its date", name, got)
		}
	}

	// one that is back on its date keeps why it was put off, started or not
	back := []ledger.Event{
		on(dec(21, 10), addedNow("A-1")), on(dec(21, 12), offUntil("A-1", "2026-12-22", nil)),
		on(dec(22, 11), ledger.MustEvent(ledger.NowStarted, &ledger.NowStartedPayload{
			Task: "A-1", StartedAt: timestamppb.New(dec(22, 11)),
		})),
	}
	if got := readAt(back, dec(22, 12), nil); got != "A-1 from:21" {
		t.Errorf("started on the day it is back = %q, want it still back", got)
	}

	// one started before its date is a new entry
	back[2] = on(dec(21, 14), ledger.MustEvent(ledger.NowStarted, &ledger.NowStartedPayload{
		Task: "A-1", StartedAt: timestamppb.New(dec(21, 14)),
	}))
	if got := readAt(back, dec(21, 15), nil); got != "A-1" {
		t.Errorf("started before its date = %q, want no mark", got)
	}

	night := ledger.MustEvent(ledger.NowStarted, &ledger.NowStartedPayload{
		Task: "A-1", StartedAt: timestamppb.New(dec(21, 18)),
	})
	if n := FoldNow([]ledger.Event{on(dec(22, 3), night)}); len(n.Worked) != 1 || !n.Worked[0].Equal(dec(21, 18)) {
		t.Errorf("worked = %v, want when the start was typed", n.Worked)
	}
}
