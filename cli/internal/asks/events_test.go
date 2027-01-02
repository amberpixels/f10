package asks

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
)

// An answered ask's row carries the ask's labels, so a stream narrowed to a
// project can match the answer as it matches the raise.
func TestAnsweredRowCarriesTheLabels(t *testing.T) {
	dir := t.TempDir()

	a, _, err := Raise(
		dir, Ask{Task: "FT-7", Root: "/src/l/.f10", Main: "/src/l", Text: "1. Go? [yes | no]"}, time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Claim(dir, a.Key(), ByAsks, "yes", false, time.Now()); err != nil {
		t.Fatal(err)
	}

	tail := ledger.OpenTail(ledger.Path(t.Context()))
	t.Cleanup(func() { _ = tail.Close() })

	page, err := tail.After(t.Context(), "", ledger.Narrow{Task: "FT-7", Kinds: []string{ledger.AskAnswered}})
	if err != nil || len(page.Rows) != 1 {
		t.Fatalf("answered rows = %+v, %v; want one", page.Rows, err)
	}

	p, err := ledger.Decode[*ledger.AskAnsweredPayload](page.Rows[0].Event)
	if err != nil || p.GetLabels()["main"] != "/src/l" || p.GetLabels()["task"] != "FT-7" {
		t.Errorf("labels = %v, %v; want the ask's", p.GetLabels(), err)
	}
}

// The background goes beside the questions, a sentence each.
func TestMessageCarriesTheBackground(t *testing.T) {
	t.Parallel()

	a := Ask{Task: "FT-1", Text: "1. Merge now?", Context: "The checks are green. Log: https://x.io/a.b"}
	if got := Message(
		a,
	).GetContext(); len(got) != 2 || got[0] != "The checks are green." ||
		got[1] != "Log: https://x.io/a.b" {
		t.Errorf("context = %q", got)
	}

	if got := Message(Ask{Task: "FT-1", Text: "1. Merge now?"}).GetContext(); len(got) != 0 {
		t.Errorf("no context = %q", got)
	}
}

// An option is cut once, where the ask is parsed. One stored without its
// parts is shown whole.
func TestAnOptionsHintIsKeptApart(t *testing.T) {
	t.Parallel()

	parsed := Parse("1. Merge? [merge now - the app is empty - for a while | wait | - odd] 2. Go on? [yes | no]")

	m := Message(Ask{Task: "FT-1", Questions: parsed}).GetQuestions()
	if len(m) != 2 || len(m[0].GetChoices()) != 3 || len(m[1].GetChoices()) != 0 {
		t.Fatalf("questions = %v", m)
	}

	for i, want := range []Choice{{"merge now", "the app is empty - for a while"}, {"wait", ""}, {"- odd", ""}} {
		c := m[0].GetChoices()[i]
		if c.GetLabel() != want.Label || c.GetHint() != want.Hint || c.GetValue() != m[0].GetOptions()[i] {
			t.Errorf("choice %d = %v, want %+v", i, c, want)
		}
	}

	for _, v := range []string{"a", "1", "merge now - the app is empty - for a while"} {
		if got, err := Resolve(parsed[0], v); err != nil || got != parsed[0].Options[0] {
			t.Errorf("Resolve(%q) = %q, %v", v, got, err)
		}
	}

	old := Question{N: 1, Options: []string{"merge now - it deploys", "wait"}}
	if c := Message(Ask{Questions: []Question{old}}).GetQuestions()[0].GetChoices(); len(c) != 0 {
		t.Errorf("a question from before got choices %v", c)
	}

	if old.Choice(0) != (Choice{Label: "merge now - it deploys"}) {
		t.Errorf("a question from before is drawn %+v", old.Choice(0))
	}
}
