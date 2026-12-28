package standup

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

func dayRow(h int, kind string, p any) ledger.Event {
	e := ledger.MustEvent(kind, p)
	e.At = at(h)

	return e
}

func putOff(h int, task, from, to, reason string, w *f10v1.DayWindow) ledger.Event {
	return dayRow(h, ledger.DayTaskMoved, &ledger.DayTaskMovedPayload{
		Day: from, Task: task, To: to, Reason: reason, Window: w, Stage: "ready", Next: "only the merge is left",
	})
}

func withDays(in Input, days ...ledger.Event) Input {
	in.Ledger = &Ledger{Days: days, Checkouts: []string{mine}, Until: at(48)}

	return in
}

// A task put off and still open is in the report's data with its reason,
// its window and how ready it was. One that landed since is not, whether a
// check recorded it or the report's own requests show it merged.
func TestMovedTasksAreTheOnesStillOpen(t *testing.T) {
	end := time.Date(2026, 10, 16, 5, 0, 0, 0, time.UTC)
	window := &f10v1.DayWindow{End: timestamppb.New(end), Zone: "Europe/Berlin"}

	in := withDays(
		input(nil, []HostPR{own(12, "FT-1/a", "main", HostOpen), own(13, "FT-3/a", "main", HostMerged)}),
		putOff(2, "FT-1", "2026-10-14", "2026-10-15", "users are on", window),
		// recorded as landed by a check
		putOff(2, "FT-2", "2026-10-14", "2026-10-15", "", nil),
		dayRow(
			30,
			ledger.DayTaskLanded,
			&ledger.DayTaskLandedPayload{Day: "2026-10-15", Task: "FT-2", State: "merged"},
		),
		// merged with no check since: the report's own request says so
		putOff(2, "FT-3", "2026-10-14", "2026-10-15", "", nil),
		// put off twice: the newer move stands
		putOff(3, "FT-4", "2026-10-14", "2026-10-15", "first", nil),
		putOff(26, "FT-4", "2026-10-15", "2026-10-16", "second", nil),
		// put off before the period and due before today: no longer this report's
		putOff(-200, "FT-5", "2026-10-05", "2026-10-06", "stale", nil),
		// put off before the period and still due
		putOff(-200, "FT-6", "2026-10-05", "2026-10-20", "later", nil),
	)

	got := Group(in).Moved
	if len(got) != 3 {
		t.Fatalf("moved = %+v, want FT-1, FT-4 and FT-6", got)
	}

	one := got[0]
	if one.ID != "FT-1" || got[1].ID != "FT-4" || got[2].ID != "FT-6" {
		t.Fatalf("moved = %+v, want the ledger's order", got)
	}

	if one.Title != "pr FT-1/a" || one.From != "2026-10-14" || one.To != "2026-10-15" || one.Reason != "users are on" ||
		one.Stage != "ready" || one.Next != "only the merge is left" || one.Window == nil ||
		one.Window.Zone != "Europe/Berlin" || !one.Window.End.Equal(end) || one.Window.Start != nil {
		t.Errorf("FT-1 = %+v, window %+v", one, one.Window)
	}

	if four := got[1]; four.Reason != "second" || four.To != "2026-10-16" || four.Window != nil {
		t.Errorf("FT-4 = %+v", four)
	}

	// a project with no Day has none, and the key is still a list
	if none := Group(withDays(input(nil, nil))).Moved; none == nil || len(none) != 0 {
		t.Errorf("no Day: moved = %#v", none)
	}
}

// Repositories of one tracker share a task's move, and the newer one stands.
func TestMergeJoinsMovedTasks(t *testing.T) {
	a := Group(withDays(repoInput("svc-a", "jira", "main", nil, nil),
		putOff(2, "FT-1", "2026-10-14", "2026-10-15", "older", nil),
		putOff(2, "FT-2", "2026-10-14", "2026-10-15", "only here", nil)))
	b := Group(withDays(repoInput("svc-b", "jira", "main", nil, nil),
		putOff(9, "ft-1", "2026-10-14", "2026-10-15", "newer", nil)))
	c := Group(repoInput("web", "other", "main", nil, nil))

	s := Merge(since, "", []Report{a, b, c})

	moved := s.Projects[0].Moved
	if len(moved) != 2 || moved[0].Reason != "newer" || moved[1].ID != "FT-2" {
		t.Errorf("moved = %+v", moved)
	}

	if other := s.Projects[1].Moved; other == nil || len(other) != 0 {
		t.Errorf("a project with no ledger: moved = %#v, want an empty list", other)
	}
}
