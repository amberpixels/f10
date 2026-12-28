package archive_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A finished task's brief leaves with its plan, so a later PR on the same
// task is not read as already debugged.
func TestArchivePlanMovesTheBrief(t *testing.T) {
	root := storage.Root(t.TempDir())

	for _, path := range []string{root.Plan("FT-1"), root.DebugBrief("FT-1")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := archive.ArchivePlan(root, "FT-1"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(root.DebugBrief("FT-1")); !os.IsNotExist(err) {
		t.Errorf("the brief is still live: %v", err)
	}

	if _, err := os.Stat(filepath.Join(storage.ArchiveOf(root.Debug()), "FT-1.md")); err != nil {
		t.Errorf("the brief was not archived: %v", err)
	}
}

// A finished task's brief is in the archive, and a live one wins over it.
func TestFindBriefReadsTheArchive(t *testing.T) {
	root := storage.Root(t.TempDir())
	archived := filepath.Join(storage.ArchiveOf(root.Debug()), "FT-5.md")

	for path, text := range map[string]string{
		archived: "task: FT-5\nreproduction: full\ncause: a.go:1\n",
		filepath.Join(storage.ArchiveOf(root.Debug()), "FT-50.md"): "task: FT-50\nreproduction: full\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if b, ok := archive.FindBrief(root, "FT-5"); !ok || b.Path != archived || b.Cause != "a.go:1" {
		t.Errorf("archived brief = %+v %v", b, ok)
	}

	if _, ok := archive.FindBrief(root, "FT-6"); ok {
		t.Error("a task with no brief found one")
	}

	live := root.DebugBrief("FT-5")
	if err := os.WriteFile(live, []byte("task: FT-5\nreproduction: obvious\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if b, ok := archive.FindBrief(root, "FT-5"); !ok || b.Path != live {
		t.Errorf("live brief = %+v %v", b, ok)
	}
}
