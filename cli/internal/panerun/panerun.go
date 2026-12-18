// Package panerun runs a command in a labeled pane beside an agent and
// waits on it. The host only opens, reads and closes panes; the exit code
// comes from a small wrapper the pane's shell runs (Exec), because a host
// such as herdr types into a shell and never learns how a command ended.
package panerun

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/fsx"
)

// A Run is one command started in a pane. ID names its spec and status
// files, so the line typed into the pane carries no label a pattern could
// match.
type Run struct {
	ID      string            `json:"id"`
	Label   string            `json:"label"`
	Argv    []string          `json:"argv"`
	Dir     string            `json:"dir"`
	Started time.Time         `json:"started"`
	Kept    agentctl.KeptPane `json:"kept"`
	// Terminal is the terminal the pane held when the run opened it
	Terminal string `json:"terminal"`
}

// Registry keeps the runs under dir: runs/<id>/ holds a run's spec and
// status, and agents/<place>/<label> names the run a label points at.
type Registry struct{ Dir string }

var labelRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// CheckLabel refuses a label that would not be a plain file name.
func CheckLabel(label string) error {
	if !labelRe.MatchString(label) {
		return fmt.Errorf("label %q: use 1-32 lowercase letters, digits, - or _", label)
	}

	return nil
}

// NewRun is a run of argv in dir under label, beside the agent at here,
// with a fresh id.
func NewRun(label string, argv []string, dir string, here agentctl.Place) (Run, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Run{}, err
	}

	return Run{
		ID: hex.EncodeToString(b[:]), Label: label, Argv: argv, Dir: dir, Started: time.Now(),
		Kept: agentctl.KeptPane{Workspace: here.Workspace, Slot: here.Slot},
	}, nil
}

// Spec is the file Exec reads a run from.
func (r Registry) Spec(id string) string { return filepath.Join(r.Dir, "runs", id, "spec.json") }

// StatusFile holds a finished run's exit code.
func (r Registry) StatusFile(id string) string { return filepath.Join(r.Dir, "runs", id, "status") }

// placeKey keeps two agents' same label apart. Pane ids such as w1:p2 are
// not safe in every file name, so anything but a plain character becomes -.
func placeKey(here agentctl.Place) string {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
				return r
			}

			return '-'
		}, s)
	}

	return clean(here.Workspace) + "_" + clean(here.Slot)
}

// Save writes the run's spec and points its label at it.
func (r Registry) Save(run Run) error {
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return err
	}

	spec := r.Spec(run.ID)
	if err := os.MkdirAll(filepath.Dir(spec), 0o700); err != nil {
		return err
	}

	if err := fsx.WriteFile(spec, data, 0o600); err != nil {
		return err
	}

	dir := r.labels(agentctl.Place{Workspace: run.Kept.Workspace, Slot: run.Kept.Slot})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	return fsx.WriteFile(filepath.Join(dir, run.Label), []byte(run.ID+"\n"), 0o600)
}

// ReadSpec reads a run back from its spec file.
func ReadSpec(path string) (Run, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Run{}, err
	}

	var run Run
	if err := json.Unmarshal(data, &run); err != nil {
		return Run{}, fmt.Errorf("reading %s: %w", path, err)
	}

	return run, nil
}

// Find is the run label names beside the agent at here; ok is false when
// it names none.
func (r Registry) Find(here agentctl.Place, label string) (Run, bool, error) {
	raw, err := os.ReadFile(filepath.Join(r.labels(here), label))
	if errors.Is(err, os.ErrNotExist) {
		return Run{}, false, nil
	}

	if err != nil {
		return Run{}, false, err
	}

	run, err := ReadSpec(r.Spec(strings.TrimSpace(string(raw))))
	if errors.Is(err, os.ErrNotExist) {
		return Run{}, false, nil
	}

	return run, err == nil, err
}

// List is every run labelled beside the agent at here, by label.
func (r Registry) List(here agentctl.Place) ([]Run, error) {
	entries, err := os.ReadDir(r.labels(here))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var runs []Run

	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}

		if run, ok, err := r.Find(here, e.Name()); err == nil && ok {
			runs = append(runs, run)
		}
	}

	slices.SortFunc(runs, func(a, b Run) int { return strings.Compare(a.Label, b.Label) })

	return runs, nil
}

// Forget drops the label and its run's files.
func (r Registry) Forget(run Run) error {
	here := agentctl.Place{Workspace: run.Kept.Workspace, Slot: run.Kept.Slot}

	err := os.Remove(filepath.Join(r.labels(here), run.Label))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}

	return errors.Join(err, os.RemoveAll(filepath.Dir(r.Spec(run.ID))))
}

// Status is a run's exit code, with done false while it has none yet.
func (r Registry) Status(id string) (int, bool, error) {
	raw, err := os.ReadFile(r.StatusFile(id))
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}

	if err != nil {
		return 0, false, err
	}

	code, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, false, fmt.Errorf("reading %s: %w", r.StatusFile(id), err)
	}

	return code, true, nil
}

// Line is what the pane's shell runs: two single-quoted paths, short of any
// shell's line limit and read alike by sh, zsh, bash and fish.
func (r Registry) Line(self string, run Run) string {
	return quote(self) + " pane exec " + quote(r.Spec(run.ID))
}

func (r Registry) labels(here agentctl.Place) string {
	return filepath.Join(r.Dir, "agents", placeKey(here))
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// ErrStillRunning is Retire refusing a run whose command has not ended.
var ErrStillRunning = errors.New("still running")

// Retire clears old's label for a new run: a finished or vanished run goes
// at once, closing a pane left open, and a running one only when replace.
func Retire(ctx context.Context, panes agentctl.CommandPanes, reg Registry, old Run, replace bool) error {
	_, done, err := reg.Status(old.ID)
	if err != nil {
		return err
	}

	open, err := Open(ctx, panes, old)
	if err != nil {
		return err
	}

	if open && !done && !replace {
		return ErrStillRunning
	}

	if open {
		if err := panes.ClosePane(ctx, old.Kept.Pane); err != nil {
			return err
		}
	}

	return reg.Forget(old)
}

// Open reports whether run's pane is still the one it opened: the id holds
// the same terminal. A run saved before its pane opened has none.
func Open(ctx context.Context, panes agentctl.CommandPanes, run Run) (bool, error) {
	if run.Kept.Pane == "" {
		return false, nil
	}

	terminal, err := panes.PaneTerminal(ctx, run.Kept.Pane)
	if err != nil || terminal == "" {
		return false, err
	}

	return run.Terminal == "" || terminal == run.Terminal, nil
}
