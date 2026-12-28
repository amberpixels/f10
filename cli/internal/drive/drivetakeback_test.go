package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// halting is the fixture for a batch whose base halts while another task
// works: GH-2 waits on GH-1, which stops at its judge on tick 2, and GH-3
// works on alone. It returns once GH-1 halted, with GH-3 still working.
func halting(t *testing.T) *driveFixture {
	t.Helper()

	fx := newDriveFixture(t, "GH-1", "GH-2", "GH-3", "judge")
	fx.in.Root = t.TempDir()
	fx.task("GH-1", tasksource.TaskInfo{Body: "base"}, "")
	fx.task("GH-2", tasksource.TaskInfo{Body: "After: GH-1"}, "")
	fx.task("GH-3", tasksource.TaskInfo{Body: "alone"}, "")
	fx.f.Script(testkit.HeadRef, "origin/main")
	// GH-2 branches from GH-1's branch, read here as a plain ref
	fx.f.Absent = append(fx.f.Absent, "git rev-parse --verify --quiet ")
	fx.f.Script(testkit.Worktrees,
		testkit.Porcelain(),
		testkit.Porcelain("GH-1", "/code/repo.GH-1"),
		testkit.Porcelain("GH-1", "/code/repo.GH-1"),
		testkit.Porcelain("GH-1", "/code/repo.GH-1", "GH-3", "/code/repo.GH-3"))

	for i, id := range []string{"GH-1", "GH-2", "GH-3"} {
		fx.opens(id, "ws:"+id, "pane:"+string(rune('1'+i)))
		fx.expects(id, "judge")
	}

	fx.f.Script("wt switch --no-cd --yes --format json --create --base GH-1 GH-2", "{}")
	fx.f.Script(testkit.WsList,
		unopened, listing("GH-1", "idle"), unopened, listing("GH-1", "idle", "GH-3", "idle"),
		listing("GH-1", "working", "GH-3", "working"))
	fx.onTick[2] = func() {
		fx.writeRunFor(t, "GH-1", "blocked", "judge", "stop: duplicate of GH-9", "")
		fx.f.Script(testkit.WsList, listing("GH-1", "idle", "GH-3", "working"))
	}

	return fx
}

// resumesGH1 asks the running batch for GH-1 back, as f10 resume does, and
// scripts the open that adopts its worktree and agent.
func (fx *driveFixture) resumesGH1(t *testing.T) {
	t.Helper()

	const id, pane = "GH-1", "pane:1"

	fx.task(id, fx.infos[id], testkit.Heads(id))
	fx.f.Script("herdr worktree open --cwd /code/repo --path /code/repo."+id+" --label "+id,
		`{"result":{"workspace":{"workspace_id":"ws:`+id+`"},"root_pane":{"pane_id":"`+pane+`"},"already_open":true}}`)
	fx.f.Script("herdr agent get "+pane, testkit.AgentFound)
	fx.f.Script("herdr pane list --workspace ws:"+id, `{"result":{"panes":[{"pane_id":"`+pane+`"}]}}`)
	fx.f.Script(testkit.Worktrees, testkit.Porcelain("GH-1", "/code/repo.GH-1", "GH-3", "/code/repo.GH-3"))

	got, _, err := drivestore.AskBack(fx.in.Root, 1, []string{id})
	if err != nil || got != drivestore.TakenBack {
		t.Fatalf("AskBack(%s) = %v, %v, want it taken back", id, got, err)
	}
}

// A halted task resumed while its batch still runs goes on from where its
// branch stands, and the dependent that waited on it follows, while the
// task that never stopped is not prompted again.
func TestDriveResumesAHaltedTaskWhileTheBatchRuns(t *testing.T) {
	fx := halting(t)
	fx.onTick[4] = func() {
		// the user settled the stop in the task's pane
		if err := os.Remove(filepath.Join(fx.in.StateDir, "s-GH-1.state")); err != nil {
			t.Fatal(err)
		}

		fx.resumesGH1(t)
	}
	fx.onTick[5] = func() {
		fx.f.Script(testkit.WsList, listing("GH-1", "working", "GH-3", "working"))
	}
	fx.onTick[6] = func() {
		fx.f.Script("git rev-list --count --no-merges refs/heads/GH-1 --not refs/heads/main", "1")
		// GH-1's judge ends, which opens GH-2 and runs its turn
		fx.f.Script(testkit.Worktrees,
			testkit.Porcelain("GH-1", "/code/repo.GH-1", "GH-3", "/code/repo.GH-3"),
			testkit.Porcelain("GH-1", "/code/repo.GH-1", "GH-2", "/code/repo.GH-2", "GH-3", "/code/repo.GH-3"))
		fx.f.Script(testkit.WsList,
			all("idle", "GH-1", "GH-3"), all("idle", "GH-1", "GH-3"), all("idle", "GH-1", "GH-2", "GH-3"),
			all("working", "GH-1", "GH-2", "GH-3"), all("idle", "GH-1", "GH-2", "GH-3"))
	}

	err := fx.drive(t)
	out := fx.out.String()

	for _, want := range []string{
		"GH-1 halted at judge: stop: duplicate of GH-9",
		"GH-1: resumed, from where its branch stands",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}

	if err != nil {
		t.Errorf("err = %v, want a clean end\n%s", err, out)
	}

	for id, want := range map[string]int{"GH-1": 2, "GH-2": 1, "GH-3": 1} {
		if got := promptsTo(fx, id); got != want {
			t.Errorf("%s was prompted %d times, want %d\n%s", id, got, want, out)
		}
	}

	rec, err := drivestore.Read(fx.in.Root, 1)
	if err != nil {
		t.Fatal(err)
	}

	if row := rec.Task("GH-1"); row.Resume || row.Outcome == nil || row.Outcome.Code != 0 {
		t.Errorf("GH-1's row = %+v, want the request cleared and a clean outcome", row)
	}
}

// A stop the run still reports holds after a resume, as it does for a
// batch resumed from stopped: the task halts again on it, unprompted.
func TestDriveHaltsAResumedTaskWhoseStopStillStands(t *testing.T) {
	fx := halting(t)
	fx.onTick[4] = func() { fx.resumesGH1(t) }
	fx.onTick[6] = func() { fx.f.Script(testkit.WsList, all("idle", "GH-1", "GH-3")) }

	err := fx.drive(t)
	out := fx.out.String()

	if testkit.ExitCode(err) != ui.ExitHalted {
		t.Fatalf("err = %v, want exit %d\n%s", err, ui.ExitHalted, out)
	}

	if got := strings.Count(out, "GH-1 halted at judge: stop: duplicate of GH-9"); got < 2 {
		t.Errorf("GH-1 halted %d times, want once more after its resume:\n%s", got, out)
	}

	if got := promptsTo(fx, "GH-1"); got != 1 {
		t.Errorf("GH-1 was prompted %d times, want 1\n%s", got, out)
	}
}

// promptsTo counts the prompts sent to id's agent.
func promptsTo(fx *driveFixture, id string) int {
	n := 0

	for _, c := range fx.f.Calls {
		if strings.HasPrefix(c, "herdr agent prompt "+testkit.AgentOf(id)+" ") {
			n++
		}
	}

	return n
}

// onLine runs do once, when the batch first prints a line holding text.
type onLine struct {
	fx   *driveFixture
	text string
	do   func()
}

func (w *onLine) Write(p []byte) (int, error) {
	n, err := w.fx.out.Write(p)

	if w.do != nil && strings.Contains(string(p), w.text) {
		do := w.do
		w.do = nil
		do()
	}

	return n, err
}

// A resume written in the batch's last tick, after it read its record, is
// still taken: the base goes on, and the dependent that had opened and
// halted on it comes back with it.
func TestDriveTakesAResumeWrittenInItsLastTick(t *testing.T) {
	fx := chained(t, "GH-1", "GH-2", "judge", "ship")
	fx.in.Root = t.TempDir()

	for _, id := range []string{"GH-1", "GH-2"} {
		fx.expects(id, "judge")
		fx.expects(id, "ship")
	}

	fx.f.Script(testkit.WsList,
		unopened, all("idle", "GH-1"),
		unopened, all("idle", "GH-1", "GH-2"),
		all("working", "GH-1", "GH-2"),
		listing("GH-1", "idle", "GH-2", "working"), // GH-1 stops on its judge
		all("idle", "GH-1", "GH-2"))
	fx.onTick[2] = func() { fx.writeRun(t, "blocked", "judge", "stop: duplicate of GH-9", "") }

	w := &onLine{fx: fx, text: "GH-2 halted before ship"}
	w.do = func() {
		if err := os.Remove(filepath.Join(fx.in.StateDir, "s-GH-1.state")); err != nil {
			t.Fatal(err)
		}

		fx.f.Script("herdr pane list --workspace ws:GH-2", `{"result":{"panes":[{"pane_id":"pane:2"}]}}`)
		fx.f.Script("herdr agent get pane:2", testkit.AgentFound)
		fx.resumesGH1(t)
		fx.f.Script(testkit.Worktrees, testkit.Porcelain("GH-1", "/code/repo.GH-1", "GH-2", "/code/repo.GH-2"))

		for i, status := range []string{"working", "idle", "working", "idle"} {
			fx.onTick[fx.sleeps+2+i] = func() { fx.f.Script(testkit.WsList, all(status, "GH-1", "GH-2")) }
		}
	}

	err := Drive(t.Context(), w, fx.in)
	out := fx.out.String()

	for _, want := range []string{
		"GH-1: resumed, from where its branch stands",
		"GH-2: resumed with its base GH-1",
		"GH-1:    done: judge ship",
		"GH-2:    done: judge ship",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	if err != nil {
		t.Errorf("err = %v, want a clean end\n%s", err, out)
	}
}

// A resume still standing in the record as the batch exits makes a batch
// the daemon runs exit to be started again, and names the command elsewhere.
func TestResumeAskedBackAtExit(t *testing.T) {
	root := t.TempDir()
	rec := batchOf(t, root, false, "GH-1", "GH-2")

	halt := func(r *drivestore.Record) {
		r.Tasks[0].Outcome = &drivestore.Outcome{Row: "halted at judge", Code: ui.ExitHalted}
	}
	if _, err := drivestore.Update(root, rec.Number, halt); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder

	in := &DriveInput{Root: root, Rec: rec, Out: &out, DaemonRun: true}
	if in.resumeAskedBack() {
		t.Fatalf("a batch with no request standing exits to resume:\n%s", out.String())
	}

	got, _, err := drivestore.AskBack(root, rec.Number, []string{"GH-1"})
	if err != nil || got != drivestore.TakenBack {
		t.Fatalf("AskBack = %v, %v", got, err)
	}

	if !in.resumeAskedBack() || !strings.Contains(out.String(), "batch 1 resumes for it") {
		t.Errorf("the standing request did not restart the batch:\n%s", out.String())
	}

	in.DaemonRun = false
	out.Reset()

	if in.resumeAskedBack() || !strings.Contains(out.String(), "f10 resume GH-1 takes it back") {
		t.Errorf("outside the daemon the command is named, not run:\n%s", out.String())
	}
}

// A task its own pane resumed comes back under the hand-back mark: the
// batch waits for that pane's turn to end, and sends the skill although
// the run still reports its stop.
func TestDriveWaitsForThePaneThatResumedItsTask(t *testing.T) {
	fx := halting(t)
	fx.onTick[4] = func() {
		fx.f.Meta.Seed("GH-1", branchmeta.Handing, "GH-1")
		fx.resumesGH1(t)
		fx.f.Script(testkit.WsList, listing("GH-1", "working", "GH-3", "working"))
	}
	fx.onTick[6] = func() { fx.f.Script(testkit.WsList, listing("GH-1", "idle", "GH-3", "working")) }
	fx.onTick[7] = func() { fx.f.Script(testkit.WsList, listing("GH-1", "working", "GH-3", "working")) }
	fx.onTick[8] = func() {
		if err := os.Remove(filepath.Join(fx.in.StateDir, "s-GH-1.state")); err != nil {
			t.Fatal(err)
		}

		fx.f.Script(testkit.WsList, all("idle", "GH-1", "GH-3"))
	}

	_ = fx.drive(t)
	out := fx.out.String()

	if !strings.Contains(out, "GH-1 judge: waiting for the pane's own turn to end") {
		t.Errorf("the batch did not wait for the pane's turn:\n%s", out)
	}

	if got := promptsTo(fx, "GH-1"); got != 2 {
		t.Errorf("GH-1 was prompted %d times, want once more after its pane rested\n%s", got, out)
	}

	if v := branchmeta.Out(t.Context(), fx.in.Main, "GH-1", branchmeta.Handing); v != "" {
		t.Errorf("the hand-back mark stayed on the branch: %q", v)
	}
}

// A run taken back keeps what its branch says until it opens again: the
// cap finds its checkout, its recorded base is not passed a second time,
// and a batch that leaves it unopened still clears the pane's mark.
func TestReopenKeepsTheBranchOfTheRunItResets(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "GH-2", "judge")
	fx.f.Meta.Seed("GH-2", branchmeta.Handing, "GH-2")

	base := &DriveRun{Task: DriveTask{Ref: ref.Ref{ID: "GH-1"}}}
	r := &DriveRun{
		Task: DriveTask{Ref: ref.Ref{ID: "GH-2"}, Base: "GH-1", source: baseBody},
		Base: base,
		O:    start.OpenedTask{Branch: "GH-2", Path: "/code/repo.GH-2"},
		End:  &driveResult{Row: "halted at judge", Code: ui.ExitHalted},
	}
	r.Phase = atRunning

	if !fx.in.reopen(r, "") {
		t.Fatalf("the run was not taken back:\n%s", fx.out.String())
	}

	if r.opened() || r.End != nil || r.Base != base {
		t.Errorf("the run = %+v, want it pending on its base again", r)
	}

	if r.Task.Branch != "GH-2" || r.Task.source != baseBranch {
		t.Errorf("branch %q, source %v: want its branch kept and its base read from it", r.Task.Branch, r.Task.source)
	}

	gate := &openGate{Trees: map[string]string{"GH-2": "/code/repo.GH-2"}}
	gate.Wss = []agentctl.Workspace{{ID: "ws:GH-2", Path: "/code/repo.GH-2"}}

	if gate.Workspace(r) == nil {
		t.Error("the cap's gate finds no workspace for the run taken back")
	}

	fx.in.dropHanding(t.Context(), r)

	if v := branchmeta.Out(t.Context(), fx.in.Main, "GH-2", branchmeta.Handing); v != "" {
		t.Errorf("the hand-back mark stayed on the branch of a run left unopened: %q", v)
	}
}
