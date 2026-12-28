//go:build unix

package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// recordedDrives is a checkout with two stopped batch records, GH-1's and
// GH-2's, and its storage root.
func recordedDrives(t *testing.T) (string, string) {
	t.Helper()

	dir := testkit.PrRepo(t)

	tg, err := target.At(t.Context(), dir, true, "test")
	if err != nil {
		t.Fatal(err)
	}

	root := tg.Layout.StorageRoot.Path()

	for _, id := range []string{"GH-1", "GH-2"} {
		rec := &drivestore.Record{Created: time.Now(), Args: []string{id}, Tasks: []drivestore.Task{{ID: id}}}
		if err := drivestore.Create(root, rec); err != nil {
			t.Fatal(err)
		}
	}

	return dir, root
}

// status --batches prints the table, and with --json the records themselves.
func TestStatusBatches(t *testing.T) {
	dir, _ := recordedDrives(t)

	out, _, err := runApp(t, "-C", dir, "status", "--batches").streams()
	if err != nil || !strings.Contains(out, "GH-2") || strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Errorf("table = %q, %v; want the text table naming GH-2", out, err)
	}

	out, _, err = runApp(t, "-C", dir, "status", "--batches", "--json").streams()
	if err != nil {
		t.Fatal(err)
	}

	var drives []struct {
		Number int      `json:"number"`
		Args   []string `json:"args"`
		State  string   `json:"state"`
	}

	if err := json.Unmarshal([]byte(out), &drives); err != nil {
		t.Fatalf("--json = %q: %v", out, err)
	}

	if len(drives) != 2 || drives[0].Number != 2 || drives[0].State != "stopped" ||
		strings.Join(drives[0].Args, " ") != "GH-2" {
		t.Errorf("drives = %+v, want GH-2's batch 2 first, stopped", drives)
	}

	if _, _, err := runApp(t, "-C", dir, "status", "--batches", "GH-1").streams(); err == nil {
		t.Error("status --batches took a task id")
	}
}

// f10 stop takes a task id of the batch, and refuses anything but one
// argument.
func TestStop(t *testing.T) {
	dir, root := recordedDrives(t)

	// a bare number is a task id like any other, never a batch number
	if _, _, err := runApp(t, "-C", dir, "stop", "1").streams(); err == nil ||
		!strings.Contains(err.Error(), "no batch holds 1") {
		t.Errorf("stop 1 = %v, want 1 read as a task id", err)
	}

	out, _, err := runApp(t, "-C", dir, "stop", "GH-1").streams()
	if err != nil || !strings.Contains(out, "batch 1 stopped (GH-1)") {
		t.Errorf("stop GH-1 = %q, %v", out, err)
	}

	if rec, err := drivestore.Read(root, 1); err != nil || rec.Cancelled == nil {
		t.Errorf("batch 1 = %+v, %v; want it cancelled", rec, err)
	}

	// a task id names its batch, a stopped one too
	out, _, err = runApp(t, "-C", dir, "stop", "GH-2").streams()
	if err != nil || !strings.Contains(out, "batch 2 stopped (GH-2)") {
		t.Errorf("stop GH-2 = %q, %v", out, err)
	}

	if _, _, err := runApp(t, "-C", dir, "stop", "GH-9").streams(); err == nil ||
		!strings.Contains(err.Error(), "no batch holds GH-9") {
		t.Errorf("stop GH-9 = %v, want no batch named", err)
	}

	if _, _, err := runApp(t, "-C", dir, "stop").streams(); err == nil {
		t.Error("stop took no argument")
	}
}

// f10 resume names a batch by a task, and with none takes the one stopped
// batch: several are listed, each with the command that resumes it.
func TestResumeNamesItsBatch(t *testing.T) {
	dir, root := recordedDrives(t)

	out, _, err := runApp(t, "-C", dir, "resume").streams()
	if err == nil || !strings.Contains(err.Error(), "2 batches are stopped") ||
		!strings.Contains(out, "f10 resume GH-1") || !strings.Contains(out, "f10 resume GH-2") {
		t.Errorf("a bare resume over two stopped batches = %q, %v; want both listed", out, err)
	}

	if _, _, err := runApp(t, "-C", dir, "resume", "GH-9").streams(); err == nil ||
		!strings.Contains(err.Error(), "no batch to resume holds GH-9") {
		t.Errorf("resume GH-9 = %v, want no batch named", err)
	}

	// --flow hands a task back from its own worktree only, never a batch
	if _, _, err := runApp(t, "-C", dir, "resume", "GH-1", "--flow", "fast").streams(); err == nil ||
		!strings.Contains(err.Error(), "--flow hands a task back from its own worktree") {
		t.Errorf("resume --flow = %v, want the flag refused", err)
	}

	now := time.Now()
	for _, n := range []int{1, 2} {
		if _, err := drivestore.Update(root, n, func(r *drivestore.Record) { r.Cancelled = &now }); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := runApp(t, "-C", dir, "resume").streams(); err == nil ||
		!strings.Contains(err.Error(), "no stopped batch in this project") {
		t.Errorf("a bare resume with nothing stopped = %v", err)
	}

	// f10 stop ends a batch for good, and a resume by its task says so
	if _, _, err := runApp(t, "-C", dir, "resume", "GH-1").streams(); err == nil ||
		!strings.Contains(err.Error(), "batch 1 was stopped for good") {
		t.Errorf("resume GH-1 after its stop = %v, want the batch named as stopped for good", err)
	}

	// a tracker prefix alone names no batch
	if _, _, err := runApp(t, "-C", dir, "stop", "GH").streams(); err == nil {
		t.Error("stop GH took a bare prefix as a task")
	}
}

// f10 daemon logs names a batch by a task.
func TestDaemonLogsNamesItsBatchByATask(t *testing.T) {
	dir, _ := recordedDrives(t)

	_, _, err := runApp(t, "-C", dir, "daemon", "logs", "GH-2").streams()
	if err == nil || !strings.Contains(err.Error(), "no daemon log for batch 2") {
		t.Errorf("logs GH-2 = %v, want the task resolved to batch 2, which has no log here", err)
	}

	if _, _, err := runApp(t, "-C", dir, "daemon", "logs", "GH-9").streams(); err == nil ||
		!strings.Contains(err.Error(), "no batch holds GH-9") {
		t.Errorf("logs GH-9 = %v, want no batch named", err)
	}
}

// status --next reads the records itself: a stopped batch names its resume,
// and a task no batch holds names finish, never the daemon's promise.
func TestStatusNext(t *testing.T) {
	dir, _ := recordedDrives(t)

	for id, want := range map[string]string{
		"GH-1": "run f10 resume GH-1, or /f10:finish GH-1 to land it now.",
		"GH-7": "no running batch holds this task, so nothing finishes it by itself: run /f10:finish GH-7",
	} {
		out, _, err := runApp(t, "-C", dir, "status", "--next", id, "--pr", "3").streams()
		if err != nil || !strings.Contains(out, want) || strings.Contains(out, "nothing to do here") {
			t.Errorf("%s: %q, %v; want %q", id, out, err, want)
		}
	}
}

// Only the user's own status read clears a finished batch from the status
// line: --next, --batches and --json are what agents and scripts run, and a
// halt stays until its batch is taken up again.
func TestStatusReadClearsFinishedNoticesOnly(t *testing.T) {
	dir, root := recordedDrives(t)
	inbox := asks.Dir(t.Context())

	if err := asks.NoticeEnd(inbox, root, 1, false, "GH-1 done"); err != nil {
		t.Fatal(err)
	}

	if err := asks.NoticeEnd(inbox, root, 2, true, "GH-2 halted"); err != nil {
		t.Fatal(err)
	}

	left := func() int {
		entries, _ := os.ReadDir(asks.NoticesDir(inbox))

		return len(entries)
	}

	for _, args := range [][]string{
		{"status", "--next", "GH-1"}, {"status", "--batches"}, {"status", "--json"},
	} {
		if _, _, err := runApp(t, append([]string{"-C", dir}, args...)...).streams(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}

		if left() != 2 {
			t.Fatalf("%v cleared a notice: %d left", args, left())
		}
	}

	if _, _, err := runApp(t, "-C", dir, "status").streams(); err != nil {
		t.Fatal(err)
	}

	names, _ := os.ReadDir(asks.NoticesDir(inbox))
	if len(names) != 1 || !strings.HasSuffix(names[0].Name(), ".2.halt") {
		t.Errorf("after the user's read, %d notices left: %v", len(names), names)
	}
}
