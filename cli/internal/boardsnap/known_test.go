package boardsnap

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// A finished task leaves the tracker's list and takes its assignee along,
// so the name learned from it is kept past the reader's last open request.
func TestTheLearnedNameOutlivesTheRequest(t *testing.T) {
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	backlog := lookaround.Task{ID: "FT-2", Title: "two", Assignee: "Ana Lima"}
	pr := func(n int, id, author, status string) lookaround.PR {
		return lookaround.PR{
			Number: n, Title: id + ": x", Status: status, Author: author, Head: id + "/x", MergedAt: at,
		}
	}

	morning := lookaround.Facts{
		Prefix: "FT", Viewer: "ana-l", Assignees: lookaround.AssigneeNames,
		Tasks: []lookaround.Task{{ID: "FT-1", Title: "one", Assignee: "Ana Lima"}, backlog},
		PRs:   []lookaround.PR{pr(11, "FT-1", "ana-l", forge.Open)},
	}
	first := Merge(morning, at, Snapshot{}, false)

	evening := morning
	evening.Tasks = []lookaround.Task{backlog}
	evening.PRs = []lookaround.PR{pr(11, "FT-1", "ana-l", forge.Merged)}

	name := func(f lookaround.Facts) string { return lookaround.Derive(f, at, at.Add(-time.Hour)).Reader.Name }

	second := Merge(evening, at, first, true)
	if got := name(second.Facts); got != "Ana Lima" {
		t.Errorf("after the merge the reader is %q, want Ana Lima", got)
	}

	// the map wins over what was kept
	mapped := second.Facts
	mapped.People = []lookaround.Person{{Name: "zed", Tracker: "Ana Lima"}}

	if got := name(mapped); got != "" {
		t.Errorf("a name the map gives away is kept: %q", got)
	}

	// another login authoring under it, or another reader, ends it
	contested := evening
	contested.PRs = []lookaround.PR{pr(12, "FT-2", "benk", forge.Open)}

	other := evening
	other.Viewer = "benk"

	for what, f := range map[string]lookaround.Facts{"contested": contested, "another login": other} {
		if got := name(Merge(f, at, second, true).Facts); got != "" {
			t.Errorf("%s: the reader is %q, want none", what, got)
		}
	}
}
