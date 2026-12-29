package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// factRow is a board row with a progress, which is what the order reads.
func factRow(id string, pr int, step string, holds ...string) lookaround.Row {
	r := dayRow(id, "Task "+id, pr)
	r.Progress = &lookaround.Progress{Step: step, Holds: holds}

	return r
}

func candidateIDs(d *f10v1.Day) string {
	ids := make([]string, 0, len(d.GetCandidates()))
	for _, c := range d.GetCandidates() {
		ids = append(ids, c.GetTask().GetId())
	}

	return strings.Join(ids, " ")
}

// A task proposed as waiting on a conflict moves up on the next read once
// the board says it is caught up and green, with no proposal in between.
func TestDayMovesATaskWhenTheBoardsFactsChange(t *testing.T) {
	rows := []lookaround.Row{
		factRow("FT-1", 11, lookaround.StepReviewed),
		factRow("FT-2", 12, lookaround.StepReviewed, lookaround.HoldConflict),
	}
	rows[1].Where.Worktree = "/code/widgets.FT-2"

	src, _ := daySrc(t, monday, rows...)
	src.ed = edition.Of("acme")

	p := proposal("FT-1", "FT-2")
	p.Tasks[1].Group, p.Tasks[1].Note = "waiting", "conflicts with main"
	p.Tasks[1].NoteWhile = []string{lookaround.HoldConflict}

	if _, err := propose(src, p); err != nil {
		t.Fatal(err)
	}

	s := &dayService{}

	d := mustDay(t, s, src, src.today())
	two := d.GetTasks()[1]

	if dayIDs(d) != "FT-1 FT-2" || two.GetGroup() != day.GroupSettleFirst || two.GetNoteOutdated() ||
		two.GetSettle() != "/acme:catchup" {
		t.Errorf("with the conflict: %s, FT-2 = %v", dayIDs(d), two)
	}

	rows[1].Progress = &lookaround.Progress{Step: lookaround.StepReady}

	d = mustDay(t, s, src, src.today())
	two = d.GetTasks()[0]

	if dayIDs(d) != "FT-2 FT-1" || two.GetGroup() != day.GroupMergeNow || !two.GetNoteOutdated() ||
		two.GetSettle() != "" || d.GetNext() != "FT-2" {
		t.Errorf("caught up: %s, FT-2 = %v", dayIDs(d), two)
	}

	// the person's order holds against the facts until they give it back
	for _, tasks := range [][]string{{"FT-1", "FT-2"}, nil} {
		e := &f10v1.DayEdited{Change: &f10v1.DayEdited_Order{Order: &f10v1.DayOrder{Tasks: tasks}}}
		if _, err := edit(src, e); err != nil {
			t.Fatal(err)
		}

		d = mustDay(t, s, src, src.today())
		if want := map[bool]string{true: "FT-1 FT-2", false: "FT-2 FT-1"}[len(tasks) > 0]; dayIDs(d) != want ||
			d.GetHandOrder() != (len(tasks) > 0) {
			t.Errorf("order %v: %s, hand %v", tasks, dayIDs(d), d.GetHandOrder())
		}
	}
}

// A past Day reads as its rows left it, whatever the board says now.
func TestAPastDayIsNotArranged(t *testing.T) {
	src, _ := daySrc(t, monday,
		factRow("FT-1", 11, lookaround.StepBuilt), factRow("FT-2", 12, lookaround.StepReady))

	p := proposal("FT-1", "FT-2")
	p.Tasks[0].Group = "waiting"

	if _, err := propose(src, p); err != nil {
		t.Fatal(err)
	}

	later := at(src, monday.AddDate(0, 0, 1))

	d := mustDay(t, &dayService{}, later, "2026-12-28")
	if dayIDs(d) != "FT-1 FT-2" || d.GetTasks()[0].GetGroup() != "waiting" || len(d.GetCandidates()) != 0 {
		t.Errorf("past day = %s, %v", dayIDs(d), d.GetTasks()[0])
	}
}

// Only the reader's own tasks and the ones they took over get into a
// proposal, and the same rows are the Day's candidates.
func TestDayHoldsTheReadersWorkAlone(t *testing.T) {
	rows := []lookaround.Row{
		factRow("FT-1", 11, lookaround.StepReviewed),
		factRow("FT-2", 12, lookaround.StepReady),    // a teammate's
		factRow("FT-3", 13, lookaround.StepReviewed), // a teammate's, started here
		factRow("FT-4", 0, lookaround.StepIdea),
		factRow("FT-7", 0, lookaround.StepPlanned), // nobody is named on it
		factRow("FT-5", 15, lookaround.StepBuilt),
		factRow("FT-6", 16, lookaround.StepReady),
	}
	rows[2].Where.Worktree = "/code/widgets.FT-3"

	for _, i := range []int{1, 2} {
		rows[i].Who.Person = "ana"
	}

	for _, i := range []int{0, 3, 5, 6} {
		rows[i].Who.Person = "me"
	}

	src, _ := daySrc(t, monday, rows...)
	src.ed = edition.Of("acme")
	src.own = func() (map[string]bool, bool) {
		return map[string]bool{"FT-1": true, "FT-4": true, "FT-5": true, "FT-6": true}, true
	}

	_, err := propose(src, proposal("FT-1", "FT-2"))
	// the refusal names whose it is, and its fix is to leave it out, never the command that lets it in
	if err == nil || !strings.Contains(err.Error(), "tasks[1]: FT-2 is ana's") ||
		!strings.Contains(err.Error(), "fix: leave it out") || strings.Contains(err.Error(), "day add") {
		t.Fatalf("a teammate's task: %v", err)
	}

	// a task nobody is named on is nobody else's
	if _, err := propose(src, proposal("FT-1", "FT-7")); err != nil {
		t.Fatalf("an unassigned task: %v", err)
	}

	if _, err := propose(src, proposal("FT-1", "FT-3")); err != nil {
		t.Fatalf("a task taken over: %v", err)
	}

	s := &dayService{}

	d := mustDay(t, s, src, src.today())
	three := d.GetTasks()[1]
	if three.GetTask().GetId() != "FT-3" || !three.GetTakenOver() || d.GetTasks()[0].GetTakenOver() {
		t.Errorf("taken over = %v", d.GetTasks())
	}

	// closest to done first, with no teammate's task and none still an idea
	if candidateIDs(d) != "FT-6 FT-5 FT-7" || d.GetCandidatesMore() != 0 {
		t.Errorf("candidates = %s, %d more", candidateIDs(d), d.GetCandidatesMore())
	}

	// the person's word lets a teammate's task in, and a removed one is a candidate again
	for _, e := range []*f10v1.DayEdited{
		{Task: "FT-2", Change: &f10v1.DayEdited_Added{Added: &f10v1.DayItem{}}},
		{Task: "FT-1", Change: &f10v1.DayEdited_Removed{Removed: "not today"}},
	} {
		if _, err := edit(src, e); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := propose(src, proposal("FT-2", "FT-3")); err != nil {
		t.Fatalf("a task the person added: %v", err)
	}

	d = mustDay(t, s, src, src.today())

	// a removed task is back in the pool at its own place, marked as removed
	at := slices.IndexFunc(d.GetCandidates(), func(c *f10v1.DayCandidate) bool { return c.GetTask().GetId() == "FT-1" })
	if dayIDs(d) != "FT-2 FT-3" || candidateIDs(d) != "FT-6 FT-1 FT-5 FT-7" || at < 0 {
		t.Fatalf("day = %s, candidates = %s", dayIDs(d), candidateIDs(d))
	}

	if one := d.GetCandidates()[at]; !one.GetRemoved() || one.GetReason() != "not today" {
		t.Errorf("the removed task = %v", one)
	}

	// a reader the board does not know gets every row, as before
	src.own = nil
	if _, err := propose(src, proposal("FT-2")); err != nil {
		t.Errorf("an unknown reader: %v", err)
	}
}

func TestCandidatesAreCapped(t *testing.T) {
	var rows []lookaround.Row
	for i := range candidatesMax + 3 {
		rows = append(rows, factRow("FT-"+string(rune('A'+i)), 20+i, lookaround.StepBuilt))
	}

	src, _ := daySrc(t, monday, rows...)

	d := mustDay(t, &dayService{}, src, src.today())
	if len(d.GetCandidates()) != candidatesMax || d.GetCandidatesMore() != 3 {
		t.Errorf("candidates = %d, %d more", len(d.GetCandidates()), d.GetCandidatesMore())
	}
}

func TestProposeRefusesANoteAboutNoKnownHold(t *testing.T) {
	src, _ := daySrc(t, monday, factRow("FT-1", 11, lookaround.StepBuilt))

	p := proposal("FT-1")
	p.Tasks[0].NoteWhile = []string{"mergeable"}

	if _, err := propose(src, p); err == nil || !strings.Contains(err.Error(), `note_while "mergeable"`) {
		t.Errorf("err = %v", err)
	}
}

func TestListDaysIsGone(t *testing.T) {
	_, err := (&dayService{}).ListDays(context.Background(), connect.NewRequest(&f10v1.ListDaysRequest{}))

	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeUnimplemented {
		t.Errorf("err = %v", err)
	}
}
