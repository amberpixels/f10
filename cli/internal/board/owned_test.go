package board

import (
	"io"
	"slices"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/target"
)

// With no people map, the tracker name on a row whose request the reader
// authored is the reader's, so a task that carries it alone is theirs too.
func TestOwnedKnowsTheReaderByTheirRequests(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	f := lookaround.Facts{
		Prefix: "FT", Viewer: "ana-l", Assignees: lookaround.AssigneeNames,
		Tasks: []lookaround.Task{
			{ID: "FT-1", Title: "one", Assignee: "Ana Lima"},
			{ID: "FT-2", Title: "two", Assignee: "Ana Lima"},
			{ID: "FT-3", Title: "three", Assignee: "Ben Kay"},
		},
		PRs: []lookaround.PR{
			{Number: 11, Title: "FT-1: one", Status: forge.Open, Author: "ana-l", Head: "FT-1/one"},
			{Number: 13, Title: "FT-3: three", Status: forge.Open, Author: "benk", Head: "FT-3/three"},
		},
	}
	b := lookaround.Derive(f, now, now.Add(-time.Hour))
	mine, known := Owned(t.Context(), b)

	var got []string
	for i, r := range b.Rows {
		if mine[i] {
			got = append(got, r.Key)
		}
	}
	slices.Sort(got)

	if !known || !slices.Equal(got, []string{"FT-1", "FT-2"}) {
		t.Errorf("mine = %v (known %v), want FT-1 and FT-2", got, known)
	}
}

// The pool holds assignees alone, so it takes the reader's name from the
// rows, and says when nothing gives one.
func TestThePoolKnowsTheReadersName(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	f := lookaround.Facts{
		Prefix: "FT", Viewer: "ana-l", Assignees: lookaround.AssigneeNames,
		Tasks: []lookaround.Task{{ID: "FT-1", Title: "one", Assignee: "Ana Lima"}},
		PRs: []lookaround.PR{
			{Number: 11, Title: "FT-1: one", Status: forge.Open, Author: "ana-l", Head: "FT-1/one"},
		},
	}

	p := poolFor(f, now, now, nil, "")
	if !p.Known || !p.Own("ana lima") || p.Own("Ben Kay") || p.Unnamed != nil {
		t.Errorf("learned: %+v", p)
	}

	// with the request gone nothing names the reader
	f.PRs = nil
	if p := poolFor(
		f,
		now,
		now,
		nil,
		"ana@x.example",
	); p.Own("Ana Lima") || p.Unnamed == nil ||
		p.Unnamed.Login != "ana-l" {
		t.Errorf("not learned: %+v", p)
	}

	// a checkout with no host knows the reader by their email alone
	f.Viewer = ""
	if p := poolFor(
		f,
		now,
		now,
		nil,
		"ana@x.example",
	); !p.Known || p.Unnamed == nil ||
		p.Unnamed.Email != "ana@x.example" {
		t.Errorf("an email alone: %+v", p)
	}

	people := []lookaround.Person{{Name: "ana", Tracker: "Ana Lima", Emails: []string{"ana@x.example"}}}
	if p := poolFor(f, now, now, people, "ana@x.example"); !p.Own("Ana Lima") || p.Unnamed != nil {
		t.Errorf("mapped: %+v", p)
	}

	// a tracker of logins needs no name
	f.Assignees = lookaround.AssigneeLogins
	if p := poolFor(f, now, now, nil, "ana@x.example"); p.Unnamed != nil {
		t.Errorf("host issues: %+v", p)
	}
}

// A tracker kept as files names people in free text, as a driver's does,
// and the host's issues name a login.
func TestInputsSayWhatAnAssigneeIs(t *testing.T) {
	for kind, want := range map[facts.TrackerKind]string{
		facts.TrackerFiles: lookaround.AssigneeNames, facts.TrackerGitHub: lookaround.AssigneeLogins,
	} {
		dir := t.TempDir()
		tg := &target.Target{
			Dir: dir, Layout: &layout.Layout{MainRoot: dir, CheckoutRoot: dir},
			Effective: &facts.Effective{TrackerKind: kind}, Probes: &probe.Probes{},
		}

		if got := inputs(t.Context(), tg, io.Discard, time.Time{}, false).Assignees; got != want {
			t.Errorf("%s: assignees = %q, want %q", kind, got, want)
		}
	}
}

// The changes page marks the reader's changes as Today does: their own, one
// nobody is named on, and a teammate's they took over, finished or not. The
// saved board gives the tracker name and the worktree a feed lacks.
func TestChangesOfTheReader(t *testing.T) {
	who := func(author, person string) lookaround.Who { return lookaround.Who{Author: author, Person: person} }
	b := lookaround.Board{Viewer: "ana-l", Feed: &lookaround.Feed{Rows: []lookaround.FeedRow{
		{Key: "FT-1", Who: who("ana-l", "ana-l")},
		{Key: "FT-2", Who: who("", "Ana Lima"), Task: &lookaround.Task{ID: "FT-2", Assignee: "Ana Lima"}},
		{Key: "FT-3", Who: who("benk", "benk")},
		{Key: "FT-4", Who: who("benk", "benk")},
		{Key: "FT-5", Who: who("benk", "benk")},
		{Key: "FT-6"},
		{Key: "FT-7"},
		{Key: "FT-8", Who: who("benk", "benk")},
		{Key: "FT-9", Who: who("benk", "benk")},
		{Key: "#12", Who: who("benk", "benk")},
	}}}
	saved := lookaround.Board{Reader: lookaround.Reader{Name: "Ana Lima", Settled: true}, Rows: []lookaround.Row{
		{Key: "FT-4", Where: lookaround.Where{Worktree: "/code/app.FT-4"}}, // taken over
		{
			Key: "FT-7",
			Who: who("benk", "benk"),
		}, // a teammate's, though the feed names nobody
		{Key: "FT-8", In: "FT-4"}, // rides in what was taken over
		{Key: "FT-9"},             // the saved board calls it the reader's
	}}

	mine := changesOf(b, saved, []bool{false, false, false, true}, map[string]bool{"FT-5": true}, "")

	var got []string
	for i, r := range b.Feed.Rows {
		if mine[i] {
			got = append(got, r.Key)
		}
	}

	if want := []string{"FT-1", "FT-2", "FT-4", "FT-5", "FT-6", "FT-8", "FT-9"}; !slices.Equal(got, want) {
		t.Errorf("mine = %v, want %v", got, want)
	}
}
