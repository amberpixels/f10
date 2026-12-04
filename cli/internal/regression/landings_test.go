package regression

import (
	"slices"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

// A commit names a task by its subject's first word, a Task: or Change:
// trailer, or a whole line the query lists; a mention anywhere else does not.
func TestTaskLandings(t *testing.T) {
	r := gitxtest.Init(t, t.TempDir(), "main")
	r.Commit("2026-01-01T00:00:00Z", "a", "1", "FT-533: Make the CLI a client (#553)")
	r.Commit("2026-01-02T00:00:00Z", "b", "1", "FT-99: unrelated (#500)\n\nFT-531 is mentioned here")
	r.Commit("2026-01-03T00:00:00Z", "c", "1", "Refresh docs\n\nTask: FT-531")
	r.Commit("2026-01-04T00:00:00Z", "d", "1", "Fix FT-531 typo")
	r.Commit("2026-01-05T00:00:00Z", "e", "1", "Tidy the docs\n\nChange: FT-9.2")
	r.Commit("2026-01-06T00:00:00Z", "f", "1", "Merge branch 'GH-1'\n\nCloses #7")

	subjects := func(q LandingQuery) []string {
		var out []string
		for _, l := range TaskLandings(t.Context(), r.Dir, "main", q) {
			out = append(out, l.Subject)
		}

		return out
	}

	got := subjects(LandingQuery{Prefix: "FT", IDs: map[string]bool{"FT-531": true, "FT-533": true}})
	if want := []string{"Refresh docs", "FT-533: Make the CLI a client (#553)"}; !slices.Equal(got, want) {
		t.Errorf("FT-531, FT-533 = %q, want %q", got, want)
	}

	if got := subjects(LandingQuery{Prefix: "FT", IDs: map[string]bool{"FT-9": true}}); len(got) != 1 {
		t.Errorf("FT-9 by Change: FT-9.2 = %q, want one", got)
	}

	if got := subjects(LandingQuery{Prefix: "FT", IDs: map[string]bool{"FT-7": true}}); got != nil {
		t.Errorf("a task nothing names landed in %q", got)
	}

	byLine := LandingQuery{Prefix: "GH", IDs: map[string]bool{"GH-2": true}, Lines: []string{"Closes #7"}}
	if got := subjects(byLine); len(got) != 1 {
		t.Errorf("by closing line = %q, want the merge", got)
	}
}
