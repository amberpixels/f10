package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/storage"
)

func write(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func TestStatePathsLiveUnderState(t *testing.T) {
	root := storage.Root(t.TempDir())

	for name, got := range map[string]string{
		"janitor.stamp": root.JanitorStamp(),
		"pending-pull":  root.PendingPull(),
		"watch.yaml":    root.WatchFile(),
		"tasks.lock":    root.TasksLock(),
		"batches":       root.Batches(),
	} {
		if want := filepath.Join(root.State(), name); got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
}

// A legacy root moves into state/ whole, its paths resolve there after, and
// a second pass changes nothing.
func TestMigrateStateMovesALegacyRoot(t *testing.T) {
	root := storage.Root(t.TempDir())
	for _, name := range []string{"janitor.stamp", "pending-pull", "watch.yaml", "tasks.lock"} {
		write(t, filepath.Join(root.Path(), name), name)
	}

	write(t, filepath.Join(root.Path(), "drives", "1.yaml"), "batch")
	write(t, filepath.Join(root.Path(), "drives", "locks", "GH-1.lock"), "pid=1")

	if warns := root.MigrateState(); len(warns) != 0 {
		t.Fatalf("warnings = %v, want none", warns)
	}

	for _, name := range []string{"janitor.stamp", "pending-pull", "watch.yaml", "tasks.lock", "drives"} {
		if _, err := os.Lstat(filepath.Join(root.Path(), name)); err == nil {
			t.Errorf("%s is still at the root", name)
		}
	}

	if got := read(t, root.PendingPull()); got != "pending-pull" {
		t.Errorf("pending pull = %q", got)
	}

	if got := read(t, filepath.Join(root.Batches(), "1.yaml")); got != "batch" {
		t.Errorf("batch record = %q", got)
	}

	if root.Batches() != filepath.Join(root.State(), "batches") {
		t.Errorf("Batches = %s after the move", root.Batches())
	}

	if warns := root.MigrateState(); len(warns) != 0 {
		t.Errorf("second pass warnings = %v", warns)
	}
}

// A root with nothing to move gets no state/ dir.
func TestMigrateStateLeavesACleanRootAlone(t *testing.T) {
	root := storage.Root(t.TempDir())
	root.MigrateState()

	if _, err := os.Stat(root.State()); err == nil {
		t.Error("state/ was created with nothing to move")
	}
}

// An older binary's batch holds a lease under drives/: nothing moves, and a
// lease taken through the new code still sees it held, because both resolve
// the same file.
func TestMigrateStateKeepsAHeldLease(t *testing.T) {
	root := storage.Root(t.TempDir())
	write(t, filepath.Join(root.Path(), "drives", "1.yaml"), "batch")

	held, err := drivestore.Acquire(root.Path(), "GH-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()

	if !strings.HasSuffix(root.Batches(), string(filepath.Separator)+"drives") {
		t.Fatalf("Batches = %s, want the legacy dir while it exists", root.Batches())
	}

	root.MigrateState()

	if _, err := os.Stat(filepath.Join(root.Path(), "drives", "1.yaml")); err != nil {
		t.Fatalf("drives/ moved under a held lease: %v", err)
	}

	var he drivestore.HeldError
	if _, err := drivestore.Acquire(root.Path(), "GH-1", 2); !errors.As(err, &he) {
		t.Fatalf("second Acquire = %v, want HeldError", err)
	}
}

// An older binary recreated drives/ after a move: its entries join the new
// dir, a lock file both hold is dropped, a record number both hold is kept
// aside with a warning, and drives/ is gone, so state/ is read again.
func TestMigrateStateMergesARecreatedDir(t *testing.T) {
	root := storage.Root(t.TempDir())
	write(t, filepath.Join(root.State(), "batches", "1.yaml"), "new")
	write(t, filepath.Join(root.State(), "batches", "locks", "GH-1.lock"), "pid=2")
	write(t, filepath.Join(root.Path(), "drives", "1.yaml"), "old")
	write(t, filepath.Join(root.Path(), "drives", "2.yaml"), "two")
	write(t, filepath.Join(root.Path(), "drives", "locks", "GH-1.lock"), "pid=1")

	warns := root.MigrateState()
	if len(warns) != 1 || !strings.Contains(warns[0], "1.yaml") {
		t.Fatalf("warnings = %v, want one naming 1.yaml", warns)
	}

	if _, err := os.Lstat(filepath.Join(root.Path(), "drives")); err == nil {
		t.Fatal("drives/ is still at the root")
	}

	if want := filepath.Join(root.State(), "batches"); root.Batches() != want {
		t.Errorf("Batches = %s, want %s", root.Batches(), want)
	}

	if got := read(t, filepath.Join(root.State(), "batches", "1.yaml.legacy")); got != "old" {
		t.Errorf("1.yaml.legacy = %q, want the legacy record kept aside", got)
	}

	if got := read(t, filepath.Join(root.State(), "batches", "2.yaml")); got != "two" {
		t.Errorf("2.yaml = %q, want it moved", got)
	}

	if got := read(t, filepath.Join(root.State(), "batches", "1.yaml")); got != "new" {
		t.Errorf("1.yaml = %q, want the new one kept", got)
	}
}

// Two pending pulls are two pulls owed: the legacy one stays and is read
// first, the new one after it.
func TestMigrateStateKeepsBothPendingPulls(t *testing.T) {
	root := storage.Root(t.TempDir())
	write(t, filepath.Join(root.State(), "pending-pull"), "main new")
	write(t, filepath.Join(root.Path(), "pending-pull"), "main old")

	root.MigrateState()

	if got := read(t, root.PendingPull()); got != "main old" {
		t.Errorf("pending pull = %q, want the legacy one first", got)
	}

	if err := os.Remove(root.PendingPull()); err != nil {
		t.Fatal(err)
	}

	if got := read(t, root.PendingPull()); got != "main new" {
		t.Errorf("pending pull = %q, want the new one once the legacy one is cleared", got)
	}
}
