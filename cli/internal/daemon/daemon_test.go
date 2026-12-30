//go:build unix

package daemon

import (
	"bytes"
	"context"
	"errors"
	"io"
	stdlog "log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
)

// runDir is a short dir: a unix socket path has about 100 bytes, and the
// test temp dir's path on macOS uses most of them.
func runDir(t *testing.T) string {
	t.Helper()

	dir, err := os.MkdirTemp("/tmp", "f10d") //nolint:usetesting // t.TempDir's path is too long for a socket
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return dir
}

// shellChild runs a drive's first argument as a shell script.
func shellChild(argv []string) (string, []string) { return "/bin/sh", []string{"-c", argv[0]} }

func serve(t *testing.T, s *Server) <-chan error {
	t.Helper()

	done, stopped := make(chan error, 1), make(chan struct{})

	register(s)
	recordPasses(s)

	go func() {
		done <- s.Serve(t.Context())

		close(stopped)
	}()

	endDrives(t, s, stopped)

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := call(t.Context(), s.Dir, request{Op: opHello}, 0); err == nil {
			return done
		}

		if time.Now().After(deadline) {
			t.Fatal("the daemon did not listen")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// armIdle puts a short idle limit in force from now. serve leaves the limit
// at its default, so a test goroutine held up on a busy machine cannot lose
// the daemon before the thing that should keep it up exists.
func armIdle(s *Server) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.Idle, s.last = 50*time.Millisecond, time.Now()
}

// endDrives kills the drives and watch passes s still runs when the test ends,
// and waits for Serve, which closes stopped. One that ignores the drain would
// otherwise outlive a test that ended before its stop, and the test binary too.
func endDrives(t *testing.T, s *Server, stopped <-chan struct{}) {
	t.Helper()

	t.Cleanup(func() {
		var killed []int

		s.mu.Lock()
		for _, c := range s.runs {
			_ = c.cmd.Process.Kill()
		}

		for _, w := range s.watches {
			if w.cmd != nil {
				killed = append(killed, w.cmd.Process.Pid) // a pass leads its own group
				_ = syscall.Kill(-w.cmd.Process.Pid, syscall.SIGKILL)
			}
		}
		s.mu.Unlock()

		select {
		case <-stopped:
		case <-time.After(30 * time.Second): // far past a drain on a busy machine
			t.Error("the daemon was still serving 30s after the test ended and its drives were killed")
		}

		endGroups(killed, 5*time.Second)

		for _, pgid := range survivingGroups(passGroupsPath(s.Dir), 5*time.Second) {
			t.Errorf("a process of watch pass group %d outlived the test", pgid)

			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	})
}

func passGroupsPath(dir string) string { return filepath.Join(dir, "pass-groups") }

// recordPasses makes every pass s starts append its pid to a file first. A
// pass leads its own group, so the pid names every process the pass leaves,
// one that ended or began outside the cleanup's own kill included.
func recordPasses(s *Server) {
	pass := s.Pass
	if pass == nil {
		return
	}

	file := passGroupsPath(s.Dir)

	s.Pass = func(dir string) (string, []string) {
		name, args := pass(dir)

		// exec keeps the pid, so the recorded one is the real pass's
		return "/bin/sh", append([]string{"-c", `echo $$ >> "$0"; exec "$@"`, file, name}, args...)
	}
}

// endGroups kills each group until it is empty or wait has passed. One kill
// is not enough: a child the pass was forking when the signal arrived can
// come up after it, still in the group.
func endGroups(pgids []int, wait time.Duration) {
	for deadline := time.Now().Add(wait); ; time.Sleep(10 * time.Millisecond) {
		pgids = slices.DeleteFunc(pgids, func(pgid int) bool {
			return errors.Is(syscall.Kill(-pgid, syscall.SIGKILL), syscall.ESRCH)
		})

		if len(pgids) == 0 || time.Now().After(deadline) {
			return
		}
	}
}

// survivingGroups returns the recorded groups that still hold a process once
// wait has passed: a killed process takes a moment to be reaped.
func survivingGroups(file string, wait time.Duration) []int {
	raw, _ := os.ReadFile(file)

	var left []int

	for f := range strings.FieldsSeq(string(raw)) {
		// kill(-1) and kill(0) reach far past one group
		if pgid, err := strconv.Atoi(f); err == nil && pgid > 1 {
			left = append(left, pgid)
		}
	}

	for deadline := time.Now().Add(wait); ; time.Sleep(10 * time.Millisecond) {
		left = slices.DeleteFunc(left, func(pgid int) bool {
			return errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
		})

		if len(left) == 0 || time.Now().After(deadline) {
			return left
		}
	}
}

// The check that fails a test for a leaked pass sees a group with a live
// process, and stops seeing it once the group is gone.
func TestSurvivingGroupsSeesALivePassGroup(t *testing.T) {
	t.Parallel()

	cmd := exec.Command("/bin/sh", "-c", `sh -c 'trap "" TERM; echo up; while :; do sleep 1; done' & wait`)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	pgid := cmd.Process.Pid

	t.Cleanup(func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) })

	// a busy machine can take longer to start the child than this test takes
	// to kill its leader, and the group would then be empty
	if _, err := io.ReadFull(out, make([]byte, len("up\n"))); err != nil {
		t.Fatalf("the child did not start: %v", err)
	}

	file := filepath.Join(t.TempDir(), "pass-groups")
	if err := os.WriteFile(file, []byte(strconv.Itoa(pgid)+"\n0\n-1\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := survivingGroups(file, 50*time.Millisecond); !slices.Equal(got, []int{pgid}) {
		t.Fatalf("surviving groups = %v, want the live one, %d", got, pgid)
	}

	// the leader alone: its child, which ignores SIGTERM, keeps the group
	_ = cmd.Process.Kill()
	_ = cmd.Wait()

	if got := survivingGroups(file, 50*time.Millisecond); !slices.Equal(got, []int{pgid}) {
		t.Fatalf("surviving groups = %v, want %d, whose child still runs", got, pgid)
	}

	_ = syscall.Kill(-pgid, syscall.SIGKILL)

	if got := survivingGroups(file, 5*time.Second); len(got) != 0 {
		t.Errorf("surviving groups = %v after the group was killed", got)
	}

	if got := survivingGroups(filepath.Join(t.TempDir(), "none"), 0); len(got) != 0 {
		t.Errorf("surviving groups = %v with no pass recorded", got)
	}
}

// A recorded pass is still the pass: same script, same directory, and the
// pid it records is the one the daemon made a group leader.
func TestRecordedPassKeepsItsPid(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	s := &Server{Dir: runDir(t), Pass: passScript}
	recordPasses(s)

	name, args := s.Pass(project)
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = project, []string{"PATH=" + os.Getenv("PATH"), "MARK=a"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(passGroupsPath(s.Dir))
	if got := strings.TrimSpace(string(raw)); got != strconv.Itoa(cmd.Process.Pid) {
		t.Errorf("recorded %q, want the pass's pid %d", got, cmd.Process.Pid)
	}

	if got := passes(t, project); !slices.Equal(got, []string{"pass_a"}) {
		t.Errorf("passes = %v, want the original script's line", got)
	}
}

func waitExit(t *testing.T, log string) Exit {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if exit, ok := ReadExit(log); ok {
			return exit
		}

		if time.Now().After(deadline) {
			t.Fatalf("%s never exited", log)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func TestServeRunsAndAttaches(t *testing.T) {
	t.Parallel()

	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild}
	serve(t, s)

	req := request{
		Op: opRun,
		Argv: []string{
			`echo 3 > "$F10_BATCH_FILE"; echo r > "$F10_BATCH_REPORT"; echo batch 3; sleep 0.3; echo done; exit 4`,
		},
		Dir:  "/",
		Root: "/r",
		Key:  "GH-1",
	}

	first, err := call(t.Context(), s.Dir, req, 0)
	if err != nil {
		t.Fatal(err)
	}

	second, err := call(t.Context(), s.Dir, req, 0)
	if err != nil {
		t.Fatal(err)
	}

	if !second.Attach || second.Log != first.Log {
		t.Errorf("second client got %+v, want to attach to %s", second, first.Log)
	}

	other := req
	other.Root = "/other"

	if rep, err := call(t.Context(), s.Dir, other, 0); err != nil || rep.Attach {
		t.Errorf("another project's drive attached: %+v, %v", rep, err)
	}

	if exit := waitExit(t, first.Log); exit != (Exit{Code: 4, Drive: 3}) {
		t.Errorf("exit = %+v, want 4 of batch 3", exit)
	}

	raw, _ := os.ReadFile(first.Log)
	if string(raw) != "batch 3\ndone\n" {
		t.Errorf("log = %q", raw)
	}

	if got := FindLog(s.Dir, "/r", 3); got != first.Log {
		t.Errorf("FindLog = %q, want %q", got, first.Log)
	}

	// the drive's report goes beside its log, where a follower reads it
	if r, ok := ReadReport(first.Log); !ok || r.Text != "r\n" {
		t.Errorf("report = %+v, %v; want the file %s names", r, ok, ReportFileEnv)
	}
}

// A resumed drive tells the daemon its number only once it has taken the
// answer; a rerun of its command before then still attaches.
func TestServeAttachesToAResumeBeforeItsNumber(t *testing.T) {
	t.Parallel()

	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild}
	serve(t, s)

	root := t.TempDir()

	rec := &drivestore.Record{Args: []string{"FT-1", "FT-2"}}
	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	resume, err := call(t.Context(), s.Dir, request{
		Op:     opRun,
		Argv:   []string{`sleep 0.5; echo 1 > "$F10_BATCH_FILE"; sleep 0.3`},
		Dir:    "/",
		Root:   root,
		Resume: rec.Number,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"FT-1 FT-2", "ft-1 ft-2"} {
		rerun, err := call(
			t.Context(),
			s.Dir,
			request{Op: opRun, Argv: []string{"exit 1"}, Dir: "/", Root: root, Key: key},
			0,
		)
		if err != nil {
			t.Fatal(err)
		}

		if !rerun.Attach || rerun.Log != resume.Log {
			t.Errorf("rerun with key %q got %+v, want to attach to %s", key, rerun, resume.Log)
		}
	}

	waitExit(t, resume.Log)
}

// A resume is indexed under its number at start, so a run that ends before
// it reports its number is still found by FindLog.
func TestServeIndexesAResumeAtStart(t *testing.T) {
	t.Parallel()

	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild}
	serve(t, s)

	resume, err := call(t.Context(), s.Dir, request{
		Op:     opRun,
		Argv:   []string{"exit 4"},
		Dir:    "/",
		Root:   "/r",
		Resume: 7,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	waitExit(t, resume.Log)

	if got := FindLog(s.Dir, "/r", 7); got != resume.Log {
		t.Errorf("FindLog = %q, want %q", got, resume.Log)
	}
}

// The other order: a resume sent while a drive started by its command line
// has not reported its number attaches to it too.
func TestServeAttachesAResumeToAnUnnumberedDrive(t *testing.T) {
	t.Parallel()

	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild}
	serve(t, s)

	root := t.TempDir()

	rec := &drivestore.Record{Args: []string{"FT-1", "FT-2"}}
	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	first, err := call(t.Context(), s.Dir, request{
		Op:   opRun,
		Argv: []string{`sleep 0.5; echo 1 > "$F10_BATCH_FILE"; sleep 0.3`},
		Dir:  "/",
		Root: root,
		Key:  "FT-1 FT-2",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	resume, err := call(t.Context(), s.Dir, request{
		Op:     opRun,
		Argv:   []string{"exit 1"},
		Dir:    "/",
		Root:   root,
		Resume: rec.Number,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	if !resume.Attach || resume.Log != first.Log {
		t.Errorf("resume got %+v, want to attach to %s", resume, first.Log)
	}

	// a cancelled record with the same command line names another drive
	cancelled := time.Now()
	old := &drivestore.Record{Args: rec.Args, Cancelled: &cancelled}

	if err := drivestore.Create(root, old); err != nil {
		t.Fatal(err)
	}

	stale, err := call(t.Context(), s.Dir, request{
		Op:     opRun,
		Argv:   []string{"exit 1"},
		Dir:    "/",
		Root:   root,
		Resume: old.Number,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	if stale.Attach {
		t.Errorf("a resume of cancelled drive %d attached to %s", old.Number, stale.Log)
	}

	waitExit(t, first.Log)
}

func TestServeExitsWhenIdle(t *testing.T) {
	t.Parallel()

	s := &Server{
		Dir: runDir(t), Version: "v1", Child: shellChild, Tick: 10 * time.Millisecond,
	}
	done := serve(t, s)

	armIdle(s)

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("an idle daemon did not exit")
	}

	if _, err := os.Stat(SocketPath(s.Dir)); !os.IsNotExist(err) {
		t.Errorf("socket left behind: %v", err)
	}
}

// A drain stops each drive at its tick (exit 6), and the next daemon
// resumes it by its record number with the same dir and environment.
func TestDrainResumesInTheNextDaemon(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	s := &Server{Dir: dir, Version: "v1", Child: shellChild}
	done := serve(t, s)

	script := `trap 'exit 6' USR1; echo 5 > "$F10_BATCH_FILE"; while :; do sleep 0.05; done`

	rep, err := call(
		t.Context(),
		dir,
		request{Op: opRun, Argv: []string{script}, Dir: "/", Root: "/r", Env: []string{"A=1"}},
		0,
	)
	if err != nil {
		t.Fatal(err)
	}

	for deadline := time.Now().Add(5 * time.Second); ; {
		st, _ := call(t.Context(), dir, request{Op: opStatus}, 0)
		if len(st.Runs) == 1 && st.Runs[0].Drive == 5 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("the drive never named itself: %+v", st)
		}

		time.Sleep(10 * time.Millisecond)
	}

	if _, err := call(t.Context(), dir, request{Op: opStop, Drain: true, Upgrade: true}, 0); err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if exit := waitExit(t, rep.Log); exit != (Exit{Code: ExitDrained, Drive: 5, Reason: ReasonUpgrade}) {
		t.Fatalf("drained drive exited %+v", exit)
	}

	var (
		mu  sync.Mutex
		got [][]string
	)

	next := &Server{Dir: dir, Version: "v2", Child: func(argv []string) (string, []string) {
		mu.Lock()
		got = append(got, argv)
		mu.Unlock()

		return "/bin/sh", []string{"-c", `echo 5 > "$F10_BATCH_FILE"; echo "$A"`}
	}}
	serve(t, next)

	mu.Lock()
	defer mu.Unlock()

	if len(got) != 1 || !slices.Equal(got[0], []string{"--resume", "5"}) {
		t.Errorf("the next daemon ran %v, want one --resume 5", got)
	}

	if _, err := os.Stat(drainedPath(dir)); !os.IsNotExist(err) {
		t.Errorf("drained list left after the resume: %v", err)
	}
}

func TestEnsureStartsOneDaemon(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var spawns atomic.Int32

	ensurer := func(version string) *Ensurer {
		return &Ensurer{Dir: dir, Version: version, Spawn: func(context.Context) error {
			spawns.Add(1)

			go func() { _ = (&Server{Dir: dir, Version: version, Child: shellChild}).Serve(ctx) }()

			return nil
		}}
	}

	var wg sync.WaitGroup

	errs := make(chan error, 2)

	for range 2 {
		wg.Go(func() {
			_, err := ensurer("0.1.0").Ensure(ctx)
			errs <- err
		})
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	if n := spawns.Load(); n != 1 {
		t.Errorf("two clients started %d daemons", n)
	}

	// a newer client replaces the idle daemon at once, with no drain
	var drained string

	e := ensurer("0.2.0")
	e.Draining = func(old string) { drained = old }

	rep, err := e.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if rep.Version != "0.2.0" || drained != "" || spawns.Load() != 2 {
		t.Errorf("replaced to %+v, drained %q, spawns %d", rep, drained, spawns.Load())
	}
}

// A plain stop drains too, but hands nothing to a next daemon: the drive's
// exit says it stopped, and the next daemon resumes nothing.
func TestStopKeepsNoDrainedList(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	s := &Server{Dir: dir, Version: "v1", Child: shellChild}
	done := serve(t, s)

	script := `trap 'exit 6' USR1; echo 5 > "$F10_BATCH_FILE"; while :; do sleep 0.05; done`

	rep, err := call(t.Context(), dir, request{Op: opRun, Argv: []string{script}, Dir: "/", Root: "/r"}, 0)
	if err != nil {
		t.Fatal(err)
	}

	waitNumbered(t, dir, 5)

	if _, err := call(t.Context(), dir, request{Op: opStop, Drain: true}, 0); err != nil {
		t.Fatal(err)
	}

	<-done

	if exit := waitExit(t, rep.Log); exit.Reason != ReasonStopped || exit.Drive != 5 {
		t.Errorf("stopped drive exited %+v", exit)
	}

	if _, err := os.Stat(drainedPath(dir)); !os.IsNotExist(err) {
		t.Errorf("a plain stop left a drained list: %v", err)
	}
}

// A drive that ignores the drain keeps the socket up, so a stop --now can
// end it rather than waiting out DrainWait.
func TestStopNowCutsADrainShort(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	s := &Server{Dir: dir, Version: "v1", Child: shellChild, DrainWait: time.Hour}
	done := serve(t, s)

	if _, err := call(
		t.Context(),
		dir,
		request{
			Op:   opRun,
			Argv: []string{`trap '' USR1; echo 2 > "$F10_BATCH_FILE"; while :; do sleep 0.05; done`},
			Dir:  "/",
			Root: "/r",
		},
		0,
	); err != nil {
		t.Fatal(err)
	}

	waitNumbered(t, dir, 2)

	if _, err := call(t.Context(), dir, request{Op: opStop, Drain: true}, 0); err != nil {
		t.Fatal(err)
	}

	st, err := call(t.Context(), dir, request{Op: opStatus}, 0)
	if err != nil || !st.Stopping {
		t.Fatalf("a draining daemon's status = %+v, %v", st, err)
	}

	if _, err := call(t.Context(), dir, request{Op: opStop}, 0); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stop --now did not end the drain")
	}
}

// A test that ends before it stops its daemon leaves no drive behind, even
// one that ignores the drain.
func TestADriveEndsWithItsTest(t *testing.T) {
	t.Parallel()

	var pid int

	t.Run("a drive that ignores the drain", func(t *testing.T) {
		dir := runDir(t)
		serve(t, &Server{Dir: dir, Version: "v1", Child: shellChild, DrainWait: time.Hour})

		script := `trap '' USR1; echo 2 > "$F10_BATCH_FILE"; while :; do sleep 0.05; done`
		run := request{Op: opRun, Argv: []string{script}, Dir: "/", Root: "/r"}
		if _, err := call(t.Context(), dir, run, 0); err != nil {
			t.Fatal(err)
		}

		// the number comes after the trap, and a drain before the trap would end the shell
		waitNumbered(t, dir, 2)

		st, err := call(t.Context(), dir, request{Op: opStatus}, 0)
		if err != nil || len(st.Runs) != 1 {
			t.Fatalf("status = %+v, %v", st, err)
		}

		pid = st.Runs[0].PID
	})

	if pid == 0 {
		t.Fatal("the drive never started")
	}

	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		_ = syscall.Kill(pid, syscall.SIGKILL)

		t.Errorf("drive %d outlived its test: %v", pid, err)
	}

	// a daemon still waiting for the lease has served nothing to end
	t.Run("a daemon awaiting the lease", func(t *testing.T) {
		dir := runDir(t)
		serve(t, &Server{Dir: dir, Version: "v1", Child: shellChild})
		serve(t, &Server{Dir: dir, Version: "v2", Child: shellChild, AwaitLease: 10 * time.Second})
	})
}

func TestNewer(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"0.46.0", "0.45.9", true},
		{"v1.0.0", "0.99.0", true},
		{"0.45.0", "0.46.0", false},
		{"0.45.0", "0.45.0", false},
		{"devel abc", "0.45.0", false},
		{"0.45.0", "devel abc", false},
	} {
		if got := Newer(tc.a, tc.b); got != tc.want {
			t.Errorf("Newer(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}

func TestPruneLogsKeepsRunningAndRecent(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	logs := logsDir(dir)

	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}

	old, recent, running := logs+"/old.log", logs+"/recent.log", logs+"/running.log"
	for _, p := range []string{old, recent, running} {
		_ = os.WriteFile(p, nil, 0o600)
	}

	_ = writeExit(old, Exit{Code: 0, Drive: 1})
	_ = writeExit(recent, Exit{Code: 0, Drive: 2})

	past := time.Now().Add(-2 * logAge)
	_ = os.Chtimes(old, past, past)
	_ = os.Chtimes(running, past, past)
	_ = os.WriteFile(logs+"/index", []byte("/r\t1\t"+old+"\n/r\t2\t"+recent+"\n"), 0o600)

	pruneLogs(dir, time.Now())

	for p, want := range map[string]bool{old: false, recent: true, running: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", p, err == nil, want)
		}
	}

	if FindLog(dir, "/r", 1) != "" || FindLog(dir, "/r", 2) != recent {
		t.Error("the index still names the pruned log, or lost the kept one")
	}
}

func waitNumbered(t *testing.T, dir string, n int) {
	t.Helper()

	for deadline := time.Now().Add(5 * time.Second); ; {
		st, _ := call(t.Context(), dir, request{Op: opStatus}, 0)
		if len(st.Runs) == 1 && st.Runs[0].Drive == n {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("the drive never named itself %d: %+v", n, st)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// Past the drain deadline every drive still running is stopped, not only
// the first one the deadline reaches.
func TestDrainDeadlineStopsEveryDrive(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	s := &Server{Dir: dir, Version: "v1", Child: shellChild, DrainWait: 200 * time.Millisecond}
	done := serve(t, s)

	for _, root := range []string{"/a", "/b"} {
		req := request{Op: opRun, Argv: []string{"trap '' USR1; while :; do sleep 0.05; done"}, Dir: "/", Root: root}
		if _, err := call(t.Context(), dir, req, 0); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := call(t.Context(), dir, request{Op: opStop, Drain: true}, 0); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a second drive that ignores the drain kept the daemon up")
	}
}

// A drive that prints its number while a drain waits on it is logged by the
// number it printed, read under the lock that guards it (run with -race).
func TestDrainReadsADriveNumberedLate(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	var logged bytes.Buffer

	s := &Server{
		Dir: dir, Version: "v1", Child: shellChild, DrainWait: 2 * time.Second, Log: stdlog.New(&logged, "", 0),
	}
	done := serve(t, s)

	// the drive numbers itself only once the test says the drain has begun,
	// so the number is late by an event and not by a sleep
	trapped, draining := filepath.Join(t.TempDir(), "trapped"), filepath.Join(t.TempDir(), "draining")
	script := `trap '' USR1; : > '` + trapped + `'; while [ ! -e '` + draining + `' ]; do sleep 0.05; done; ` +
		`echo 7 > "$` + NumberFileEnv + `"; while :; do sleep 0.05; done`
	run := request{Op: opRun, Argv: []string{script}, Dir: "/", Root: "/a"}
	if _, err := call(t.Context(), dir, run, 0); err != nil {
		t.Fatal(err)
	}

	// a drain signal landing before the trap would kill the shell
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(trapped); err == nil {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("the drive never set its trap")
		}
	}

	if _, err := call(t.Context(), dir, request{Op: opStop, Drain: true}, 0); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(draining, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the drive that ignores the drain kept the daemon up")
	}

	if !strings.Contains(logged.String(), "batch 7 did not drain") {
		t.Errorf("log:\n%s", logged.String())
	}
}

// A drive that exits ExitResume is started again with --resume in the same
// place, and a follower's resume request attaches to the new run.
func TestServeResumesADriveThatAsksIt(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	var (
		mu  sync.Mutex
		got [][]string
	)

	s := &Server{Dir: dir, Version: "v1", Child: func(argv []string) (string, []string) {
		mu.Lock()
		got = append(got, argv)
		mu.Unlock()

		if argv[0] == "--resume" {
			return "/bin/sh", []string{"-c", `echo "resumed $A"; sleep 1`}
		}

		return "/bin/sh", []string{"-c", argv[0]}
	}}
	serve(t, s)

	first, err := call(t.Context(), dir, request{
		Op:   opRun,
		Argv: []string{`echo 5 > "$F10_BATCH_FILE"; sleep 0.4; exit 8`},
		Dir:  "/",
		Root: "/r",
		Env:  []string{"A=1"},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	if exit := waitExit(t, first.Log); exit != (Exit{Code: ExitResume, Drive: 5, Reason: ReasonResumed}) {
		t.Fatalf("exit = %+v, want batch 5 resumed", exit)
	}

	follow, err := call(t.Context(), dir, resumeRequest("/r", "/", nil, 5), 0)
	if err != nil || !follow.Attach || follow.Log == first.Log {
		t.Fatalf("follower got %+v, %v, want to attach to the resumed run", follow, err)
	}

	waitExit(t, follow.Log)

	if raw, _ := os.ReadFile(follow.Log); string(raw) != "resumed 1\n" {
		t.Errorf("resumed log = %q", raw)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(got) != 2 || !slices.Equal(got[1], []string{"--resume", "5"}) {
		t.Errorf("ran %v, want the drive then --resume 5", got)
	}
}

// A drive asking to resume while an upgrade drains goes to the next daemon.
func TestDrainKeepsADriveThatAsksToResume(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	s := &Server{Dir: dir, Version: "v1", Child: shellChild}
	done := serve(t, s)

	rep, err := call(t.Context(), dir, request{
		Op:   opRun,
		Argv: []string{`trap 'exit 8' USR1; echo 5 > "$F10_BATCH_FILE"; while :; do sleep 0.05; done`},
		Dir:  "/",
		Root: "/r",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	for deadline := time.Now().Add(5 * time.Second); ; {
		st, _ := call(t.Context(), dir, request{Op: opStatus}, 0)
		if len(st.Runs) == 1 && st.Runs[0].Drive == 5 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("the drive never named itself: %+v", st)
		}

		time.Sleep(10 * time.Millisecond)
	}

	if _, err := call(t.Context(), dir, request{Op: opStop, Drain: true, Upgrade: true}, 0); err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if exit := waitExit(t, rep.Log); exit != (Exit{Code: ExitResume, Drive: 5, Reason: ReasonUpgrade}) {
		t.Fatalf("exit = %+v, want batch 5 kept for the upgrade", exit)
	}

	if raw, err := os.ReadFile(drainedPath(dir)); err != nil || !strings.Contains(string(raw), `"drive":5`) {
		t.Errorf("drained list = %s, %v", raw, err)
	}
}

// A call in flight, such as an event stream, keeps an otherwise idle
// daemon serving.
func TestACallInFlightKeepsTheDaemonUp(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})

	s := &Server{
		Dir: runDir(t), Version: "v1", Child: shellChild, Tick: 10 * time.Millisecond,
		Handler: func(*Server) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				<-release
				w.WriteHeader(http.StatusOK)
			})
		},
	}
	done := serve(t, s)

	go func() {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, SocketURL+"/stream", http.NoBody)
		if res, err := SocketHTTP(s.Dir).Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()

	waitFor(t, "the call in flight", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()

		return s.calls > 0
	})
	armIdle(s)

	select {
	case err := <-done:
		t.Fatalf("the daemon idled out with a call in flight: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	close(release)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the daemon did not idle out once the call ended")
	}
}

// fakeRouter counts its passes and holds the daemon up while pending.
type fakeRouter struct {
	passes  atomic.Int32
	pending atomic.Bool
}

func (r *fakeRouter) Pass(context.Context) error { r.passes.Add(1); return nil }

func (r *fakeRouter) Pending() bool { return r.pending.Load() }

// A delivery waiting for a busy pane keeps an otherwise idle daemon up, and
// the router gets its passes meanwhile.
func TestAPendingDeliveryKeepsTheDaemonUp(t *testing.T) {
	t.Parallel()

	r := &fakeRouter{}
	r.pending.Store(true)

	s := &Server{
		Dir: runDir(t), Version: "v1", Child: shellChild, Tick: 10 * time.Millisecond,
		Router: r, DeliverEvery: 10 * time.Millisecond,
	}
	done := serve(t, s)

	armIdle(s)

	select {
	case err := <-done:
		t.Fatalf("the daemon idled out with a delivery pending: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	if r.passes.Load() == 0 {
		t.Error("the router got no pass")
	}

	r.pending.Store(false)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the daemon did not idle out once nothing was pending")
	}
}
