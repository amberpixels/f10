package api

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/atlas"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// daysWorld is a few projects on disk, each with its Day sources, and the
// inputs a read of them all takes.
type daysWorld struct {
	t    *testing.T
	base string
	srcs map[string]daySources // by main checkout
	in   daysInputs
	// listing is set while the read runs: only then is a host call a failure
	listing bool
}

func newDaysWorld(t *testing.T) *daysWorld {
	t.Helper()

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	w := &daysWorld{t: t, base: base, srcs: map[string]daySources{}}
	prefix := "example.com/" + t.Name() + "/"

	w.in = daysInputs{
		now:  monday,
		zone: "Europe/Berlin",
		events: func() ([]ledger.Event, error) {
			all, err := ledger.ReadEvents(t.Context(), ledger.Path(t.Context()), ledger.Filter{Kinds: day.Kinds})

			var mine []ledger.Event

			for _, e := range all {
				if strings.HasPrefix(e.Project, prefix) {
					mine = append(mine, e)
				}
			}

			return mine, err
		},
		asks:    func() ([]asks.Ask, error) { return nil, nil },
		roots:   func() ([]string, bool, error) { return nil, false, nil },
		groups:  func() []string { return []string{"work"} },
		members: func([]string) ([]string, []string, error) { return nil, nil, errors.New("no group") },
		where: func(main string) ledger.Place {
			return ledger.Place{Project: prefix + filepath.Base(main), Checkout: main}
		},
		sources: func(place ledger.Place, main string) daySources {
			if src, ok := w.srcs[main]; ok {
				return src
			}

			src, _ := daySrc(t, monday)
			src.place = place

			return src
		},
		outline: func([]atlas.Checkout) (map[string]atlas.Entry, []atlas.Edge, []string) { return nil, nil, nil },
	}

	return w
}

// project makes a project named name with a checkout on disk and rows as
// its saved board. Its host fails the test when asked.
func (w *daysWorld) project(name string, rows ...lookaround.Row) daySources {
	w.t.Helper()

	main := filepath.Join(w.base, name)
	if err := os.MkdirAll(main, 0o755); err != nil {
		w.t.Fatal(err)
	}

	src, _ := daySrc(w.t, monday, rows...)
	src.place = ledger.Place{Project: "example.com/" + w.t.Name() + "/" + name, Checkout: main}
	src.events = func() ([]ledger.Event, error) {
		return ledger.ReadEvents(w.t.Context(), ledger.Path(w.t.Context()),
			ledger.Filter{Project: src.place.Project, Kinds: day.Kinds})
	}
	src.states = func([]int) (map[int]forge.PullState, error) {
		if w.listing {
			w.t.Error("a read of every project's Day asked the host")
		}

		return nil, nil
	}
	w.srcs[main] = src

	return src
}

func (w *daysWorld) list(groups ...string) *f10v1.ListDaysResponse {
	w.t.Helper()

	w.listing = true
	defer func() { w.listing = false }()

	out, err := (&dayService{}).listDays(w.in, groups)
	if err != nil {
		w.t.Fatal(err)
	}

	return out
}

func mustPropose(t *testing.T, src daySources, tasks ...string) {
	t.Helper()

	if _, err := propose(src, proposal(tasks...)); err != nil {
		t.Fatal(err)
	}
}

func dayNames(out *f10v1.ListDaysResponse) string {
	names := make([]string, 0, len(out.GetProjects()))
	for _, p := range out.GetProjects() {
		names = append(names, p.GetName())
	}

	return strings.Join(names, " ")
}

func TestListDaysShowsEveryProjectWithADayAndItsNext(t *testing.T) {
	w := newDaysWorld(t)

	mustPropose(t, w.project("alpha", dayRow("A-1", "One", 1), dayRow("A-2", "Two", 2)), "A-1", "A-2")
	mustPropose(t, w.project("beta", dayRow("B-1", "Uno", 0)), "B-1")
	gamma := w.project("gamma", dayRow("C-1", "Ein", 3))
	mustPropose(t, gamma, "C-1")

	out := w.list()
	if dayNames(out) != "alpha beta gamma" || out.GetDate() != "2026-12-28" || out.GetZone() == "" {
		t.Fatalf("projects = %q on %s", dayNames(out), out.GetDate())
	}

	for i, next := range []string{"A-1", "B-1", "C-1"} {
		p := out.GetProjects()[i]
		if p.GetDay().GetNext() != next || !p.GetDay().GetSaved() || p.GetError() != "" ||
			p.GetCheckout() != filepath.Join(w.base, p.GetName()) {
			t.Errorf(
				"%s = next %q, error %q, checkout %s",
				p.GetName(),
				p.GetDay().GetNext(),
				p.GetError(),
				p.GetCheckout(),
			)
		}
	}

	if got := out.GetProjects()[0].GetDay().GetTasks()[0].GetTask().GetTitle(); got != "One" {
		t.Errorf("the saved board's title = %q", got)
	}

	// a change to one Day is in the next read, with nothing else to update
	if _, err := edit(
		gamma,
		&f10v1.DayEdited{Task: "C-1", Change: &f10v1.DayEdited_Note{Note: "after lunch"}},
	); err != nil {
		t.Fatal(err)
	}

	if got := w.list().GetProjects()[2].GetDay().GetTasks()[0].GetNote(); got != "after lunch" {
		t.Errorf("the edited note = %q", got)
	}
}

func TestListDaysLeavesOutAProjectWithNothingToday(t *testing.T) {
	w := newDaysWorld(t)

	mustPropose(t, w.project("today", dayRow("A-1", "One", 0)), "A-1")

	// its only Day is for another date
	other := w.project("friday", dayRow("B-1", "Uno", 0))
	if _, err := propose(other, &f10v1.DayProposed{
		Day: "2026-12-30", Tasks: []*f10v1.DayItem{{Task: "B-1"}},
	}); err != nil {
		t.Fatal(err)
	}

	if out := w.list(); dayNames(out) != "today" {
		t.Errorf("projects = %q, want today alone", dayNames(out))
	}
}

func TestListDaysShowsAProjectWithOnlyAnOpenAskFirst(t *testing.T) {
	w := newDaysWorld(t)

	mustPropose(t, w.project("alpha", dayRow("A-1", "One", 0)), "A-1")

	waiting := filepath.Join(w.base, "zeta")
	if err := os.MkdirAll(waiting, 0o755); err != nil {
		t.Fatal(err)
	}

	w.in.asks = func() ([]asks.Ask, error) {
		return []asks.Ask{
			{Task: "Z-9", Main: waiting, Text: "1. Merge now? [yes | no]"},
			{Task: "Z-1", Text: "an ask that names no checkout"},
		}, nil
	}

	out := w.list()
	if dayNames(out) != "zeta alpha" {
		t.Fatalf("projects = %q, want the waiting one first", dayNames(out))
	}

	z := out.GetProjects()[0]
	if len(z.GetAsks()) != 1 || z.GetAsks()[0].GetTask() != "Z-9" || z.GetAsks()[0].GetText() == "" ||
		z.GetAsks()[0].GetId() == "" || z.GetDay().GetSaved() {
		t.Errorf("zeta = %v", z)
	}
}

func TestListDaysScope(t *testing.T) {
	w := newDaysWorld(t)

	mustPropose(t, w.project("alpha", dayRow("A-1", "One", 0)), "A-1")
	mustPropose(t, w.project("beta", dayRow("B-1", "Uno", 0)), "B-1")
	mustPropose(t, w.project("gamma", dayRow("C-1", "Ein", 0)), "C-1")

	// the roots are links, as a directory of symlinks to the checkouts is
	links := filepath.Join(w.base, "links")
	if err := os.MkdirAll(links, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(w.base, "alpha"), filepath.Join(links, "a")); err != nil {
		t.Fatal(err)
	}

	w.in.roots = func() ([]string, bool, error) { return []string{filepath.Join(links, "a")}, true, nil }
	w.in.watched = []string{filepath.Join(w.base, "gamma")}

	if out := w.list(); dayNames(out) != "alpha gamma" {
		t.Errorf("under the roots and watched = %q, want alpha gamma", dayNames(out))
	}

	w.in.members = func(names []string) ([]string, []string, error) {
		if len(names) != 1 || names[0] != "work" {
			return nil, nil, errors.New(`no group "` + names[0] + `" in board.md (declared: work)`)
		}

		return []string{filepath.Join(w.base, "beta")}, []string{"example.com/" + t.Name() + "/gamma"}, nil
	}

	out := w.list("work")
	if dayNames(out) != "beta gamma" || len(out.GetGroups()) != 1 || out.GetGroups()[0] != "work" {
		t.Errorf("the group = %q, groups %v", dayNames(out), out.GetGroups())
	}

	_, err := (&dayService{}).listDays(w.in, []string{"nope"})
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "nope") {
		t.Errorf("an unknown group = %v", err)
	}
}

func TestListDaysKeepsAProjectWhoseCheckoutIsGone(t *testing.T) {
	w := newDaysWorld(t)

	mustPropose(t, w.project("alpha", dayRow("A-1", "One", 0)), "A-1")
	mustPropose(t, w.project("moved", dayRow("B-1", "Uno", 0)), "B-1")

	if err := os.RemoveAll(filepath.Join(w.base, "moved")); err != nil {
		t.Fatal(err)
	}

	var outlined []string

	w.in.outline = func(shown []atlas.Checkout) (map[string]atlas.Entry, []atlas.Edge, []string) {
		for _, c := range shown {
			outlined = append(outlined, c.Name)
		}

		return nil, nil, nil
	}

	out := w.list()
	if dayNames(out) != "alpha moved" {
		t.Fatalf("projects = %q", dayNames(out))
	}

	gone := out.GetProjects()[1]
	if !strings.Contains(gone.GetError(), "is gone") || gone.GetDay().GetNext() != "B-1" {
		t.Errorf("the gone project = error %q, next %q", gone.GetError(), gone.GetDay().GetNext())
	}

	if out.GetProjects()[0].GetError() != "" || strings.Join(outlined, " ") != "alpha" {
		t.Errorf("alpha's error = %q, outlined %v", out.GetProjects()[0].GetError(), outlined)
	}
}

func TestListDaysTakesRolesAndLinksFromTheAtlas(t *testing.T) {
	w := newDaysWorld(t)

	mustPropose(t, w.project("lib", dayRow("A-1", "One", 0)), "A-1")
	mustPropose(t, w.project("app", dayRow("B-1", "Uno", 0)), "B-1")

	id := func(name string) string { return "example.com/" + t.Name() + "/" + name }

	w.in.outline = func(shown []atlas.Checkout) (map[string]atlas.Entry, []atlas.Edge, []string) {
		entries := map[string]atlas.Entry{}

		for _, c := range shown {
			if c.Name == "lib" {
				entries[c.Main] = atlas.Entry{Role: "Go library", Status: "stable"}
			}
		}

		return entries, []atlas.Edge{
			{From: id("app"), To: id("lib"), Kind: "depends", Dev: true},
			{From: id("app"), To: id("lib"), Kind: "link", Relation: "plugin for"},
		}, []string{"app: a manifest did not read, so its depends edges are left out"}
	}

	out := w.list()

	lib := out.GetProjects()[1]
	if lib.GetName() != "lib" || lib.GetRole() != "Go library" || lib.GetStatus() != "stable" ||
		out.GetProjects()[0].GetRole() != "" {
		t.Errorf("roles = %v", out.GetProjects())
	}

	if len(out.GetLinks()) != 2 || out.GetLinks()[0].GetRelation() != "dev" ||
		out.GetLinks()[1].GetRelation() != "plugin for" || out.GetLinks()[0].GetFrom() != id("app") ||
		out.GetLinks()[0].GetTo() != id("lib") {
		t.Errorf("links = %v", out.GetLinks())
	}

	if len(out.GetNotes()) != 1 {
		t.Errorf("notes = %v", out.GetNotes())
	}
}

func TestOutlineOfABrokenAtlasIsANoteNotAFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	dir := filepath.Join(home, ".f10")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	body := "---\nprojects:\n  gears:\n    status: shiny\n---\n"
	if err := os.WriteFile(filepath.Join(dir, atlas.DeclaredFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	entries, edges, notes := outline(t.Context(), []atlas.Checkout{{Main: t.TempDir(), Name: "gears"}})
	if entries != nil || edges != nil || len(notes) != 1 ||
		!strings.Contains(notes[0], "roles and links are left out") {
		t.Errorf("outline = %v, %v, %v", entries, edges, notes)
	}
}

// With no target, a project's sources come from its row's place alone: no
// git runs, which a PATH with no git in it proves.
func TestListDaysSourcesRunNoGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	s := &dayService{}
	place := ledger.Place{Project: "example.com/" + t.Name(), Checkout: t.TempDir()}
	src := s.sourcesOf(t.Context(), place, place.Checkout, nil)
	src.now = monday

	src.remember(ledger.TaskRef{ID: "A-1", Title: "One"})
	mustPropose(t, src, "A-1")

	d := mustDay(t, s, src, "2026-12-28")
	if dayIDs(d) != "A-1" || d.GetNext() != "A-1" {
		t.Errorf("day = %q, next %q", dayIDs(d), d.GetNext())
	}

	if _, err := src.states([]int{1}); err == nil {
		t.Error("sources with no target reached the host")
	}
}

// A project whose Day rows came from two checkouts, one moved or cloned
// twice, is one row, at the checkout of its newest row.
func TestListDaysShowsAProjectWithTwoCheckoutsOnce(t *testing.T) {
	w := newDaysWorld(t)

	old := w.project("old", dayRow("A-1", "One", 0))
	mustPropose(t, old, "A-1")

	moved := w.project("new", dayRow("A-1", "One", 0))
	moved.place.Project = old.place.Project
	moved.events = old.events
	w.srcs[moved.place.Checkout] = moved

	if _, err := edit(moved, &f10v1.DayEdited{Task: "A-1", Change: &f10v1.DayEdited_Note{Note: "moved"}}); err != nil {
		t.Fatal(err)
	}

	if err := os.RemoveAll(filepath.Join(w.base, "old")); err != nil {
		t.Fatal(err)
	}

	// an ask from the checkout lands on the one row
	w.in.asks = func() ([]asks.Ask, error) {
		return []asks.Ask{{Task: "A-1", Main: filepath.Join(w.base, "new"), Text: "1. Merge? [yes | no]"}}, nil
	}

	out := w.list()
	if dayNames(out) != "new" {
		t.Fatalf("projects = %q, want the newest checkout alone", dayNames(out))
	}

	p := out.GetProjects()[0]
	if p.GetError() != "" || p.GetDay().GetNext() != "A-1" || len(p.GetAsks()) != 1 {
		t.Errorf("the project = error %q, next %q, asks %v", p.GetError(), p.GetDay().GetNext(), p.GetAsks())
	}
}

// A main checkout is placed with git once, however often the page reads.
func TestPlaceOfAsksGitOnce(t *testing.T) {
	s := &dayService{}
	main := t.TempDir()

	first := s.placeOf(t.Context(), main)
	if first.Project == "" {
		t.Fatal("a directory has no place")
	}

	// with no git to run, the second read can only be the kept one
	t.Setenv("PATH", t.TempDir())

	if again := s.placeOf(t.Context(), main); again != first {
		t.Errorf("the second read = %+v, want the kept %+v", again, first)
	}
}
