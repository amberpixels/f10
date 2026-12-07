package tasksource_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func filesTarget(t *testing.T) *target.Target {
	t.Helper()

	tg := testkit.DeclaredTracker(t, facts.TrackerFiles)
	tg.Effective.IDPrefix = "WIN"
	tg.Effective.TasksDir = tg.Layout.StorageRoot.Tasks()
	tg.Effective.TrackerStatus = map[string]string{"finished": facts.FilesClosed}

	return tg
}

func writeTask(t *testing.T, tg *target.Target, name, text string) {
	t.Helper()

	if err := os.MkdirAll(tg.Effective.TasksDir, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(tg.Effective.TasksDir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readTask(t *testing.T, tg *target.Target, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(tg.Effective.TasksDir, name))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func wref(n string) ref.Ref { return ref.Ref{ID: "WIN-" + n, Number: n} }

func TestFilesTrackerIsPickedAndGivesWayToADriver(t *testing.T) {
	tg := filesTarget(t)
	if _, ok := tasksource.TasksFor(tg).(tasksource.FilesSource); !ok {
		t.Fatalf("declared files: TasksFor = %T, want FilesSource", tasksource.TasksFor(tg))
	}

	// a derived files kind keeps a driver the project kept without declaring a kind
	tg.Effective.Facts = []facts.Fact{
		{Key: "tracker.kind", Value: "local files", Origin: facts.OriginOf(facts.OriginDetected)},
	}
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

	if _, ok := tasksource.TasksFor(tg).(tasksource.FallbackSource); !ok {
		t.Errorf("derived files with a driver: TasksFor = %T, want the driver", tasksource.TasksFor(tg))
	}
}

func TestFilesReadAHandWrittenFile(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "001-first-cut.md", "# First cut\n\nDo the thing.\n")

	src := tasksource.NewFilesSource(tg)
	ctx := context.Background()

	// any padding names the one file, and the id comes back unpadded
	for _, n := range []string{"1", "001", "0001"} {
		doc, k, err := src.Read(ctx, wref(n))
		if err != nil {
			t.Fatalf("read %s: %v", n, err)
		}

		if !strings.HasPrefix(doc, "# WIN-1: First cut\n\nOPEN · file://") || !strings.Contains(doc, "Do the thing.") {
			t.Errorf("read %s = %q", n, doc)
		}

		if k.ID != "WIN-1" || k.Title != "First cut" {
			t.Errorf("ref = %+v", k)
		}
	}

	info, err := src.Info(ctx, wref("1"))
	if err != nil || info.Closed || !info.Stated || info.Body != "Do the thing." {
		t.Errorf("info = %+v, %v", info, err)
	}

	if _, _, err := src.Read(ctx, wref("2")); err == nil || !strings.Contains(err.Error(), "no task WIN-2") {
		t.Errorf("missing task err = %v", err)
	}

	writeTask(t, tg, "1-dup.md", "# Dup\n")

	if _, _, err := src.Read(ctx, wref("1")); err == nil || !strings.Contains(err.Error(), "two files") {
		t.Errorf("duplicate number err = %v", err)
	}
}

func TestFilesCreateUpdateCommentAndClose(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "007-old.md", "# Old\n")

	src := tasksource.NewFilesSource(tg)
	ctx := context.Background()

	r, url, err := src.Create(ctx, io.Discard, tasksource.NewTask{
		Doc:    "# Add a cache\n\nBody text.\n\nAfter: WIN-7\n",
		Props:  hostops.Props{Priority: "high", Labels: []string{"perf"}, Set: []string{"area=cli"}},
		Parent: wref("7"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if r.ID != "WIN-8" || !strings.HasSuffix(url, "/008-add-a-cache.md") {
		t.Fatalf("created %+v at %s", r, url)
	}

	text := readTask(t, tg, "008-add-a-cache.md")
	for _, want := range []string{"status: open", "priority: high", "labels: [perf]", "area: cli", "created: ", "# Add a cache", "After: WIN-7", "Parent: WIN-7"} {
		if !strings.Contains(text, want) {
			t.Errorf("created file lacks %q:\n%s", want, text)
		}
	}

	if err := src.Update(
		ctx,
		io.Discard,
		r,
		hostops.Props{Status: "in-progress", Labels: []string{"perf", "cache"}},
	); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if _, err := src.Comment(ctx, io.Discard, r, "a note"); err != nil {
			t.Fatal(err)
		}
	}

	text = readTask(t, tg, "008-add-a-cache.md")
	if !strings.Contains(text, "status: in-progress") || !strings.Contains(text, "labels: [perf, cache]") ||
		strings.Count(text, "## Comments") != 1 || strings.Count(text, "a note") != 2 {
		t.Errorf("after update and comments:\n%s", text)
	}

	kids, err := src.Children(ctx, wref("7"))
	if err != nil || len(kids) != 1 || kids[0].ID != "WIN-8" || kids[0].After != "WIN-7" || kids[0].State != "open" {
		t.Errorf("children = %+v, %v", kids, err)
	}

	if parent, err := src.Parent(ctx, r); err != nil || parent != "WIN-7" {
		t.Errorf("parent = %q, %v", parent, err)
	}

	if rows, err := src.Search(ctx, "CACHE"); err != nil || len(rows) != 1 || rows[0].ID != "WIN-8" {
		t.Errorf("search = %+v, %v", rows, err)
	}

	if err := src.Update(ctx, io.Discard, r, hostops.Props{Status: facts.FilesClosed}); err != nil {
		t.Fatal(err)
	}

	if rows, _ := src.List(ctx, 0); len(rows) != 1 || rows[0].ID != "WIN-7" {
		t.Errorf("list after close = %+v, want only WIN-7", rows)
	}

	if k, _ := src.Ref(ctx, r); !k.Closed {
		t.Errorf("ref after close = %+v, want closed", k)
	}

	if err := src.Relink(ctx, io.Discard, r, "", ""); err != nil {
		t.Fatal(err)
	}

	if parent, _ := src.Parent(ctx, r); parent != "" {
		t.Errorf("parent after unlink = %q", parent)
	}
}

func TestFilesConcurrentCreatesTakeDistinctNumbers(t *testing.T) {
	tg := filesTarget(t)
	src := tasksource.NewFilesSource(tg)

	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		ids = map[string]bool{}
	)

	for range 8 {
		wg.Go(func() {
			r, _, err := src.Create(context.Background(), io.Discard, tasksource.NewTask{Doc: "# Same title\n"})
			if err != nil {
				t.Error(err)

				return
			}

			mu.Lock()
			ids[r.ID] = true
			mu.Unlock()
		})
	}

	wg.Wait()

	if len(ids) != 8 {
		t.Errorf("8 creates gave %d ids: %v", len(ids), ids)
	}
}

func TestFilesUpdateRefusesABadSet(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "001-a.md", "# A\n")

	err := tasksource.NewFilesSource(tg).
		Update(context.Background(), io.Discard, wref("1"), hostops.Props{Set: []string{"novalue"}})
	if err == nil || readTask(t, tg, "001-a.md") != "# A\n" {
		t.Errorf("bad --set: err %v, file %q", err, readTask(t, tg, "001-a.md"))
	}
}
