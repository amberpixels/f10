//go:build unix

package daemon

import (
	"bytes"
	stdlog "log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// hangingPass stands in for a pass stuck on a dead fetch: its child ignores
// SIGTERM, as an ssh mid-handshake may, and writes its pid for the test.
func hangingPass(string) (string, []string) {
	return "/bin/sh", []string{"-c", `echo pass >> passes
sh -c 'trap "" TERM; echo $$ > child.pid; while :; do sleep 1; done' &
wait`}
}

// syncBuffer is a log sink the daemon's goroutines and the test share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// A pass past PassDeadline is ended with its whole group, child included,
// counted as a failed pass, and the project gets its next pass.
func TestWatchPassPastItsDeadlineIsKilledWithItsGroup(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	logged := &syncBuffer{}
	s := &Server{
		Dir: runDir(t), Version: "v1", Child: shellChild, Pass: hangingPass,
		WatchEvery: 50 * time.Millisecond, NudgeEvery: time.Hour, Tick: 10 * time.Millisecond,
		PassDeadline: 300 * time.Millisecond, PassGrace: 200 * time.Millisecond,
		Log: stdlog.New(logged, "", 0),
	}
	serve(t, s)

	env := []string{"PATH=" + os.Getenv("PATH")}
	if _, err := WatchProject(t.Context(), s.Dir, "/r", project, env); err != nil {
		t.Fatal(err)
	}

	pidFile := filepath.Join(project, "child.pid")

	var child int

	waitFor(t, "the pass's child", func() bool {
		raw, err := os.ReadFile(pidFile)
		child, _ = strconv.Atoi(strings.TrimSpace(string(raw)))

		return err == nil && child > 0
	})

	waitFor(t, "a pass after the stuck one", func() bool { return len(passes(t, project)) >= 2 })

	// a killed process answers until the system reaps it, which a busy one does late
	waitFor(t, "the stuck pass's child to be gone", func() bool { return syscall.Kill(child, 0) != nil })

	if out := logged.String(); !strings.Contains(out, "stopped at its 300ms deadline") {
		t.Errorf("no deadline line in the daemon log:\n%s", out)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.watches) != 1 || s.watches[0].fails == 0 {
		t.Errorf("the stuck pass was not counted as failed: %+v", s.watches)
	}
}

// While a pass runs, status shows when it began rather than the last
// pass's exit, so a frozen watch is visible.
func TestWatchStatusShowsARunningPass(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	s := &Server{
		Dir: runDir(t), Version: "v1", Child: shellChild, Pass: hangingPass,
		WatchEvery: time.Hour, NudgeEvery: time.Hour, Tick: time.Hour,
		PassDeadline: time.Hour, PassGrace: 100 * time.Millisecond,
	}
	serve(t, s)

	before := time.Now()

	if _, err := WatchProject(t.Context(), s.Dir, "/r", project, []string{"PATH=" + os.Getenv("PATH")}); err != nil {
		t.Fatal(err)
	}

	st, err := GetStatus(t.Context(), s.Dir, "v1")
	if err != nil {
		t.Fatal(err)
	}

	if len(st.Watches) != 1 || st.Watches[0].Since.Before(before.Add(-time.Second)) {
		t.Fatalf("status has no running pass: %+v", st.Watches)
	}
}

// A drain that waits on a pass says which one and for how long, so a stop
// that takes minutes does not read as hung.
func TestDrainLogsThePassItWaitsOn(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	logged := &syncBuffer{}
	s := &Server{
		Dir: runDir(t), Version: "v1", Child: shellChild, Pass: hangingPass,
		WatchEvery: time.Hour, NudgeEvery: time.Hour, Tick: time.Hour,
		PassDeadline: time.Hour, PassGrace: 100 * time.Millisecond, DrainWait: 200 * time.Millisecond,
		Log: stdlog.New(logged, "", 0),
	}
	serve(t, s)

	if _, err := WatchProject(t.Context(), s.Dir, "/d", project, []string{"PATH=" + os.Getenv("PATH")}); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "the pass", func() bool { return len(passes(t, project)) == 1 })

	s.endPasses(time.After(s.DrainWait))

	if out := logged.String(); !strings.Contains(out, "waiting on the watch pass in "+project) {
		t.Errorf("the drain logged no wait:\n%s", out)
	}

	if !s.passIdle("/d") {
		t.Error("the pass was still running after the drain")
	}
}

// A pid a dead daemon recorded is ended only while it still runs a watch
// pass: after a reboot the same pid may be anyone's.
func TestOrphanPassKillOnlyEndsAPass(t *testing.T) {
	t.Parallel()

	start := func(args ...string) *exec.Cmd {
		cmd := exec.Command("/bin/sh", args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); _ = cmd.Wait() })

		return cmd
	}

	other := start("-c", "sleep 30")
	pass := start("-c", "sleep 30; :", "watch", "--pass")

	endOrphanPass(other.Process.Pid)
	endOrphanPass(pass.Process.Pid)

	if err := pass.Wait(); err == nil {
		t.Error("the orphan pass was not killed")
	}

	if err := syscall.Kill(other.Process.Pid, 0); err != nil {
		t.Errorf("a process that is no pass was killed: %v", err)
	}
}
