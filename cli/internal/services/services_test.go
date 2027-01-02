package services

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
)

// harness is a supervisor over a fresh registry and checkout, whose
// wrapper is the test binary. Every run it started is stopped at the end.
func harness(t *testing.T) (Supervisor, string) {
	t.Helper()

	// a plain shell with no rc file, so no test depends on the person's own
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("F10_SERVICES_TEST_GRACE", "500ms")

	checkout := t.TempDir()
	sup := Supervisor{
		Reg:       Registry{Dir: filepath.Join(t.TempDir(), "services")},
		Wrapper:   []string{os.Args[0]},
		Listeners: Listeners,
	}

	t.Cleanup(func() {
		runs, _ := sup.Reg.List()
		for _, r := range runs {
			_, _ = sup.Stop(context.Background(), r)
		}
	})

	return sup, checkout
}

func start(t *testing.T, sup Supervisor, req StartRequest) Run {
	t.Helper()

	run, _, err := sup.Start(t.Context(), req)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	return run
}

func ready(t *testing.T, sup Supervisor, run Run) Run {
	t.Helper()

	got, err := sup.Await(t.Context(), run.ID, 20*time.Second)
	if err != nil {
		t.Fatalf("await: %v (state %+v)\nlog:\n%s", err, got.State, logOf(sup, run))
	}

	return got
}

func logOf(sup Supervisor, run Run) string {
	raw, _ := os.ReadFile(sup.Reg.LogPath(run.ID))

	return string(raw)
}

func TestStartRunsTheCommandOnItsPortAndStopEndsIt(t *testing.T) {
	sup, checkout := harness(t)

	svc := webService()
	svc.Env = map[string]string{"EXTRA": "declared"}

	run := start(t, sup, StartRequest{Service: svc, Task: "FT-1", Checkout: checkout, By: "test"})
	run = ready(t, sup, run)

	if run.Port == 0 || !Answers(t.Context(), run.Port) {
		t.Fatalf("port %d does not answer", run.Port)
	}

	// its own port is PORT, a peer's is PORT_<NAME>, and its own name is no peer
	want := fmt.Sprintf("listening on %d; peer 9100; own \"\"; extra declared\n", run.Port)
	if got := logOf(sup, run); got != want {
		t.Errorf("log = %q; want %q", got, want)
	}

	again, started, err := sup.Start(t.Context(), StartRequest{Service: svc, Task: "FT-1", Checkout: checkout})
	if err != nil || started || again.ID != run.ID {
		t.Errorf("a second start = run %s, started %v, %v; want the same run", again.ID, started, err)
	}

	// a supervisor that knows nothing but the folder reads the same run
	if cur, ok := (Registry{Dir: sup.Reg.Dir}).Current("FT-1", "web"); !ok || cur.ID != run.ID || !cur.Up() {
		t.Errorf("a fresh registry read %+v, %v", cur, ok)
	}

	stopped, err := sup.Stop(t.Context(), run)
	if err != nil {
		t.Fatal(err)
	}

	if stopped.Run.Live || stopped.Run.State.State != StateStopped || stopped.Left != nil {
		t.Errorf("stopped = %+v, left %+v", stopped.Run.State, stopped.Left)
	}

	if Answers(t.Context(), run.Port) {
		t.Error("the port still answers after the stop")
	}
}

func TestReadyByHTTPAndByLog(t *testing.T) {
	sup, checkout := harness(t)

	web := webService()
	web.ReadyKind, web.ReadyArg = facts.ReadyHTTP, "/up"

	logged := webService()
	logged.Name, logged.ReadyKind, logged.ReadyArg = "api", facts.ReadyLog, `^listening on \d+`

	never := webService()
	never.Name, never.ReadyKind, never.ReadyArg = "slow", facts.ReadyLog, "no such line"

	for _, svc := range []facts.Service{web, logged} {
		run := ready(t, sup, start(t, sup, StartRequest{Service: svc, Task: "FT-1", Checkout: checkout}))
		if run.State.State != StateReady {
			t.Errorf("%s: %+v", svc.Name, run.State)
		}
	}

	run := start(t, sup, StartRequest{Service: never, Task: "FT-1", Checkout: checkout})
	if got, err := sup.Await(t.Context(), run.ID, 700*time.Millisecond); !errors.Is(err, ErrNotReady) ||
		got.State.State != StateStarting {
		t.Errorf("a pattern that never matches: %+v, %v", got.State, err)
	}
}

func TestACommandThatExitsFirstIsNotReady(t *testing.T) {
	sup, checkout := harness(t)

	svc := facts.Service{
		Name:      "web",
		Command:   "echo boom; exit 7",
		PortKind:  facts.PortFree,
		ReadyKind: facts.ReadyPort,
	}

	run := start(t, sup, StartRequest{Service: svc, Task: "FT-1", Checkout: checkout})

	got, err := sup.Await(t.Context(), run.ID, 10*time.Second)
	if !errors.Is(err, ErrNotReady) || got.State.State != StateExited || got.State.Code != 7 || got.Live {
		t.Fatalf("got %+v live %v, %v; want exited 7", got.State, got.Live, err)
	}

	if log := logOf(sup, run); log != "boom\n" {
		t.Errorf("log = %q", log)
	}
}

// f10 web shows the log too, and calls a service an app there.
func TestTheWrappersOwnLinesInTheLogOpenWithTheProgramsName(t *testing.T) {
	sup, checkout := harness(t)
	t.Setenv("SHELL", "false")

	svc := facts.Service{Name: "web", Command: "echo up; sleep 60", ReadyKind: facts.ReadyLog, ReadyArg: "^up"}
	run := ready(t, sup, start(t, sup, StartRequest{Service: svc, Task: "FT-1", Checkout: checkout}))

	if log := logOf(sup, run); !strings.HasPrefix(log, edition.CLI()+": the shell's environment was not read") {
		t.Errorf("log = %q", log)
	}
}

func TestStopEndsACommandThatIgnoresSIGTERM(t *testing.T) {
	sup, checkout := harness(t)

	svc := webService()
	svc.Command = fmt.Sprintf("exec %q serve-deaf", os.Args[0])

	run := ready(t, sup, start(t, sup, StartRequest{Service: svc, Task: "FT-1", Checkout: checkout}))

	stopped, err := sup.Stop(t.Context(), run)
	if err != nil {
		t.Fatal(err)
	}

	if stopped.Run.Live || stopped.Run.State.State != StateStopped || Answers(t.Context(), run.Port) {
		t.Errorf("state %+v, live %v, answers %v", stopped.Run.State, stopped.Run.Live, Answers(t.Context(), run.Port))
	}
}

func TestRestartKeepsThePort(t *testing.T) {
	sup, checkout := harness(t)

	req := StartRequest{Service: webService(), Task: "FT-1", Checkout: checkout}
	run := ready(t, sup, start(t, sup, req))

	next, err := sup.Restart(t.Context(), run, req)
	if err != nil {
		t.Fatal(err)
	}

	next = ready(t, sup, next)
	if next.ID == run.ID || next.Port != run.Port {
		t.Errorf("restart: run %s port %d after run %s port %d", next.ID, next.Port, run.ID, run.Port)
	}

	if _, ok := sup.Reg.Load(run.ID); ok {
		t.Error("the earlier run's files were kept")
	}
}

func TestTwoTasksRunSideBySideAndATakenPortNamesItsHolder(t *testing.T) {
	sup, checkout := harness(t)

	other := t.TempDir()
	sup.Checkouts = func(context.Context) []Checkout {
		return []Checkout{{Path: checkout, Task: "FT-1"}, {Path: other, Task: "FT-2"}}
	}

	svc := webService()

	one := ready(t, sup, start(t, sup, StartRequest{Service: svc, Task: "FT-1", Checkout: checkout}))
	two := ready(t, sup, start(t, sup, StartRequest{Service: svc, Task: "FT-2", Checkout: other}))

	if one.Port == two.Port || !Answers(t.Context(), one.Port) || !Answers(t.Context(), two.Port) {
		t.Fatalf("ports %d and %d", one.Port, two.Port)
	}

	fixed := svc
	fixed.Name, fixed.PortKind, fixed.Port = "api", facts.PortFixed, one.Port

	_, _, err := sup.Start(t.Context(), StartRequest{Service: fixed, Task: "FT-2", Checkout: other})

	var taken *TakenError
	if !errors.As(err, &taken) {
		t.Fatalf("err = %v; want a taken port", err)
	}

	if taken.Port != one.Port || taken.Holder == nil || taken.Task != "FT-1" {
		t.Errorf("taken = %+v, holder %+v", taken, taken.Holder)
	}

	want := fmt.Sprintf("api: port %d is taken by ", one.Port)
	if msg := err.Error(); !strings.HasPrefix(msg, want) || !strings.HasSuffix(msg, ", which is FT-1's worktree") {
		t.Errorf("message = %q", msg)
	}
}

// A server takes a moment to open its port, and until then nothing listens
// on it. The port is taken all the same.
func TestAPortGivenToARunThatDoesNotListenYetIsTaken(t *testing.T) {
	sup, checkout := harness(t)

	port, err := freePort(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	slow := facts.Service{Name: "web", Command: "exec sleep 60", PortKind: facts.PortFixed, Port: port}
	start(t, sup, StartRequest{Service: slow, Task: "FT-1", Checkout: checkout})

	next := slow
	next.Name = "api"

	_, _, err = sup.Start(t.Context(), StartRequest{Service: next, Task: "FT-1", Checkout: checkout})

	want := fmt.Sprintf("api: port %d is taken by web of FT-1, which has not opened it yet", port)
	if err == nil || err.Error() != want {
		t.Errorf("err = %v; want %q", err, want)
	}
}

// A listener nothing declared is taken too, and named without a task.
func TestATakenPortWithNoReadableHolder(t *testing.T) {
	sup, checkout := harness(t)
	sup.Listeners = nil

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	svc := webService()
	svc.PortKind, svc.Port = facts.PortFixed, l.Addr().(*net.TCPAddr).Port

	_, _, err = sup.Start(t.Context(), StartRequest{Service: svc, Task: "FT-1", Checkout: checkout})
	if err == nil || !strings.HasSuffix(err.Error(), "is taken, and what holds it could not be read") {
		t.Errorf("err = %v", err)
	}
}

// The run outlives the process that started it, a killed one included,
// which is what a daemon's restart, drain or crash is to a server.
func TestARunOutlivesTheProcessThatStartedIt(t *testing.T) {
	sup, checkout := harness(t)

	cmd := exec.Command(os.Args[0], "starter", sup.Reg.Dir, checkout)
	cmd.Env = os.Environ()

	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	line, _ := bufio.NewReader(out).ReadString('\n')
	id := strings.TrimSpace(line)

	run := ready(t, sup, Run{ID: id})

	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	_ = cmd.Wait()

	time.Sleep(300 * time.Millisecond)

	after, ok := sup.Reg.Current("FT-1", "web")
	answers := Answers(t.Context(), run.Port)
	if !ok || after.ID != id || !after.Up() || after.Port != run.Port || !answers {
		t.Fatalf("after the starter was killed: %+v live %v, answers %v", after.State, after.Live, answers)
	}

	if log := logOf(sup, after); !strings.HasPrefix(log, "listening on ") {
		t.Errorf("log = %q", log)
	}
}

// A wrapper killed with no last word reads as gone, never as running.
func TestAKilledWrapperReadsAsGone(t *testing.T) {
	sup, checkout := harness(t)

	run := ready(t, sup, start(t, sup, StartRequest{Service: webService(), Task: "FT-1", Checkout: checkout}))

	_ = syscall.Kill(run.State.PID, syscall.SIGKILL)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ := sup.Reg.Load(run.ID); !got.Live {
			break
		}

		time.Sleep(50 * time.Millisecond)
	}

	got, _ := sup.Reg.Load(run.ID)
	if got.Live || got.State.State != StateGone || got.Up() {
		t.Errorf("got %+v live %v", got.State, got.Live)
	}

	// the kill left its command behind, which is ended by its group
	_ = syscall.Kill(-run.State.PGID, syscall.SIGKILL)
}

// A child that takes a session of its own is still the run's listener, by
// descent or by its port and folder, and a stop that leaves it names it.
func TestAChildInItsOwnSessionIsTheRunsListener(t *testing.T) {
	sup, checkout := harness(t)

	svc := webService()
	svc.Command = fmt.Sprintf("exec %q serve-away", os.Args[0])

	run := ready(t, sup, start(t, sup, StartRequest{Service: svc, Task: "FT-1", Checkout: checkout}))

	ls, err := Listeners(t.Context())
	if err != nil {
		t.Skipf("no listener read here: %v", err)
	}

	var mine *Listener

	for _, l := range ls {
		if l.Port == run.Port {
			mine = &l
		}
	}

	if mine == nil {
		t.Skip("the listener read did not show the port")
	}

	if filepath.Base(mine.Exe) != filepath.Base(os.Args[0]) || len(mine.Args) == 0 {
		t.Errorf("the listener's program = %q %q", mine.Exe, mine.Args)
	}

	if mine.PGID == run.State.PGID {
		t.Fatal("the child did not leave the command's group")
	}

	if !Owns(run, *mine) {
		t.Errorf("the run does not own %+v", *mine)
	}

	if out := Outsiders(ls, []Run{run}, []Checkout{{Path: checkout, Task: "FT-1"}}, noAgent); len(out) != 0 {
		t.Errorf("listed as started outside: %+v", out)
	}

	stopped, err := sup.Stop(t.Context(), run)
	if err != nil {
		t.Fatal(err)
	}

	if stopped.Left == nil || stopped.Left.PID != mine.PID {
		t.Errorf("the stop left pid %d listening and named %+v", mine.PID, stopped.Left)
	}

	_ = syscall.Kill(mine.PID, syscall.SIGKILL)
}

func TestTheLogMovesAsideAtItsLimit(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "log")

	l, err := openLog(path, 10)
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range []string{"12345678", "abcdefgh", "ABCD"} {
		if _, err := l.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}

	_ = l.Close()

	now, _ := os.ReadFile(path)
	earlier, _ := os.ReadFile(EarlierLog(path))

	if string(now) != "ABCD" || string(earlier) != "abcdefgh" {
		t.Errorf("log %q, earlier %q", now, earlier)
	}
}

func TestTheLogPatternMatchesALineSplitOverWrites(t *testing.T) {
	t.Parallel()

	l, err := openLog(filepath.Join(t.TempDir(), "log"), LogLimit)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	seen := make(chan struct{})
	l.watch(mustCompile(t, `ready in \d+ms$`), func() { close(seen) })

	for _, s := range []string{"booting\nread", "y in 4", "2ms\nmore\n"} {
		_, _ = l.Write([]byte(s))
	}

	select {
	case <-seen:
	case <-time.After(2 * time.Second):
		t.Fatal("the pattern never matched")
	}
}

func TestATaskScopedSpecAndASharedOneHaveTheirOwnKeys(t *testing.T) {
	t.Parallel()

	reg := Registry{Dir: t.TempDir()}

	for _, s := range []Spec{
		{ID: "a", Service: "web", Task: "FT-1"},
		{ID: "b", Service: "web", Task: "FT-2"},
		{ID: "c", Service: "worker"},
	} {
		if err := reg.Save(s); err != nil {
			t.Fatal(err)
		}
	}

	runs, err := reg.List()
	if err != nil || len(runs) != 3 {
		t.Fatalf("list = %+v, %v", runs, err)
	}

	// no wrapper ever held these: each reads as gone, none as up
	for _, r := range runs {
		if r.Live || r.Up() || r.State.State != StateGone {
			t.Errorf("%s: %+v live %v", r.ID, r.State, r.Live)
		}
	}

	if cur, ok := reg.Current(SharedKey, "worker"); !ok || cur.ID != "c" {
		t.Errorf("shared worker = %+v, %v", cur, ok)
	}
}

// A scope that systemd refuses leaves no wrapper, and the service then
// starts plainly, where it would otherwise never run.
func TestAStartFallsBackWhenTheScopeIsRefused(t *testing.T) {
	sup, checkout := harness(t)

	oldRun, oldBus, oldWait := systemdRun, userBus, firstWordWait

	t.Cleanup(func() { systemdRun, userBus, firstWordWait = oldRun, oldBus, oldWait })

	refuse := filepath.Join(t.TempDir(), "systemd-run")
	script := "#!/bin/sh\necho 'Failed to connect to user scope bus' >&2\nexit 1\n"

	if err := os.WriteFile(refuse, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	systemdRun = func() (string, bool) { return refuse, true }
	userBus = func() bool { return true }
	firstWordWait = time.Second
	sup.Scope = true

	run := ready(t, sup, start(t, sup, StartRequest{Service: webService(), Task: "FT-1", Checkout: checkout}))
	if !run.Up() || !Answers(t.Context(), run.Port) {
		t.Errorf("after a refused scope: %+v live %v", run.State, run.Live)
	}
}
