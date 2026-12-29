package day

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/storage"
)

func berlin(t *testing.T, hour int) *timestamppb.Timestamp {
	t.Helper()

	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone data on this machine")
	}

	return timestamppb.New(time.Date(2026, 12, 29, hour, 0, 0, 0, loc))
}

// The printed Day names each task title first and number second, marks the
// next one, and lists what was put off and left out by name.
func TestRender(t *testing.T) {
	t.Parallel()

	d := &f10v1.Day{
		Date: "2026-12-29", Zone: "Europe/Berlin", Saved: true, Next: "FT-2",
		Groups: []*f10v1.DayGroup{{Name: "merge now", Reason: "green and reviewed"}, {Name: "waiting"}},
		Tasks: []*f10v1.DayTask{
			{
				Task:  &f10v1.TaskRef{Id: "FT-1", Title: "First"},
				Pr:    &f10v1.PrRef{Number: 11},
				Group: "merge now", State: f10v1.DayTaskState_DAY_TASK_STATE_FINISHED,
			},
			{
				Task:  &f10v1.TaskRef{Id: "FT-2", Title: "Second"},
				Pr:    &f10v1.PrRef{Number: 12},
				Group: "merge now", State: f10v1.DayTaskState_DAY_TASK_STATE_PLANNED,
				Note:    "touches billing",
				After:   []*f10v1.TaskRef{{Id: "FT-1", Title: "First"}},
				Window:  &f10v1.DayWindow{End: berlin(t, 7), Zone: "Europe/Berlin"},
				Carried: &f10v1.DayCarried{From: "2026-12-28", Reason: "users are on", Stage: "ready", Next: "merge"},
			},
			{
				Task: &f10v1.TaskRef{Id: "FT-3"}, Group: "waiting", State: f10v1.DayTaskState_DAY_TASK_STATE_PLANNED,
				Must: true, Alone: true, Note: "conflicts with main", NoteOutdated: true,
			},
		},
		Moved: []*f10v1.DayMoved{{
			Task: &f10v1.TaskRef{Id: "FT-4", Title: "Fourth"}, To: "2026-12-30", Reason: "deploy alone",
			Window: &f10v1.DayWindow{Start: berlin(t, 6), End: berlin(t, 7), Zone: "Europe/Berlin"},
		}},
		Candidates: []*f10v1.DayCandidate{
			{
				Task:     &f10v1.TaskRef{Id: "FT-5", Title: "Fifth"},
				Progress: &f10v1.Progress{Step: "built", Mover: "agent", Move: "at review"},
			},
			{Task: &f10v1.TaskRef{Id: "FT-6", Title: "Sixth"}, Removed: true, Reason: "not today"},
		},
		CandidatesMore: 4,
	}

	var buf bytes.Buffer

	Render(&buf, d)

	want := `the Day · 2026-12-29 · Europe/Berlin
finished (1): FT-1
 1. Second (FT-2, PR #12)  [next · merge now]
    moved from 2026-12-28: users are on
    then: ready, merge
    window: before 07:00 Europe/Berlin
    note: touches billing
    after: First (FT-1)
 2. FT-3  [must today · deploys alone · waiting]
moved
    Fourth (FT-4) to 2026-12-30: deploy alone, 06:00-07:00 Europe/Berlin
candidates
    Fifth (FT-5)  [■■■□□□] Built · agent: at review
    Sixth (FT-6): removed by you, not today
    and 4 more
merge now: green and reviewed
`
	if got := buf.String(); got != want {
		t.Errorf("rendered:\n%s\nwant:\n%s", got, want)
	}

	buf.Reset()
	Render(&buf, &f10v1.Day{Date: "2026-12-29", Zone: "UTC", CheckError: "HTTP 502"})

	if got := buf.String(); !strings.Contains(got, "host  failed  HTTP 502") || !strings.Contains(got, "no Day saved") {
		t.Errorf("an empty Day = %q", got)
	}
}

func TestWindowReadsTimesOnTheDayInItsZone(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)

	w, err := Window("07:00", "", "Europe/Berlin", day)
	if err != nil {
		t.Fatal(err)
	}

	if w.GetStart() != nil || !w.GetEnd().AsTime().Equal(berlin(t, 7).AsTime()) || w.GetZone() != "Europe/Berlin" {
		t.Errorf("--before = %v", w)
	}

	w, err = Window("", "06:00-07:30", "Europe/Berlin", day)
	if err != nil || !w.GetStart().AsTime().Equal(berlin(t, 6).AsTime()) ||
		w.GetEnd().AsTime().Sub(w.GetStart().AsTime()) != 90*time.Minute {
		t.Errorf("--window = %v, %v", w, err)
	}

	if w, err := Window("", "", "", day); w != nil || err != nil {
		t.Errorf("no flag = %v, %v", w, err)
	}

	for name, c := range map[string][3]string{
		"an end before its start": {"", "07:00-06:00", "Europe/Berlin"},
		"both flags":              {"07:00", "06:00-07:00", ""},
		"a time that is none":     {"7am", "", ""},
		"one time as a window":    {"", "07:00", ""},
		"an unknown zone":         {"07:00", "", "Mars/Olympus"},
		"a zone with no time":     {"", "", "Europe/Berlin"},
	} {
		if _, err := Window(c[0], c[1], c[2], day); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}

func TestReadProposal(t *testing.T) {
	t.Parallel()

	p, err := ReadProposal([]byte(`{
	  "groups": [{"name": "merge now", "reason": "green"}],
	  "tasks": [{"task": "FT-1", "group": "merge now", "after": ["FT-2"],
	    "window": {"end": "2026-12-29T07:00:00+02:00", "zone": "Europe/Berlin"}}],
	  "left_out": [{"task": "FT-3", "reason": "not reviewed yet"}]
	}`))
	if err != nil {
		t.Fatal(err)
	}

	if one := p.GetTasks()[0]; one.GetTask() != "FT-1" || one.GetAfter()[0] != "FT-2" ||
		one.GetWindow().GetEnd().AsTime().UTC().Hour() != 5 || p.GetLeftOut()[0].GetReason() == "" {
		t.Errorf("proposal = %v", p)
	}

	for name, body := range map[string]string{
		"a misspelt key": `{"tasks": [{"task": "FT-1", "grup": "x"}]}`,
		"no task":        `{"groups": []}`,
		"not JSON":       `tasks: FT-1`,
	} {
		if _, err := ReadProposal([]byte(body)); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}

// A row carries its request, its review state and its handoff's path, only
// where a handoff file exists.
func TestRows(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	if err := os.MkdirAll(root.Handoffs(), 0o755); err != nil {
		t.Fatal(err)
	}

	handoff := filepath.Join(root.Handoffs(), "FT-1.md")
	if err := os.WriteFile(handoff, []byte("run the backfill"), 0o644); err != nil {
		t.Fatal(err)
	}

	rows := Rows(&f10v1.Board{ReaderKnown: true, Rows: []*f10v1.Row{
		{
			Task:  &f10v1.BoardTask{Ref: &f10v1.TaskRef{Id: "FT-1", Title: "First"}, After: "FT-0"},
			Stage: "in review", Mine: true,
			Where:  &f10v1.Where{Pr: &f10v1.PrRef{Number: 11, Checks: "green", Mergeable: "clean"}},
			Review: &f10v1.ReviewFacts{Approvals: 1},
			Next:   &f10v1.Next{Command: "f10 finish FT-1"},
		},
		// nobody is named on it, so it is nobody else's
		{Task: &f10v1.BoardTask{Ref: &f10v1.TaskRef{Id: "FT-2"}}, Stage: "next"},
		{Task: &f10v1.BoardTask{Ref: &f10v1.TaskRef{Id: "FT-7"}}, Stage: "in review", Who: &f10v1.Who{Person: "ana"}},
		{
			Task: &f10v1.BoardTask{Ref: &f10v1.TaskRef{Id: "FT-8"}}, Stage: "in review", Who: &f10v1.Who{Person: "ana"},
			Where:    &f10v1.Where{Worktree: "/code/widgets.FT-8"},
			Progress: &f10v1.Progress{Step: "reviewed", Holds: []string{"conflict"}},
		},
		{Key: "#9"},
		{Task: &f10v1.BoardTask{Ref: &f10v1.TaskRef{Id: "FT-3", Title: "Shipped"}}, Stage: "done"},
	}}, root)

	// a teammate's row is in only when it was started on this machine
	if len(rows) != 3 {
		t.Fatalf("rows = %+v, want the reader's two open ones and the one taken over", rows)
	}

	if three := rows[2]; three.Task != "FT-8" || !three.TakenOver || len(three.Holds) != 1 || rows[0].TakenOver {
		t.Errorf("FT-8 = %+v", three)
	}

	// a board that does not know its reader gives every row
	all := Rows(&f10v1.Board{Rows: []*f10v1.Row{
		{Task: &f10v1.BoardTask{Ref: &f10v1.TaskRef{Id: "FT-1"}}, Stage: "in review", Who: &f10v1.Who{Person: "ana"}},
	}}, root)
	if len(all) != 1 || all[0].TakenOver {
		t.Errorf("an unknown reader's rows = %+v", all)
	}

	if one := rows[0]; one.Handoff != handoff || one.PR.Number != 11 || one.PR.Approvals != 1 || !one.Mine ||
		one.Next != "f10 finish FT-1" || one.After != "FT-0" {
		t.Errorf("FT-1 = %+v", one)
	}

	if two := rows[1]; two.Handoff != "" || two.PR != nil {
		t.Errorf("FT-2 = %+v", two)
	}
}

// A bar reads in words: the step with its round and part, then whose move
// it is. A blocked one says blocked and marks its step apart.
func TestBarText(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		p    *f10v1.Progress
		want string
	}{
		"a person's": {
			&f10v1.Progress{Step: "ready", Mover: "person", Who: "ann", Move: "sanity check and merge"},
			"[■■■■■□] Ready · ann: sanity check and merge",
		},
		"the reader's own": {
			&f10v1.Progress{Step: "reviewed", Mover: "person", Who: "Dan Poe", Viewer: true, Move: "review it"},
			"[■■■■□□] Reviewed · you: review it",
		},
		"an agent's, second round": {
			&f10v1.Progress{Step: "reviewed", Round: 2, Mover: "agent", Move: "at resolve (6 of 9)"},
			"[■■■■□□] Reviewed · review 2 · agent: at resolve (6 of 9)",
		},
		"blocked": {
			&f10v1.Progress{Step: "built", Mover: "blocked", Move: "waiting on FT-12"},
			"[■■▣□□□] Built · blocked: waiting on FT-12",
		},
		"part 2, not compared": {
			&f10v1.Progress{Step: "reviewed", Guessed: true, Part: 2, Mover: "person", Move: "fix the red checks"},
			"[■■■■□□] Reviewed? · part 2 · person: fix the red checks",
		},
		"done":        {&f10v1.Progress{Step: "done"}, "[■■■■■■] Done"},
		"no progress": {nil, ""},
	} {
		if got := BarText(tc.p); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// The printed Day draws each task's bar and lists its merged parts.
func TestRenderDrawsTheBar(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	Render(&buf, &f10v1.Day{
		Date: "2026-12-29", Zone: "Europe/Berlin",
		Tasks: []*f10v1.DayTask{{
			Task: &f10v1.TaskRef{Id: "FT-1", Title: "First"}, Pr: &f10v1.PrRef{Number: 14},
			Progress: &f10v1.Progress{
				Step: "built", Mover: "person", Who: "ann", Move: "review it", Part: 2,
				Parts: []*f10v1.Part{{Number: 11}},
			},
		}},
	})

	for _, want := range []string{"    [■■■□□□] Built · part 2 · ann: review it\n", "    merged parts: #11\n"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("the Day lacks %q:\n%s", want, buf.String())
		}
	}
}

// The pool prints each candidate with why it is there, and the hidden ones
// only when asked for.
func TestRenderCandidates(t *testing.T) {
	t.Parallel()

	res := &f10v1.GetCandidatesResponse{
		Date:  "2026-12-29",
		Notes: []string{"no open task is in the status Selected"},
		Candidates: []*f10v1.DayCandidate{
			{
				Task:     &f10v1.TaskRef{Id: "FT-5", Title: "Fifth"},
				Progress: &f10v1.Progress{Step: "built", Mover: "agent", Move: "at review"},
				Why:      &f10v1.CandidateWhy{Rule: "open request", Text: "open PR"},
			},
			{
				Task: &f10v1.TaskRef{Id: "FT-8", Title: "Eighth"}, Priority: "high",
				Why: &f10v1.CandidateWhy{Rule: "related", Text: "follow-up of Three quick repairs"},
			},
			{Task: &f10v1.TaskRef{Id: "FT-6", Title: "Sixth"}, Removed: true, Reason: "not today"},
		},
		More:   3,
		Hidden: []*f10v1.DayCandidate{{Task: &f10v1.TaskRef{Id: "FT-9"}, Why: &f10v1.CandidateWhy{Text: "backlog"}}},
	}

	var buf bytes.Buffer

	RenderCandidates(&buf, res, false)

	want := `candidates · 2026-12-29
note  no open task is in the status Selected
    Fifth (FT-5)  [■■■□□□] Built · agent: at review  (open PR)
    Eighth (FT-8)  (follow-up of Three quick repairs, high)
    Sixth (FT-6): removed by you, not today
    and 3 more
1 hidden: --hidden lists them
`
	if got := buf.String(); got != want {
		t.Errorf("rendered:\n%s\nwant:\n%s", got, want)
	}

	buf.Reset()
	RenderCandidates(&buf, res, true)

	if got := buf.String(); !strings.Contains(got, "not candidates\n    FT-9  (backlog)\n") {
		t.Errorf("with the hidden ones:\n%s", got)
	}

	rows := MarkHidden([]InputRow{{Task: "ft-9"}, {Task: "FT-5"}}, res)
	if !rows[0].NotCandidate || rows[1].NotCandidate {
		t.Errorf("rows = %+v", rows)
	}

	if got := Candidates(
		res,
	); len(got) != 3 || got[1].Why != "follow-up of Three quick repairs" ||
		got[1].Rule != "related" {
		t.Errorf("as a proposal reads them = %+v", got)
	}
}
