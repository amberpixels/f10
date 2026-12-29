package services

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/fsx"
)

// SharedKey stands in for the task of a service shared by every task.
const SharedKey = "_shared"

// The states a run goes through, as its wrapper writes them.
const (
	StateStarting = "starting"
	StateReady    = "ready"
	StateExited   = "exited"  // the command ended by itself
	StateStopped  = "stopped" // the command was told to end
	// StateGone is a run whose wrapper vanished without a last word: a kill
	// of the wrapper, or a reboot. It is read, never written.
	StateGone = "gone"
)

// A Spec is one run of a service as it was started. It is written once.
type Spec struct {
	ID      string `json:"id"`
	Service string `json:"service"`
	// Task is the task the run belongs to, "" for a shared service.
	Task string `json:"task,omitempty"`
	// Dir is where the command runs; Checkout is the worktree it is in.
	Dir      string            `json:"dir"`
	Checkout string            `json:"checkout"`
	Command  string            `json:"command"`
	Port     int               `json:"port,omitempty"`
	Ready    Ready             `json:"ready,omitzero"`
	Env      map[string]string `json:"env,omitempty"`
	// Peers are the ports of the services started with this one, by name.
	Peers map[string]int `json:"peers,omitempty"`
	// By is who asked for the start, in a word.
	By      string    `json:"by,omitempty"`
	Started time.Time `json:"started"`
	// Project, ProjectLocal and Main are the ledger's place for the run's
	// rows, kept so the wrapper asks git nothing.
	Project      string `json:"project,omitempty"`
	ProjectLocal bool   `json:"projectLocal,omitempty"`
	Main         string `json:"main,omitempty"`
}

// Ready is how a run is known to be ready: Kind is one of the facts
// package's Ready* words, Arg its path or pattern.
type Ready struct {
	Kind string `json:"kind,omitempty"`
	Arg  string `json:"arg,omitempty"`
}

// A State is where a run stands, as its wrapper last wrote it.
type State struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
	// PID is the wrapper, and PGID the command's process group.
	PID  int `json:"pid,omitempty"`
	PGID int `json:"pgid,omitempty"`
	// Code is the command's exit code once it ended.
	Code int    `json:"code,omitempty"`
	Note string `json:"note,omitempty"`
}

// A Run is a spec with its state as read now: Live says the wrapper still
// holds the run's lock.
type Run struct {
	Spec

	State State
	Live  bool
}

// Up reports a run whose command is running, ready or not.
func (r Run) Up() bool {
	return r.Live && (r.State.State == StateStarting || r.State.State == StateReady)
}

// Key is the task the run is listed under.
func (r Spec) Key() string {
	if r.Task == "" {
		return SharedKey
	}

	return r.Task
}

// Registry keeps the runs under Dir: runs/<id>/ holds a run's spec, state,
// lock and log, and current/<task>/<service> names the run that stands for
// a service now.
type Registry struct{ Dir string }

// SpecPath is the file a wrapper reads its run from.
func (r Registry) SpecPath(id string) string { return filepath.Join(r.runDir(id), "spec.json") }

// LogPath is a run's output.
func (r Registry) LogPath(id string) string { return filepath.Join(r.runDir(id), "log") }

// lockPath is held by the run's wrapper for as long as it lives.
func lockPath(dir string) string { return filepath.Join(dir, "lock") }

func statePath(dir string) string { return filepath.Join(dir, "state.json") }

// fileKey makes a task id a plain file name.
func fileKey(key string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' {
			return c
		}

		return '-'
	}, key)
}

func newID() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}

	return hex.EncodeToString(b[:]), nil
}

// Save writes the run's spec and makes it the current run of its service.
func (r Registry) Save(spec Spec) error {
	if err := os.MkdirAll(r.runDir(spec.ID), 0o700); err != nil {
		return err
	}

	if err := writeJSON(r.SpecPath(spec.ID), spec); err != nil {
		return err
	}

	ptr := r.pointer(spec.Key(), spec.Service)
	if err := os.MkdirAll(filepath.Dir(ptr), 0o700); err != nil {
		return err
	}

	return fsx.WriteFile(ptr, []byte(spec.ID+"\n"), 0o600)
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}

	return fsx.WriteFile(path, data, 0o600)
}

// ReadSpec reads a run's spec from its file.
func ReadSpec(path string) (Spec, error) {
	var spec Spec

	// the path is the spec a start wrote, handed to its own wrapper
	data, err := os.ReadFile(path) //nolint:gosec // see above
	if err != nil {
		return spec, err
	}

	if err := json.Unmarshal(data, &spec); err != nil {
		return spec, fmt.Errorf("reading %s: %w", path, err)
	}

	return spec, nil
}

// writeState records where the run in dir stands.
func writeState(dir string, st State) error { return writeJSON(statePath(dir), st) }

// Load is run id as it stands now; ok is false for one with no spec.
func (r Registry) Load(id string) (Run, bool) {
	spec, err := ReadSpec(r.SpecPath(id))
	if err != nil {
		return Run{}, false
	}

	run := Run{Spec: spec}

	if data, err := os.ReadFile(statePath(r.runDir(id))); err == nil {
		_ = json.Unmarshal(data, &run.State)
	}

	_, run.Live = flock.Probe(lockPath(r.runDir(id)))

	switch {
	case run.Live && run.State.State == "":
		// the wrapper holds the lock and has not written its first word yet
		run.State = State{State: StateStarting, At: spec.Started}
	case !run.Live && (run.State.State == StateStarting || run.State.State == StateReady || run.State.State == ""):
		run.State.State = StateGone
	}

	return run, true
}

// Current is the run that stands for service under key now.
func (r Registry) Current(key, service string) (Run, bool) {
	raw, err := os.ReadFile(r.pointer(key, service))
	if err != nil {
		return Run{}, false
	}

	return r.Load(strings.TrimSpace(string(raw)))
}

// List is the current run of every service that ever ran, by task then
// service.
func (r Registry) List() ([]Run, error) {
	keys, err := os.ReadDir(filepath.Join(r.Dir, "current"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var runs []Run

	for _, k := range keys {
		if !k.IsDir() {
			continue
		}

		entries, _ := os.ReadDir(filepath.Join(r.Dir, "current", k.Name()))
		for _, e := range entries {
			// a pointer being replaced leaves a dot-prefixed temp file
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}

			raw, err := os.ReadFile(filepath.Join(r.Dir, "current", k.Name(), e.Name()))
			if err != nil {
				continue
			}

			if run, ok := r.Load(strings.TrimSpace(string(raw))); ok {
				runs = append(runs, run)
			}
		}
	}

	slices.SortFunc(runs, func(a, b Run) int {
		return strings.Compare(a.Key()+"\x00"+a.Service, b.Key()+"\x00"+b.Service)
	})

	return runs, nil
}

// Forget drops a run that is not live: its files, and its pointer when it
// is still the current one. Older runs of the same service go with it.
func (r Registry) Forget(run Run) error {
	if cur, ok := r.Current(run.Key(), run.Service); ok && cur.ID == run.ID {
		if err := os.Remove(r.pointer(run.Key(), run.Service)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	return os.RemoveAll(r.runDir(run.ID))
}

// SetPane remembers the pane that shows a run's log, so a stop can close
// it. The line is the pane's id, then the terminal it held.
func (r Registry) SetPane(id, pane, terminal string) error {
	return fsx.WriteFile(r.panePath(id), []byte(pane+"\n"+terminal+"\n"), 0o600)
}

// Pane is the pane that shows a run's log and the terminal it held, "" for
// a run nobody opened one for.
func (r Registry) Pane(id string) (string, string) {
	raw, err := os.ReadFile(r.panePath(id))
	if err != nil {
		return "", ""
	}

	pane, terminal, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")

	return pane, terminal
}

func (r Registry) runDir(id string) string { return filepath.Join(r.Dir, "runs", id) }

// opLock serialises starts and stops, so two callers never settle one port.
func (r Registry) opLock() string { return filepath.Join(r.Dir, "ops.lock") }

func (r Registry) pointer(key, service string) string {
	return filepath.Join(r.Dir, "current", fileKey(key), service)
}

// prune removes the earlier runs of spec's service, which nothing points
// at any more. A live one is left: its stop is still in flight.
func (r Registry) prune(spec Spec) {
	entries, _ := os.ReadDir(filepath.Join(r.Dir, "runs"))
	for _, e := range entries {
		if e.Name() == spec.ID {
			continue
		}

		old, ok := r.Load(e.Name())
		if ok && !old.Live && old.Service == spec.Service && old.Key() == spec.Key() {
			_ = os.RemoveAll(r.runDir(old.ID))
		}
	}
}

func (r Registry) panePath(id string) string { return filepath.Join(r.runDir(id), "pane") }
