package flow

import (
	"slices"
	"testing"
)

// What stands before an entry decides its words: which judge it is, and
// whether a pr opens the request.
func TestWordsAt(t *testing.T) {
	f := Of([]string{
		"plan", "judge", "implement", "pr", "review:local", "judge", "pr", "docs", "deploy:prod[ship it]", "finish",
	})
	want := []Words{
		{"Plan", "Planning"},
		{"Judge the plan", "Judging the plan"},
		{"Build", "Building"},
		{"Open the PR", "Opening the PR"},
		{"Review", "Reviewing"},
		{"Judge the change", "Judging the change"},
		{"Update the PR", "Updating the PR"},
		{"docs", "At docs"},
		{"ship it", "At ship it"},
		{"Finish", "Finishing"},
	}

	got := make([]Words, len(f))
	for i := range f {
		got[i] = f.WordsAt(i)
	}

	if !slices.Equal(got, want) {
		t.Errorf("words = %v, want %v", got, want)
	}
}

// A step f10 ships and nobody named would show by its key.
func TestEveryStepAFlowMayNameHasWords(t *testing.T) {
	for name, class := range Steps {
		if _, ok := steps[name]; !ok && class == EntryStep {
			t.Errorf("%s has no words", name)
		}
	}
}
