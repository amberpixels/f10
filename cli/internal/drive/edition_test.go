package drive

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/state"
)

// A batch types its own edition's skills, whatever edition the process that
// drives it runs as: an f10 batch under an acme daemon still sends /f10:.
// Not parallel: it sets the process edition.
func TestBatchPromptsUseTheRecordedEdition(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	for _, c := range []struct {
		recorded, want string
	}{
		{"acme", "/acme:plan GH-1 --driven"},
		{"", "/f10:plan GH-1 --driven"},
		{"f10", "/f10:plan GH-1 --driven"},
	} {
		in := &DriveInput{}
		in.Rec = &drivestore.Record{Edition: c.recorded}

		if got := skillPrompt(in.edition(), "plan", "GH-1", nil, runplan.ShipFlow{}, false); got != c.want {
			t.Errorf("record edition %q: prompt = %q, want %q", c.recorded, got, c.want)
		}
	}

	ship := skillPrompt(edition.Of("acme"), "ship", "GH-1", nil, runplan.ShipFlow{Name: "local"}, false)
	if ship != "/acme:ship local: GH-1 --driven" {
		t.Errorf("ship = %q", ship)
	}
}

// The watcher types the skills of the edition the task's session recorded.
func TestWatchedTaskEdition(t *testing.T) {
	t.Parallel()

	if got := (WatchedTask{Run: &state.Run{Edition: "acme"}}).edition().Skill("ci"); got != "/acme:ci" {
		t.Errorf("an acme session's watcher prompt = %q", got)
	}

	if got := (WatchedTask{Run: &state.Run{}}).edition(); got != edition.Default {
		t.Errorf("a run with no edition reads as %q, want f10", got.Name())
	}
}

// A drive resumed from another edition's client reads and writes its batch's
// sessions and asks. Not parallel: openRecord sets the process edition.
func TestResumedDriveUsesItsBatchsDirs(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })

	root := t.TempDir()

	rec := &drivestore.Record{Args: []string{"GH-1"}, Edition: "acme"}
	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	in := &DriveInput{
		Root: root, Now: time.Now, StateDir: "f10-state", InboxDir: "f10-inbox",
		Dirs: func(e edition.Edition) (string, string) { return e.Name() + "-state", e.Name() + "-inbox" },
	}
	in.Args.Resume = rec.Number

	if err := in.openRecord(nil); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(in.releaseAll)

	if in.StateDir != "acme-state" || in.InboxDir != "acme-inbox" {
		t.Errorf("dirs = %s, %s, want acme's", in.StateDir, in.InboxDir)
	}

	if edition.Process().Name() != "acme" {
		t.Errorf("the drive runs as %s, want its batch's acme", edition.Process().Name())
	}
}
