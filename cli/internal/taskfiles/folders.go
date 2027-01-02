package taskfiles

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/amberpixels/f10/cli/internal/storage"
)

// Folders is a storage root whose folders are each listed once. A list of
// every task asks for the same archives again for each of them.
type Folders struct {
	storage.Root

	seen map[string]map[string]fs.DirEntry
}

func foldersOf(root storage.Root) *Folders {
	return &Folders{Root: root, seen: map[string]map[string]fs.DirEntry{}}
}

// In is what dir holds, by name, empty for a folder that cannot be read.
func (f *Folders) In(dir string) map[string]fs.DirEntry {
	if got, ok := f.seen[dir]; ok {
		return got
	}

	entries, _ := os.ReadDir(dir)
	got := make(map[string]fs.DirEntry, len(entries))

	for _, e := range entries {
		got[e.Name()] = e
	}

	f.seen[dir] = got

	return got
}

// numbered is a task's `<n>.md` files in dir, the last one first. Most
// tasks have no such folder, which its parent's listing says for free.
func (f *Folders) numbered(dir string) []string {
	if !f.has(dir) {
		return nil
	}

	paths := slices.Clone(storage.Numbered(dir))
	slices.Reverse(paths)

	return paths
}

// has reports an entry at path.
func (f *Folders) has(path string) bool {
	_, ok := f.In(filepath.Dir(path))[filepath.Base(path)]

	return ok
}

// linked reports a link among dir and the folders over it, down from the
// kind's own folder, which a person may have put elsewhere.
func (f *Folders) linked(dir, kind string) bool {
	for top := filepath.Join(f.Path(), kind); dir != top && len(dir) > len(top); dir = filepath.Dir(dir) {
		if e, ok := f.In(filepath.Dir(dir))[filepath.Base(dir)]; ok && e.Type()&fs.ModeSymlink != 0 {
			return true
		}
	}

	return false
}
