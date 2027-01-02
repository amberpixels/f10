package services

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flock"
)

// StopGrace is how long a command has between SIGTERM and SIGKILL.
var StopGrace = 10 * time.Second

// probeEvery is how often a port or an http readiness is tried.
var probeEvery = 250 * time.Millisecond

// ExecOpts is what the wrapper's command gives Exec beyond the spec.
type ExecOpts struct {
	// Notify hears each state the run reaches, for the ledger. Nil hears none.
	Notify func(Spec, State)
	// Peers are the ports of the other services up now, by service name,
	// which the command reads as PORT_<NAME>.
	Peers func() map[string]int
}

// Exec is the wrapper: it runs the run whose spec is at path until its
// command ends, holding the run's lock, writing its log and its state. It
// returns the command's exit code.
func Exec(ctx context.Context, path string, o ExecOpts) (int, error) {
	spec, err := ReadSpec(path)
	if err != nil {
		return 0, err
	}

	dir := filepath.Dir(path)

	lease, err := flock.Acquire(lockPath(dir), "pid="+strconv.Itoa(os.Getpid()))
	if err != nil {
		return 0, err
	}
	defer lease.Release()

	log, err := openLog(filepath.Join(dir, "log"), LogLimit)
	if err != nil {
		return 0, err
	}
	defer log.Close()

	w := &wrapper{spec: spec, dir: dir, log: log, notify: o.Notify}

	env, err := ShellEnv(ctx, BaseEnv(os.Environ()))
	if err != nil {
		fmt.Fprintf(
			log,
			"%s: the shell's environment was not read (%v): the command runs under a plain one\n",
			edition.CLI(), err,
		)
	}

	// the command outlives a cancelled context: only the wrapper's own
	// signal handling ends it, so it gets its grace
	//nolint:gosec // the project's declared command
	cmd := exec.CommandContext(context.WithoutCancel(ctx), "sh", "-c", spec.Command)
	cmd.Dir = spec.Dir
	cmd.Env = withVars(env, commandVars(spec, o.Peers))
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// a grandchild that keeps the output open must not hold the wrapper
	cmd.WaitDelay = 2 * time.Second

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	// before the command starts, whose first line may be the one that says ready
	seen := watchReadyLine(log, spec.Ready)

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(log, "%s: %v\n", edition.CLI(), err)
		w.set(State{State: StateExited, Code: 127, Note: err.Error()})

		return 127, nil
	}

	w.pid, w.pgid = os.Getpid(), cmd.Process.Pid
	w.set(State{State: StateStarting})

	done := make(chan struct{})
	defer close(done)

	go w.awaitReady(context.WithoutCancel(ctx), seen, done)
	go w.awaitStop(signals, done)

	code := exitCode(cmd.Wait())

	// whatever the command left in its group goes with it
	_ = syscall.Kill(-w.pgid, syscall.SIGKILL)

	end := State{State: StateExited, Code: code}
	if w.stopping() {
		end.State = StateStopped
	}

	w.set(end)

	return code, nil
}

// commandVars are the variables a service's command gets over the shell's.
// They are its port and its peers' ports, then the project's own, which win.
func commandVars(spec Spec, peers func() map[string]int) map[string]string {
	vars := map[string]string{}

	// the ones started with this one, then the ones up now, which win
	known := maps.Clone(spec.Peers)
	if known == nil {
		known = map[string]int{}
	}

	if peers != nil {
		maps.Copy(known, peers())
	}

	for name, port := range known {
		if name != spec.Service && port > 0 {
			vars["PORT_"+envName(name)] = strconv.Itoa(port)
		}
	}

	if spec.Port > 0 {
		vars["PORT"] = strconv.Itoa(spec.Port)
	}

	maps.Copy(vars, spec.Env)

	return vars
}

// envName is a service's name as a variable's: upper case, - as _.
func envName(service string) string {
	b := []byte(service)
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z':
			b[i] = c - 'a' + 'A'
		case c == '-':
			b[i] = '_'
		}
	}

	return string(b)
}

type wrapper struct {
	spec   Spec
	dir    string
	log    *logFile
	notify func(Spec, State)

	pid, pgid int

	mu      sync.Mutex
	stopped bool
	ended   bool
}

func (w *wrapper) stopping() bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.stopped
}

// set writes a state. A ready that arrives after the end is dropped.
func (w *wrapper) set(st State) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.ended {
		return
	}

	w.ended = st.State == StateExited || st.State == StateStopped
	st.At, st.PID, st.PGID = time.Now(), w.pid, w.pgid

	if err := writeState(w.dir, st); err != nil {
		fmt.Fprintf(w.log, "%s: the state was not written: %v\n", edition.CLI(), err)
	}

	if w.notify != nil {
		w.notify(w.spec, st)
	}
}

// awaitStop ends the command's group on a signal: SIGTERM, then SIGKILL
// once StopGrace is over.
func (w *wrapper) awaitStop(signals <-chan os.Signal, done <-chan struct{}) {
	select {
	case <-signals:
	case <-done:
		return
	}

	w.mu.Lock()
	w.stopped = true
	w.mu.Unlock()

	_ = syscall.Kill(-w.pgid, syscall.SIGTERM)

	select {
	case <-time.After(StopGrace):
		_ = syscall.Kill(-w.pgid, syscall.SIGKILL)
	case <-done:
	}
}

// watchReadyLine is closed once the log holds the line a log check waits
// for. It is nil for any other check, and for a pattern that is none.
func watchReadyLine(log *logFile, check Ready) <-chan struct{} {
	if check.Kind != facts.ReadyLog {
		return nil
	}

	re, err := regexp.Compile(check.Arg)
	if err != nil {
		return nil
	}

	seen := make(chan struct{})
	log.watch(re, func() { close(seen) })

	return seen
}

// awaitReady marks the run ready once its check passes. seen is what
// watchReadyLine gave.
func (w *wrapper) awaitReady(ctx context.Context, seen, done <-chan struct{}) {
	ready := func() { w.set(State{State: StateReady}) }

	switch w.spec.Ready.Kind {
	case facts.ReadyRunning:
		ready()
	case facts.ReadyLog:
		select {
		case <-seen:
			ready()
		case <-done:
		}
	case facts.ReadyPort, facts.ReadyHTTP:
		tick := time.NewTicker(probeEvery)
		defer tick.Stop()

		for {
			if probe(ctx, w.spec.Ready, w.spec.Port) {
				ready()

				return
			}

			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}
}

// probe reports whether a port answers, or an http path answers below 500.
func probe(ctx context.Context, r Ready, port int) bool {
	if r.Kind == facts.ReadyHTTP {
		client := http.Client{
			Timeout: 2 * time.Second,
			// a redirect is an answer, and following it could leave the service
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}

		for _, host := range loopbacks {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet,
				"http://"+net.JoinHostPort(host, strconv.Itoa(port))+r.Arg, http.NoBody)
			if err != nil {
				return false
			}

			res, err := client.Do(req)
			if err != nil {
				continue
			}

			_ = res.Body.Close()

			return res.StatusCode < http.StatusInternalServerError
		}

		return false
	}

	return Answers(ctx, port)
}

// loopbacks are the addresses a local server may listen on.
var loopbacks = []string{"127.0.0.1", "::1"}

// Answers reports whether something accepts connections on port here.
func Answers(ctx context.Context, port int) bool {
	dialer := net.Dialer{Timeout: time.Second}

	for _, host := range loopbacks {
		c, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			_ = c.Close()

			return true
		}
	}

	return false
}

// exitCode is the code a shell would show: 128 plus the signal for a
// command a signal ended.
func exitCode(err error) int {
	if err == nil {
		return 0
	}

	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return 1
	}

	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}

	return ee.ExitCode()
}
