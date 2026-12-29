package drivestore

import (
	"testing"

	"github.com/amberpixels/f10/cli/internal/ui"
)

// Only a task halted on its own takes the request: a working task and one
// halted on its base are answered as such, and their rows stay as they were.
func TestAskBackAnswersByTheRowsHalt(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	rec := &Record{Tasks: []Task{
		{ID: "FT-1", Outcome: &Outcome{Row: "halted at judge", Code: ui.ExitHalted}},
		{ID: "FT-2", Outcome: &Outcome{Row: "halted: base FT-1 halted", Code: ui.ExitHalted, Base: "FT-1"}},
		{ID: "FT-3"},
		{ID: "FT-4", Outcome: &Outcome{Row: "asked at ship", Code: ui.ExitAsk}},
	}}

	if err := Create(root, rec); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		id   string
		want AskedBack
		base string
	}{
		{"FT-1", TakenBack, ""},
		{"FT-2", HaltedOnBase, "FT-1"},
		{"FT-3", NotHalted, ""},
		{"FT-4", NotHalted, ""},
		{"FT-9", NotHalted, ""},
	} {
		got, base, err := AskBack(root, rec.Number, []string{"other", tc.id})
		if err != nil || got != tc.want || base != tc.base {
			t.Errorf("AskBack(%s) = %v, %q, %v, want %v, %q", tc.id, got, base, err, tc.want, tc.base)
		}
	}

	after, err := Read(root, rec.Number)
	if err != nil {
		t.Fatal(err)
	}

	for i, want := range []bool{true, false, false, false} {
		if after.Tasks[i].Resume != want {
			t.Errorf("%s: resume = %v, want %v", after.Tasks[i].ID, after.Tasks[i].Resume, want)
		}
	}
}
