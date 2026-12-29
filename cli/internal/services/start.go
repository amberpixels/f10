package services

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flock"
)

// opWait is how long a start or a stop waits for another one in flight.
const opWait = 30 * time.Second

// A Supervisor starts and stops a project's runs. It keeps nothing in
// memory: every answer is read from the registry, so any process may be one.
type Supervisor struct {
	Reg Registry
	// Wrapper is the command line that runs a spec's wrapper, before the
	// spec's path: the f10 binary and `service exec`.
	Wrapper []string
	// Listeners reads what listens on this machine. Nil reads nothing, and
	// a taken port is then reported without its holder.
	Listeners func(ctx context.Context) ([]Listener, error)
	// Checkouts are the project's checkouts, for naming a port's holder.
	Checkouts func(ctx context.Context) []Checkout
	// Scope reports a daemon run by systemd, whose unit's stop would kill
	// the wrappers unless each starts in a scope of its own.
	Scope bool
}

// A StartRequest is one service to start.
type StartRequest struct {
	Service facts.Service
	// Task is the task's id, "" for a shared service, and Number its
	// tracker number, 0 for a task with none.
	Task   string
	Number int
	// Checkout is the worktree the service runs in.
	Checkout string
	By       string
	// Port asks for one port whatever the declaration says, as a restart
	// does. 0 settles it from the declaration.
	Port int
	// Peers are the ports of the other services of the same request, by
	// name, which the command reads as PORT_<NAME> beside the ones up.
	Peers map[string]int
	// Project, ProjectLocal and Main are the ledger's place.
	Project      string
	ProjectLocal bool
	Main         string
}

// A TakenError is a start refused because its port is in use.
type TakenError struct {
	Service string
	Port    int
	// Holder is what listens there, nil when it could not be read.
	Holder *Listener
	// Given is the service the port is already given to, when it does not
	// listen there yet. Holder is nil then.
	Given string
	// Task is the task whose worktree the holder runs in, or the one Given
	// runs for, "" for none.
	Task string
}

func (e *TakenError) Error() string {
	msg := fmt.Sprintf("%s: port %d is taken", e.Service, e.Port)

	if e.Given != "" {
		msg += " by the service " + e.Given
		if e.Task != "" {
			msg += " of " + e.Task
		}

		return msg + ", which has not opened it yet"
	}

	h := e.Holder
	if h == nil {
		return msg + ", and what holds it could not be read"
	}

	msg += fmt.Sprintf(" by %s (pid %d)", h.Command, h.PID)
	if h.Dir != "" {
		msg += " in " + h.Dir
	}

	if e.Task != "" {
		msg += ", which is " + e.Task + "'s worktree"
	}

	return msg
}

// Start runs the service, or answers the run that already stands for it:
// started is false then, so three callers get one entry.
func (s Supervisor) Start(ctx context.Context, req StartRequest) (Run, bool, error) {
	release, err := flock.Wait(s.Reg.opLock(), opWait)
	if err != nil {
		return Run{}, false, err
	}
	defer release()

	key := req.Task
	if req.Service.Shared {
		key = ""
	}

	if cur, ok := s.Reg.Current(specKey(key), req.Service.Name); ok && cur.Up() {
		return cur, false, nil
	}

	port, err := s.settlePort(ctx, req)
	if err != nil {
		return Run{}, false, err
	}

	id, err := newID()
	if err != nil {
		return Run{}, false, err
	}

	spec := Spec{
		ID: id, Service: req.Service.Name, Task: key,
		Dir: filepath.Join(req.Checkout, req.Service.Dir), Checkout: req.Checkout,
		Command: req.Service.Command, Port: port,
		Ready: Ready{Kind: req.Service.ReadyKind, Arg: req.Service.ReadyArg},
		Env:   req.Service.Env, By: req.By, Started: time.Now(), Peers: req.Peers,
		Project: req.Project, ProjectLocal: req.ProjectLocal, Main: req.Main,
	}

	if fi, err := os.Stat(spec.Dir); err != nil || !fi.IsDir() {
		return Run{}, false, fmt.Errorf("%s: %s is not a folder to run in", spec.Service, spec.Dir)
	}

	if err := s.Reg.Save(spec); err != nil {
		return Run{}, false, err
	}

	if err := s.spawn(ctx, spec); err != nil {
		_ = s.Reg.Forget(Run{Spec: spec})

		return Run{}, false, fmt.Errorf("%s: starting it: %w", spec.Service, err)
	}

	s.Reg.prune(spec)

	run, err := s.awaitFirstWord(ctx, spec)

	// a scope that systemd refused leaves no wrapper at all. The service
	// then starts plainly, since one that a daemon restart may end is
	// better than one that never runs
	if errors.Is(err, errNoWrapper) && s.Scope {
		plain := s
		plain.Scope = false

		if err := plain.spawn(ctx, spec); err != nil {
			return Run{}, false, fmt.Errorf("%s: starting it: %w", spec.Service, err)
		}

		run, err = plain.awaitFirstWord(ctx, spec)
	}

	return run, true, err
}

// errNoWrapper is a start whose wrapper never took the run's lock.
var errNoWrapper = errors.New("its wrapper did not start")

func specKey(task string) string { return Spec{Task: task}.Key() }

// freePort asks the system for a port nothing holds now.
func freePort(ctx context.Context) (int, error) {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("finding a free port: %w", err)
	}

	defer func() { _ = l.Close() }()

	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("finding a free port: %s is no tcp address", l.Addr())
	}

	return addr.Port, nil
}

// systemdRun is the command that starts another in a scope of its own.
var systemdRun = func() (string, bool) {
	path, err := exec.LookPath("systemd-run")

	return path, err == nil
}

// userBus reports a user session bus, which `systemd-run --user` needs. A
// process that only inherited systemd's marker from an ancestor, such as a
// CI runner's job, has none, and a scope asked for there fails the start.
var userBus = func() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}

	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return false
	}

	_, err := os.Stat(filepath.Join(dir, "bus"))

	return err == nil
}

// firstWordWait is how long a start waits for the wrapper to say it runs.
var firstWordWait = 10 * time.Second

// Port is the port a start of req would take: the standing run's when the
// service is up, else the one settled now, refused when it is taken.
func (s Supervisor) Port(ctx context.Context, req StartRequest) (int, error) {
	key := req.Task
	if req.Service.Shared {
		key = ""
	}

	if cur, ok := s.Reg.Current(specKey(key), req.Service.Name); ok && cur.Up() {
		return cur.Port, nil
	}

	return s.settlePort(ctx, req)
}

// ErrNotReady is Await's answer for a run that ended or ran out of time
// before it was ready.
var ErrNotReady = errors.New("not ready")

// Await waits until run id is ready, at most wait. A run that ended first,
// or is not ready in time, comes back with ErrNotReady.
func (s Supervisor) Await(ctx context.Context, id string, wait time.Duration) (Run, error) {
	deadline := time.Now().Add(wait)

	for {
		run, ok := s.Reg.Load(id)
		if !ok {
			return run, fmt.Errorf("run %s is gone", id)
		}

		switch {
		case run.State.State == StateReady && run.Live:
			return run, nil
		case !run.Up(), time.Now().After(deadline):
			return run, ErrNotReady
		}

		select {
		case <-ctx.Done():
			return run, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// stopWait is how long a stop waits for the wrapper past its own grace.
var stopWait = 5 * time.Second

// A Stopped is what a stop found: the run as it ended, and a process that
// still listens on its port, which the stop names and leaves.
type Stopped struct {
	Run  Run
	Left *Listener
}

// Stop ends the run and waits for it. A run that is not up is answered as
// it stands.
func (s Supervisor) Stop(ctx context.Context, run Run) (Stopped, error) {
	release, err := flock.Wait(s.Reg.opLock(), opWait)
	if err != nil {
		return Stopped{}, err
	}
	defer release()

	return s.stop(ctx, run)
}

// Restart stops the run and starts its service again on the same port.
func (s Supervisor) Restart(ctx context.Context, run Run, req StartRequest) (Run, error) {
	if _, err := s.Stop(ctx, run); err != nil {
		return Run{}, err
	}

	if req.Port == 0 {
		req.Port = run.Port
	}

	next, _, err := s.Start(ctx, req)

	return next, err
}

// settlePort is the port the run takes: the one asked for, the declared
// one, or a free one. A port something answers on is refused, and so is one
// given to a run that is up and does not listen yet.
func (s Supervisor) settlePort(ctx context.Context, req StartRequest) (int, error) {
	port := req.Port

	if port == 0 {
		var known bool

		port, known = req.Service.PortFor(req.Number)
		if !known {
			if req.Service.PortKind == facts.PortNone {
				return 0, nil
			}

			return freePort(ctx)
		}
	}

	if holder, taken := s.holder(ctx, port); taken {
		e := &TakenError{Service: req.Service.Name, Port: port, Holder: holder}

		if holder != nil && s.Checkouts != nil {
			if c, ok := CheckoutOf(s.Checkouts(ctx), holder.Dir); ok {
				e.Task = c.Task
			}
		}

		return 0, e
	}

	runs, err := s.Reg.List()
	if err != nil {
		return 0, err
	}

	for _, r := range runs {
		if r.Port == port && r.Up() {
			return 0, &TakenError{Service: req.Service.Name, Port: port, Given: r.Service, Task: r.Task}
		}
	}

	return port, nil
}

// holder is what listens on port, and whether anything does.
func (s Supervisor) holder(ctx context.Context, port int) (*Listener, bool) {
	var found *Listener

	if s.Listeners != nil {
		if all, err := s.Listeners(ctx); err == nil {
			for _, l := range all {
				if l.Port == port {
					found = &l

					break
				}
			}
		}
	}

	return found, found != nil || Answers(ctx, port)
}

// spawn starts the spec's wrapper in a session of its own, so it outlives
// this process and no terminal's hangup reaches it.
func (s Supervisor) spawn(ctx context.Context, spec Spec) error {
	argv := s.wrapperLine(s.Reg.SpecPath(spec.ID))

	// what the wrapper says before its log is open, such as a failed lock
	errs, err := os.OpenFile(filepath.Join(s.Reg.runDir(spec.ID), "wrapper.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer errs.Close()

	// the wrapper outlives the call that started it, and this process too
	//nolint:gosec // this binary's own wrapper command
	cmd := exec.CommandContext(context.WithoutCancel(ctx), argv[0], argv[1:]...)
	cmd.Dir = spec.Dir
	cmd.Stdout, cmd.Stderr = errs, errs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := cmd.Start(); err != nil {
		return err
	}

	// the process that starts a wrapper must wait on it, or it stays a zombie
	go func() { _ = cmd.Wait() }()

	return nil
}

// wrapperLine is the command that runs the wrapper of the spec at path.
// Under systemd it runs in a scope of its own, since the daemon's unit
// kills every process in its control group when it stops.
func (s Supervisor) wrapperLine(path string) []string {
	argv := append(append([]string{}, s.Wrapper...), path)

	if !s.Scope {
		return argv
	}

	run, ok := systemdRun()
	if !ok || !userBus() {
		return argv
	}

	return append([]string{run, "--user", "--scope", "--quiet", "--collect", "--"}, argv...)
}

// awaitFirstWord waits until the wrapper wrote a state, so the answer to a
// start carries the run as it stands. A wrapper that died first is an error.
func (s Supervisor) awaitFirstWord(ctx context.Context, spec Spec) (Run, error) {
	deadline := time.Now().Add(firstWordWait)
	seen := false

	for {
		run, _ := s.Reg.Load(spec.ID)

		if run.State.PID != 0 || (!run.Live && run.State.State != StateGone) {
			return run, nil
		}

		seen = seen || run.Live

		if seen && !run.Live {
			return run, fmt.Errorf("%s: its wrapper ended before the command started: %s",
				spec.Service, s.wrapperSaid(spec.ID))
		}

		if time.Now().After(deadline) {
			if !seen {
				return run, fmt.Errorf("%s: %w: %s", spec.Service, errNoWrapper, s.wrapperSaid(spec.ID))
			}

			return run, nil
		}

		select {
		case <-ctx.Done():
			return run, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s Supervisor) wrapperSaid(id string) string {
	raw, _ := os.ReadFile(filepath.Join(s.Reg.runDir(id), "wrapper.log"))
	if said := strings.TrimSpace(string(raw)); said != "" {
		return said
	}

	return "it said nothing"
}

func (s Supervisor) stop(ctx context.Context, run Run) (Stopped, error) {
	run, ok := s.Reg.Load(run.ID)
	if !ok {
		return Stopped{}, fmt.Errorf("run %s is gone", run.ID)
	}

	if run.Live {
		if err := s.end(ctx, run); err != nil {
			return Stopped{Run: run}, err
		}

		run, _ = s.Reg.Load(run.ID)
	}

	out := Stopped{Run: run}

	if run.Port > 0 {
		if l, taken := s.holder(ctx, run.Port); taken && l != nil {
			out.Left = l
		}
	}

	return out, nil
}

// end signals the wrapper that holds the run's lock and waits for the lock
// to drop. The pid is the one the holder wrote into the lock, so a pid
// reused by another process is never signalled.
func (s Supervisor) end(ctx context.Context, run Run) error {
	holder, held := flock.Probe(lockPath(s.Reg.runDir(run.ID)))
	if !held {
		return nil
	}

	var pid int
	if _, err := fmt.Sscanf(holder, "pid=%d", &pid); err != nil || pid <= 0 {
		return fmt.Errorf("%s: its lock names no wrapper (%q)", run.Service, holder)
	}

	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("%s: stopping pid %d: %w", run.Service, pid, err)
	}

	deadline := time.Now().Add(StopGrace + stopWait)

	for {
		if _, held := flock.Probe(lockPath(s.Reg.runDir(run.ID))); !held {
			return nil
		}

		if time.Now().After(deadline) {
			// the wrapper itself hangs: end its command's group, then it
			if run.State.PGID > 0 {
				_ = syscall.Kill(-run.State.PGID, syscall.SIGKILL)
			}

			_ = syscall.Kill(pid, syscall.SIGKILL)

			return fmt.Errorf("%s: its wrapper (pid %d) did not end, and was killed", run.Service, pid)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}
