// Package skillrun is a skill started on a project with no task, such as an
// audit from f10 web. It holds which skills may be started, the record of
// each run and where one stands. That state is never written, only read from
// the agent host, the inbox, the session's run and the saved report. So a run
// that died is seen as stopped without having said so.
package skillrun

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A Run is one started skill. The record is written before its agent starts,
// since the agent's first hooks look the run up by its worktree.
type Run struct {
	ID      string    `json:"id"`
	Skill   string    `json:"skill"`
	Args    string    `json:"args,omitempty"`
	Started time.Time `json:"started"`
	By      string    `json:"by,omitempty"` // who asked for it, in a word
	// Commit is what the worktree was made at, on Branch
	Commit    string `json:"commit"`
	Branch    string `json:"branch"`
	Worktree  string `json:"worktree"`
	Workspace string `json:"workspace,omitempty"`
	// Agent is "" until the agent started
	Agent string `json:"agent,omitempty"`
}

const ext = ".json"

// A Store is a project's run records.
type Store struct{ Dir string }

// In is the store of the project whose storage root is root.
func In(root storage.Root) Store { return Store{Dir: root.SkillRuns()} }

// Lock is held by a start or a close for as long as it runs.
func (s Store) Lock() string { return filepath.Join(s.Dir, "ops.lock") }

// Save writes the run's record.
func (s Store) Save(r Run) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}

	return fsx.WriteFile(s.path(r.ID), raw, 0o600)
}

// Remove drops the run's record.
func (s Store) Remove(id string) error {
	err := os.Remove(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return err
}

// List is every recorded run, newest first.
func (s Store) List() ([]Run, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("reading the started skills: %w", err)
	}

	var out []Run

	for _, e := range entries {
		// a record being replaced leaves a dot-prefixed temp file
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !strings.HasSuffix(e.Name(), ext) {
			continue
		}

		raw, err := os.ReadFile(filepath.Join(s.Dir, e.Name()))
		if err != nil {
			continue
		}

		var r Run
		if json.Unmarshal(raw, &r) == nil && r.ID != "" {
			out = append(out, r)
		}
	}

	slices.SortFunc(out, func(a, b Run) int { return b.Started.Compare(a.Started) })

	return out, nil
}

// At is the run whose worktree is checkout.
func (s Store) At(checkout string) (Run, bool) {
	if checkout == "" {
		return Run{}, false
	}

	runs, err := s.List()
	if err != nil {
		return Run{}, false
	}

	i := slices.IndexFunc(runs, func(r Run) bool { return gitx.SamePath(r.Worktree, checkout) })
	if i < 0 {
		return Run{}, false
	}

	return runs[i], true
}

func (s Store) path(id string) string { return filepath.Join(s.Dir, id+ext) }
