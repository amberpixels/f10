package drive

import (
	"os"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// outsideStacked is GH-2 driven alone, its branch stacked on GH-1. Another
// batch or none holds GH-1, which is started and has a branch of its own.
func outsideStacked(t *testing.T) *driveFixture {
	t.Helper()

	fx := newDriveFixture(t, "GH-2", "ship")
	fx.task("GH-1", tasksource.TaskInfo{Body: "base"}, testkit.Heads("GH-1"))
	fx.task("GH-2", tasksource.TaskInfo{Body: "dependent"}, testkit.Heads("GH-2"))
	fx.f.Meta.Seed("GH-2", branchmeta.After, "GH-1")
	fx.f.Meta.Seed("GH-2", branchmeta.AfterBranch, "GH-1")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain("GH-1", "/code/repo.GH-1", "GH-2", "/code/repo.GH-2"))
	fx.opens("GH-2", "ws:GH-2", "pane:2")
	fx.expects("GH-2", "ship")
	fx.in.InboxDir = t.TempDir()

	return fx
}

// otherBatch records id in a batch of its own, still running its ship.
func (fx *driveFixture) otherBatch(t *testing.T, id string) {
	t.Helper()

	fx.in.Root = t.TempDir()

	rec := &drivestore.Record{Args: []string{id}, Tasks: []drivestore.Task{{ID: id, Skill: "ship"}}}
	if err := drivestore.Create(fx.in.Root, rec); err != nil {
		t.Fatal(err)
	}
}

// commits scripts id's branch gaining its first commit, at head.
func (fx *driveFixture) commits(id, head string) {
	fx.f.Script("git rev-list --count --no-merges refs/heads/"+id+" --not refs/heads/main", "1")
	fx.f.Script("git rev-parse -q --verify refs/heads/"+id, head)
}

// resent scripts ship sent to GH-2 again at entry.
func (fx *driveFixture) resent(entry string) {
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-2")+" "+
		steered(
			skillPrompt(edition.Default, "ship", "GH-2", nil, runplan.ShipFlow{}, false),
			"resume at "+entry,
		), "{}")
}

// assertParkedThenDone checks GH-2 waited on GH-1 for what, raised no ask,
// was never halted, and its resent ship reported.
func (fx *driveFixture) assertParkedThenDone(t *testing.T, what string) {
	t.Helper()

	out := fx.out.String()
	for _, want := range []string{"GH-2 ship: waiting on GH-1 for " + what, "GH-2:    done: ship"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	if strings.Contains(out, "halted") {
		t.Errorf("a base outside the batch halted the ship:\n%s", out)
	}

	if entries, _ := os.ReadDir(fx.in.InboxDir); len(entries) > 0 {
		t.Errorf("a parked ship raised an ask: %v", entries)
	}
}

// A ship whose base runs in another batch, or in none, parks on it with no
// ask, and goes again at implement once the base's branch has code.
func TestDriveParksAShipOnABaseOutsideIt(t *testing.T) {
	for _, held := range []string{"another batch", "no batch"} {
		t.Run(held, func(t *testing.T) {
			fx := outsideStacked(t)
			if held == "another batch" {
				fx.otherBatch(t, "GH-1")
			}

			fx.f.Script("git rev-list --count --no-merges refs/heads/GH-1 --not refs/heads/main", "0")
			fx.f.Script("git rev-parse -q --verify refs/heads/GH-1", "a1")
			fx.resent("implement")
			fx.f.Script(testkit.WsList,
				unopened, listing("GH-2", "idle"),
				listing("GH-2", "working"),
				listing("GH-2", "idle"), // GH-2 parks
				listing("GH-2", "idle"), // GH-1 still without code
				listing("GH-2", "idle"), // GH-1 committed
				listing("GH-2", "working"),
				listing("GH-2", "idle"))
			fx.onTick[2] = func() { fx.writeWait(t) }
			fx.onTick[4] = func() { fx.commits("GH-1", "a2") }
			fx.onTick[5] = func() { fx.writeRunFor(t, "GH-2", "done", "", "", "") }

			if err := fx.drive(t); err != nil {
				t.Fatalf("%v\n%s", err, fx.out.String())
			}

			fx.assertParkedThenDone(t, "code")
		})
	}
}

// A ship that stops before pr on a base outside the batch that origin lacks
// parks for origin, and goes again at pr once the base's branch is there.
func TestDriveParksAShipOnABaseOutsideItUntilOriginHasIt(t *testing.T) {
	fx := outsideStacked(t)
	fx.f.Script("git rev-list --count --no-merges refs/heads/GH-1 --not refs/heads/main", "1")
	fx.f.Script("git rev-parse -q --verify refs/heads/GH-1", "a1")
	fx.f.Script("git rev-parse -q --verify refs/remotes/origin/GH-1", "", "", "o1")
	fx.resent("pr")
	fx.f.Script(testkit.WsList,
		unopened, listing("GH-2", "idle"),
		listing("GH-2", "working"),
		listing("GH-2", "idle"), // GH-2 parks
		listing("GH-2", "idle"), // origin still lacks GH-1
		listing("GH-2", "idle"), // GH-1 pushed
		listing("GH-2", "working"),
		listing("GH-2", "idle"))
	fx.onTick[2] = func() { fx.writeWaitAt(t, "pr", "its branch is not on origin") }
	fx.onTick[5] = func() { fx.writeRunFor(t, "GH-2", "done", "", "", "") }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	fx.assertParkedThenDone(t, "origin")
}

// A base outside the batch that merges while the ship waits releases it,
// though finish unset the branch's record of it. The branch is caught up on
// the default branch, and ship goes again.
func TestDriveReleasesAShipWhenItsOutsideBaseMerges(t *testing.T) {
	fx := outsideStacked(t)
	fx.f.Script("git rev-list --count --no-merges refs/heads/GH-1 --not refs/heads/main", "0")
	fx.f.Script("git rev-parse -q --verify refs/heads/GH-1", "a1")
	fx.f.Script(catchupTurn("GH-2"), "{}")
	fx.f.Script(testkit.WsList,
		unopened, listing("GH-2", "idle"),
		listing("GH-2", "working"),
		listing("GH-2", "idle"),                             // GH-2 parks
		listing("GH-2", "idle"),                             // GH-1 merged
		listing("GH-2", "idle"),                             // the look before the catchup
		listing("GH-2", "working"), listing("GH-2", "idle"), // the catchup
		listing("GH-2", "idle"),
		listing("GH-2", "working"),
		listing("GH-2", "working"),
		listing("GH-2", "working"),
		listing("GH-2", "idle"))
	fx.onTick[2] = func() { fx.writeWait(t) }
	fx.onTick[3] = func() {
		// what finish leaves: the dependency swapped for landed, the branch gone
		fx.f.Meta.Seed("GH-2", branchmeta.After, "")
		fx.f.Meta.Seed("GH-2", branchmeta.AfterBranch, "")
		fx.f.Meta.Script("GH-2", branchmeta.Landed, "GH-1", "GH-1", "")
		fx.f.Script("git rev-parse -q --verify refs/heads/GH-1", "")
	}
	fx.onTick[13] = func() { fx.writeRunFor(t, "GH-2", "done", "", "", "") }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	fx.assertOrder(t, []string{
		testkit.AgentOf("GH-2") + " /f10:ship",
		testkit.AgentOf("GH-2") + " /f10:catchup",
		testkit.AgentOf("GH-2") + " /f10:ship GH-2",
	}, "herdr agent prompt")
	fx.assertParkedThenDone(t, "code")
}

// A drive started on a task whose ship already waits on a base outside it
// parks without sending ship, as after f10 resume. It sends ship once the
// base has code.
func TestDriveResumedOnAnOutsideWaitParksFirst(t *testing.T) {
	fx := newDriveFixture(t, "GH-2", "ship")
	fx.task("GH-1", tasksource.TaskInfo{Body: "base"}, testkit.Heads("GH-1"))
	fx.task("GH-2", tasksource.TaskInfo{Body: "dependent"}, testkit.Heads("GH-2"))
	fx.f.Meta.Seed("GH-2", branchmeta.After, "GH-1")
	fx.f.Meta.Seed("GH-2", branchmeta.AfterBranch, "GH-1")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain("GH-1", "/code/repo.GH-1", "GH-2", "/code/repo.GH-2"))
	fx.opens("GH-2", "ws:GH-2", "pane:2")
	fx.in.InboxDir = t.TempDir()
	fx.writeWait(t)

	fx.f.Script("git rev-list --count --no-merges refs/heads/GH-1 --not refs/heads/main", "0")
	fx.f.Script("git rev-parse -q --verify refs/heads/GH-1", "a1")
	fx.resent("implement")
	fx.onTick[2] = func() { fx.commits("GH-1", "a2") }
	fx.f.Script(testkit.WsList,
		unopened, listing("GH-2", "idle"),
		listing("GH-2", "idle"), // GH-1 still without code
		listing("GH-2", "idle"), // GH-1 committed
		listing("GH-2", "working"),
		listing("GH-2", "idle"))
	fx.onTick[3] = func() { fx.writeRunFor(t, "GH-2", "done", "", "", "") }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	fx.assertOrder(t, []string{
		testkit.AgentOf("GH-2") + " /f10:ship GH-2 resume at implement",
	}, "herdr agent prompt")
	fx.assertParkedThenDone(t, "code")
}

// A ship that stops again on an outside base that merged ends halted, so a
// base that left nothing to wait for never loops the ship.
func TestDriveHaltsASecondStopOnAMergedOutsideBase(t *testing.T) {
	fx := newDriveFixture(t, "GH-2")
	fx.f.Meta.Seed("GH-2", branchmeta.Landed, "GH-1")

	r := &DriveRun{
		Phase: atRunning, Skill: "ship", WaitHead: "through",
		Outside: &waitBase{ID: "GH-1", Branch: "GH-1"},
		O:       start.OpenedTask{Branch: "GH-2", Path: "/code/repo.GH-2"},
		Task:    DriveTask{Ref: ref.Ref{ID: "GH-2"}},
	}
	run := &state.Run{
		Ship: "blocked",
		Leaf: "implement",
		Wait: "GH-1",
		Note: "waiting on GH-1: its branch has no code yet",
	}

	if err := fx.in.onTask(t.Context(), r, fx.in.park(t.Context(), r, run)); err != nil {
		t.Fatal(err)
	}

	if r.End == nil || r.End.Code != ui.ExitHalted {
		t.Errorf("end = %+v, want a halt", r.End)
	}
}

// A batch that stops while a ship waits on a base outside it, such as when
// another task asks, names that base in its report.
func TestReportNamesAnOutsideBase(t *testing.T) {
	fx := newDriveFixture(t, "GH-2", "GH-3")
	parked := &DriveRun{
		Phase: atParked, Skill: "ship",
		Outside: &waitBase{ID: "GH-1", Branch: "GH-1"},
		Task:    DriveTask{Ref: ref.Ref{ID: "GH-2"}},
	}
	asked := &DriveRun{
		Task: DriveTask{Ref: ref.Ref{ID: "GH-3"}},
		End:  &driveResult{Row: "asked at plan", Code: ui.ExitAsk},
	}

	_ = fx.in.Report([]*DriveRun{parked, asked}, nil)

	if out := fx.out.String(); !strings.Contains(out, "waiting on GH-1") {
		t.Errorf("report = %s", out)
	}
}

// An outside base that only origin holds is read on origin, as --after stacks
// on it. Lacking a local branch does not make it merged, and code on its
// origin branch releases it.
func TestOutsideBaseOnlyOriginHolds(t *testing.T) {
	fx := newDriveFixture(t, "GH-2")
	fx.f.Meta.Seed("GH-2", branchmeta.After, "GH-1")
	fx.f.Meta.Seed("GH-2", branchmeta.AfterBranch, "GH-1")
	fx.f.Script("git rev-parse -q --verify refs/remotes/origin/GH-1", "o1")

	r := &DriveRun{
		O:    start.OpenedTask{Branch: "GH-2", Path: "/code/repo.GH-2"},
		Task: DriveTask{Ref: ref.Ref{ID: "GH-2"}},
	}

	b := fx.in.waitBase(t.Context(), r, &state.Run{Ship: "blocked", Leaf: "implement", Wait: "GH-1"})
	if b == nil || !b.origin {
		t.Fatalf("wait base = %+v, want GH-1 read on origin", b)
	}

	if fx.in.baseThrough(t.Context(), r, b) {
		t.Error("a base only origin holds read as merged")
	}

	fx.f.Script("git rev-list --count --no-merges refs/remotes/origin/GH-1 --not refs/heads/main", "1")

	if !fx.in.baseReleased(t.Context(), b) {
		t.Error("a base with code on origin did not release")
	}
}
