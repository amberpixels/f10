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
