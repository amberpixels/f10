//go:build unix

package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A nudge asking for a pass runs the project's pass now, at most once per
// NudgeEvery. A nudge that only wakes drives runs none.
func TestNudgeRunsAPassWhenAsked(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	s := &Server{
		Dir: runDir(t), Version: "v1", Child: shellChild, Pass: passScript,
		WatchEvery: time.Hour, NudgeEvery: time.Hour, Tick: 10 * time.Millisecond,
	}
	serve(t, s)

	env := []string{"PATH=" + os.Getenv("PATH"), "MARK=a"}
	if _, err := WatchProject(t.Context(), s.Dir, "/r", project, env); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "the registration's pass", func() bool { return len(passes(t, project)) == 1 && s.passIdle("/r") })

	if err := Nudge(t.Context(), s.Dir, "/r", project, "stop", false); err != nil {
		t.Fatal(err)
	}

	if err := Nudge(t.Context(), s.Dir, "/elsewhere", project, "stop", true); err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)

	if n := len(passes(t, project)); n != 1 {
		t.Fatalf("%d passes after a wake-only nudge and another project's, want 1", n)
	}

	if err := Nudge(t.Context(), s.Dir, "/r", project, "state_ask", true); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "the nudged pass", func() bool { return len(passes(t, project)) == 2 && s.passIdle("/r") })

	if err := Nudge(t.Context(), s.Dir, "/r", project, "state_ask", true); err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)

	if n := len(passes(t, project)); n != 2 {
		t.Errorf("%d passes after a second nudge inside NudgeEvery, want 2", n)
	}
}

// A drive gets SIGUSR2 only once it wrote its number, because before that
// it may not catch the signal yet, and an uncaught SIGUSR2 ends it.
func TestNudgeSignalsOnlyNumberedDrives(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild, NudgeEvery: time.Hour, Tick: time.Hour}
	serve(t, s)

	env := []string{"PATH=" + os.Getenv("PATH")}

	// no number yet: the default action of SIGUSR2 would end this one
	early, err := s.RunDrive(DriveSpec{Argv: []string{"sleep 30"}, Dir: dir, Root: "/r", Env: env})
	if err != nil {
		t.Fatal(err)
	}

	nudged := filepath.Join(dir, "nudged")
	script := `trap 'echo n >> ` + nudged + `' USR2; echo 4 > "$F10_BATCH_FILE"; while :; do sleep 0.02; done`

	if _, err := s.RunDrive(DriveSpec{Argv: []string{script}, Dir: dir, Root: "/r", Env: env}); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "the drive's number", func() bool { return s.driveNumbered("/r", 4) })

	if err := Nudge(t.Context(), s.Dir, "/r", dir, "stop", false); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "the numbered drive's trap", func() bool {
		_, err := os.Stat(nudged)

		return err == nil
	})

	// a killed drive leaves the list once reaped
	time.Sleep(200 * time.Millisecond)

	for _, r := range s.list() {
		if r.Log == early.Log {
			return
		}
	}

	t.Error("the drive with no number yet died to the nudge")
}

func (s *Server) passIdle(root string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, w := range s.watches {
		if w.Root == root {
			return w.cmd == nil
		}
	}

	return false
}

func (s *Server) driveNumbered(root string, n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.runs {
		if c.Root == root && c.Drive == n && c.numbered {
			return true
		}
	}

	return false
}

// With no daemon listening a nudge fails at once, well inside a hook's
// timeout, and starts no daemon.
func TestNudgeWithoutADaemonReturnsAtOnce(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	started := time.Now()
	if err := Nudge(t.Context(), dir, "/r", "/w", "stop", true); err == nil {
		t.Fatal("a nudge with no daemon succeeded")
	}

	// the spare second is for a busy machine: the claim is no retry and no
	// daemon start, not the speed of one failed dial
	if took := time.Since(started); took > nudgeTimeout+time.Second {
		t.Errorf("the nudge took %s", took)
	}

	if _, err := os.Stat(SocketPath(dir)); err == nil {
		t.Error("the nudge started a daemon")
	}
}

// A nudge NudgeEvery holds back is deferred, not dropped: another task's
// stop inside the window gets its pass on the first tick past it.
func TestNudgeInsideTheWindowRunsOnTheNextTick(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	s := &Server{
		Dir: runDir(t), Version: "v1", Child: shellChild, Pass: passScript,
		WatchEvery: time.Hour, NudgeEvery: 300 * time.Millisecond, Tick: 10 * time.Millisecond,
	}
	serve(t, s)

	env := []string{"PATH=" + os.Getenv("PATH"), "MARK=a"}
	if _, err := WatchProject(t.Context(), s.Dir, "/r", project, env); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "the registration's pass", func() bool { return len(passes(t, project)) == 1 && s.passIdle("/r") })

	for range 2 {
		if err := Nudge(t.Context(), s.Dir, "/r", project, "stop", true); err != nil {
			t.Fatal(err)
		}
	}

	waitFor(t, "the first nudge's pass", func() bool { return len(passes(t, project)) == 2 })

	if n := len(passes(t, project)); n != 2 {
		t.Fatalf("%d passes right after two nudges, want 2", n)
	}

	waitFor(t, "the held nudge's pass", func() bool { return len(passes(t, project)) == 3 })

	time.Sleep(500 * time.Millisecond)

	if n := len(passes(t, project)); n != 3 {
		t.Errorf("%d passes, want the held nudge to run once", n)
	}
}

// A call that attaches to a running batch wakes it, so what the caller
// wrote into its record is read now. A batch with no number yet is left be.
func TestAttachWakesANumberedBatch(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild, NudgeEvery: time.Hour, Tick: time.Hour}
	serve(t, s)

	env := []string{"PATH=" + os.Getenv("PATH")}
	early := DriveSpec{Argv: []string{"sleep 30"}, Dir: dir, Root: "/r", Env: env}

	first, err := s.run(early, "early")
	if err != nil {
		t.Fatal(err)
	}

	woken := filepath.Join(dir, "woken")
	spec := DriveSpec{
		Argv: []string{`trap 'echo n >> ` + woken + `' USR2; echo 4 > "$F10_BATCH_FILE"; while :; do sleep 0.02; done`},
		Dir:  dir, Root: "/r", Env: env,
	}

	if _, err := s.run(spec, "late"); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "the batch's number", func() bool { return s.driveNumbered("/r", 4) })

	for key, again := range map[string]DriveSpec{"early": early, "late": spec} {
		if st, err := s.run(again, key); err != nil || !st.Attach {
			t.Fatalf("the second call = %+v, %v, want it attached", st, err)
		}
	}

	waitFor(t, "the numbered batch's trap", func() bool {
		_, err := os.Stat(woken)

		return err == nil
	})

	time.Sleep(200 * time.Millisecond)

	for _, r := range s.list() {
		if r.Log == first.Log {
			return
		}
	}

	t.Error("the batch with no number yet died to the attach")
}
