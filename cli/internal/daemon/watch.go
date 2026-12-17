//go:build unix

package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A watcher is one watched project, and the pass running for it, if any.
type watcher struct {
	Watch

	env  []string
	cmd  *exec.Cmd // nil between passes
	done chan struct{}
	// overdue ends the running pass at PassDeadline, and late marks a pass it ended
	overdue *time.Timer
	late    bool
	rerun   bool      // registered again while a pass ran, which may predate the new task
	fails   int       // passes in a row that failed
	nudged  time.Time // the last pass a nudge asked for
	// pending is a nudge NudgeEvery held back: the first tick past it runs
	// the pass, so another task's stop is late by a minute at most, not lost
	pending bool
}

// watchedProject is a watcher as watch.json keeps it, env included, so a
// restarted daemon goes on watching with no client.
type watchedProject struct {
	Root string    `json:"root"`
	Dir  string    `json:"dir"`
	Env  []string  `json:"env"`
	Last time.Time `json:"last,omitzero"`
	Exit int       `json:"exit"`
	// Pass is the running pass's pid, which leads its process group, so a
	// daemon killed mid-pass leaves the next one a group to end
	Pass int `json:"pass,omitempty"`
}

func watchPath(dir string) string { return filepath.Join(dir, "watch.json") }

const watchFailMax = 10

// watchLogMax caps a project's watch log: a pass appends a few lines every
// few minutes for as long as the project has tasks.
const watchLogMax = 1 << 20

func watchLog(dir, root string) string {
	sum := sha256.Sum256([]byte(root))

	return filepath.Join(logsDir(dir), "watch-"+hex.EncodeToString(sum[:6])+".log")
}

// WatchProject adds or refreshes a project, newest env winning, and starts a
// pass for it now, so a task just started is seen without waiting a tick.
func (s *Server) WatchProject(root, dir string, env []string) (string, error) {
	if root == "" || dir == "" {
		return "", errors.New("watch needs the storage root and the main checkout")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(env) > 0 {
		s.remember(env)
	}

	i := slices.IndexFunc(s.watches, func(w *watcher) bool { return w.Root == root })
	if i < 0 {
		w := &watcher{}
		w.Root, w.Log = root, watchLog(s.Dir, root)
		s.watches = append(s.watches, w)
		i = len(s.watches) - 1
		s.Log.Printf("watching %s", dir)
	}

	w := s.watches[i]
	w.Dir, w.env, w.fails = dir, env, 0
	w.rerun = w.cmd != nil

	s.saveWatches()

	if !s.draining {
		s.startPass(w)
	}

	return w.Log, nil
}

// Nudge wakes the drives of the project at root, and with pass runs its
// watch pass now, at most once per NudgeEvery: a run there just moved. A
// drive still starting is never signalled, because Go ends a process on a
// SIGUSR2 it has not caught yet.
func (s *Server) Nudge(root, worktree, event string, pass bool) {
	if root == "" {
		return
	}

	s.mu.Lock()

	if s.draining {
		s.mu.Unlock()

		return
	}

	var drives []*os.Process

	for _, c := range s.runs {
		if c.Root == root && c.numbered {
			drives = append(drives, c.cmd.Process)
		}
	}

	passed := false

	if i := slices.IndexFunc(s.watches, func(w *watcher) bool { return w.Root == root }); pass && i >= 0 {
		w := s.watches[i]
		if now := time.Now(); now.Sub(w.nudged) >= s.NudgeEvery {
			// a pass already running may have read the project before this
			// run moved: one more reads it
			w.nudged, w.rerun, w.pending, passed = now, w.rerun || w.cmd != nil, false, true
			s.startPass(w)
		} else {
			w.pending = true
		}
	}

	s.mu.Unlock()

	for _, p := range drives {
		_ = p.Signal(syscall.SIGUSR2)
	}

	if len(drives) > 0 || passed {
		s.Log.Printf("nudged by %s in %s: %d batches woken, pass %t", event, worktree, len(drives), passed)
	}
}

func (s *Server) passDue(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.draining {
		return
	}

	for _, w := range s.watches {
		held := w.pending && now.Sub(w.nudged) >= s.NudgeEvery
		if w.cmd != nil || (!held && now.Sub(w.Last) < s.WatchEvery) {
			continue
		}

		if held {
			w.nudged = now
		}

		w.pending = false
		s.startPass(w)
	}
}

// startPass runs one pass; the caller holds mu. A failed start is retried
// next tick.
func (s *Server) startPass(w *watcher) {
	if w.cmd != nil {
		return
	}

	if fi, err := os.Stat(w.Log); err == nil && fi.Size() > watchLogMax {
		_ = os.Truncate(w.Log, 0)
	}

	f, err := os.OpenFile(w.Log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		s.Log.Printf("watch log for %s: %v", w.Dir, err)

		return
	}

	_, _ = fmt.Fprintf(f, "--- pass %s\n", time.Now().Format(time.DateTime))

	name, args := s.Pass(w.Dir)

	// a pass may be finishing a task: it ends on its own, never with a call
	cmd := exec.CommandContext(context.WithoutCancel(s.ctx), name, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.Env = w.Dir, f, f, slices.Clone(w.env)
	// its own group, so a kill reaches the git and ssh it runs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		_ = f.Close()
		w.Last, w.Exit = time.Now(), -1
		s.Log.Printf("starting a watch pass in %s: %v", w.Dir, err)
		s.failed(w)
		s.saveWatches()

		return
	}

	done := make(chan struct{})
	w.cmd, w.done, w.Since, w.late = cmd, done, time.Now(), false
	if s.PassDeadline > 0 {
		w.overdue = time.AfterFunc(s.PassDeadline, func() { s.passOverdue(w, cmd, done) })
	}

	s.saveWatches()

	go s.reapPass(w, cmd, done, f)
}

// passOverdue ends a pass past PassDeadline: a hung fetch would otherwise
// hold the project's watch, and every later pass, for hours.
func (s *Server) passOverdue(w *watcher, cmd *exec.Cmd, done chan struct{}) {
	s.mu.Lock()
	if w.cmd != cmd {
		s.mu.Unlock()

		return
	}

	w.late = true
	s.mu.Unlock()

	s.Log.Printf("watch pass in %s ran past %s: stopping it", w.Dir, s.PassDeadline)
	endGroup(cmd, done, s.PassGrace)
}

// endGroup sends SIGTERM to a pass's group, then SIGKILL past grace, and
// waits for the pass to be reaped.
func endGroup(cmd *exec.Cmd, done chan struct{}, grace time.Duration) {
	pgid := -cmd.Process.Pid
	_ = syscall.Kill(pgid, syscall.SIGTERM)

	select {
	case <-done:
	case <-time.After(grace):
		_ = syscall.Kill(pgid, syscall.SIGKILL)
		<-done
	}

	// the pass is gone, but a child that ignored SIGTERM may not be
	_ = syscall.Kill(pgid, syscall.SIGKILL)
}

// reapPass ends one pass; cmd and done are that pass's, since the next
// pass replaces w's once this one lets go of mu.
func (s *Server) reapPass(w *watcher, cmd *exec.Cmd, done chan struct{}, f *os.File) {
	err := cmd.Wait()
	_ = f.Close()

	code := 0
	if exit := (&exec.ExitError{}); errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		code = 1
	}

	s.mu.Lock()
	if w.overdue != nil {
		w.overdue.Stop()
		w.overdue = nil
	}

	if w.late && code == 0 {
		code = -1
	}

	w.cmd, w.Last, w.Exit, w.Since = nil, time.Now(), code, time.Time{}
	s.last = time.Now()
	rerun := w.rerun
	w.rerun = false

	switch {
	case code == 0:
		w.fails = 0
	case code == ExitNothingWatched && !rerun:
		s.drop(w, "nothing left to watch")
	case code == ExitNothingWatched:
		w.fails = 0
	case w.late:
		s.Log.Printf("watch pass in %s stopped at its %s deadline: %s", w.Dir, s.PassDeadline, w.Log)
		s.failed(w)
	default:
		s.Log.Printf("watch pass in %s exited %d: %s", w.Dir, code, w.Log)
		s.failed(w)
	}

	s.saveWatches()

	// the pass that ran during a registration may have listed the project
	// before the new task: one more pass reads it
	if rerun && !s.draining && slices.Contains(s.watches, w) {
		s.startPass(w)
	}

	s.mu.Unlock()

	close(done)
}

// failed counts a failed pass, dropping w once hopeless; the caller holds mu.
func (s *Server) failed(w *watcher) {
	w.fails++

	if _, err := os.Stat(w.Dir); err != nil {
		s.drop(w, "its checkout is gone")
	} else if w.fails >= watchFailMax {
		s.drop(w, fmt.Sprintf("%d passes in a row failed, see %s", w.fails, w.Log))
	}
}

// drop stops watching w; the caller holds mu.
func (s *Server) drop(w *watcher, why string) {
	s.watches = slices.DeleteFunc(s.watches, func(o *watcher) bool { return o == w })
	s.Log.Printf("stopped watching %s: %s", w.Dir, why)
}

// saveWatches writes the list; the caller holds mu.
func (s *Server) saveWatches() {
	list := make([]watchedProject, 0, len(s.watches))
	for _, w := range s.watches {
		p := watchedProject{Root: w.Root, Dir: w.Dir, Env: w.env, Last: w.Last, Exit: w.Exit}
		if w.cmd != nil {
			p.Pass = w.cmd.Process.Pid
		}

		list = append(list, p)
	}

	raw, err := json.Marshal(list)
	if err == nil {
		err = os.WriteFile(watchPath(s.Dir), raw, 0o600)
	}

	if err != nil {
		s.Log.Printf("keeping the watch list: %v", err)
	}
}

// loadWatches reads the list a previous daemon kept; passes start on the
// first tick.
func (s *Server) loadWatches() {
	raw, err := os.ReadFile(watchPath(s.Dir))
	if err != nil {
		return
	}

	var list []watchedProject
	if err := json.Unmarshal(raw, &list); err != nil {
		s.Log.Printf("watch list unreadable: %v", err)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, p := range list {
		endOrphanPass(p.Pass)

		w := &watcher{env: p.Env}
		w.Root, w.Dir, w.Last, w.Exit, w.Log = p.Root, p.Dir, p.Last, p.Exit, watchLog(s.Dir, p.Root)
		s.watches = append(s.watches, w)
	}
}

// endOrphanPass kills the group of a pass a dead daemon left running. A pid
// is reused after a reboot, so it must still lead its own group and still
// run a watch pass.
func endOrphanPass(pid int) {
	if pid <= 0 {
		return
	}

	if pgid, err := syscall.Getpgid(pid); err != nil || pgid != pid {
		return
	}

	psArgs := []string{"-o", "command=", "-p", strconv.Itoa(pid)}

	ps := exec.CommandContext(context.Background(), "ps", psArgs...)

	out, err := ps.Output()
	if err != nil || !strings.Contains(string(out), "watch --pass") {
		return
	}

	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

func (s *Server) watchList() []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]Watch, 0, len(s.watches))
	for _, w := range s.watches {
		out = append(out, w.Watch)
	}

	return out
}

func (s *Server) endPasses(deadline <-chan time.Time) {
	s.mu.Lock()

	type pass struct {
		cmd   *exec.Cmd
		done  chan struct{}
		dir   string
		since time.Time
	}

	var running []pass

	for _, w := range s.watches {
		if w.cmd != nil {
			running = append(running, pass{cmd: w.cmd, done: w.done, dir: w.Dir, since: w.Since})
		}
	}
	s.mu.Unlock()

	late := false

	for _, p := range running {
		if !late {
			select {
			case <-p.done:
				continue
			default:
			}

			// a drain that waits in silence reads as a hung stop
			s.Log.Printf("waiting on the watch pass in %s (pid %d), running for %s",
				p.dir, p.cmd.Process.Pid, time.Since(p.since).Round(time.Second))

			select {
			case <-p.done:
				continue
			case <-s.escalate:
			case <-deadline:
				late = true
			}
		}

		endGroup(p.cmd, p.done, s.PassGrace)
	}
}
