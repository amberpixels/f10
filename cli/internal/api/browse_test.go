package api

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
)

// browsed is a project with a file of each sort, the first the newest.
type browsed struct {
	dir  string
	root storage.Root
	s    *artifactService
}

const audited = "# Audit\n\nwindow: since v1\nhead: abc1234\n\n## Verdict\n\nFine.\n\n## Bugs - none\n\n## Phases - none\n"

func browsedAt(t *testing.T) browsed {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "widgets")
	repo := gitxtest.Init(t, dir, "main")
	write(t, filepath.Join(dir, ".f10", "instructions", "project.md"),
		"---\ntracker:\n  kind: github\n  id: FT-###\n---\n# demo\n")
	repo.Commit("2026-12-28T10:00:00", "a.txt", "a", "first")

	b := browsed{dir: dir, root: storage.InRepo(dir), s: &artifactService{sup: &fakeSup{}, kinds: taskfiles.All()}}
	now := time.Now()

	for i, f := range []struct{ path, body string }{
		{b.root.Plan("FT-1"), "Roles: an architect\n# FT-1: Sort the harbor list\n"},
		{filepath.Join(b.root.Reviews("FT-2"), "1.md"), "task: FT-2\nround: 1\nverdict: findings\n\n## Findings\n\n### 1.1 A\nverdict: fix\n"},
		{filepath.Join(b.root.Verdicts("FT-T3"), "1.md"), "subject: task FT-T3\nverdict: stop\n"},
		{b.root.DebugBrief("the-page-hangs"), "reproduction: full\nconfidence: confirmed\n"},
		{filepath.Join(b.root.Demo("FT-2"), storage.DemoHTML), "<img src=a.png>"},
		{filepath.Join(b.root.Explains(), "fares.md"), "# How a fare is picked\n\nText\n"},
		{filepath.Join(b.root.Path(), "audits", "autumn.md"), audited},
		{filepath.Join(b.root.Archive(), "FT-4.md"), "no heading"},
		{filepath.Join(b.root.Archive(), "FT-5.md"), "# FT-5 - Sort the quays\n"},
	} {
		write(t, f.path, f.body)

		at := now.Add(-time.Duration(i) * time.Minute)
		if err := os.Chtimes(f.path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	write(t, filepath.Join(b.root.Transient(), "003-a-local-idea.md"), "---\nstatus: open\n---\n# A local idea\n")
	ledger.RememberRefs(t.Context(), ledger.Where(t.Context(), dir).Project,
		ledger.TaskRef{ID: "FT-2", Title: "Show the delays"})

	return b
}

func (b browsed) list(t *testing.T, req *f10v1.BrowseArtifactsRequest) ([]string, int32) {
	t.Helper()

	req.Project = b.dir

	res, err := b.s.BrowseArtifacts(t.Context(), connect.NewRequest(req))
	if err != nil {
		t.Fatal(err)
	}

	var out []string
	for _, a := range res.Msg.GetArtifacts() {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s|%s|%s", a.GetLabel(), a.GetTitle(), a.GetTask().GetId())))
	}

	return out, res.Msg.GetTotal()
}

func TestBrowseArtifacts(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "ledger.db"))

	b := browsedAt(t)
	all := []string{
		"Plan|Sort the harbor list|FT-1", "Review round 1|Show the delays|FT-2", "Verdict|A local idea|FT-T3",
		"Debug brief|the-page-hangs|", "Demo report|Show the delays|FT-2", "Explain|How a fare is picked|",
		"Audit|since v1|", "Plan||FT-4", "Plan|Sort the quays|FT-5",
	}

	if got, total := b.list(t, &f10v1.BrowseArtifactsRequest{}); !slices.Equal(got, all) || total != 9 {
		t.Errorf("listed %d\n%s\nwant\n%s", total, strings.Join(got, "\n"), strings.Join(all, "\n"))
	}

	if got, total := b.list(t, &f10v1.BrowseArtifactsRequest{Limit: 2}); len(got) != 2 || total != 9 {
		t.Errorf("a limit of 2 gave %v of %d", got, total)
	}

	for _, c := range []struct {
		filter, query string
		want          []int
	}{
		{"plan", "", []int{0, 7, 8}},
		{"findings", "", []int{1}},
		{"demo", "", []int{4}},
		{"explain", "", []int{5}},
		{"audit", "", []int{6}},
		{"other", "", []int{2, 3}},
		{"", "DELAYS show", []int{1, 4}},
		{"", "ft-2 review", []int{1}},
		{"", "verdict", []int{2}},
		{"plan", "harbor", []int{0}},
		{"", "nothing like it", nil},
	} {
		var want []string
		for _, i := range c.want {
			want = append(want, all[i])
		}

		if got, _ := b.list(
			t,
			&f10v1.BrowseArtifactsRequest{Filter: c.filter, Query: c.query},
		); !slices.Equal(
			got,
			want,
		) {
			t.Errorf("filter %q, query %q: %v, want %v", c.filter, c.query, got, want)
		}
	}

	if _, err := b.s.BrowseArtifacts(t.Context(), connect.NewRequest(&f10v1.BrowseArtifactsRequest{
		Project: b.dir, Filter: "sketch",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("an unknown filter gave %v", err)
	}
}

func (b browsed) notes(t *testing.T, keys ...*f10v1.ArtifactKey) []string {
	t.Helper()

	res, err := b.s.GetArtifactNotes(t.Context(),
		connect.NewRequest(&f10v1.GetArtifactNotesRequest{Project: b.dir, Artifacts: keys}))
	if err != nil {
		t.Fatal(err)
	}

	var out []string
	for _, n := range res.Msg.GetNotes() {
		tone := strings.TrimPrefix(n.GetTone().String(), "ARTIFACT_TONE_")
		out = append(out, n.GetKey().GetKeptAs()+" "+n.GetText()+" "+tone)
	}

	slices.Sort(out)

	return out
}

func TestGetArtifactNotes(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "ledger.db"))

	b := browsedAt(t)
	key := func(kind, keptAs, name string) *f10v1.ArtifactKey {
		return &f10v1.ArtifactKey{KindName: kind, KeptAs: keptAs, Name: name}
	}

	got := b.notes(
		t,
		key("plan", "FT-1", "FT-1"),
		key("findings", "FT-2", "1"),
		key("verdict", "FT-T3", "1"),
		key("brief", "the-page-hangs", "the-page-hangs"),
		key("audit", "", "autumn"),
		key("explain", "", "fares"),
		key(
			"findings",
			"FT-2",
			"../FT-2/1",
		),
		key("plan", "../plans/FT-1", "FT-1"),
		key("audit", "", "../audits/autumn"),
	)

	want := []string{
		" No findings UNSPECIFIED",
		"FT-2 1 found, 1 fixed GOOD",
		"FT-T3 Stop BAD",
		"the-page-hangs Cause confirmed GOOD",
	}
	if !slices.Equal(got, want) {
		t.Errorf("notes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// a file that changed is read again
	path := filepath.Join(b.root.Reviews("FT-2"), "1.md")
	write(t, path, "task: FT-2\nround: 1\nverdict: clean\n\n## Findings\n")

	if got := b.notes(t, key("findings", "FT-2", "1")); !slices.Equal(got, []string{"FT-2 Clean GOOD"}) {
		t.Errorf("after a change: %v", got)
	}

	many := slices.Repeat([]*f10v1.ArtifactKey{key("plan", "FT-1", "FT-1")}, maxNotes+1)
	if _, err := b.s.GetArtifactNotes(t.Context(), connect.NewRequest(&f10v1.GetArtifactNotesRequest{
		Project: b.dir, Artifacts: many,
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("%d files gave %v", len(many), err)
	}
}

// A kind whose own call the token may not make is in no answer, its count
// and its note included.
func TestBrowseLeavesOutWhatTheTokenMayNotOpen(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "ledger.db"))

	b := browsedAt(t)
	keys := []*f10v1.ArtifactKey{
		{KindName: "audit", Name: "autumn"}, {KindName: "findings", KeptAs: "FT-2", Name: "1"},
	}

	for _, c := range []struct {
		name, may, note string
		kinds           []string
	}{
		{
			"files", f10v1connect.ArtifactServiceGetArtifactProcedure, "1 found, 1 fixed",
			[]string{"plan", "findings", "verdict", "brief", "demo", "plan", "plan"},
		},
		{"records", f10v1connect.RecordServiceGetRecordProcedure, "No findings", []string{"explain", "audit"}},
	} {
		ctx := daemon.WithCaller(t.Context(), daemon.Caller{Token: "phone", Procedures: []string{c.may}})

		res, err := b.s.BrowseArtifacts(ctx, connect.NewRequest(&f10v1.BrowseArtifactsRequest{Project: b.dir}))
		if err != nil {
			t.Fatal(err)
		}

		var kinds []string
		for _, a := range res.Msg.GetArtifacts() {
			kinds = append(kinds, a.GetKey().GetKindName())
		}

		if !slices.Equal(kinds, c.kinds) || int(res.Msg.GetTotal()) != len(c.kinds) {
			t.Errorf("%s: %v of %d, want %v", c.name, kinds, res.Msg.GetTotal(), c.kinds)
		}

		notes, err := b.s.GetArtifactNotes(ctx,
			connect.NewRequest(&f10v1.GetArtifactNotesRequest{Project: b.dir, Artifacts: keys}))
		if err != nil {
			t.Fatal(err)
		}

		if got := notes.Msg.GetNotes(); len(got) != 1 || got[0].GetText() != c.note {
			t.Errorf("%s: notes %v, want %q alone", c.name, got, c.note)
		}
	}
}

// A file kept under no task's id says so, so its page links no task.
func TestGetArtifactSaysWhenThereIsNoTask(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "ledger.db"))

	b := browsedAt(t)

	for task, want := range map[string]bool{"the-page-hangs": true, "FT-1": false} {
		kind := map[bool]string{true: "brief", false: "plan"}[want]

		res, err := b.s.GetArtifact(t.Context(), connect.NewRequest(&f10v1.GetArtifactRequest{
			Project: b.dir, Task: task, KindName: kind, Name: task,
		}))
		if err != nil || res.Msg.GetNoTask() != want {
			t.Errorf("%s: no task is %v (%v), want %v", task, res.Msg.GetNoTask(), err, want)
		}
	}
}
