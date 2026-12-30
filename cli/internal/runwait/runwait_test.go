package runwait_test

import (
	"errors"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/branchmeta/branchmetatest"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/runwait"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testenv"
	"github.com/amberpixels/f10/cli/internal/ui"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// A wait is over once finish cleared the base from the branch, or the base's
// branch is gone everywhere. Anything not read, a base that still stands and
// a task somebody holds keep it.
func TestSettledDropsAWaitOnAFinishedBase(t *testing.T) {
	for _, c := range []struct {
		name string
		ref  string // the base branch's only ref, "" for none
		set  func(t *testing.T, f *branchmetatest.Memory, root string)
		over bool
	}{
		{name: "finish cleared the base", over: true, set: func(_ *testing.T, f *branchmetatest.Memory, _ string) {
			f.Seed("FT-2/y", branchmeta.Landed, "FT-1")
		}},
		{name: "its branch gone everywhere", over: true, set: func(_ *testing.T, f *branchmetatest.Memory, _ string) {
			stacked(f)
		}},
		{name: "its branch here", ref: "refs/heads/FT-1/x", set: func(_ *testing.T, f *branchmetatest.Memory, _ string) {
			stacked(f)
		}},
		{name: "its branch on origin", ref: "refs/remotes/origin/FT-1/x", set: func(_ *testing.T, f *branchmetatest.Memory, _ string) {
			stacked(f)
		}},
		{name: "a record not read", set: func(_ *testing.T, f *branchmetatest.Memory, _ string) {
			f.FailRead("FT-2/y", branchmeta.After, errors.New("locked"))
		}},
		{name: "a batch holds the task", set: func(t *testing.T, _ *branchmetatest.Memory, root string) {
			own, err := drivestore.Acquire(root, "FT-2", 1)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(own.Release)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, root := branchmetatest.Use(t), t.TempDir()
			repo := gitxtest.Init(t, t.TempDir(), "main")
			repo.Commit("2026-12-30T12:00:00Z", "a", "a", "first")

			if c.ref != "" {
				repo.Git("update-ref", c.ref, "HEAD")
			}

			c.set(t, f, root)

			run := &state.Run{
				Task: "FT-2", Ship: "blocked", Leaf: "implement", Wait: "FT-1",
				Note: "waiting on FT-1: its branch has no code yet",
			}

			got := runwait.Settled(t.Context(), repo.Dir, storage.Root(root), "FT-2/y", run)
			if !c.over {
				if got != run {
					t.Fatalf("settled = %+v, want the run as read", got)
				}

				return
			}

			if got.Wait != "" || got.Note != "FT-1 is finished, so ship can go on" || got.Next != "f10 resume FT-2" {
				t.Errorf("settled = wait %q, note %q, next %q", got.Wait, got.Note, got.Next)
			}

			if run.Wait != "FT-1" {
				t.Error("the run as read was changed")
			}
		})
	}
}

func stacked(f *branchmetatest.Memory) {
	f.Seed("FT-2/y", branchmeta.After, "FT-1")
	f.Seed("FT-2/y", branchmeta.AfterBranch, "FT-1/x")
}

// A run that went on after its batch halted it says that the batch does not
// finish it. A run from before the halt, one of another attempt and one a
// batch holds say nothing.
func TestSettledSaysThatARunIsOutsideItsHaltedBatch(t *testing.T) {
	halt := time.Now().Add(-time.Minute)

	for _, c := range []struct {
		name, row string
		updated   time.Time
		held      bool
		outside   bool
	}{
		{name: "runs again", row: "FT-2", updated: halt.Add(30 * time.Second), outside: true},
		{name: "a rider", row: "FT-1+FT-2", updated: halt.Add(30 * time.Second), outside: true},
		{name: "before the halt", row: "FT-2", updated: halt.Add(-time.Second)},
		{name: "another attempt", row: "FT-2-c", updated: halt.Add(30 * time.Second)},
		{name: "held", row: "FT-2", updated: halt.Add(30 * time.Second), held: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()

			if err := drivestore.Create(root, &drivestore.Record{Tasks: []drivestore.Task{
				{ID: c.row, Outcome: &drivestore.Outcome{Row: "halted at ship", Code: ui.ExitHalted, At: halt}},
			}}); err != nil {
				t.Fatal(err)
			}

			if c.held {
				own, err := drivestore.Acquire(root, "FT-2", 1)
				if err != nil {
					t.Fatal(err)
				}
				defer own.Release()
			}

			run := &state.Run{Task: "FT-2", Plan: "done", Ship: "running", Leaf: "pr", Updated: c.updated}

			got := runwait.Settled(t.Context(), "/code/repo", storage.Root(root), "FT-2/y-b", run)
			if outside := got.Note != "" && got.Next == "f10 resume FT-2"; outside != c.outside {
				t.Errorf("note %q, next %q; want outside %v", got.Note, got.Next, c.outside)
			}
		})
	}
}

// A run listed for every project settles from its own checkout.
func TestSettledAtReadsTheRunsOwnCheckout(t *testing.T) {
	branchmetatest.Use(t)

	repo := gitxtest.Init(t, t.TempDir(), "FT-2/y")
	repo.Commit("2026-12-30T12:00:00Z", "a", "a", "first")

	run := &state.Run{Root: repo.Dir, Task: "FT-2", Ship: "blocked", Leaf: "implement", Wait: "FT-1"}
	if got := runwait.SettledAt(t.Context(), run); got.Wait != "" || got.Next != "f10 resume FT-2" {
		t.Errorf("settled = wait %q, next %q", got.Wait, got.Next)
	}
}
