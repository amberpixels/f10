package drive

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// workSeen is what a drive said it does with a task, each new phrase once in
// a row as `<who>: <phrase>`, and how each of its own steps ended.
type workSeen struct {
	said  []string
	ended []string
}

// seesWork reads the task's record and its status line at every step the
// drive begins and on every tick, and fails where the two part.
func seesWork(t *testing.T, in *DriveInput, r func() *DriveRun) *workSeen {
	t.Helper()

	seen := &workSeen{}
	look := func() {
		run := r()
		if in.Rec == nil || run == nil || run.O.Path == "" {
			return
		}

		row := in.Rec.Task(run.row())
		if row == nil {
			return
		}

		d, ok := row.Doing()
		raw, _ := os.ReadFile(state.WorkPath(in.StateDir, gitx.Resolved(run.O.Path)))

		if shows := ok && d.By != drivestore.ByAgent; shows != (len(raw) > 0) ||
			shows && !strings.HasSuffix(string(raw), " "+d.Text+"\n") {
			t.Errorf("the record says %+v and the status line %q", d, raw)
		}

		if !ok {
			return
		}

		if said := d.By + ": " + d.Text; len(seen.said) == 0 || seen.said[len(seen.said)-1] != said {
			seen.said = append(seen.said, said)
		}
	}

	in.Record = func(_ context.Context, _ string, e ledger.Event) {
		if e.Kind != ledger.BatchStep {
			return
		}

		p, err := ledger.Decode[*ledger.BatchStepPayload](e)
		if err != nil {
			t.Fatal(err)
		}

		if p.GetState() == workStarted {
			look()
		} else {
			seen.ended = append(seen.ended, p.GetStep()+" "+p.GetState())
		}
	}

	if sleep := in.Sleep; sleep != nil {
		in.Sleep = func(ctx context.Context, d time.Duration) error {
			look()

			return sleep(ctx, d)
		}
	}

	return seen
}

func (fx *driveFixture) seesWork(t *testing.T) *workSeen {
	t.Helper()

	return seesWork(t, fx.in, func() *DriveRun {
		if len(fx.in.Runs) == 0 {
			return nil
		}

		return fx.in.Runs[0]
	})
}

// noneLeft fails on a step the drive left on its record or a status line.
func noneLeft(t *testing.T, in *DriveInput) {
	t.Helper()

	rec, err := drivestore.Read(in.Root, in.Rec.Number)
	if err != nil {
		t.Fatal(err)
	}

	for _, row := range rec.Tasks {
		if row.Work != nil {
			t.Errorf("%s is left at %+v", row.ID, row.Work)
		}
	}

	entries, _ := os.ReadDir(in.StateDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".work") {
			t.Errorf("the status line still has %s", e.Name())
		}
	}
}

func assertWork(t *testing.T, what string, got, want []string) {
	t.Helper()

	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

// A catchup the agent has no part in says each thing the daemon does.
func TestWorkOfACleanCatchup(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "ship")
	fx.adoptsGH1()
	fx.binaryCatchup(t, &binaryCatchupFake{stops: []bool{false}}, t.TempDir())
	fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+resumeGH1, "{}")

	idle, working := listing("GH-1", "idle"), listing("GH-1", "working")
	fx.f.Script(testkit.WsList, unopened, idle, idle, idle, idle, working, idle)
	fx.onTick[6] = func() { fx.writeRun(t, "done", "", "", "") }

	seen := fx.seesWork(t)
	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	// origin has no such branch here, so there is no push to hold back
	assertWork(t, "said", seen.said, []string{"daemon: bringing in main", "daemon: testing the branch"})
	assertWork(t, "ended", seen.ended, []string{"integrate ok", "test ok"})
	noneLeft(t, fx.in)
}

// Red tests go to the agent under words of their own, and are told apart
// from the tests that follow its fix.
func TestWorkOfRedTests(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "ship")
	fx.adoptsGH1()
	fx.binaryCatchup(t, &binaryCatchupFake{stops: []bool{false}, reds: []string{"just test"}}, t.TempDir())
	fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+resumeGH1, "{}")
	red := "/f10:catchup main came in cleanly and verify is red: `just test` failed, its output is in " +
		filepath.Join(fx.in.Root, "catchup", "GH-1.log") +
		": fix it by the branch's intent, verify, and commit the fix --driven"
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+red, "{}")
	fx.agent(t, func(prompt string) {
		if prompt == resumeGH1 {
			fx.writeRun(t, "done", "", "", "")

			return
		}

		fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
		fx.reports(t, fx.clock)
	})

	seen := fx.seesWork(t)
	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	assertWork(t, "said", seen.said, []string{
		"daemon: bringing in main", "daemon: testing the branch", "agent: fixing what the tests found",
		"daemon: testing the branch",
	})
	assertWork(t, "ended", seen.ended, []string{"integrate ok", "test red", "test ok"})
	noneLeft(t, fx.in)
}

// A conflict is the agent's, and the tests after it the daemon's.
func TestWorkOfAConflict(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "ship")
	fx.adoptsGH1()
	fx.binaryCatchup(t, &binaryCatchupFake{stops: []bool{true}}, t.TempDir())
	fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+resumeGH1, "{}")
	conflict := "/f10:catchup f10 rebased GH-1 onto main (main0) and git stopped on conflicts in a.go: " +
		"settle them in place, keeping both sides, then conclude the rebase --driven"
	fx.f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+conflict, "{}")
	fx.agent(t, func(prompt string) {
		if prompt == resumeGH1 {
			fx.writeRun(t, "done", "", "", "")

			return
		}

		fx.writeShipStop(t, "partial", "pr", 4, catchupNext)
		fx.reports(t, fx.clock)
	})

	seen := fx.seesWork(t)
	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	assertWork(t, "said", seen.said, []string{
		"daemon: bringing in main", "agent: settling a conflict with main", "daemon: testing the branch",
	})
	noneLeft(t, fx.in)
}

// workDrive is a drive with a record and one task in a real directory, for
// the steps that need no tick.
func workDrive(t *testing.T, in *DriveInput) (*DriveRun, *workSeen) {
	t.Helper()

	in.Root, in.StateDir = t.TempDir(), t.TempDir()

	in.Rec = &drivestore.Record{Tasks: []drivestore.Task{{ID: "GH-1", Phase: drivestore.PhaseRunning}}}
	if err := drivestore.Create(in.Root, in.Rec); err != nil {
		t.Fatal(err)
	}

	r := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Phase: atRunning}
	r.O.Path = t.TempDir()
	in.Runs = []*DriveRun{r}

	return r, seesWork(t, in, func() *DriveRun { return r })
}

// The wait for CI keeps its start over the ticks that read it again, starts
// over on a new head, and the merge and the cleanup follow it.
func TestWorkOfAFinish(t *testing.T) {
	in, now := checksDrive()
	began := now.Add(-time.Minute)
	pending := func(sha string, started time.Time) error {
		return finish.ChecksError{URL: "https://gh/pr/9", Checks: forge.HeadChecks{
			State: forge.Pending, SHA: sha, Started: started,
			Running: []forge.Check{{Name: "test", URL: "https://gh/run/1"}},
		}}
	}
	answers := []error{pending("h1", time.Time{}), pending("h1", began), pending("h1", began), pending("h2", *now), nil}
	in.Finish = func(_ context.Context, _ io.Writer, req DriveFinish) error {
		err := answers[0]
		answers = answers[1:]

		if err == nil {
			req.Phase(finish.PhaseMerge)
			*now = now.Add(10 * time.Second)
			req.Phase(finish.PhaseCleanup)
		}

		return err
	}

	r, seen := workDrive(t, in)

	var since []time.Time

	for range 4 {
		if err := in.finishOrHold(t.Context(), r); err != nil {
			t.Fatal(err)
		}

		w := in.Rec.Task("GH-1").Work
		if w == nil || w.Step != drivestore.StepCI || w.Look != "https://gh/run/1" {
			t.Fatalf("work = %+v, want the wait for CI", w)
		}

		since = append(since, w.Since.UTC())
		*now = now.Add(30 * time.Second)
	}

	start := began.Add(time.Minute)
	if want := []time.Time{start, began, began, start}; !slices.Equal(since, want) {
		t.Errorf("since = %v, want %v", since, want)
	}

	if err := in.onTask(t.Context(), r, in.finishOrHold(t.Context(), r)); err != nil {
		t.Fatal(err)
	}

	assertWork(t, "said", seen.said, []string{
		"daemon: checking that it can merge", "daemon: waiting for CI", "daemon: merging", "daemon: cleaning up",
	})
	assertWork(t, "ended", seen.ended, []string{"ready left", "ci left", "ci ok", "merge ok", "cleanup ok"})
	noneLeft(t, in)
}

// A finish that fails, and CI past its budget, leave no step behind.
func TestWorkEndsWithAHalt(t *testing.T) {
	in, now := checksDrive("h3ad")
	r, seen := workDrive(t, in)

	if err := in.finishOrHold(t.Context(), r); err != nil {
		t.Fatal(err)
	}

	*now = now.Add(finish.ChecksBudget)

	if err := in.onTask(t.Context(), r, in.finishOrHold(t.Context(), r)); err != nil || r.End == nil ||
		r.End.Code != ui.ExitHalted {
		t.Fatalf("end = %+v, %v; want halted", r.End, err)
	}

	assertWork(t, "ended", seen.ended, []string{"ready left", "ci failed"})
	noneLeft(t, in)
}

// A finish held for a person says so, and not that it waits for a base.
func TestWorkOfASignOff(t *testing.T) {
	in, _ := checksDrive()
	in.Finish = func(context.Context, io.Writer, DriveFinish) error {
		return finish.SignOffError{Task: "GH-1", Owed: []finish.OwedSignOff{{Task: "GH-2", Who: "Ann"}}}
	}
	in.SignOffsOwed = func(context.Context, []string) []finish.OwedSignOff {
		return []finish.OwedSignOff{{Task: "GH-2", Who: "Ann"}}
	}

	r, _ := workDrive(t, in)

	for range 2 {
		if err := in.finishOrHold(t.Context(), r); err != nil {
			t.Fatal(err)
		}

		got := taskStanding(*in.Rec.Task("GH-1"), true, nil, nil)
		if !strings.HasPrefix(got, "waiting for Ann to accept GH-2, ") {
			t.Errorf("standing = %q", got)
		}
	}
}

// A slow wait for CI points at a check that still runs, not at the first one.
func TestWorkLooksAtACheckStillRunning(t *testing.T) {
	in, _ := checksDrive("")
	r, seen := workDrive(t, in)

	began := time.Unix(1_800_000_000, 0)
	for _, url := range []string{"https://gh/pr/9", "https://gh/run/lint", "https://gh/run/e2e"} {
		in.begin(t.Context(), r, drivestore.Work{Step: drivestore.StepCI, Head: "h3ad", Look: url, Since: began})

		if w := in.Rec.Task("GH-1").Work; w.Look != url || !w.Since.Equal(began) {
			t.Errorf("work = %+v, want it to look at %s", w, url)
		}
	}

	assertWork(t, "said", seen.said, []string{"daemon: waiting for CI"})
}

// Finish reads the host after a push of its own, and says so.
func TestWorkAfterFinishsOwnPush(t *testing.T) {
	in, _ := checksDrive()
	r, seen := workDrive(t, in)
	in.Finish = func(context.Context, io.Writer, DriveFinish) error {
		if d, ok := in.Rec.Task("GH-1").Doing(); !ok || d.Text != "checking that it can merge" {
			t.Errorf("while finish reads the host the task says %+v, %v", d, ok)
		}

		return nil
	}

	pushed := func() (string, error) { return workOK, nil }
	_ = in.during(t.Context(), r, drivestore.Work{Step: drivestore.StepPush}, pushed)

	if _, ok := endOf(in.finishOrHold(t.Context(), r)); !ok {
		t.Error("the finish did not end")
	}

	assertWork(t, "said", seen.said, []string{"daemon: pushing", "daemon: checking that it can merge"})
}

// A stuck catchup is named for what it does.
func TestStuckNamesNoInternalStep(t *testing.T) {
	got := taskStanding(drivestore.Task{Skill: "catchup", Stuck: "its agent still works"}, true, nil, nil)
	if got != "catching up with its base stuck: its agent still works" {
		t.Errorf("standing = %q", got)
	}
}

// A push is a step whether it goes through or not.
func TestWorkOfAPush(t *testing.T) {
	for name, c := range map[string]struct {
		run func() (string, error)
		end string
	}{
		"pushed":          {func() (string, error) { return workOK, nil }, "push ok"},
		"nothing to push": {func() (string, error) { return workLeft, nil }, "push left"},
		"refused":         {func() (string, error) { return workOK, errors.New("origin moved") }, "push failed"},
	} {
		t.Run(name, func(t *testing.T) {
			in, _ := checksDrive("")
			r, seen := workDrive(t, in)

			_ = in.during(t.Context(), r, drivestore.Work{Step: drivestore.StepPush}, c.run)

			assertWork(t, "said", seen.said, []string{"daemon: pushing"})
			assertWork(t, "ended", seen.ended, []string{c.end})
			noneLeft(t, in)
		})
	}
}

// The push after a catchup goes through the step.
func TestPushAfterCatchupIsAStep(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script("git rev-parse -q --verify refs/remotes/origin/GH-1", "old")
	f.Script("git fetch origin", "")
	f.Script("git rev-parse -q --verify HEAD", "new")
	f.Script("git merge-base --is-ancestor old HEAD", "")
	f.Script("git push origin HEAD:refs/heads/GH-1", "")

	in, _ := checksDrive("")
	r, seen := workDrive(t, in)
	r.O.Branch = "GH-1"
	r.LastCatchup = &drivestore.Catchup{Base: "origin/main", Origin: "old"}

	if err := in.pushAfterCatchup(t.Context(), r, "catchup", ""); err != nil {
		t.Fatal(err)
	}

	assertWork(t, "said", seen.said, []string{"daemon: pushing"})
	assertWork(t, "ended", seen.ended, []string{"push ok"})

	if w := r.testWork(false, "/log"); w.On != "the push" {
		t.Errorf("the tests before a push are about %q", w.On)
	}
}

// A drive that leaves while the tests run, as on an upgrade, clears the step,
// and one that died has it cleared by the next.
func TestWorkOutlivesNoDrive(t *testing.T) {
	in, _ := checksDrive("")
	r, seen := workDrive(t, in)

	in.begin(t.Context(), r, r.testWork(false, "/log"))
	in.leaveRuns(t.Context(), in.Runs)
	assertWork(t, "ended", seen.ended, []string{"test left"})
	noneLeft(t, in)

	in.save(func(rec *drivestore.Record) {
		rec.Tasks[0].Work = &drivestore.Work{Step: drivestore.StepTest, Since: time.Now()}
	})

	next := &DriveInput{Now: time.Now, Out: io.Discard}
	next.Root, next.StateDir, next.InboxDir, next.Args.Resume = in.Root, in.StateDir, t.TempDir(), in.Rec.Number

	// a dead drive's step shows nowhere, whoever asks before the next takes it up
	if all := drivestore.DoingAll(in.Root); len(all) != 0 {
		t.Errorf("a step nobody works on shows: %+v", all)
	}

	if err := next.openRecord(nil); err != nil {
		t.Fatal(err)
	}
	defer next.releaseAll()

	if w := next.Rec.Tasks[0].Work; w != nil {
		t.Errorf("the next drive kept %+v", w)
	}

	next.save(func(rec *drivestore.Record) {
		rec.Tasks[0].Work = &drivestore.Work{Step: drivestore.StepMerge, Since: time.Now()}
	})

	if d, ok := drivestore.DoingFor(drivestore.DoingAll(in.Root), "GH-1", "GH-1"); !ok || d.Text != "merging" {
		t.Errorf("a running drive's step = %+v, %v", d, ok)
	}
}

func TestSlowAfter(t *testing.T) {
	minutes := func(ms ...int) []time.Duration {
		out := make([]time.Duration, len(ms))
		for i, m := range ms {
			out[i] = time.Duration(m) * time.Minute
		}

		return out
	}

	for name, c := range map[string]struct {
		step string
		took []time.Duration
		want time.Duration
	}{
		"nothing known, tests":  {drivestore.StepTest, nil, slowLong},
		"nothing known, CI":     {drivestore.StepCI, minutes(1, 1), slowLong},
		"nothing known, a push": {drivestore.StepPush, nil, slowShort},
		"twice the median":      {drivestore.StepCI, minutes(8, 1, 9, 8, 30), 16 * time.Minute},
		"never under the floor": {drivestore.StepTest, minutes(1, 1, 1), slowFloor},
	} {
		if got := slowAfter(c.step, c.took); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// Only a run that ended well, from a known start, says how long a step takes.
func TestLedgerStepTimes(t *testing.T) {
	t.Setenv("F10_LEDGER", t.TempDir()+"/f10.db")
	f := testkit.NewFakes(t)
	f.Absent = append(f.Absent, "git ")

	main := t.TempDir()

	for i, p := range []*ledger.BatchStepPayload{
		{Step: "test", State: workOK, Seconds: 60},
		{Step: "test", State: workRed, Seconds: 0},  // stopped at a fast lint
		{Step: "ci", State: workOK, Seconds: 0},     // its start was not known
		{Step: "test", State: workLeft, Seconds: 0}, // the drive left
		{Step: "test", State: workOK, Seconds: 120},
	} {
		e := ledger.MustEvent(ledger.BatchStep, p)
		e.At, e.Task, e.Source = time.Unix(int64(1_800_000_000+i), 0), "GH-1", ledger.Observed
		RecordAt(t.Context(), main, e)
	}

	times := LedgerStepTimes(main)

	if got := times(t.Context(), "test"); !slices.Equal(got, []time.Duration{2 * time.Minute, time.Minute}) {
		t.Errorf("tests took %v", got)
	}

	if got := times(t.Context(), "ci"); len(got) != 0 {
		t.Errorf("CI took %v, want nothing known", got)
	}
}
