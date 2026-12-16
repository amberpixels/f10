package drivectl

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// recordOf records a batch of ids, none finished, with its flow read from
// them as a drive records it.
func recordOf(t *testing.T, root string, ids ...string) *drivestore.Record {
	t.Helper()

	a, err := ParseDriveArgs(ids)
	if err != nil {
		t.Fatal(err)
	}

	rec := &drivestore.Record{Created: time.Now(), Args: ids, Flow: a.Flow}
	for _, id := range ids {
		rec.Tasks = append(rec.Tasks, drivestore.Task{ID: id})
	}

	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	return rec
}

// A driven ship's closing line promises the daemon's finish only while a
// running batch holds the task with its row still open. A halted row, a
// stopped batch or no batch names the command that lands the task instead.
func TestNextLineFollowsTheBatch(t *testing.T) {
	root := t.TempDir()

	running := recordOf(t, root, "GH-1", "GH-2")
	running.Tasks[1].Outcome = &drivestore.Outcome{Row: "halted at ship", Code: 5}

	if _, err := drivestore.Update(
		root,
		running.Number,
		func(r *drivestore.Record) { r.Tasks = running.Tasks },
	); err != nil {
		t.Fatal(err)
	}

	lease, err := drivestore.Acquire(root, drivestore.DriveKey(running.Number), running.Number)
	if err != nil {
		t.Fatal(err)
	}

	stopped := recordOf(t, root, "GH-3")
	cancelled := recordOf(t, root, "GH-4")

	if _, err := drivestore.Update(
		root,
		cancelled.Number,
		func(r *drivestore.Record) { r.Cancelled = new(time.Now()) },
	); err != nil {
		t.Fatal(err)
	}

	cases := []struct{ id, want string }{
		{"GH-1", "Next: the daemon merges #12 and removes this worktree; nothing to do here."},
		{
			"GH-2",
			"Next: batch " + itoa(
				running.Number,
			) + " halted this task (halted at ship), so nothing finishes it by itself: run /f10:finish GH-2 to land it.",
		},
		{
			"GH-3",
			"Next: batch " + itoa(
				stopped.Number,
			) + " is stopped, so nothing finishes this task until it runs again: run f10 resume GH-3, or /f10:finish GH-3 to land it now.",
		},
		{
			"GH-4",
			"Next: no running batch holds this task, so nothing finishes it by itself: run /f10:finish GH-4 to land it.",
		},
		{
			"GH-9",
			"Next: no running batch holds this task, so nothing finishes it by itself: run /f10:finish GH-9 to land it.",
		},
	}

	for _, c := range cases {
		if got := nextLine(root, c.id, []string{c.id}, 12); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.id, got, c.want)
		}
	}

	if got, want := nextLine(
		root,
		"GH-1",
		[]string{"GH-1"},
		0,
	), "Next: the daemon finishes GH-1 and removes this worktree; nothing to do here."; got != want {
		t.Errorf("no PR:\n got %q\nwant %q", got, want)
	}

	if err := os.MkdirAll(filepath.Dir(storage.Root(root).Spike("GH-1")), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(storage.Root(root).Spike("GH-1"), []byte("report"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, want := nextLine(
		root,
		"GH-1",
		[]string{"GH-1"},
		0,
	), "Next: the daemon closes the spike and removes this worktree; nothing to do here."; got != want {
		t.Errorf("spike:\n got %q\nwant %q", got, want)
	}

	lease.Release()

	if got := nextLine(
		root,
		"GH-1",
		[]string{"GH-1"},
		12,
	); !strings.HasPrefix(
		got,
		"Next: batch "+itoa(running.Number)+" is stopped",
	) {
		t.Errorf("after the batch's process ended: %q", got)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
