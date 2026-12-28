package tasksource_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// A worktree with a .f10/ of its own and no driver finds main's, where it
// finds main's instructions; a worktree replacing main's instructions does not.
func TestDriverFromAWorktree(t *testing.T) {
	main := filepath.Join(t.TempDir(), "main", ".f10")
	wt := filepath.Join(t.TempDir(), "wt", ".f10")
	mainDriver := testkit.WriteDriver(t, main)

	extends := &target.Target{Layout: &layout.Layout{
		StorageRoot: storage.Root(wt),
		Layers: []layout.Layer{
			{Label: "main", Dir: filepath.Join(main, "instructions")},
			{Label: "worktree", Dir: filepath.Join(wt, "instructions")},
		},
	}}

	if d := extends.Driver(); d == nil || d.Path != mainDriver {
		t.Errorf("driver = %+v, want main's %s", d, mainDriver)
	}

	replaces := &target.Target{Layout: &layout.Layout{
		StorageRoot: storage.Root(wt),
		Layers:      []layout.Layer{{Label: "worktree", Dir: filepath.Join(wt, "instructions")}},
	}}

	if d := replaces.Driver(); d != nil {
		t.Errorf("driver = %+v, want none: the worktree replaces main", d)
	}

	// the worktree's own driver wins over main's
	own := testkit.WriteDriver(t, wt)
	if d := extends.Driver(); d == nil || d.Path != own {
		t.Errorf("driver = %+v, want the worktree's own %s", d, own)
	}
}

// A declared tracker no host CLI reaches never falls back to host issues.
func TestIssuesRefusesADeclaredNonHostTracker(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".f10")
	gh := &probe.Probes{CLI: probe.Signal{Value: "gh"}}

	notion := &target.Target{
		Layout: &layout.Layout{CheckoutRoot: filepath.Dir(root), StorageRoot: storage.Root(root)},
		Probes: gh,
		Effective: &facts.Effective{
			TrackerKind: facts.TrackerNotion,
			Facts: []facts.Fact{
				{Key: "tracker.kind", Value: "Notion", Origin: facts.DeclaredFrontmatter("main")},
			},
		},
	}

	_, err := tasksource.TasksFor(notion).Title(t.Context(), ref.Ref{Number: "7"})
	if err == nil || !strings.Contains(err.Error(), "Notion") ||
		!strings.Contains(err.Error(), filepath.Join(root, "driver")) {
		t.Errorf("Title() = %v, want the Notion refusal naming the driver path", err)
	}

	github := &target.Target{
		Layout: &layout.Layout{CheckoutRoot: filepath.Dir(root), StorageRoot: storage.Root(root)},
		Probes: gh,
		Effective: &facts.Effective{
			TrackerKind: facts.TrackerGitHub,
			Facts:       []facts.Fact{{Key: "tracker.kind", Value: "GitHub Issues", Origin: facts.DeclaredIn("main")}},
		},
	}

	if _, ok := tasksource.TrackerFor(github).(tasksource.HostSource); !ok {
		t.Errorf("a GitHub tracker = %T, want its host", tasksource.TrackerFor(github))
	}
}

// Every verb falling back to host issues is refused by name on a non-host
// tracker, with what needs it; the title lookup behind the default branch
// name answers for a declined branch.
func TestDeclinedVerbRefusalNamesTheNeed(t *testing.T) {
	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	path := testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

	verbs := []string{
		trackerdriver.VerbRead,
		trackerdriver.VerbURL,
		trackerdriver.VerbIndex,
		trackerdriver.VerbList,
		trackerdriver.VerbSearch,
		trackerdriver.VerbBranch,
	}
	for _, verb := range verbs {
		err := tasksource.RefusedSource{Target: tg, Driver: tg.Driver()}.Refuse(verb)
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "`"+verb+"`") ||
			!strings.Contains(err.Error(), tasksource.VerbNeeds[verb]) {
			t.Errorf("refuse(%s) = %v, want the driver path, the verb and what needs it", verb, err)
		}
	}

	if !strings.Contains(
		tasksource.VerbNeeds[trackerdriver.VerbList],
		"`f10 task open --print` and the board's next rows",
	) {
		t.Errorf("list need = %q", tasksource.VerbNeeds[trackerdriver.VerbList])
	}

	if _, err := worktree.TitleLookup(
		tg,
		"7",
	)(
		t.Context(),
	); err == nil ||
		strings.Contains(err.Error(), "none was found") {
		t.Errorf("title lookup = %v, want the declined branch, not a missing driver", err)
	}
}

// A host tracker whose driver declines a verb still falls back to host issues.
func TestDeclinedVerbOnHostTrackerFallsBack(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerGitHub)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

	f.Fail("driver list", shell.Result{Code: trackerdriver.ExitUnsupported})
	f.Script(
		"gh issue list --json number,title,state,url,labels,body,assignees,createdAt --limit 30",
		`[{"number":7,"title":"host issue","state":"OPEN","url":"https://github.com/o/r/issues/7","labels":[]}]`,
	)

	if rows, err := stack.TaskRows(
		t.Context(),
		tg,
		hostops.IssuePage,
	); err != nil || len(rows) != 1 ||
		rows[0].ID != "FT-7" {
		t.Errorf("fallback = %+v, %v; want the host issue", rows, err)
	}
}

// A driver's read carries the task's own url, in the doc and in the ref the
// ledger records, so a body linking another task never stands in for it.
func TestDriverReadCarriesTheTaskURL(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	f.Script("driver read 7", "# Rate limits\n\nStatus: Todo\n\nAfter [FT-6](https://tracker.example.com/ft-6).\n")
	f.Script("driver url 7", "https://tracker.example.com/ft-7\n")
	f.Script("driver api-url 7", "https://api.tracker.example.com/pages/abc7\n")

	doc, k, err := tasksource.TasksFor(tg).Read(t.Context(), ref.Ref{ID: "FT-7", Number: "7"})
	if err != nil {
		t.Fatal(err)
	}

	if k.URL != "https://tracker.example.com/ft-7" || k.APIURL != "https://api.tracker.example.com/pages/abc7" {
		t.Errorf("ref = %+v, want the task's own url and api url", k)
	}

	if want := "# Rate limits\n\nhttps://tracker.example.com/ft-7\n\nStatus: Todo"; !strings.HasPrefix(doc, want) {
		t.Errorf("doc = %q, want it to open with %q", doc, want)
	}
}

// A driver that declines the url verb still reads the task.
func TestDriverReadWithoutAURL(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	f.Script("driver read 7", "# Rate limits\n\nStatus: Todo\n")
	f.Fail("driver url 7", shell.Result{Code: trackerdriver.ExitUnsupported})
	f.Fail("driver api-url 7", shell.Result{Code: trackerdriver.ExitUnsupported})

	doc, k, err := tasksource.TasksFor(tg).Read(t.Context(), ref.Ref{ID: "FT-7", Number: "7"})
	if err != nil || k.URL != "" || k.APIURL != "" || doc != "# Rate limits\n\nStatus: Todo\n" {
		t.Errorf("read = %q, %+v, %v; want the doc as the driver gave it", doc, k, err)
	}
}

// A url the ledger recorded for the task is used without asking the driver.
func TestDriverReadUsesTheRecordedURL(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))
	seam.Swap(t, &target.ProjectOf, func(context.Context, string) string { return "tracker" })
	ledger.RememberRefs(t.Context(), "tracker", ledger.TaskRef{
		ID: "FT-7", Title: "Rate limits", URL: "https://tracker.example.com/ft-7", APIURL: "https://api.example.com/7",
	})

	f.Script("driver read 7", "# Rate limits\n\nStatus: Todo\n")

	_, k, err := tasksource.TasksFor(tg).Read(t.Context(), ref.Ref{ID: "FT-7", Number: "7"})
	if called := f.Called("driver url") || f.Called("driver api-url"); err != nil ||
		k.URL != "https://tracker.example.com/ft-7" || k.APIURL != "https://api.example.com/7" || called {
		t.Errorf("ref = %+v, %v, url verbs called %v; want the recorded urls and no driver call", k, err, called)
	}
}

// A driver with the `changes` verb lists what changed since a time, closed
// tasks included, and is asked with that time.
func TestChangedAsksTheDriver(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

	since := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	f.Script("driver changes 2026-12-28T10:00:00Z",
		`[{"id":"FT-7","title":"Moved","status":"In Review","url":"https://example.test/7"},
		  {"id":"FT-8","title":"Shipped","status":"Done"}]`)

	rows, err := tasksource.Changed(t.Context(), tg, since)
	if err != nil || len(rows) != 2 || rows[0].Status != "In Review" || rows[1].Status != "Done" {
		t.Errorf("changed = %+v, %v", rows, err)
	}
}

// A driver without the verb, on a tracker that is not the host's issues,
// cannot list changes, which is an answer of its own and no failure of the
// driver: the caller reads the whole list in its place.
func TestChangedSaysWhenADriverCannot(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

	f.Fail("driver changes 2026-12-28T10:00:00Z", shell.Result{Code: trackerdriver.ExitUnsupported})

	_, err := tasksource.Changed(t.Context(), tg, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC))
	if !errors.Is(err, tasksource.ErrNoChanges) {
		t.Errorf("err = %v, want ErrNoChanges", err)
	}
}

// On the host's issues a declining driver falls back to the host, which
// lists the issues changed since the time, closed ones included.
func TestChangedFallsBackToTheHostsIssues(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerGitHub)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

	f.Fail("driver changes 2026-12-28T10:00:00Z", shell.Result{Code: trackerdriver.ExitUnsupported})
	f.Script(
		"gh issue list --state all --search updated:>=2026-12-28T10:00:00Z sort:updated-desc "+
			"--json number,title,state,url,labels,body,assignees,createdAt --limit 30",
		`[{"number":7,"title":"closed since","state":"CLOSED","url":"https://github.com/o/r/issues/7","labels":[]}]`,
	)

	rows, err := tasksource.Changed(t.Context(), tg, time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC))
	if err != nil || len(rows) != 1 || rows[0].ID != "FT-7" || !strings.EqualFold(rows[0].Status, "closed") {
		t.Errorf("changed = %+v, %v", rows, err)
	}
}
