package drive

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A task another drive holds is skipped, naming that drive: nothing is
// opened or prompted for it.
func TestDriveSkipsATaskAnotherDriveOwns(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "judge")
	fx.in.Root = t.TempDir()
	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")

	// bouncing off the lease says nothing about the owner's task
	fx.in.Record = func(_ context.Context, _ string, e ledger.Event) { t.Errorf("recorded %+v", e) }

	other, err := drivestore.Acquire(fx.in.Root, "GH-1", 7)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()

	err = fx.drive(t)
	if testkit.ExitCode(err) != ui.ExitHalted {
		t.Fatalf("err = %v, want exit %d\n%s", err, ui.ExitHalted, fx.out.String())
	}

	want := "GH-1:    owned by batch 7 (pid " + strconv.Itoa(os.Getpid()) + ")"
	if !strings.Contains(fx.out.String(), want) {
		t.Errorf("output lacks %q:\n%s", want, fx.out.String())
	}

	if fx.f.Called("wt switch") || fx.f.Called("herdr agent prompt") {
		t.Errorf("an owned task was acted on: %v", fx.f.Calls)
	}
}

// A drive that asks leaves its record with the outcome, and is answered
// by its number; rerunning the same command picks the record up, and the
// answer it takes is recorded.
func TestDriveRecordIsPickedUpByTheSameCommand(t *testing.T) {
	root := t.TempDir()

	fx := newDriveFixture(t, "GH-1", "judge")
	fx.in.Root = root
	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	fx.opens("GH-1", "ws:GH-1", "pane:1")
	fx.f.Script(
		"herdr agent prompt "+testkit.AgentOf(
			"GH-1",
		)+" "+skillPrompt(
			edition.Default,
			"judge",
			"GH-1",
			nil,
			runplan.ShipFlow{},
			false,
		),
		"{}",
	)
	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"), listing("GH-1", "idle"))
	fx.onTick[2] = func() { fx.writeRun(t, "blocked", "judge", "", "1. Rethink: [proceed | stop]") }

	if err := fx.drive(t); testkit.ExitCode(err) != ui.ExitAsk {
		t.Fatalf("err = %v", err)
	}

	if want := `answer with: f10 resume GH-1 --answer "1. … 2. …"`; !strings.Contains(fx.out.String(), want) {
		t.Errorf("output lacks %q:\n%s", want, fx.out.String())
	}

	rec, err := drivestore.Read(root, 1)
	if err != nil {
		t.Fatal(err)
	}

	if o := rec.Task("GH-1").Outcome; o == nil || o.Row != "asked at judge" || o.Code != ui.ExitAsk {
		t.Errorf("recorded outcome = %+v", o)
	}

	// the drive's leases went with it
	if _, held := drivestore.Probe(root, "GH-1"); held {
		t.Error("the task's lease outlived the drive")
	}

	fx = newDriveFixture(t, "GH-1", "judge", "--answer", "1. proceed")
	fx.in.Root = root
	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, testkit.Heads("GH-1"))
	fx.f.Script(testkit.Worktrees, testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	fx.f.Script("herdr worktree open --cwd /code/repo --path /code/repo.GH-1 --label GH-1",
		`{"result":{"workspace":{"workspace_id":"ws:GH-1"},"root_pane":{"pane_id":"pane:1"},"already_open":true}}`)
	fx.f.Script("herdr agent get pane:1", testkit.AgentFound)
	fx.writeRun(t, "blocked", "judge", "", "1. Rethink: [proceed | stop]")
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" 1. proceed", "{}")

	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"), listing("GH-1", "idle"))
	fx.onTick[1] = func() {
		// the task runs again: the outcome its last run left is gone
		if rec, err := drivestore.Read(root, 1); err != nil || rec.Task("GH-1").Outcome != nil {
			t.Errorf("record while running = %+v, %v", rec.Task("GH-1"), err)
		}
	}
	fx.onTick[2] = func() { fx.writeRun(t, "done", "", "", "") }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	if !strings.HasPrefix(fx.out.String(), "batch 1\n") {
		t.Errorf("the rerun did not pick up batch 1:\n%s", fx.out.String())
	}

	rec, err = drivestore.Read(root, 1)
	if err != nil {
		t.Fatal(err)
	}

	if o := rec.Task("GH-1").Outcome; o == nil || o.Row != "done: judge" || !rec.Done() {
		t.Errorf("recorded outcome = %+v", o)
	}

	if len(rec.Answered) != 1 || rec.Answered[0].Text != "1. proceed" || len(rec.Answers) != 0 {
		t.Errorf("answers = %+v, answered = %+v", rec.Answers, rec.Answered)
	}

	if all, _ := drivestore.List(root); len(all) != 1 {
		t.Errorf("%d records, want the one picked up", len(all))
	}
}

// An answer the drive reports unused is dropped from the record, so a
// resume never sends it to a later question.
func TestDriveDropsUnusedAnswers(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "judge", "--answer", "GH-1=1. proceed")
	fx.in.Root = t.TempDir()
	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	fx.opens("GH-1", "ws:GH-1", "pane:1")
	fx.expects("GH-1", "judge")
	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"), listing("GH-1", "idle"))
	fx.onTick[2] = func() { fx.writeRun(t, "done", "", "", "") }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	if !strings.Contains(fx.out.String(), "--answer for GH-1 went unused") {
		t.Errorf("output:\n%s", fx.out.String())
	}

	rec, err := drivestore.Read(fx.in.Root, 1)
	if err != nil {
		t.Fatal(err)
	}

	if len(rec.Answers) != 0 {
		t.Errorf("record keeps %v", rec.Answers)
	}
}

// An answer a drive kept, because it stopped before an agent took it, is
// given again on the rerun, unless the rerun gives that task another.
func TestOpenRecordKeepsAnswersNotTaken(t *testing.T) {
	root := t.TempDir()

	rec := &drivestore.Record{
		Args:    []string{"GH-1", "GH-2"},
		Answers: map[string]string{"GH-1": "1. yes", "GH-2": "1. no"},
	}
	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	in := &DriveInput{
		Root: root,
		Argv: []string{"GH-1", "GH-2", "--answer", "GH-2=2. maybe"},
		Now:  time.Now,
	}
	in.Args.Answers = []string{"GH-2=2. maybe"}

	if err := in.openRecord(answerTasks("GH-1", "GH-2")); err != nil {
		t.Fatal(err)
	}
	defer in.releaseAll()

	// only the answer carried over is the record's, whatever the rerun's says
	if want := []string{"GH-1"}; !slices.Equal(in.keptAnswers, want) {
		t.Errorf("kept answers = %q, want %q", in.keptAnswers, want)
	}

	if want := []string{"GH-1=1. yes", "GH-2=2. maybe"}; !slices.Equal(in.Args.Answers, want) {
		t.Errorf("answers = %q, want %q", in.Args.Answers, want)
	}

	// the drive's own lease is held: a second drive on the record refuses
	second := &DriveInput{
		Root: root,
		Argv: []string{"GH-1", "GH-2"},
		Now:  time.Now,
	}
	if err := second.openRecord(nil); err == nil || !strings.Contains(err.Error(), "batch 1 is running") {
		t.Errorf("second openRecord = %v", err)
	}
}

// FT-927: an inbox answer a stopped batch kept comes back as the inbox
// answer it was, with its ask, unless the rerun gives that task another.
func TestTakeAnswersRestoresAKeptInboxAnswer(t *testing.T) {
	asked := time.Date(2026, 12, 28, 22, 22, 14, 0, time.UTC)

	book := NewAnswerBook()
	book.Give(answer{Task: "GH-1", Text: "1. fix it", From: fromInbox, AskedAt: asked, Ask: "1. CI is red: [fix it]"})
	book.Give(answer{
		Task: "GH-2", Text: "1. stop", From: fromInbox, Skill: "judge", AskedAt: asked, Ask: "1. Rethink?",
	})
	book.Give(answer{Task: "GH-3", Text: "merge", From: fromFlag})

	in := &DriveInput{Rec: &drivestore.Record{Answers: book.Pending(), AnswerAsks: book.PendingAsks()}}
	// the rerun gave GH-2 an answer of its own, with the kept one's text
	in.Args.Answers = []string{"GH-1=1. fix it", "GH-2=1. stop", "GH-3=merge"}
	in.keptAnswers = []string{"GH-1", "GH-3"}

	if err := in.takeAnswers(answerTasks("GH-1", "GH-2", "GH-3")); err != nil {
		t.Fatal(err)
	}

	a, _ := in.Answers.Keyed("GH-1")
	if a.From != fromInbox || !a.AskedAt.Equal(asked) || a.Ask != "1. CI is red: [fix it]" {
		t.Errorf("the kept inbox answer = %+v, want its source and ask back", a)
	}

	if a, _ := in.Answers.Keyed("GH-2"); a.From != fromFlag || a.Skill != "" || !a.AskedAt.IsZero() {
		t.Errorf("the replaced answer = %+v, want the rerun's flag", a)
	}

	if a, _ := in.Answers.Keyed("GH-3"); a.From != fromFlag {
		t.Errorf("the kept flag = %+v, want a flag", a)
	}
}

// A bare answer whose text holds "=" stays bare: the rerun's replaces the
// kept one, or takeAnswers sees two bare answers and refuses.
func TestOpenRecordReplacesABareAnswerHoldingEquals(t *testing.T) {
	root := t.TempDir()

	rec := &drivestore.Record{Args: []string{"GH-1"}, Answers: map[string]string{"": "1. old"}}
	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	in := &DriveInput{
		Root: root,
		Argv: []string{"GH-1", "--answer", "use x=1"},
		Now:  time.Now,
	}
	in.Args.Answers = []string{"use x=1"}

	tasks := answerTasks("GH-1")
	if err := in.openRecord(tasks); err != nil {
		t.Fatal(err)
	}
	defer in.releaseAll()

	if want := []string{"use x=1"}; !slices.Equal(in.Args.Answers, want) {
		t.Errorf("answers = %q, want %q", in.Args.Answers, want)
	}

	if err := in.takeAnswers(tasks); err != nil || in.Answers.Bare != "use x=1" {
		t.Errorf("takeAnswers = %v, answer %q", err, in.Answers.Bare)
	}
}

func answerTasks(ids ...string) []DriveTask {
	tasks := make([]DriveTask, len(ids))
	for i, id := range ids {
		tasks[i] = DriveTask{Ref: ref.Ref{ID: id}}
	}

	return tasks
}

// writeShipRun records GH-1's run as the given skill's turn left it: ship
// done, with a pipeline that delivers nothing on the branch.
func (fx *driveFixture) writeShipRun(t *testing.T, skill string) {
	t.Helper()

	body := fmt.Sprintf("v 1\ntask GH-1\nroot /code/repo.GH-1\nskill %s\ncapture prior\nplan done\nship done\n"+
		"pipeline implement\nupdated %d\n", skill, fx.clock.Unix())

	if err := os.WriteFile(filepath.Join(fx.in.StateDir, "s-GH-1.state"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The agent got past a skill before the drive could send it, as after a
// drive stopped mid-ship: the skill is counted done, not prompted again.
func TestDriveSkipsAPromptTheAgentAlreadyFinished(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "plan", "ship")
	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	fx.opens("GH-1", "ws:GH-1", "pane:1")
	fx.expects("GH-1", "plan")

	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"), listing("GH-1", "idle"),
		listing("GH-1", "idle"))
	// plan's turn ends with a ship turn done too, typed in its pane
	fx.onTick[2] = func() { fx.writeShipRun(t, "ship") }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	if fx.f.Called("herdr agent prompt " + testkit.AgentOf("GH-1") + " /f10:ship") {
		t.Error("ship was prompted again")
	}

	for _, want := range []string{"GH-1 ship: already done", "GH-1:    done: plan ship"} {
		if !strings.Contains(fx.out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, fx.out.String())
		}
	}
}

// FT-533: a run that reads ship done though no ship turn ran (a catchup's
// stray write in a plan session, promoted by the Stop backstop) is no proof:
// ship is prompted.
func TestDriveSendsAShipNoShipTurnRan(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "plan", "ship")
	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	fx.opens("GH-1", "ws:GH-1", "pane:1")
	fx.expects("GH-1", "plan")
	fx.expects("GH-1", "ship")

	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"), listing("GH-1", "idle"),
		listing("GH-1", "idle"), listing("GH-1", "working"), listing("GH-1", "idle"))
	fx.onTick[2] = func() { fx.writeShipRun(t, "plan") }
	fx.onTick[4] = func() { fx.writeShipRun(t, "ship") }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	if !fx.f.Called("herdr agent prompt " + testkit.AgentOf("GH-1") + " /f10:ship") {
		t.Errorf("ship was not prompted:\n%s", fx.out.String())
	}

	if strings.Contains(fx.out.String(), "ship: already done") {
		t.Errorf("a ship no ship turn ran read as done:\n%s", fx.out.String())
	}
}

// A drive cancelled mid-run sends nothing more: its tasks end cancelled
// and their worktrees stay.
func TestDriveStopsWhenCancelled(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "judge", "ship")
	fx.in.Root = t.TempDir()
	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	fx.opens("GH-1", "ws:GH-1", "pane:1")
	fx.expects("GH-1", "judge")
	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"))
	fx.in.Record = func(_ context.Context, _ string, e ledger.Event) {
		if e.Kind != ledger.NowStarted {
			t.Errorf("recorded %+v", e)
		}
	}
	fx.onTick[1] = func() {
		var out strings.Builder
		if err := DriveCancel(&out, fx.in.Root, 1, fx.clock); err != nil {
			t.Error(err)
		}

		if !strings.Contains(out.String(), "batch 1 stopped (GH-1): pid") {
			t.Errorf("cancel said %q", out.String())
		}
	}

	if err := fx.drive(t); testkit.ExitCode(err) != ui.ExitHalted {
		t.Fatalf("err = %v\n%s", err, fx.out.String())
	}

	if !strings.Contains(fx.out.String(), "GH-1:    cancelled") {
		t.Errorf("output:\n%s", fx.out.String())
	}

	if fx.f.Called("herdr agent prompt "+testkit.AgentOf("GH-1")+" /f10:ship") || fx.f.Called("git worktree remove") {
		t.Errorf("acted after the cancel: %v", fx.f.Calls)
	}

	var list strings.Builder
	if err := DriveList(t.Context(), &list, nil, "", fx.in.Root, false, nil, nil); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"batch 1 ", "  cancelled\n", "f10 start GH-1 judge ship", "└─ GH-1:  cancelled"} {
		if !strings.Contains(list.String(), want) {
			t.Errorf("list lacks %q:\n%s", want, list.String())
		}
	}
}

// A stopped drive's open rows whose task finished outside it read finished,
// and the record on disk says so; a row whose task is not finished stays.
func TestDriveListHealsRowsFinishedOutside(t *testing.T) {
	root := t.TempDir()
	rec := &drivestore.Record{Args: []string{"GH-1", "GH-2", "GH-3"}, Tasks: []drivestore.Task{
		{ID: "GH-1", Outcome: &drivestore.Outcome{Row: "halted at catchup", Code: ui.ExitHalted}},
		{ID: "GH-2", Outcome: &drivestore.Outcome{Row: "halted at catchup", Code: ui.ExitHalted}},
		{ID: "GH-3", Skill: "ship"},
	}}

	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	finished := func(row string) bool { return row == "GH-1" || row == "GH-3" }

	var list strings.Builder
	if err := DriveList(t.Context(), &list, nil, "", root, false, finished, nil); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"GH-1:  finished", "GH-2:  halted at catchup", "GH-3:  finished"} {
		if !strings.Contains(list.String(), want) {
			t.Errorf("list lacks %q:\n%s", want, list.String())
		}
	}

	got, err := drivestore.Read(root, 1)
	if err != nil {
		t.Fatal(err)
	}

	for id, want := range map[string]string{"GH-1": drivectl.RowFinished, "GH-2": "halted at catchup", "GH-3": drivectl.RowFinished} {
		if o := got.Task(id).Outcome; o == nil || o.Row != want {
			t.Errorf("%s recorded %+v, want %q", id, o, want)
		}
	}

	if got.Task("GH-3").Skill != "" {
		t.Errorf("GH-3 kept its skill %q", got.Task("GH-3").Skill)
	}
}

// A running drive owns its record: list checks none of its rows.
func TestDriveListLeavesARunningDrive(t *testing.T) {
	root := t.TempDir()
	rec := &drivestore.Record{Args: []string{"GH-1"}, Tasks: []drivestore.Task{
		{ID: "GH-1", Outcome: &drivestore.Outcome{Row: "halted at catchup", Code: ui.ExitHalted}},
	}}

	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	before, err := os.ReadFile(drivestore.Path(root, 1))
	if err != nil {
		t.Fatal(err)
	}

	own, err := drivestore.Acquire(root, drivestore.DriveKey(1), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer own.Release()

	var list strings.Builder
	if err := DriveList(t.Context(), &list, nil, "", root, false, func(string) bool { return true }, nil); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(list.String(), "GH-1:  halted at catchup") {
		t.Errorf("list:\n%s", list.String())
	}

	if after, _ := os.ReadFile(drivestore.Path(root, 1)); !bytes.Equal(after, before) {
		t.Errorf("record changed:\n%s", after)
	}
}

func TestRecordArgs(t *testing.T) {
	got := recordArgs(
		[]string{
			"GH-1", "--answer", "1. x", "--every=5s", "--flow", "local", "--resume", "2",
			"--parallel", "3", "GH-2:opus", "--parallel=4",
		},
	)
	if want := []string{"GH-1", "--flow", "local", "GH-2:opus"}; !slices.Equal(got, want) {
		t.Errorf("recordArgs = %q, want %q", got, want)
	}
}

// A drive is the launch of each session that types it, the rerun of a
// stopped drive from a new session included; a --resume or an --answer
// relay is nobody's. The record keeps the session that created it.
func TestOpenRecordRecordsTheLaunch(t *testing.T) {
	root, stateDir := t.TempDir(), t.TempDir()

	open := func(session string, change func(*DriveInput)) *DriveInput {
		in := &DriveInput{
			Root:     root,
			StateDir: stateDir,
			Session:  session,
			Argv:     []string{"GH-1"},
			Now:      time.Now,
		}
		if change != nil {
			change(in)
		}

		if err := in.openRecord(nil); err != nil {
			t.Fatal(err)
		}

		if err := in.recordLaunch(); err != nil {
			t.Fatal(err)
		}

		in.releaseAll()

		return in
	}

	if in := open("sess-1", nil); in.Rec.Session != "sess-1" {
		t.Errorf("record session = %q", in.Rec.Session)
	}

	if in := open("sess-2", nil); in.Rec.Session != "sess-1" {
		t.Errorf("a rerun rewrote the record's session to %q", in.Rec.Session)
	}

	open("sess-3", func(in *DriveInput) { in.Args.Resume = 1 })
	open("sess-4", func(in *DriveInput) { in.Args.Answers = []string{"1. yes"} })

	for session, want := range map[string]string{"sess-1": "drive 1\n", "sess-2": "drive 1\n", "sess-3": "", "sess-4": ""} {
		b, err := os.ReadFile(state.LaunchesPath(stateDir, session))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}

		if got := string(b); got != want {
			t.Errorf("%s launches = %q, want %q", session, got, want)
		}
	}
}

// The record keeps the pane the batch was last launched from, which the
// daemon reports to. A resume keeps it.
func TestOpenRecordKeepsTheLaunchingPane(t *testing.T) {
	root := t.TempDir()

	open := func(pane string, resume int) *DriveInput {
		in := &DriveInput{Root: root, StateDir: t.TempDir(), Pane: pane, Argv: []string{"GH-1"}, Now: time.Now}
		in.Args.Resume = resume

		if err := in.openRecord(nil); err != nil {
			t.Fatal(err)
		}

		in.releaseAll()

		return in
	}

	for _, c := range []struct {
		pane   string
		resume int
		want   string
	}{
		{pane: "w1:p1", want: "w1:p1"},
		{pane: "w9:p9", resume: 1, want: "w1:p1"},
		{pane: "w2:p1", want: "w2:p1"},
		{pane: "", want: ""},
	} {
		if in := open(c.pane, c.resume); in.Rec.Pane != c.want {
			t.Errorf("pane %q (resume %d): record pane = %q, want %q", c.pane, c.resume, in.Rec.Pane, c.want)
		}
	}
}

// The cap a drive starts with is kept in its record: a rerun without
// --parallel keeps it, one with a new cap replaces it, and a drive started
// with none takes the default.
func TestOpenRecordKeepsTheCap(t *testing.T) {
	root := t.TempDir()

	open := func(argv []string, parallel int) *DriveInput {
		in := &DriveInput{
			Root:            root,
			StateDir:        t.TempDir(),
			Argv:            argv,
			DefaultParallel: 6,
			Args:            drivectl.DriveArgs{Parallel: parallel},
			Now:             time.Now,
		}
		if err := in.openRecord(nil); err != nil {
			t.Fatal(err)
		}

		in.releaseAll()

		return in
	}

	for _, c := range []struct {
		argv     []string
		parallel int
		want     int
	}{
		{[]string{"GH-1", "--parallel", "3"}, 3, 3},
		{[]string{"GH-1"}, 0, 3},
		{[]string{"GH-1", "--parallel=5"}, 5, 5},
		{[]string{"GH-1"}, 0, 5},
		{[]string{"GH-2"}, 0, 6},
	} {
		in := open(c.argv, c.parallel)
		if in.Parallel != c.want {
			t.Errorf("%q: cap %d, want %d", c.argv, in.Parallel, c.want)
		}

		rec, err := drivestore.Read(root, in.Rec.Number)
		if err != nil {
			t.Fatal(err)
		}

		if rec.Parallel != c.want {
			t.Errorf("%q: record keeps %d, want %d", c.argv, rec.Parallel, c.want)
		}
	}
}

func TestTaskStandingQueued(t *testing.T) {
	if got := taskStanding(drivestore.Task{Queued: true}, true, nil, nil); got != "queued" {
		t.Errorf("a queued task in a running drive stands %q", got)
	}

	if got := taskStanding(drivestore.Task{Queued: true}, false, nil, nil); got != "not reached" {
		t.Errorf("a queued task in a stopped drive stands %q", got)
	}
}

// A task its running drive parked, or holds at finish, stands waiting, not
// running the skill it last had in flight.
func TestTaskStandingWaiting(t *testing.T) {
	parked := drivestore.Task{Skill: "ship", Phase: drivestore.PhaseParked}
	if got := taskStanding(parked, true, nil, nil); got != "waiting on its base" {
		t.Errorf("a parked task stands %q", got)
	}

	held := drivestore.Task{Skill: "finish", Phase: drivestore.PhaseWaiting}
	if got := taskStanding(held, true, nil, nil); got != "waiting to finish after its base" {
		t.Errorf("a finish held for its base stands %q", got)
	}

	if got := taskStanding(parked, false, nil, nil); got != "stopped at ship" {
		t.Errorf("a parked task in a stopped drive stands %q", got)
	}
}

// drive list decides a row by FinishedTask. It asks the tracker unless a
// branch or a live plan decides, because an open task may ship another PR.
func TestFinishedLazily(t *testing.T) {
	cases := []struct {
		name                     string
		branched, archived, live bool
		closed, stated           bool
		wantInfo, want           bool
	}{
		{name: "closed, nothing on disk", closed: true, stated: true, wantInfo: true, want: true},
		{name: "open, nothing on disk", stated: true, wantInfo: true},
		{name: "branched", branched: true, closed: true},
		{name: "archived, no state", archived: true, wantInfo: true, want: true},
		{name: "archived, open", archived: true, stated: true, wantInfo: true},
		{name: "re-planned", archived: true, live: true, closed: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := storage.Root(t.TempDir())
			if c.archived {
				testkit.WritePlan(t, filepath.Join(root.Archive(), "GH-1.md"))
			}

			if c.live {
				testkit.WritePlan(t, root.Plan("GH-1"))
			}

			asked := false
			got := finishedLazily(root, "GH-1",
				func() (bool, error) { return c.branched, nil },
				func() tasksource.TaskInfo {
					asked = true
					return tasksource.TaskInfo{Closed: c.closed, Stated: c.stated}
				})

			if got != c.want || asked != c.wantInfo {
				t.Errorf("finishedLazily = %v, tracker asked %v; want %v, %v", got, asked, c.want, c.wantInfo)
			}
		})
	}
}

// The record names where a task stands as its phase moves: held by the cap,
// running, parked on its base, waiting at finish, ended; queued is kept
// beside the phase for readers that know only it.
func TestRecordFollowsThePhase(t *testing.T) {
	root := t.TempDir()

	rec := &drivestore.Record{Args: []string{"GH-1"}, Tasks: []drivestore.Task{{ID: "GH-1"}}}
	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	in := &DriveInput{
		Root: root,
		Out:  io.Discard,
		Rec:  rec,
	}
	in.Now = time.Now
	r := &DriveRun{Task: DriveTask{Ref: ref.Ref{ID: "GH-1"}}}

	want := func(phase string, queued bool) {
		t.Helper()

		got, err := drivestore.Read(root, rec.Number)
		if err != nil {
			t.Fatal(err)
		}

		if task := got.Tasks[0]; task.Phase != phase || task.Queued != queued {
			t.Errorf("task = %+v, want phase %q queued %v", task, phase, queued)
		}
	}

	in.Queue(r)
	want(drivestore.PhaseQueued, true)

	in.unqueue(r)
	in.enter(r, atRunning)
	want(drivestore.PhaseRunning, false)

	in.enter(r, atParked)
	want(drivestore.PhaseParked, false)

	in.enter(r, atWaiting)
	want(drivestore.PhaseWaiting, false)

	in.end(t.Context(), r, driveResult{Row: "done: ship"})
	want(drivestore.PhaseEnded, false)
}

// A parent expands into several tasks, so a later token's :profile must land
// on its own task's row, not on the row at the token's index.
func TestRecordKeepsEachTasksOwnProfile(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "GH-9:opus")
	fx.in.Root = t.TempDir()

	for _, id := range []string{"GH-1", "GH-2", "GH-3", "GH-9"} {
		fx.task(id, tasksource.TaskInfo{Body: "x"}, "")
	}

	fx.in.Tracker.Children = func(_ context.Context, r ref.Ref) ([]stack.ChildRow, error) {
		if r.ID == "GH-1" {
			return []stack.ChildRow{{ID: "GH-2"}, {ID: "GH-3"}}, nil
		}

		return nil, tasksource.ErrNoParentLink
	}

	tasks, _, err := fx.in.resolveTasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := fx.in.graph(t.Context(), tasks); err != nil {
		t.Fatal(err)
	}

	if err := fx.in.openRecord(tasks); err != nil {
		t.Fatal(err)
	}

	defer fx.in.releaseAll()

	got := make([]string, 0, len(fx.in.Rec.Tasks))
	for _, row := range fx.in.Rec.Tasks {
		got = append(got, row.ID+"="+row.Agent)
	}

	if want := "GH-2= GH-3= GH-9=opus"; strings.Join(got, " ") != want {
		t.Errorf("rows = %q, want %q", strings.Join(got, " "), want)
	}
}

// A task the batch takes up again drops its halt whatever it does next, a
// finish held on checks included. One the cap still queues has not run again.
func TestEnterDropsAHaltOnceTheTaskRuns(t *testing.T) {
	for _, c := range []struct {
		name  string
		phase runPhase
		code  int
		kept  bool
	}{
		{name: "waiting on checks", phase: atWaiting, code: ui.ExitHalted},
		{name: "queued, not opened", phase: AtHeld, code: ui.ExitHalted, kept: true},
		{name: "an open question", phase: atWaiting, code: ui.ExitAsk, kept: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, inbox := t.TempDir(), t.TempDir()
			ended := &drivestore.Outcome{Row: "halted at catchup", Code: c.code}
			rec := &drivestore.Record{Args: []string{"GH-1", "GH-2"}, Tasks: []drivestore.Task{
				{ID: "GH-1", Outcome: ended}, {ID: "GH-2", Outcome: ended},
			}}

			if err := drivestore.Create(root, rec); err != nil {
				t.Fatal(err)
			}

			for _, id := range []string{"GH-1", "GH-2"} {
				if err := asks.NoticeHalt(inbox, root, 1, id, id+" halted"); err != nil {
					t.Fatal(err)
				}
			}

			in := &DriveInput{Root: root, Out: io.Discard, Rec: rec, InboxDir: inbox}
			in.enter(&DriveRun{Task: DriveTask{Ref: ref.Ref{ID: "GH-1"}}}, c.phase)

			got, err := drivestore.Read(root, 1)
			if err != nil {
				t.Fatal(err)
			}

			if kept := got.Tasks[0].Outcome != nil; kept != c.kept {
				t.Errorf("GH-1's outcome kept = %v, want %v", kept, c.kept)
			}

			if got.Tasks[1].Outcome == nil {
				t.Error("GH-2, still halted, lost its outcome")
			}

			want := 1
			if c.kept {
				want = 2
			}

			if left, _ := os.ReadDir(asks.NoticesDir(inbox)); len(left) != want {
				t.Errorf("%d notices left, want %d", len(left), want)
			}
		})
	}
}

// A halted row whose task runs again says so, with the way back in. A run
// from before the halt, one that stopped again and a record with no time
// leave the halt.
func TestDriveListFollowsARunAfterTheHalt(t *testing.T) {
	halt := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	running := &state.Run{Task: "GH-1", Plan: "done", Ship: "running", Leaf: "pr", Updated: halt.Add(time.Minute)}
	older := &state.Run{Task: "GH-1", Plan: "done", Ship: "running", Leaf: "pr", Updated: halt.Add(-time.Minute)}
	stopped := &state.Run{Task: "GH-1", Plan: "done", Ship: "failed", Leaf: "pr", Updated: halt.Add(time.Minute)}

	const outside = "running outside the batch: f10 resume GH-1 takes it back in"

	for _, c := range []struct {
		name string
		at   time.Time
		run  *state.Run
		want string
	}{
		{"runs again", halt, running, outside},
		{"an older run", halt, older, "halted at ship"},
		{"stopped again", halt, stopped, "halted at ship"},
		{"no time kept", time.Time{}, running, "halted at ship"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if err := drivestore.Create(root, &drivestore.Record{Args: []string{"GH-1"}, Tasks: []drivestore.Task{
				{ID: "GH-1", Outcome: &drivestore.Outcome{Row: "halted at ship", Code: ui.ExitHalted, At: c.at}},
			}}); err != nil {
				t.Fatal(err)
			}

			var list strings.Builder

			again := func(_ string, since time.Time) bool { return c.run.RunsAgain(since) }
			if err := DriveList(t.Context(), &list, nil, "", root, false, nil, again); err != nil {
				t.Fatal(err)
			}

			if !strings.Contains(list.String(), "GH-1:  "+c.want) {
				t.Errorf("list lacks %q:\n%s", c.want, list.String())
			}
		})
	}
}

// The live runs are read by worktree, a suffixed row by its own.
func TestRunsAgainReadsTheTasksWorktree(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("F10_STATE_DIR", dir)

	f := testkit.NewFakes(t)
	f.Script(testkit.Worktrees, testkit.Porcelain("GH-1/x", "/code/repo.GH-1", "GH-2/x-b", "/code/repo.GH-2-b"))

	halt := time.Now().Add(-time.Minute)

	for id, root := range map[string]string{
		"GH-1": "/code/repo.GH-1", "GH-2": "/code/repo.GH-2-b", "GH-3": "/elsewhere",
	} {
		r := state.Fresh("s-" + id)
		r.Task, r.Root, r.Plan, r.Ship = id, root, "done", "running"

		if err := r.Save(t.Context(), dir, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	again := RunsAgainIn(t.Context(), "/code/repo")
	for row, want := range map[string]bool{
		"GH-1": true, "GH-1+GH-9": true, "GH-2-b": true, "GH-2-c": false, "GH-3": false, "GH-9": false,
	} {
		if got := again(row, halt); got != want {
			t.Errorf("again(%s) = %v, want %v", row, got, want)
		}
	}
}
