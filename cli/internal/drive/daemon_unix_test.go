package drive

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// The drives these tests run: a script typed as the argv's first word, and
// a resume that names itself and ends.
const (
	waitsForDrain = `trap 'exit 6' USR1; echo 5 > "$F10_BATCH_FILE"; echo batch 5; while :; do sleep 0.05; done`
	resumed       = `echo 5 > "$F10_BATCH_FILE"; echo resumed; exit 0`
)

func scriptChild(argv []string) (string, []string) {
	if argv[0] == "--resume" {
		return "/bin/sh", []string{"-c", resumed}
	}

	return "/bin/sh", []string{"-c", argv[0]}
}

// shortRunDir fits a unix socket path, which t.TempDir on macOS does not.
func shortRunDir(t *testing.T) string {
	t.Helper()

	dir, err := os.MkdirTemp("/tmp", "f10f") //nolint:usetesting // a socket path has about 100 bytes
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return dir
}

// heldBatch is waitsForDrain, except that a drain waits for release. A client
// keeps a stopping daemon only while a batch still runs there, so a batch that
// drained at once would race the test's next call. The wait also ends with the
// run dir, so a test that fails first leaves no shell behind.
func heldBatch(t *testing.T, dir string) (string, func()) {
	t.Helper()

	released := filepath.Join(dir, "released")
	script := `trap 'while [ -d "` + dir + `" ] && [ ! -e "` + released + `" ]; do sleep 0.05; done; exit 6' USR1; ` +
		`echo 5 > "$F10_BATCH_FILE"; echo batch 5; while :; do sleep 0.05; done`

	return script, func() {
		if err := os.WriteFile(released, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.b.String()
}

// testRuns serves RunService.Drive over the server with the drive's
// script as its attach key and one project, since the real handler resolves
// a project from a checkout these tests do not have.
type testRuns struct {
	f10v1connect.UnimplementedRunServiceHandler

	s *daemon.Server
}

func (r testRuns) StartBatch(
	_ context.Context,
	req *connect.Request[f10v1.StartBatchRequest],
) (*connect.Response[f10v1.StartBatchResponse], error) {
	m := req.Msg

	st, err := r.s.RunDrive(daemon.DriveSpec{
		Argv: m.GetArgs(), Dir: m.GetDir(), Root: "/r", Env: m.GetEnv(), Resume: int(m.GetResume()),
	})
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.StartBatchResponse{Log: st.Log, Attached: st.Attach, Queued: st.Queued}), nil
}

func serving(ctx context.Context, dir string) func(context.Context) error {
	return servingAt(ctx, dir, "0.1.0")
}

// servingAt is serving at a release of the caller's choosing.
func servingAt(ctx context.Context, dir, version string) func(context.Context) error {
	return func(context.Context) error {
		s := &daemon.Server{
			Dir:     dir,
			Version: version,
			Child:   scriptChild,
			Key:     func(argv []string) string { return argv[0] },
			// never the newer client's binary, which is this test's
			HandOver:      func(context.Context, string, string) error { return nil },
			HandOverGrace: time.Second,
			Handler: func(s *daemon.Server) http.Handler {
				_, h := f10v1connect.NewRunServiceHandler(testRuns{s: s})

				return h
			},
		}
		go func() { _ = s.Serve(ctx) }()

		return nil
	}
}

func awaitDrive(t *testing.T, dir string, n int) {
	t.Helper()

	for deadline := time.Now().Add(5 * time.Second); ; {
		st, _ := daemon.GetStatus(t.Context(), dir, "test")
		if len(st.Runs) == 1 && st.Runs[0].Drive == n {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("drive %d never ran: %+v", n, st)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func runReq(script string) daemon.DriveCall {
	return daemon.DriveCall{Args: []string{script}, Dir: "/"}
}

func TestFollowDriveEndsWithItsCode(t *testing.T) {
	dir := shortRunDir(t)

	var out syncBuffer

	err := followDrive(
		t.Context(),
		&out,
		dir,
		"0.1.0",
		"/r",
		runReq("echo batch 3; echo asks; exit 4"),
		serving(t.Context(), dir),
	)
	if testkit.ExitCode(err) != ui.ExitAsk {
		t.Fatalf("err = %v, want exit %d", err, ui.ExitAsk)
	}

	if out.String() != "batch 3\nasks\n" {
		t.Errorf("output = %q", out.String())
	}
}

// A plain stop ends the follower with the resume command, and starts no
// daemon to resume the drive.
func TestFollowDriveStopsWithAStop(t *testing.T) {
	dir := shortRunDir(t)

	var spawns atomic.Int32

	spawn := serving(t.Context(), dir)
	counted := func(ctx context.Context) error { spawns.Add(1); return spawn(ctx) }

	var out syncBuffer

	done := make(chan error, 1)

	go func() { done <- followDrive(t.Context(), &out, dir, "0.1.0", "/r", runReq(waitsForDrain), counted) }()

	awaitDrive(t, dir, 5)

	if err := daemon.Stop(t.Context(), dir, true, false); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if testkit.ExitCode(err) != daemon.ExitDrained {
			t.Fatalf("err = %v, want exit %d", err, daemon.ExitDrained)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the follower did not end on a stop")
	}

	if !strings.Contains(out.String(), "f10 resume goes on") {
		t.Errorf("output = %q", out.String())
	}

	if n := spawns.Load(); n != 1 {
		t.Errorf("%d daemons started, want only the first", n)
	}
}

// A newer client hands the older daemon's batch over at once. The client
// keeps the stopping daemon without waiting, and the batch drains. The
// follower follows it into the next daemon, which resumes it.
func TestFollowDriveFollowsItsBatchThroughAHandover(t *testing.T) {
	dir := shortRunDir(t)
	batch, release := heldBatch(t, dir)

	var spawns atomic.Int32

	first := serving(t.Context(), dir)
	counted := func(ctx context.Context) error { spawns.Add(1); return first(ctx) }

	var out syncBuffer

	done := make(chan error, 1)

	go func() { done <- followDrive(t.Context(), &out, dir, "0.1.0", "/r", runReq(batch), counted) }()

	awaitDrive(t, dir, 5)

	newer := &daemon.Ensurer{
		Dir: dir, Version: "0.2.0", Spawn: func(context.Context) error { spawns.Add(1); return nil },
	}

	rep, err := newer.Ensure(t.Context())
	if err != nil || rep.Version != "0.1.0" || !rep.Stopping || rep.Refresh == nil || rep.Refresh.Version != "0.2.0" {
		t.Fatalf("newer client = %+v, %v; want the handing-over daemon kept", rep, err)
	}

	release()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the follower ended with %v\n%s", err, out.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("the follower did not follow the batch through the handover\n%s", out.String())
	}

	if got := out.String(); !strings.Contains(got, "batch 5\n") || !strings.Contains(got, "resumed\n") {
		t.Errorf("output = %q, want the batch and its resumed run", got)
	}
}

// A start sent while the daemon hands over is queued and returns no error:
// the follower waits for the next daemon, which starts it, and follows it.
func TestFollowDriveFollowsAStartQueuedInAHandover(t *testing.T) {
	dir := shortRunDir(t)
	batch, release := heldBatch(t, dir)

	spawn := serving(t.Context(), dir)
	if _, err := (&daemon.Ensurer{Dir: dir, Version: "0.1.0", Spawn: spawn}).Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}

	if _, err := daemon.RunDrive(t.Context(), dir, runReq(batch)); err != nil {
		t.Fatal(err)
	}

	awaitDrive(t, dir, 5)

	newer := &daemon.Ensurer{Dir: dir, Version: "0.2.0", Spawn: func(context.Context) error { return nil }}
	if _, err := newer.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}

	var out syncBuffer

	later := runReq(`echo 7 > "$F10_BATCH_FILE"; echo later`)

	done := make(chan error, 1)

	go func() {
		done <- followDrive(t.Context(), &out, dir, "0.1.0", "/r", later, servingAt(t.Context(), dir, "0.2.0"))
	}()

	// the follower prints this once the old daemon has queued its start
	const handing = "handing over from f10 0.1.0: the batch starts on 0.2.0"

	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(out.String(), handing); {
		if time.Now().After(deadline) {
			t.Fatalf("the start was never queued: %q", out.String())
		}

		time.Sleep(10 * time.Millisecond)
	}

	release()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("err = %v\n%s", err, out.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("the follower did not follow its start into the next daemon: %q", out.String())
	}

	if got := out.String(); !strings.Contains(got, "later\n") {
		t.Errorf("output = %q, want the batch run by the next daemon", got)
	}
}

// A drive that exits for a resume is followed into its restarted run, and
// the follower ends with that run's code.
func TestFollowDriveFollowsAResume(t *testing.T) {
	dir := shortRunDir(t)

	var out syncBuffer

	err := followDrive(
		t.Context(),
		&out,
		dir,
		"0.1.0",
		"/r",
		runReq(`echo 5 > "$F10_BATCH_FILE"; echo batch 5; sleep 0.3; exit 8`),
		serving(t.Context(), dir),
	)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out.String())
	}

	if got := out.String(); !strings.Contains(got, "batch 5\n") || !strings.Contains(got, "resumed\n") {
		t.Errorf("output = %q, want both runs", got)
	}
}

// asking is a drive that stops on its asks once the daemon read its number.
const asking = `echo 5 > "$F10_BATCH_FILE"; echo batch 5 asks; sleep 0.3; exit 4`

// waitAsks shortens the wait for a resumed run and fixes whether the
// drive's record is gone.
func waitAsks(t *testing.T, gone bool) {
	t.Helper()

	poll, was := askPoll, driveGone
	askPoll, driveGone = 10*time.Millisecond, func(string, int) bool { return gone }

	t.Cleanup(func() { askPoll, driveGone = poll, was })
}

// A drive stopped on its asks is waited on, not left: the run an answer
// resumes is followed, and the follower ends with that run's code.
func TestFollowDriveWaitsThroughAnAsk(t *testing.T) {
	waitAsks(t, false)

	dir := shortRunDir(t)

	var out syncBuffer

	done := make(chan error, 1)
	go func() {
		done <- followDrive(t.Context(), &out, dir, "0.1.0", "/r", runReq(asking), serving(t.Context(), dir))
	}()

	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(out.String(), "waits on its asks"); {
		if time.Now().After(deadline) {
			t.Fatalf("the follower never waited: %q", out.String())
		}

		time.Sleep(10 * time.Millisecond)
	}

	// the answer resumes the drive, as f10 inbox answer does
	if _, err := daemon.RunDrive(t.Context(), dir, daemon.ResumeCall("/", nil, 5)); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("err = %v\n%s", err, out.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the follower never followed the resumed run: %q", out.String())
	}

	if got := out.String(); !strings.Contains(got, "batch 5 asks\n") || !strings.Contains(got, "resumed\n") {
		t.Errorf("output = %q, want both runs", got)
	}
}

// A drive stopped while it waited on its asks ends the follower with the
// ask's code.
func TestFollowDriveEndsWhenAnAskingDriveStops(t *testing.T) {
	waitAsks(t, true)

	dir := shortRunDir(t)

	var out syncBuffer

	err := followDrive(t.Context(), &out, dir, "0.1.0", "/r", runReq(asking), serving(t.Context(), dir))
	if testkit.ExitCode(err) != ui.ExitAsk {
		t.Fatalf("err = %v, want exit %d\n%s", err, ui.ExitAsk, out.String())
	}

	if !strings.Contains(out.String(), "batch 5 was stopped while it waited on its asks") {
		t.Errorf("output = %q", out.String())
	}
}
