package standup

import (
	"testing"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

func nowRow(h int, kind string, p any) ledger.Event {
	e := ledger.MustEvent(kind, p)
	e.At = at(h)

	return e
}

func onNow(h int, tasks ...string) ledger.Event {
	p := &ledger.NowProposedPayload{}
	for _, id := range tasks {
		p.Tasks = append(p.Tasks, &f10v1.DayItem{Task: id})
	}

	return nowRow(h, ledger.NowProposed, p)
}

func putOff(h int, task, reason string) ledger.Event {
	return nowRow(h, ledger.NowPutOff, &ledger.NowPutOffPayload{
		Task: task, Reason: reason, Stage: "ready", Next: "only the merge is left",
	})
}

func addedBack(h int, task string) ledger.Event {
	return nowRow(h, ledger.NowEdited, &ledger.NowEditedPayload{
		Task: task, Change: &f10v1.NowEdited_Added{Added: &f10v1.DayItem{Task: task}},
	})
}

func withNow(in Input, rows ...ledger.Event) Input {
	in.Ledger = &Ledger{Now: rows, Checkouts: []string{mine}, Until: at(48)}

	return in
}

// A task put off in the period and still off Now is in the report's data
// with its reason and how ready it was. One that landed or came back since
// is not, whether a check recorded the merge or the report's own requests
// show it. The older ones stay among the candidates alone.
func TestPutOffTasksAreTheOnesStillOff(t *testing.T) {
	in := withNow(
		input(nil, []HostPR{own(12, "FT-1/a", "main", HostOpen), own(13, "FT-3/a", "main", HostMerged)}),
		onNow(-300, "FT-1", "FT-2", "FT-3", "FT-4", "FT-5", "FT-6"),
		putOff(-200, "FT-5", "stale"),
		putOff(2, "FT-1", "users are on"),
		// recorded as landed by a check
		putOff(2, "FT-2", ""),
		nowRow(30, ledger.NowLanded, &ledger.NowLandedPayload{Task: "FT-2", Pr: 2, State: "merged"}),
		// merged with no check since: the report's own request says so
		putOff(2, "FT-3", ""),
		// put off twice: the newer one stands
		putOff(3, "FT-4", "first"), addedBack(20, "FT-4"), putOff(26, "FT-4", "second"),
		// put off and taken up again
		putOff(4, "FT-6", ""), addedBack(5, "FT-6"),
	)

	got := Group(in).PutOff
	if len(got) != 2 || got[0].ID != "FT-4" || got[1].ID != "FT-1" {
		t.Fatalf("put off = %+v, want FT-4 and FT-1, the newest first", got)
	}

	if one := got[1]; one.Title != "pr FT-1/a" || one.Reason != "users are on" || one.Stage != "ready" ||
		one.Next != "only the merge is left" || !one.At.Equal(at(2)) {
		t.Errorf("FT-1 = %+v", one)
	}

	if four := got[0]; four.Reason != "second" {
		t.Errorf("FT-4 = %+v", four)
	}

	// a project with nothing put off has none, and the key is still a list
	if none := Group(withNow(input(nil, nil))).PutOff; none == nil || len(none) != 0 {
		t.Errorf("no rows: put off = %#v", none)
	}
}

// A task the last Day put off, before Now had a row, is still reported.
func TestATaskTheLastDayPutOffIsReported(t *testing.T) {
	day := "2026-10-14"
	got := Group(withNow(
		input(nil, nil),
		nowRow(1, ledger.DayProposed, &ledger.DayProposedPayload{Day: day, Tasks: []*f10v1.DayItem{{Task: "FT-1"}}}),
		nowRow(2, ledger.DayTaskMoved, &ledger.DayTaskMovedPayload{
			Day: day, Task: "FT-1", To: "2026-10-15", Reason: "users are on", Stage: "ready",
		}),
	)).PutOff

	if len(got) != 1 || got[0].ID != "FT-1" || got[0].Reason != "users are on" || got[0].Stage != "ready" {
		t.Errorf("put off = %+v", got)
	}
}

// Repositories of one tracker share a task's put-off, and the newer one stands.
func TestMergeJoinsPutOffTasks(t *testing.T) {
	a := Group(withNow(repoInput("svc-a", "jira", "main", nil, nil),
		onNow(1, "FT-1", "FT-2"), putOff(2, "FT-1", "older"), putOff(2, "FT-2", "only here")))
	b := Group(withNow(repoInput("svc-b", "jira", "main", nil, nil),
		onNow(1, "ft-1"), putOff(9, "ft-1", "newer")))
	c := Group(repoInput("web", "other", "main", nil, nil))

	s := Merge(since, "", []Report{a, b, c})

	off := s.Projects[0].PutOff
	if len(off) != 2 || off[0].Reason != "newer" || off[1].ID != "FT-2" {
		t.Errorf("put off = %+v", off)
	}

	if other := s.Projects[1].PutOff; other == nil || len(other) != 0 {
		t.Errorf("a project with no ledger: put off = %#v, want an empty list", other)
	}
}
