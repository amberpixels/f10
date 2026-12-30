package drive

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// inboxFixture is a drive fixture with a record and an inbox, as the daemon
// runs it, counting notifications.
func inboxFixture(t *testing.T, args ...string) (*driveFixture, *int) {
	t.Helper()

	fx := newDriveFixture(t, args...)
	fx.in.Root, fx.in.InboxDir, fx.in.DaemonRun = t.TempDir(), t.TempDir(), true

	notified := 0
	fx.in.Notify = func(context.Context, asks.Ask) error {
		notified++

		return nil
	}

	return fx, &notified
}

// asking scripts GH-1 sent judge, then stopping on a question.
func (fx *driveFixture) asking(t *testing.T) {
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
}

// resumedOnAsk scripts a rerun finding GH-1 stopped on its question.
func (fx *driveFixture) resumedOnAsk(t *testing.T) {
	fx.adoptsGH1()
	fx.writeRun(t, "blocked", "judge", "", "1. Rethink: [proceed | stop]")

	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"), listing("GH-1", "idle"))
	fx.onTick[2] = func() { fx.writeRun(t, "done", "", "", "") }
}

// A task that asks puts its question in the inbox, naming the drive, and
// the user is told once.
func TestDriveRaisesAskIntoInbox(t *testing.T) {
	fx, notified := inboxFixture(t, "GH-1", "judge")
	fx.asking(t)

	if err := fx.drive(t); testkit.ExitCode(err) != ui.ExitAsk {
		t.Fatalf("err = %v\n%s", err, fx.out.String())
	}

	open, err := asks.Open(fx.in.InboxDir)
	if err != nil || len(open) != 1 {
		t.Fatalf("open asks = %+v, %v", open, err)
	}

	a := open[0]
	if a.Task != "GH-1" || a.Drive != 1 || a.Skill != "judge" || a.Worktree != "/code/repo.GH-1" ||
		len(a.Questions) != 1 || a.Questions[0].Default() != "proceed" {
		t.Errorf("ask = %+v", a)
	}

	if *notified != 1 || strings.Contains(fx.out.String(), "resumes for it") {
		t.Errorf("notified %d, and the drive resumed\n%s", *notified, fx.out.String())
	}
}

// An answer given through the inbox reaches the agent on the resume, as an
// --answer would, and the ask reads taken.
func TestDriveTakesInboxAnswer(t *testing.T) {
	fx, _ := inboxFixture(t, "GH-1", "judge")
	fx.resumedOnAsk(t)
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" 1. stop", "{}")

	a, _, _ := asks.Raise(fx.in.InboxDir, asks.Ask{
		Task: "GH-1", Root: fx.in.Root, Drive: 1,
		Worktree: "/code/repo.GH-1", Text: "1. Rethink: [proceed | stop]",
	}, time.Now())
	if _, err := asks.Claim(fx.in.InboxDir, a.Key(), asks.ByAsks, "1. stop", false, time.Now()); err != nil {
		t.Fatal(err)
	}

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	if !strings.Contains(fx.out.String(), "GH-1 judge: answer sent") {
		t.Errorf("output:\n%s", fx.out.String())
	}

	got, _, _ := asks.Get(fx.in.InboxDir, a.Key())
	if got.DeliveredAt.IsZero() {
		t.Error("the answer the batch sent reads as not delivered")
	}

	if got.TakenAt.IsZero() {
		t.Error("the inbox answer was not marked taken")
	}

	rec, _ := drivestore.Read(fx.in.Root, 1)
	if len(rec.Answered) != 1 || rec.Answered[0].Text != "1. stop" {
		t.Errorf("record answered = %+v", rec.Answered)
	}
}

// An answer typed in the agent's pane already reached it: the resume sends
// nothing and follows the turn.
func TestDriveFollowsPaneAnswer(t *testing.T) {
	fx, _ := inboxFixture(t, "GH-1", "judge")
	fx.resumedOnAsk(t)

	a, _, _ := asks.Raise(fx.in.InboxDir, asks.Ask{
		Task: "GH-1", Root: fx.in.Root, Drive: 1,
		Worktree: "/code/repo.GH-1", Text: "1. Rethink: [proceed | stop]",
	}, time.Now())
	if _, err := asks.Claim(fx.in.InboxDir, a.Key(), asks.ByPane, "stop", true, time.Now()); err != nil {
		t.Fatal(err)
	}

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	if fx.f.Called("herdr agent prompt") {
		t.Errorf("a pane answer was sent again: %v", fx.f.Calls)
	}

	if out := fx.out.String(); !strings.Contains(out, "following the turn") || !strings.Contains(out, "done: judge") {
		t.Errorf("output:\n%s", out)
	}
}

// An answer claimed while the drive still held its lease is not lost: the
// drive, once it lets go, exits for the daemon to start it again.
func TestDriveResumesForLateAnswer(t *testing.T) {
	fx, _ := inboxFixture(t, "GH-1", "judge")
	fx.asking(t)

	// the user answers the moment they are told, before the drive exits
	fx.in.Notify = func(_ context.Context, a asks.Ask) error {
		if _, held := drivestore.Probe(fx.in.Root, drivestore.DriveKey(1)); !held {
			t.Error("the drive's lease was free before it exited")
		}

		_, err := asks.Claim(fx.in.InboxDir, a.Key(), asks.ByAsks, "1. proceed", false, time.Now())

		return err
	}

	if err := fx.drive(t); testkit.ExitCode(err) != daemon.ExitResume {
		t.Fatalf("err = %v, want exit %d\n%s", err, daemon.ExitResume, fx.out.String())
	}

	out := fx.out.String()
	if !strings.Contains(out, "GH-1 was answered") || !strings.Contains(out, "batch 1 resumes for it") {
		t.Errorf("out = %s", out)
	}

	// outside the daemon the drive ends as it would, naming the command
	fx2, _ := inboxFixture(t, "GH-1", "judge")
	fx2.in.DaemonRun = false
	fx2.asking(t)
	fx2.in.Notify = func(_ context.Context, a asks.Ask) error {
		_, err := asks.Claim(fx2.in.InboxDir, a.Key(), asks.ByAsks, "1. proceed", false, time.Now())

		return err
	}

	if err := fx2.drive(t); testkit.ExitCode(err) != ui.ExitAsk {
		t.Fatalf("foreground err = %v\n%s", err, fx2.out.String())
	}

	if !strings.Contains(fx2.out.String(), "f10 resume GH-1 takes the answer") {
		t.Errorf("foreground out = %s", fx2.out.String())
	}
}

// A cancelled drive leaves nothing waiting in the inbox.
func TestCloseDriveAsks(t *testing.T) {
	dir, now := t.TempDir(), time.Now()

	for _, a := range []asks.Ask{
		{Task: "GH-1", Root: "/r", Drive: 2, Text: "1. x? [a | b]"},
		{Task: "GH-2", Root: "/r", Drive: 3, Text: "1. y? [a | b]"},
	} {
		if _, _, err := asks.Raise(dir, a, now); err != nil {
			t.Fatal(err)
		}
	}

	CloseDriveAsks(t.Context(), io.Discard, dir, "/r", 2, now)

	open, _ := asks.Open(dir)
	if len(open) != 1 || open[0].Task != "GH-2" {
		t.Errorf("open = %+v", open)
	}

	if left, _ := asks.Untaken(dir, "/r"); len(left) != 0 {
		t.Errorf("a cancelled ask waits to be taken: %+v", left)
	}
}

// writeAsked records GH-1's run stopped at judge on its ask, asked at at.
func (fx *driveFixture) writeAsked(t *testing.T, at time.Time) {
	t.Helper()

	body := fmt.Sprintf("v 1\ntask GH-1\nroot /code/repo.GH-1\ncapture prior\nplan done\nship blocked\nleaf judge\n"+
		"ask 1. Rethink: [proceed | stop]\nask_at %d\nupdated %d\n", at.Unix(), fx.clock.Unix())

	if err := os.WriteFile(filepath.Join(fx.in.StateDir, "s-GH-1.state"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The hook lost the run's lock, so a pane answer left the ask on the run.
// The drive's raise is then an echo and opens nothing. The batch resumes on
// the answer the agent already heard (FT-685).
func TestDriveEchoOfAPaneAnswerResumesTheBatch(t *testing.T) {
	fx, notified := inboxFixture(t, "GH-1", "judge")
	fx.asking(t)

	asked := fx.clock

	a, _, _ := asks.Raise(fx.in.InboxDir, asks.Ask{
		Task: "GH-1", Root: fx.in.Root, Worktree: "/code/repo.GH-1",
		Text: "1. Rethink: [proceed | stop]", AskedAt: asked,
	}, asked)
	if _, err := asks.Claim(fx.in.InboxDir, a.Key(), asks.ByPane, "1. stop", true, asked.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	fx.onTick[2] = func() { fx.writeAsked(t, asked) }

	if err := fx.drive(t); testkit.ExitCode(err) != daemon.ExitResume {
		t.Fatalf("err = %v, want exit %d\n%s", err, daemon.ExitResume, fx.out.String())
	}

	if open, _ := asks.Open(fx.in.InboxDir); len(open) != 0 || *notified != 0 {
		t.Errorf("the answered ask opened again: %+v, notified %d", open, *notified)
	}

	untaken, _ := asks.Untaken(fx.in.InboxDir, fx.in.Root)
	if len(untaken) != 1 || untaken[0].Drive != 1 || untaken[0].DeliveredAt.IsZero() || untaken[0].Answer != "1. stop" {
		t.Errorf("untaken = %+v", untaken)
	}

	if !strings.Contains(fx.out.String(), "batch 1 resumes for it") {
		t.Errorf("output:\n%s", fx.out.String())
	}
}

// The prompt hook moved the run back to running on a pane answer, and the pane
// stays idle until the agent works. The drive reads that as a turn in progress
// and follows it to its report without raising, settling or halting it.
func TestDriveFollowsARunTheHookMovedOffItsAsk(t *testing.T) {
	fx, notified := inboxFixture(t, "GH-1", "judge")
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
	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "working"), listing("GH-1", "idle"), listing("GH-1", "idle"),
		listing("GH-1", "working"), listing("GH-1", "idle"))
	fx.onTick[1] = func() { fx.writeRun(t, "running", "judge", "", "") }
	fx.onTick[3] = func() { fx.writeRun(t, "done", "", "", "") }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	out := fx.out.String()
	if strings.Contains(out, "halted") || strings.Contains(out, "asks") || !strings.Contains(out, "done: judge") {
		t.Errorf("output:\n%s", out)
	}

	if open, _ := asks.Open(fx.in.InboxDir); len(open) != 0 || *notified != 0 {
		t.Errorf("open = %+v, notified %d", open, *notified)
	}
}
