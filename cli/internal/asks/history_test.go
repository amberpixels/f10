package asks

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/state"
)

// answered raises text for the task at asked and answers it a minute later.
func answered(t *testing.T, dir, text, by string, asked time.Time) Ask {
	t.Helper()

	a := sample("/r")
	a.Text, a.AskedAt = text, asked

	raised, _, err := Raise(dir, a, asked)
	if err != nil {
		t.Fatal(err)
	}

	got, err := Claim(dir, raised.Key(), by, "1. yes", false, asked.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func texts(list []Ask) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.Text)
	}

	return out
}

func same(t *testing.T, what string, got []Ask, want ...string) {
	t.Helper()

	have := texts(got)
	if len(have) != len(want) {
		t.Fatalf("%s = %q, want %q", what, have, want)
	}

	for i := range want {
		if have[i] != want[i] {
			t.Fatalf("%s = %q, want %q", what, have, want)
		}
	}
}

// Every answer of a task is kept, past the week its newest one is.
func TestHistoryKeepsEveryAnswer(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()
	old := now.Add(-30 * 24 * time.Hour)

	first := answered(t, dir, "1. first? [yes | no]", ByPane, old)
	answered(t, dir, "1. second? [yes | no]", ByAPI, now.Add(-2*time.Hour))
	answered(t, dir, "1. third? [yes | no]", ByCancelled, now.Add(-time.Hour))

	got, err := History(dir, "/r", now.Add(-3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	same(t, "today", got, "1. second? [yes | no]", "1. third? [yes | no]")

	if got[1].By != ByCancelled {
		t.Errorf("a stopped batch's question reads as answered %s", got[1].By)
	}

	Prune(dir, now.Add(20*24*time.Hour))

	if left, _ := Answered(dir, time.Time{}); len(left) != 0 {
		t.Errorf("answered after the prune = %q", texts(left))
	}

	same(t, "the task's", TaskHistory(dir, "/r", first.Task),
		"1. third? [yes | no]", "1. second? [yes | no]", "1. first? [yes | no]")

	if other, _ := History(dir, "/other", time.Time{}); len(other) != 0 {
		t.Errorf("another project lists %q", texts(other))
	}
}

// An answer that could not be sent was never given.
func TestHistoryDropsAReopenedAnswer(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	a := answered(t, dir, "1. go? [yes | no]", ByAPI, time.Now())

	if _, err := Reopen(dir, a.Key()); err != nil {
		t.Fatal(err)
	}

	same(t, "history", TaskHistory(dir, "/r", a.Task))
}

// A delivery is recorded on the answer it is of, and not on a newer one.
func TestMarkDeliveredFindsItsAnswer(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()
	first := answered(t, dir, "1. first? [yes | no]", ByAPI, now.Add(-2*time.Hour))
	second := answered(t, dir, "1. second? [yes | no]", ByAPI, now.Add(-time.Hour))

	if err := MarkDelivered(dir, first.Key(), first.AskedAt, now); err != nil {
		t.Fatal(err)
	}

	got := TaskHistory(dir, "/r", first.Task)
	if !got[0].DeliveredAt.IsZero() || !got[1].DeliveredAt.Equal(now) {
		t.Fatalf("delivered: second %v, first %v", got[0].DeliveredAt, got[1].DeliveredAt)
	}

	if err := MarkDelivered(dir, second.Key(), second.AskedAt, now); err != nil {
		t.Fatal(err)
	}

	if a, _, _ := Get(dir, second.Key()); !a.DeliveredAt.Equal(now) {
		t.Error("the newest answer is not marked")
	}
}

func TestGivenSplitsTheAnswer(t *testing.T) {
	t.Parallel()

	two := "1. Merge now? [yes | wait] 2. Which port?"

	for _, c := range []struct {
		text, answer string
		want         map[int]string
	}{
		{"1. Merge now? [yes | wait]", "1. wait", map[int]string{1: "wait"}},
		{two, "1. yes 2. 8080", map[int]string{1: "yes", 2: "8080"}},
		{"1. Why?", "1. it broke 2. times", map[int]string{1: "it broke 2. times"}},
		{two, "do neither", nil},
		{two, "1. yes", nil},
		{two, "", nil},
	} {
		got := Given(Ask{Questions: Parse(c.text), Answer: c.answer})
		if len(got) != len(c.want) {
			t.Errorf("Given(%q) = %v, want %v", c.answer, got, c.want)

			continue
		}

		for n, v := range c.want {
			if got[n] != v {
				t.Errorf("Given(%q)[%d] = %q, want %q", c.answer, n, got[n], v)
			}
		}
	}
}

// A question closes with no answer once none can reach its agent.
func TestSettleClosesWhatNobodyCanAnswer(t *testing.T) {
	t.Parallel()

	asked := time.Now().Add(-time.Hour).Truncate(time.Second)
	wt := t.TempDir()
	text := "1. go? [yes | no]"

	holding := &state.Run{
		Session: "s1",
		Root:    wt,
		Task:    "FT-1",
		Ship:    "blocked",
		Ask:     text,
		AskAt:   asked,
		Updated: asked,
	}
	moved := &state.Run{Session: "s1", Root: wt, Task: "FT-1", Ship: "running", Updated: asked.Add(time.Minute)}
	other := &state.Run{Session: "s2", Root: wt, Task: "FT-1", Ship: "running", Updated: asked.Add(time.Minute)}
	elsewhere := &state.Run{Root: t.TempDir(), Task: "FT-2", Ship: "running", Updated: asked.Add(time.Minute)}

	unknown := func(Ask) (bool, bool) { return false, false }
	there := func(Ask) (bool, bool) { return true, true }
	closed := func(Ask) (bool, bool) { return false, true }

	for name, c := range map[string]struct {
		runs  []*state.Run
		pane  Pane
		drive int
		skill string
		gone  bool
	}{
		"its run holds it":                       {runs: []*state.Run{holding}, pane: unknown},
		"its agent went on":                      {runs: []*state.Run{moved, elsewhere}, pane: there, gone: true},
		"a batch's agent went on":                {runs: []*state.Run{moved}, pane: unknown, drive: 3, gone: true},
		"another session went on, its own holds": {runs: []*state.Run{other, holding}, pane: unknown},
		"a batch's, another session went on":     {runs: []*state.Run{other}, pane: unknown, drive: 3},
		"its run is gone":                        {runs: []*state.Run{elsewhere}, pane: unknown, gone: true},
		"its run is gone, its pane is there":     {pane: there},
		"its pane closed":                        {runs: []*state.Run{holding}, pane: closed, gone: true},
		"a batch outlives its run":               {pane: closed, drive: 3},
		"finish's own question, no run asked":    {runs: []*state.Run{moved}, pane: closed, drive: 3, skill: "finish"},
	} {
		dir := t.TempDir()
		a := Ask{
			Task:     "FT-1",
			Root:     "/r",
			Worktree: wt,
			Text:     text,
			AskedAt:  asked,
			Session:  "s1",
			Drive:    c.drive,
			Skill:    c.skill,
		}

		if _, _, err := Raise(dir, a, asked); err != nil {
			t.Fatal(err)
		}

		Settle(dir, "/r", c.runs, c.pane, time.Now())

		if open, _ := Open(dir); (len(open) == 0) != c.gone {
			t.Errorf("%s: open = %d", name, len(open))
		}

		if h := TaskHistory(dir, "/r", "FT-1"); len(h) != 0 {
			t.Errorf("%s: a question nobody answered is in the history", name)
		}
	}
}
