package api

import (
	"strings"
	"testing"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/state"
)

// planned saves a proposal as an earlier version did, with no check of
// whose tasks it places.
func planned(t *testing.T, src daySources, date string, tasks ...string) {
	t.Helper()

	p := proposal(tasks...)
	p.Day = date

	if err := src.write(ledger.DayProposed, ledger.Claimed, "", p); err != nil {
		t.Fatal(err)
	}
}

func teammates(d *f10v1.Day) string {
	var out []string
	for _, m := range d.GetTeammates() {
		out = append(out, m.GetTask().GetId()+" "+m.GetWho())
	}

	return strings.Join(out, ", ")
}

// mixedDay is a Day whose rows are the reader's FT-1 and ben's others.
func mixedDay(t *testing.T, rows ...lookaround.Row) daySources {
	t.Helper()

	for i := range rows {
		rows[i].Who.Person, rows[i].Theirs = "ben", true
	}

	mine := factRow("FT-1", 11, lookaround.StepReviewed)
	mine.Who.Person = "me"

	src, _ := daySrc(t, monday, append(rows, mine)...)
	src.own = func() (map[string]bool, bool) { return map[string]bool{"FT-1": true}, true }

	return src
}

// A Day saved before a proposal could refuse a teammate's task holds one:
// it is no open work of the reader's Day, and the Day says whose it is.
func TestDayDropsATeammatesTaskPlannedEarlier(t *testing.T) {
	src := mixedDay(t, factRow("FT-2", 12, lookaround.StepReady))
	planned(t, src, src.today(), "FT-2", "FT-1")

	s := &dayService{}

	d := mustDay(t, s, src, src.today())
	if dayIDs(d) != "FT-1" || d.GetNext() != "FT-1" || len(d.GetGroups()) != 1 || teammates(d) != "FT-2 ben" {
		t.Errorf("tasks = %s, next %s, groups %v, left %q", dayIDs(d), d.GetNext(), d.GetGroups(), teammates(d))
	}

	// the person's word puts it back
	if _, err := edit(src, &f10v1.DayEdited{
		Task: "FT-2", Change: &f10v1.DayEdited_Added{Added: &f10v1.DayItem{}},
	}); err != nil {
		t.Fatal(err)
	}

	if d := mustDay(t, s, src, src.today()); len(d.GetTasks()) != 2 || teammates(d) != "" {
		t.Errorf("added: tasks = %s, left %q", dayIDs(d), teammates(d))
	}
}

func TestDayKeepsWhatIsNotPlainlyATeammates(t *testing.T) {
	for _, c := range []struct {
		name string
		row  func(*lookaround.Row)
	}{
		{"taken over", func(r *lookaround.Row) { r.Where.Worktree = "/code/widgets.FT-2" }},
		// a name no longer learned, or one two people authored under
		{"not known to be a teammate's", func(r *lookaround.Row) { r.Theirs = false }},
		// one taken over loses its worktree before the Day records the merge
		{"finished", func(r *lookaround.Row) { r.Progress.Step = lookaround.StepDone }},
		{"in a bundle with the reader's", func(r *lookaround.Row) {
			r.Bundle = &lookaround.Bundle{Members: []lookaround.Member{{Key: "FT-2"}, {Key: "FT-1"}}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := mixedDay(t, factRow("FT-2", 12, lookaround.StepReviewed))
			saved, _ := src.saved()
			c.row(&saved.Rows[0])
			src.saved = func() (lookaround.Board, bool) { return saved, true }

			planned(t, src, src.today(), "FT-2", "FT-1")

			if d := mustDay(t, &dayService{}, src, src.today()); len(d.GetTasks()) != 2 || teammates(d) != "" {
				t.Errorf("tasks = %s, left %q", dayIDs(d), teammates(d))
			}
		})
	}
}

// Moving a task is the person's own act, so it stays where they put it.
func TestDayKeepsATeammatesTaskPutOff(t *testing.T) {
	src := mixedDay(t, factRow("FT-2", 12, lookaround.StepReady))
	planned(t, src, src.today(), "FT-2", "FT-1")

	if _, _, err := move(src, &f10v1.MoveTaskRequest{Task: "FT-2"}); err != nil {
		t.Fatal(err)
	}

	next := at(src, monday.AddDate(0, 0, 1))
	if d := mustDay(t, &dayService{}, next, next.today()); dayIDs(d) != "FT-2" || teammates(d) != "" {
		t.Errorf("put off: tasks = %s, left %q", dayIDs(d), teammates(d))
	}

	if _, err := propose(next, proposal("FT-2", "FT-1")); err != nil {
		t.Errorf("a proposal keeping the task put off: %v", err)
	}
}

func TestAPastDayKeepsATeammatesTask(t *testing.T) {
	past := mixedDay(t, factRow("FT-2", 12, lookaround.StepReady))
	planned(t, past, past.today(), "FT-2", "FT-1")

	date := past.today()
	if d := mustDay(t, &dayService{}, at(past, monday.AddDate(0, 0, 1)), date); len(d.GetTasks()) != 2 {
		t.Errorf("past: tasks = %s", dayIDs(d))
	}
}

// The Day's own candidates and the Candidates page read one Day: a task
// tied to the one taken out is on neither.
func TestATaskTakenOutBringsNoCandidate(t *testing.T) {
	pool := []lookaround.PoolTask{poolTask("FT-41", "Backlog"), poolTask("FT-42", "Todo")}
	pool[0].Mentions = []string{"FT-2"}

	src := withPool(t, mixedDay(t, factRow("FT-2", 12, lookaround.StepReady)), &pool)
	planned(t, src, src.today(), "FT-2", "FT-1")

	s := &dayService{}
	if v, got := mustPool(
		t,
		s,
		src,
	), candidateIDs(
		mustDay(t, s, src, src.today()),
	); poolIDs(v) != got ||
		got != "FT-42" {
		t.Errorf("the page has %q, the Day %q, want FT-42 on both", poolIDs(v), got)
	}
}

func TestTheUnnamedReaderIsToldWhatToWrite(t *testing.T) {
	ben := []lookaround.PoolTask{poolTask("FT-41", "Todo")}
	ben[0].Assignee = "Ben Kay"

	nobody := func(string) bool { return false }

	for _, c := range []struct {
		name string
		pool board.SavedPool
		want string
	}{
		{"a login", board.SavedPool{Tasks: ben, Own: nobody, Unnamed: &board.Unnamed{Login: "ana-l", Email: "a@x.example"}}, "host: ana-l}"},
		{"an email alone", board.SavedPool{Tasks: ben, Own: nobody, Unnamed: &board.Unnamed{Email: "a@x.example"}}, "emails: [a@x.example]}"},
		{"an entry with no tracker name", board.SavedPool{Tasks: ben, Own: nobody, Unnamed: &board.Unnamed{Login: "ana-l", Entry: "ana"}}, "to ana's entry"},
		{"a name known", board.SavedPool{Tasks: ben, Own: nobody}, ""},
		{"nothing assigned", board.SavedPool{Own: nobody, Unnamed: &board.Unnamed{Login: "ana-l"}}, ""},
		{"an assignee who is the reader", board.SavedPool{
			Tasks: ben, Own: func(string) bool { return true }, Unnamed: &board.Unnamed{Login: "ana-l"},
		}, ""},
	} {
		got := unnamedNote(c.pool)
		if (got == "") != (c.want == "") || !strings.Contains(got, c.want) || strings.Contains(got, "\n") {
			t.Errorf("%s: note = %q", c.name, got)
		}
	}
}

// A live run's question is newer than the saved row, and on the reader's
// own row it is theirs to answer.
func TestALiveQuestionOnTheReadersRowIsTheirs(t *testing.T) {
	row := factRow("FT-1", 11, lookaround.StepReviewed)
	row.Where.Worktree = t.TempDir()
	runs := []*state.Run{{Root: row.Where.Worktree, Task: "FT-1", Ask: "1. go on? [yes | no]"}}

	for _, own := range []bool{true, false} {
		row.Own = own
		if p := progressOf(row, runs, "p", ""); p.GetMove() != "answer the question" || p.GetViewer() != own {
			t.Errorf("own %v: progress = %v", own, p)
		}
	}
}
