//go:build unix

package api

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/drive"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// drivesProject is a checkout with n drive records, the newest holding the
// GH-1 lease, and a client for its API; the project is the checkout's path.
func drivesProject(t *testing.T, n int) (string, string, f10v1connect.RunServiceClient) {
	t.Helper()

	dir := testkit.PrRepo(t)

	tg, err := target.At(t.Context(), dir, true, "test")
	if err != nil {
		t.Fatal(err)
	}

	root := tg.Layout.StorageRoot.Path()

	for i := range n {
		id := "GH-" + strconv.Itoa(i+1)
		rec := &drivestore.Record{Created: time.Now(), Args: []string{id}, Tasks: []drivestore.Task{{ID: id}}}

		if err := drivestore.Create(root, rec); err != nil {
			t.Fatal(err)
		}
	}

	l, err := drivestore.Acquire(root, "GH-1", 1)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(l.Release)

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	return dir, root, f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)
}

// status --batches lists the newest records the table shows, and every one
// with all.
func TestListBatches(t *testing.T) {
	dir, _, c := drivesProject(t, drive.DrivesShown+1)

	res, err := c.ListBatches(t.Context(), connect.NewRequest(&f10v1.ListBatchesRequest{Project: dir}))
	if err != nil {
		t.Fatal(err)
	}

	batches := res.Msg.GetBatches()
	if len(batches) != drive.DrivesShown || batches[0].GetNumber() != int32(drive.DrivesShown+1) {
		t.Errorf("batches = %d, newest %d; want the newest %d", len(batches), batches[0].GetNumber(), drive.DrivesShown)
	}

	res, err = c.ListBatches(t.Context(), connect.NewRequest(&f10v1.ListBatchesRequest{Project: dir, All: true}))
	if err != nil || len(res.Msg.GetBatches()) != drive.DrivesShown+1 {
		t.Errorf("all = %d batches, %v; want every one", len(res.Msg.GetBatches()), err)
	}
}

// The deprecated Drive, ListDrives and CancelDrive answer Unimplemented:
// v1 keeps their messages, but no handler serves them.
//
//nolint:staticcheck // the deprecated methods, called to see them refused
func TestDeprecatedRunMethodsAreUnimplemented(t *testing.T) {
	dir, _, c := drivesProject(t, 1)

	_, driveErr := c.Drive(t.Context(), connect.NewRequest(&f10v1.DriveRequest{Dir: dir, Args: []string{"GH-1"}}))
	_, listErr := c.ListDrives(t.Context(), connect.NewRequest(&f10v1.ListDrivesRequest{Project: dir}))
	_, cancelErr := c.CancelDrive(
		t.Context(),
		connect.NewRequest(&f10v1.CancelDriveRequest{Project: dir, Task: "GH-1"}),
	)

	for name, err := range map[string]error{"Drive": driveErr, "ListDrives": listErr, "CancelDrive": cancelErr} {
		if connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Errorf("%s = %v, want Unimplemented", name, err)
		}
	}
}

// A batch lists its tasks, and a stop by task stops the batch that holds it.
func TestStopBatchByTask(t *testing.T) {
	dir, root, c := drivesProject(t, 3)

	res, err := c.ListBatches(t.Context(), connect.NewRequest(&f10v1.ListBatchesRequest{Project: dir}))
	if err != nil {
		t.Fatal(err)
	}

	batches := res.Msg.GetBatches()
	if len(batches) != 3 {
		t.Fatalf("batches = %+v, want three", batches)
	}

	if got := strings.Join(batches[0].GetTasks(), " "); got != "GH-3" {
		t.Errorf("the newest batch's tasks = %q, want GH-3", got)
	}

	// GH-1's batch runs, GH-3's is stopped: a task names either
	for task, n := range map[string]int{"GH-1": 1, "GH-3": 3} {
		out, err := c.StopBatch(t.Context(), connect.NewRequest(&f10v1.StopBatchRequest{Project: dir, Task: task}))
		if err != nil {
			t.Fatal(err)
		}

		if rec, _ := drivestore.Read(root, n); rec == nil || rec.Cancelled == nil ||
			!strings.Contains(out.Msg.GetPrinted().GetStdout(), "batch "+strconv.Itoa(n)+" stopped") {
			t.Errorf("stop %s left batch %d = %+v, printed %q", task, n, rec, out.Msg.GetPrinted().GetStdout())
		}
	}

	_, err = c.StopBatch(t.Context(), connect.NewRequest(&f10v1.StopBatchRequest{Project: dir}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a stop with no task = %v, want InvalidArgument", err)
	}
}

// Resume names a batch by a task and hands the supervisor the record's
// --resume line, with the answers starting a process of their own.
func TestResumeByTask(t *testing.T) {
	sup := &fakeSup{}
	srv := httptest.NewServer(Handler(sup))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)
	dir := testkit.PrRepo(t)

	tg, err := target.At(t.Context(), dir, true, "test")
	if err != nil {
		t.Fatal(err)
	}

	root := tg.Layout.StorageRoot.Path()

	_, err = c.Resume(t.Context(), connect.NewRequest(&f10v1.ResumeRequest{Project: dir}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("a resume with nothing stopped = %v, want NotFound", err)
	}

	for _, ids := range []string{"GH-1+GH-2", "GH-3"} {
		rec := &drivestore.Record{Created: time.Now(), Args: []string{ids}, Tasks: []drivestore.Task{{ID: ids}}}
		if err := drivestore.Create(root, rec); err != nil {
			t.Fatal(err)
		}
	}

	_, err = c.Resume(t.Context(), connect.NewRequest(&f10v1.ResumeRequest{Project: dir}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "GH-1") ||
		!strings.Contains(err.Error(), "GH-3") {
		t.Errorf("a resume over two stopped batches = %v, want both named", err)
	}

	// a rider names its bundle's batch
	res, err := c.Resume(t.Context(), connect.NewRequest(&f10v1.ResumeRequest{Project: dir, Task: "GH-2"}))
	if err != nil {
		t.Fatal(err)
	}

	if res.Msg.GetBatch() != 1 || len(sup.drives) != 1 || sup.drives[0].Resume != 1 ||
		strings.Join(sup.drives[0].Argv, " ") != "--resume 1" ||
		!strings.Contains(res.Msg.GetPrinted().GetStdout(), "batch 1 resumed: f10 daemon logs GH-1 -f") {
		t.Errorf("resume GH-2 = %+v, ran %+v", res.Msg, sup.drives)
	}

	_, err = c.Resume(t.Context(), connect.NewRequest(&f10v1.ResumeRequest{
		Project: dir, Task: "GH-3", Answers: []string{"1. yes"}, Parallel: 2,
	}))
	if err != nil {
		t.Fatal(err)
	}

	if got := sup.drives[1]; got.Resume != 0 ||
		strings.Join(got.Argv, "|") != "--resume|2|--answer|1. yes|--parallel|2" {
		t.Errorf("a resume with answers ran %+v, want its own process and the flags on the line", got)
	}

	// a batch still running is attached to, which discards the line: the cap
	// reaches it through its record, read each tick
	_, err = c.Resume(t.Context(), connect.NewRequest(&f10v1.ResumeRequest{Project: dir, Task: "GH-1", Parallel: 3}))
	if err != nil {
		t.Fatal(err)
	}

	if rec, err := drivestore.Read(root, 1); err != nil || rec.Parallel != 3 {
		t.Errorf("batch 1's recorded cap = %+v, %v; want 3", rec, err)
	}

	_, err = c.Resume(t.Context(), connect.NewRequest(&f10v1.ResumeRequest{Project: dir, Task: "GH-9"}))
	if connect.CodeOf(err) != connect.CodeNotFound || !strings.Contains(err.Error(), "GH-9") {
		t.Errorf("resume GH-9 = %v, want NotFound naming it", err)
	}
}

// Stop reaches a start still queued for the daemon's refresh, which has no
// batch. The start that runs the task is dropped. One that only names the
// task in a flag stays queued.
func TestStopDropsAQueuedStart(t *testing.T) {
	dir := testkit.PrRepo(t)

	sup := &fakeSup{queued: [][]string{{"GH-8", "--after", "GH-7"}, {"GH-7+GH-9", "--plan"}}}
	srv := httptest.NewServer(Handler(sup))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)

	out, err := c.StopBatch(t.Context(), connect.NewRequest(&f10v1.StopBatchRequest{Project: dir, Task: "GH-7"}))
	if err != nil || !strings.Contains(out.Msg.GetPrinted().GetStdout(), "dropped the queued start of GH-7") {
		t.Fatalf("stop GH-7 = %v, %v", out, err)
	}

	if len(sup.queued) != 1 || sup.queued[0][0] != "GH-8" {
		t.Errorf("queued = %v, want the start that only bases on GH-7 kept", sup.queued)
	}

	// nothing queued and no batch: the refusal stands
	_, err = c.StopBatch(t.Context(), connect.NewRequest(&f10v1.StopBatchRequest{Project: dir, Task: "GH-7"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("a second stop = %v, want NotFound", err)
	}
}

// A resume of a task halted in a batch that still runs asks that batch for
// it, through the record. A task halted on its base is pointed at the base,
// and a task still working only follows.
func TestResumeTakesAHaltedTaskBack(t *testing.T) {
	sup := &fakeSup{}
	srv := httptest.NewServer(Handler(sup))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)
	dir := testkit.PrRepo(t)

	tg, err := target.At(t.Context(), dir, true, "test")
	if err != nil {
		t.Fatal(err)
	}

	root := tg.Layout.StorageRoot.Path()
	rec := &drivestore.Record{Created: time.Now(), Args: []string{"GH-1", "GH-2", "GH-3"}, Tasks: []drivestore.Task{
		{ID: "GH-1", Outcome: &drivestore.Outcome{Row: "halted at ship", Code: ui.ExitHalted}},
		{ID: "GH-2", After: "GH-1", Outcome: &drivestore.Outcome{
			Row: "halted: base GH-1 halted", Code: ui.ExitHalted, Base: "GH-1",
		}},
		{ID: "GH-3", Skill: "ship"},
	}}

	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	lease, err := drivestore.Acquire(root, drivestore.DriveKey(rec.Number), rec.Number)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(lease.Release)

	for task, want := range map[string]string{
		"GH-1": "batch 1 takes GH-1 back",
		"GH-2": "GH-2 is halted on its base GH-1, and comes back with it: f10 resume GH-1",
		"GH-3": "batch 1",
	} {
		res, err := c.Resume(t.Context(), connect.NewRequest(&f10v1.ResumeRequest{Project: dir, Task: task}))
		if err != nil {
			t.Fatal(err)
		}

		if got := res.Msg.GetPrinted().GetStdout(); !strings.Contains(got, want) {
			t.Errorf("resume %s printed %q, want %q in it", task, got, want)
		}
	}

	after, err := drivestore.Read(root, rec.Number)
	if err != nil {
		t.Fatal(err)
	}

	for i, want := range []bool{true, false, false} {
		if after.Tasks[i].Resume != want {
			t.Errorf("%s: asked back = %v, want %v", after.Tasks[i].ID, after.Tasks[i].Resume, want)
		}
	}
}
