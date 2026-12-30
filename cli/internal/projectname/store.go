package projectname

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/amberpixels/f10/cli/internal/fsx"
)

// A Store keeps every checkout that was ever named, so an address goes on
// working for a project the daemon does not watch.
type Store struct {
	// Dir is the daemon's run dir. Empty keeps the projects in memory alone.
	Dir string

	mu   sync.Mutex
	kept []Project
}

// With is the kept projects and more together, each checkout once, sorted by
// checkout. more is kept too, and a kept checkout whose folder is gone is
// dropped. The list is right even when the error says it was not written.
func (s *Store) With(more ...Project) ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	was, err := s.load()
	byDir := map[string]Project{}

	for _, p := range was {
		if fsx.IsDir(p.Dir) {
			byDir[p.Dir] = p
		}
	}

	for _, p := range more {
		byDir[p.Dir] = p
	}

	all := make([]Project, 0, len(byDir))
	for _, p := range byDir {
		all = append(all, p)
	}

	slices.SortFunc(all, func(a, b Project) int { return cmp.Compare(a.Dir, b.Dir) })

	if slices.Equal(was, all) {
		return all, err
	}

	s.kept = all

	return all, errors.Join(err, s.save(all))
}

func (s *Store) path() string { return filepath.Join(s.Dir, "projects.json") }

// load reads the file each time: a daemon that hands over to a newer one
// still writes it for a moment.
func (s *Store) load() ([]Project, error) {
	if s.Dir == "" {
		return s.kept, nil
	}

	raw, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return s.kept, err
	}

	var kept []Project
	if err := json.Unmarshal(raw, &kept); err != nil {
		return s.kept, err
	}

	return kept, nil
}

func (s *Store) save(all []Project) error {
	if s.Dir == "" {
		return nil
	}

	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}

	return fsx.WriteFile(s.path(), raw, 0o600)
}
