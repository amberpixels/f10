package drive

import (
	"context"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// joins keeps the now_started rows a batch writes.
func joins(in *DriveInput) *[]ledger.Event {
	var rows []ledger.Event

	in.Record = func(_ context.Context, _ string, e ledger.Event) {
		if e.Kind == ledger.NowStarted {
			rows = append(rows, e)
		}
	}

	return &rows
}

func typedAt(t *testing.T, e ledger.Event) time.Time {
	t.Helper()

	p, err := ledger.Decode[*ledger.NowStartedPayload](e)
	if err != nil {
		t.Fatal(err)
	}

	return p.GetStartedAt().AsTime()
}

// Every way a batch is taken up, and whether it puts an open task in Now
// again: only a start somebody typed does.
func TestABatchTakenUpJoinsNowOnlyWhenItsStartWasTyped(t *testing.T) {
	argv := []string{"GH-1"}
	t0 := time.Now().Add(-time.Hour)

	parse := func(t *testing.T, argv ...string) drivectl.DriveArgs {
		t.Helper()

		a, err := drivectl.ParseDriveArgs(argv)
		if err != nil {
			t.Fatal(err)
		}

		return a
	}

	for _, c := range []struct {
		name string
		args []string
		// client is the daemon path, whose client reads the line first
		client bool
		daemon bool
		want   int
	}{
		{name: "the same line, through the daemon", args: argv, client: true, daemon: true, want: 1},
		{name: "the same line, in this process", args: argv, want: 1},
		// the daemon starts a queued or a followed line by itself later on
		{name: "the daemon runs the line again", args: argv, daemon: true},
		{name: "a resume, or a restart of the daemon", args: []string{"--resume", "1"}, client: true, daemon: true},
		{name: "a relayed answer", args: []string{"GH-1", "--answer", "1. yes"}, client: true, daemon: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			rec := &drivestore.Record{
				Created: t0, Args: argv, Tasks: []drivestore.Task{{ID: "GH-1", Opened: true, InNow: t0}},
			}

			if err := drivestore.Create(root, rec); err != nil {
				t.Fatal(err)
			}

			a := parse(t, c.args...)
			if c.client {
				TuneAttach(io.Discard, root, c.args, a)
			}

			in := &DriveInput{Root: root, Argv: c.args, Args: a, Now: time.Now, DaemonRun: c.daemon, Out: io.Discard}
			rows := joins(in)

			if err := in.openRecord(answerTasks("GH-1")); err != nil {
				t.Fatal(err)
			}
			defer in.releaseAll()

			r := in.newRun(answerTasks("GH-1")[0])
			r.O = start.OpenedTask{Task: ref.Ref{ID: "GH-1"}}

			in.joinNow(t.Context(), r)
			in.joinNow(t.Context(), r)

			if len(*rows) != c.want {
				t.Fatalf("rows = %d, want %d", len(*rows), c.want)
			}

			if c.want > 0 && !typedAt(t, (*rows)[0]).After(t0) {
				t.Error("the row names the first start, want the one typed now")
			}
		})
	}
}

// Over a batch that runs, a line that follows it, tunes it or names several
// tasks is no new start. Once the batch stopped, each is.
func TestALineOverARunningBatchIsAStartOnlyForOneTask(t *testing.T) {
	for _, c := range []struct {
		name    string
		tasks   []string
		args    drivectl.DriveArgs
		running bool
		want    bool
	}{
		{name: "one task", tasks: []string{"GH-1"}, running: true, want: true},
		{name: "following", tasks: []string{"GH-1"}, args: drivectl.DriveArgs{Follow: true}, running: true},
		{name: "a new cap", tasks: []string{"GH-1"}, args: drivectl.DriveArgs{Parallel: 2}, running: true},
		{name: "several tasks", tasks: []string{"GH-1", "GH-2"}, running: true},
		{name: "several tasks, stopped", tasks: []string{"GH-1", "GH-2"}, want: true},
		{name: "a new cap, stopped", tasks: []string{"GH-1"}, args: drivectl.DriveArgs{Parallel: 2}, want: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			rec := &drivestore.Record{Created: time.Now().Add(-time.Hour), Args: c.tasks}

			for _, id := range c.tasks {
				rec.Tasks = append(rec.Tasks, drivestore.Task{ID: id})
			}

			if err := drivestore.Create(root, rec); err != nil {
				t.Fatal(err)
			}

			if c.running {
				l, err := drivestore.Acquire(root, drivestore.DriveKey(rec.Number), rec.Number)
				if err != nil {
					t.Fatal(err)
				}
				defer l.Release()
			}

			TuneAttach(io.Discard, root, c.tasks, c.args)

			got, err := drivestore.Read(root, rec.Number)
			if err != nil || got.Launched.IsZero() == c.want {
				t.Errorf("launched = %s, %v; want it set: %t", got.Launched, err, c.want)
			}
		})
	}
}

// A record from before batches said this joins Now as of its own start, so a
// task put off since stays off.
func TestAnOlderBatchJoinsNowAsOfItsStart(t *testing.T) {
	created := time.Now().Add(-time.Hour)
	in := &DriveInput{
		Now: time.Now, Out: io.Discard, Root: t.TempDir(),
		Rec: &drivestore.Record{
			Created: created, Args: []string{"GH-1+GH-2"}, Tasks: []drivestore.Task{{ID: "GH-1+GH-2"}},
		},
	}
	rows := joins(in)

	if err := drivestore.Create(in.Root, in.Rec); err != nil {
		t.Fatal(err)
	}

	bundle := ref.Ref{ID: "GH-1", Bundle: []string{"GH-1", "GH-2"}}
	r := in.newRun(DriveTask{Ref: bundle})
	r.O = start.OpenedTask{Task: bundle}
	in.joinNow(t.Context(), r)
	in.joinNow(t.Context(), r)

	if len(*rows) != 1 || !typedAt(t, (*rows)[0]).Equal(created) {
		t.Fatalf("rows = %+v, want one as of %s", *rows, created)
	}

	p, _ := ledger.Decode[*ledger.NowStartedPayload]((*rows)[0])
	if p.GetTask() != "GH-1" || !slices.Equal(p.GetMembers(), bundle.Bundle) || (*rows)[0].Task != "GH-1" {
		t.Errorf("row = %v, want the lead with its members", p)
	}
}

// Each task joins as it opens, and the same start typed over the running
// batch says it again, which brings back a task put off meanwhile.
func TestARunningBatchJoinsNowAgainWhenItsStartIsTyped(t *testing.T) {
	fx := newDriveFixture(t, "GH-1", "judge")
	fx.clock = time.Now()
	fx.in.Root = t.TempDir()
	rows := joins(fx.in)

	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	fx.opens("GH-1", "ws:GH-1", "pane:1")
	fx.expects("GH-1", "judge")
	fx.f.Script(testkit.WsList,
		unopened, listing("GH-1", "idle"),
		listing("GH-1", "working"), listing("GH-1", "working"), listing("GH-1", "idle"))

	before := 0
	fx.onTick[1] = func() {
		before = len(*rows)
		TuneAttach(io.Discard, fx.in.Root, fx.in.Argv, drivectl.DriveArgs{Tasks: []string{"GH-1"}})
	}
	// a resume of the batch that runs says nothing
	fx.onTick[2] = func() { TuneAttach(io.Discard, fx.in.Root, nil, drivectl.DriveArgs{Resume: 1}) }

	if err := fx.drive(t); err != nil {
		t.Fatalf("%v\n%s", err, fx.out.String())
	}

	if before != 1 || len(*rows) != 2 || !typedAt(t, (*rows)[1]).After(typedAt(t, (*rows)[0])) {
		t.Errorf("rows = %d as it opened, %d in all; want 1, and 2 once the line is typed again", before, len(*rows))
	}
}

// A queued task is not started, and neither is one only planned.
func TestATaskNotBuiltDoesNotJoinNow(t *testing.T) {
	in := &DriveInput{
		Now: time.Now, Rec: &drivestore.Record{Created: time.Now()}, Args: drivectl.DriveArgs{PlanOnly: true},
	}
	rows := joins(in)
	in.joinNow(t.Context(), in.newRun(answerTasks("GH-1")[0]))

	if len(*rows) != 0 {
		t.Errorf("a plan-only batch wrote %d rows", len(*rows))
	}

	fx := newDriveFixture(t, "GH-1", "GH-2", "judge")
	fx.in.Root = t.TempDir()
	fx.task("GH-1", tasksource.TaskInfo{Body: "x"}, "")
	fx.task("GH-2", tasksource.TaskInfo{Body: "After: GH-1"}, "")
	fx.f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	fx.opens("GH-1", "ws:GH-1", "pane:1")
	fx.expects("GH-1", "judge")
	fx.f.Script(testkit.WsList, unopened, listing("GH-1", "idle"), listing("GH-1", "working"))

	opened := joins(fx.in)
	fx.onTick[1] = func() {
		if err := DriveCancel(io.Discard, fx.in.Root, 1, fx.clock); err != nil {
			t.Error(err)
		}
	}

	_ = fx.drive(t) // stopped, which is not what this reads

	if len(*opened) != 1 || (*opened)[0].Task != "GH-1" {
		t.Errorf("rows = %+v, want GH-1's alone", *opened)
	}
}
