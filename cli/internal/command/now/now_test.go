package now

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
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

// The printed list names each task title first and number second, marks the
// next one, and lists the candidates with what was put off first. What
// stands still and a long list are each said in a line.
func TestRender(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	before := func(days int) *timestamppb.Timestamp { return timestamppb.New(now.AddDate(0, 0, -days)) }

	n := &f10v1.Now{
		Next: "FT-2", FinishedCount: 1, FinishedSince: before(1),
		Finished: []*f10v1.DayTask{{Task: &f10v1.TaskRef{Id: "FT-1", Title: "First"}}},
		Groups:   []*f10v1.DayGroup{{Name: "merge now", Reason: "green and reviewed"}, {Name: "waiting"}},
		Tasks: []*f10v1.DayTask{
			{
				Task:  &f10v1.TaskRef{Id: "FT-2", Title: "Second"},
				Pr:    &f10v1.PrRef{Number: 12},
				Group: "merge now", State: f10v1.DayTaskState_DAY_TASK_STATE_PLANNED,
				Note:  "touches billing",
				After: []*f10v1.TaskRef{{Id: "FT-3"}},
			},
			{
				Task: &f10v1.TaskRef{Id: "FT-3"}, Group: "waiting", State: f10v1.DayTaskState_DAY_TASK_STATE_PLANNED,
				Alone: true, Note: "conflicts with main", NoteOutdated: true, Untouched: true, MovedAt: before(9),
			},
		},
		Candidates: []*f10v1.DayCandidate{
			{
				Task:     &f10v1.TaskRef{Id: "FT-4", Title: "Fourth"},
				PutOff:   true,
				PutOffAt: before(2),
				Reason:   "users are on",
			},
			{
				Task:     &f10v1.TaskRef{Id: "FT-5", Title: "Fifth"},
				Progress: &f10v1.Progress{Step: "built", Mover: "agent", Move: "at review"},
			},
			{Task: &f10v1.TaskRef{Id: "FT-6", Title: "Sixth"}, Removed: true, Reason: "not mine"},
		},
		CandidatesMore: 4, Many: true,
	}

	var buf bytes.Buffer

	Render(&buf, n, now)

	want := `Now · 2 open tasks
finished since 2026-12-28 12:00 (1): FT-1
 1. Second (FT-2, PR #12)  [next · merge now]
    note: touches billing
    after: FT-3
 2. FT-3  [deploys alone · waiting]
candidates
    Fourth (FT-4): put off 27 Dec, users are on
    Fifth (FT-5)  [■■■□□□] Built · agent: at review
    Sixth (FT-6): sent back by you, not mine
    and 4 more
merge now: green and reviewed
nothing happened for a week or more: FT-3, since 20 Dec
2 tasks are open, and Now is meant for a few: put off what is not next
`
	if word := regexp.MustCompile(`(?i)\b(today|tomorrow|days?)\b`).FindString(buf.String()); word != "" {
		t.Errorf("Now has no date, and its print says %q", word)
	}

	if got := buf.String(); got != want {
		t.Errorf("rendered:\n%s\nwant:\n%s", got, want)
	}

	buf.Reset()
	Render(&buf, &f10v1.Now{CheckError: "HTTP 502"}, now)

	if got := buf.String(); got != "Now · 0 open tasks\nhost  failed  HTTP 502; the next `f10 now` reads it again\n" {
		t.Errorf("an empty list = %q", got)
	}
}

// A saved Day prints as it stood, with the windows and moves it had.
func TestRenderASavedDay(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	RenderDay(&buf, &f10v1.Day{
		Date: "2026-12-29", Zone: "Europe/Berlin", Saved: true, Next: "FT-2",
		Tasks: []*f10v1.DayTask{
			{Task: &f10v1.TaskRef{Id: "FT-1", Title: "First"}, State: f10v1.DayTaskState_DAY_TASK_STATE_FINISHED},
			{
				Task:    &f10v1.TaskRef{Id: "FT-2", Title: "Second"},
				Window:  &f10v1.DayWindow{End: berlin(t, 7), Zone: "Europe/Berlin"},
				Carried: &f10v1.DayCarried{From: "2026-12-28", Reason: "users are on", Stage: "ready", Next: "merge"},
			},
		},
		Moved: []*f10v1.DayMoved{{
			Task: &f10v1.TaskRef{Id: "FT-4", Title: "Fourth"}, To: "2026-12-30", Reason: "deploy alone",
			Window: &f10v1.DayWindow{Start: berlin(t, 6), End: berlin(t, 7), Zone: "Europe/Berlin"},
		}},
		LeftOut: []*f10v1.DayOut{{Task: &f10v1.TaskRef{Id: "FT-6", Title: "Sixth"}, Reason: "not today", Yours: true}},
	})

	want := `the Day · 2026-12-29 · Europe/Berlin
finished (1): FT-1
 1. Second (FT-2)  [next]
    moved from 2026-12-28: users are on
    then: ready, merge
    window: before 07:00 Europe/Berlin
moved
    Fourth (FT-4) to 2026-12-30: deploy alone, 06:00-07:00 Europe/Berlin
removed
    Sixth (FT-6): not today
`
	if got := buf.String(); got != want {
		t.Errorf("rendered:\n%s\nwant:\n%s", got, want)
	}

	buf.Reset()
	RenderDay(&buf, &f10v1.Day{Date: "2026-12-20", Zone: "UTC"})

	if !strings.Contains(buf.String(), "no Day saved") {
		t.Errorf("a date with none = %q", buf.String())
	}
}

func TestRenderFinished(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	RenderFinished(&buf, &f10v1.GetFinishedResponse{
		From: "2026-12-28", To: "2026-12-29", Zone: "Europe/Berlin", Tasks: []*f10v1.FinishedTask{
			{Task: &f10v1.TaskRef{Id: "FT-1", Title: "First"}, Pr: &f10v1.PrRef{Number: 11}, LandedAt: berlin(t, 9)},
			{Task: &f10v1.TaskRef{Id: "FT-2"}, LandedAt: berlin(t, 10)},
		},
	})
	RenderFinished(&buf, &f10v1.GetFinishedResponse{From: "2026-12-27", To: "2026-12-27", Zone: "UTC"})

	want := `finished · 2026-12-28 to 2026-12-29 · Europe/Berlin
    2026-12-29 09:00  First (FT-1, PR #11)
    2026-12-29 10:00  FT-2
finished · 2026-12-27 · UTC
    none
`
	if got := buf.String(); got != want {
		t.Errorf("rendered:\n%s\nwant:\n%s", got, want)
	}
}

func TestReadProposal(t *testing.T) {
	t.Parallel()

	p, err := ReadProposal([]byte(`{
	  "groups": [{"name": "merge now", "reason": "green"}],
	  "tasks": [{"task": "FT-1", "group": "merge now", "after": ["FT-2"]}]
	}`))
	if err != nil {
		t.Fatal(err)
	}

	if one := p.GetTasks()[0]; one.GetTask() != "FT-1" || one.GetAfter()[0] != "FT-2" {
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

// The printed list draws each task's bar and lists its merged parts.
func TestRenderDrawsTheBar(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	Render(&buf, &f10v1.Now{
		Tasks: []*f10v1.DayTask{{
			Task: &f10v1.TaskRef{Id: "FT-1", Title: "First"}, Pr: &f10v1.PrRef{Number: 14},
			Progress: &f10v1.Progress{
				Step: "built", Mover: "person", Who: "ann", Move: "review it", Part: 2,
				Parts: []*f10v1.Part{{Number: 11}},
			},
		}},
	}, time.Now())

	for _, want := range []string{"    [■■■□□□] Built · part 2 · ann: review it\n", "    merged parts: #11\n"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("Now lacks %q:\n%s", want, buf.String())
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

	RenderCandidates(&buf, res, false, time.Now())

	want := `candidates
note  no open task is in the status Selected
    Fifth (FT-5)  [■■■□□□] Built · agent: at review  (open PR)
    Eighth (FT-8)  (follow-up of Three quick repairs, high)
    Sixth (FT-6): sent back by you, not today
    and 3 more
1 hidden: --hidden lists them
`
	if got := buf.String(); got != want {
		t.Errorf("rendered:\n%s\nwant:\n%s", got, want)
	}

	buf.Reset()
	RenderCandidates(&buf, res, true, time.Now())

	if got := buf.String(); !strings.Contains(got, "not candidates\n    FT-9  (backlog)\n") {
		t.Errorf("with the hidden ones:\n%s", got)
	}

	rows := MarkHidden([]InputRow{{Task: "ft-9"}, {Task: "FT-5"}}, res)
	if !rows[0].NotCandidate || rows[1].NotCandidate {
		t.Errorf("rows = %+v", rows)
	}

	rows = MarkOff([]InputRow{{Task: "ft-9"}, {Task: "FT-5"}, {Task: "FT-6"}}, &f10v1.Now{Held: []*f10v1.NowHeld{
		{Task: &f10v1.TaskRef{Id: "FT-9"}, PutOff: true}, {Task: &f10v1.TaskRef{Id: "FT-5"}},
	}})
	if rows[0].Off != "put off" || rows[1].Off != "sent back" || rows[2].Off != "" {
		t.Errorf("rows = %+v", rows)
	}

	if got := Candidates(
		res,
	); len(got) != 3 || got[1].Why != "follow-up of Three quick repairs" ||
		got[1].Rule != "related" {
		t.Errorf("as a proposal reads them = %+v", got)
	}
}

// How long ago something was is said as the page says it, with no word for a
// day.
func TestAgo(t *testing.T) {
	t.Parallel()

	now := time.Date(2027, 1, 2, 1, 0, 0, 0, time.UTC)

	for since, want := range map[time.Duration]string{
		20 * time.Second:   "just now",
		6 * time.Minute:    "6 min ago",
		3 * time.Hour:      "3 h ago",
		23 * time.Hour:     "23 h ago",
		24 * time.Hour:     "1 Jan",
		3 * 24 * time.Hour: "30 Dec 2026",
	} {
		if got := ago(now, now.Add(-since)); got != want {
			t.Errorf("%s ago = %q, want %q", since, got, want)
		}
	}
}

// With working days the list says its date, and what an earlier day left.
func TestRenderOnAWorkingDay(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 29, 11, 0, 0, 0, time.UTC)
	window := &f10v1.DayWindow{End: berlin(t, 7), Zone: "Europe/Berlin"}

	n := &f10v1.Now{
		Calendar:      &f10v1.NowCalendar{Date: "2026-12-30", Zone: "Europe/Berlin", Working: true},
		FinishedCount: 1, FinishedSince: timestamppb.New(now),
		Finished: []*f10v1.DayTask{{Task: &f10v1.TaskRef{Id: "FT-1", Title: "First"}}},
		Tasks: []*f10v1.DayTask{
			{Task: &f10v1.TaskRef{Id: "FT-2"}, Must: true, LeftOverSince: "2026-12-29"},
			{Task: &f10v1.TaskRef{Id: "FT-3"}, Must: true, MustSince: "2026-12-29", Window: window, WindowMissed: true},
			{Task: &f10v1.TaskRef{Id: "FT-4"}, Carried: &f10v1.DayCarried{
				From: "2026-12-28", Reason: "users are on", Stage: "ready",
			}},
		},
		Candidates: []*f10v1.DayCandidate{
			{Task: &f10v1.TaskRef{Id: "FT-5"}, PutOff: true, PutOffAt: timestamppb.New(now), BackOn: "2026-12-31"},
			{
				Task: &f10v1.TaskRef{Id: "FT-6"}, PutOff: true, PutOffAt: timestamppb.New(now),
				BackOn: "2027-01-04", DayNamed: true,
			},
		},
	}

	var buf bytes.Buffer

	Render(&buf, n, now)

	want := `Now · Wednesday, 30 December · Europe/Berlin · 3 open tasks
finished today (1): FT-1
 1. FT-2  [must be done today]
    left over since 29 Dec
 2. FT-3  [had to be done on 29 Dec]
    missed its window: before 07:00 Europe/Berlin on 29 Dec
 3. FT-4  []
    put off on 28 Dec: users are on
    then: ready
candidates
    FT-5: put off just now, back on the next working day
    FT-6: put off just now, back on 4 Jan
`
	if got := buf.String(); got != want {
		t.Errorf("printed:\n%s\nwant:\n%s", got, want)
	}

	buf.Reset()

	n.Calendar.Date, n.Calendar.Working, n.Tasks = "2027-01-02", false, nil
	Render(&buf, n, now)

	if head, _, _ := strings.Cut(buf.String(), "\n"); head !=
		"Now · Saturday, 2 January · Europe/Berlin · not a working day · 0 open tasks" {
		t.Errorf("a day off: %s", head)
	}
}

func TestClocks(t *testing.T) {
	t.Parallel()

	if from, to, err := clocks("07:00-09:00", ""); err != nil || from != "07:00" || to != "09:00" {
		t.Errorf("window = %s, %s, %v", from, to, err)
	}

	if from, to, err := clocks("", "07:00"); err != nil || from != "" || to != "07:00" {
		t.Errorf("before = %s, %s, %v", from, to, err)
	}

	for _, bad := range [][2]string{{"07:00", ""}, {"-09:00", ""}, {"07:00-09:00", "10:00"}} {
		if _, _, err := clocks(bad[0], bad[1]); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
}
