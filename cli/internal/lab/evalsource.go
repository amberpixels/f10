package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// OpenPath reads path as an eval run folder or an eval set folder. A run
// folder holds before/, after/ or a transcript. A set folder holds reports.
func OpenPath(dir string) (Source, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}

	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", dir)
	}

	if isRunFolder(dir) {
		run := folderRun(dir, filepath.Base(dir))

		// a run opened alone takes its summary from the report beside it
		if body, err := os.ReadFile(dir + ".json"); err == nil && json.Valid(body) {
			run.info.Summary = bytes.TrimSpace(body)

			// a report may carry the line the page shows beside the run
			var report struct {
				Note string `json:"note"`
			}

			if json.Unmarshal(body, &report) == nil {
				run.info.Note = report.Note
			}
		}

		return &folderSource{runs: []*evalRun{run}}, nil
	}

	entries, err := ReadSet(dir)
	if err != nil {
		return nil, err
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("%s is neither a run folder (before/, after/ or %s) nor a set folder (*.json reports)",
			dir, TranscriptFile)
	}

	src := &folderSource{runs: []*evalRun{}}

	for _, e := range entries {
		// a report from before run folders, or one naming a folder outside
		// the set, has nothing to open
		if e.RunDir == "" || e.RunDir == "." || !filepath.IsLocal(e.RunDir) || e.RunDir != filepath.Base(e.RunDir) {
			continue
		}

		// run folders stay out of git, so a fresh clone holds only the
		// reports. Listed as runs, each would look like a run that did nothing
		run := folderRun(filepath.Join(dir, e.RunDir), e.RunDir)
		if !isRunFolder(run.dir) {
			continue
		}

		run.info.Summary = e.Summary
		src.runs = append(src.runs, run)
	}

	if len(src.runs) == 0 {
		return nil, fmt.Errorf(
			"%s holds %d reports and none of their run folders: they stay out of git, so rerun the evals here",
			dir,
			len(entries),
		)
	}

	return src, nil
}

func isRunFolder(dir string) bool {
	for _, name := range []string{BeforeDir, AfterDir, TranscriptFile} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}

	return false
}

// A folderSource is the runs of one run folder or one set folder.
type folderSource struct {
	runs []*evalRun
}

func (s *folderSource) Runs(context.Context) ([]RunInfo, error) {
	infos := make([]RunInfo, len(s.runs))
	for i, r := range s.runs {
		infos[i] = r.info
	}

	return infos, nil
}

func (s *folderSource) Open(_ context.Context, id string) (Run, error) {
	for _, r := range s.runs {
		if r.info.ID == id {
			return r, nil
		}
	}

	return nil, fmt.Errorf("run %q: %w", id, fs.ErrNotExist)
}

// An evalRun is one run folder.
type evalRun struct {
	dir  string
	info RunInfo
}

func folderRun(dir, id string) *evalRun {
	return &evalRun{dir: dir, info: RunInfo{ID: id, Title: id}}
}

func (r *evalRun) Info() RunInfo { return r.info }

// treeEntry is one path of a tree: a regular file's size, or a link.
type treeEntry struct {
	size int64
	link bool
}

// Files decides each path's status once across both trees. A path on one
// side only is added or deleted. Otherwise the sizes are compared, then the
// bytes, and a link compares its target.
func (r *evalRun) Files(context.Context) ([]File, error) {
	before, err := walkTree(filepath.Join(r.dir, BeforeDir))
	if err != nil {
		return nil, err
	}

	after, err := walkTree(filepath.Join(r.dir, AfterDir))
	if err != nil {
		return nil, err
	}

	files := []File{}

	for p, b := range before {
		a, ok := after[p]
		if !ok {
			files = append(files, File{Path: p, Status: Deleted, Link: b.link})

			continue
		}

		same, err := r.same(p, b, a)
		if err != nil {
			return nil, err
		}

		f := File{Path: p, Status: Modified, Link: b.link || a.link}
		if same {
			f.Status = Unchanged
		}

		files = append(files, f)
	}

	for p, a := range after {
		if _, ok := before[p]; !ok {
			files = append(files, File{Path: p, Status: Added, Link: a.link})
		}
	}

	slices.SortFunc(files, func(x, y File) int { return strings.Compare(x.Path, y.Path) })

	return files, nil
}

func (r *evalRun) Content(_ context.Context, side Side, p string) ([]byte, error) {
	if side != Before && side != After {
		return nil, fmt.Errorf("side %q is neither %s nor %s", side, Before, After)
	}

	return r.read(side, p)
}

// walkTree is a tree's files and links by slash path. A missing tree, as
// after a setup error, is empty.
func walkTree(dir string) (map[string]treeEntry, error) {
	tree := map[string]treeEntry{}

	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return tree, nil
	}

	if err != nil {
		return nil, err
	}
	defer root.Close()

	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		switch {
		case d.Type()&fs.ModeSymlink != 0:
			tree[path.Clean(p)] = treeEntry{link: true}
		case d.Type().IsRegular():
			tree[path.Clean(p)] = treeEntry{size: info.Size()}
		}

		return nil
	})

	return tree, err
}

// Transcript keeps the lines that are JSON, each with its own time.
func (r *evalRun) Transcript(context.Context) ([]Event, error) {
	lines, err := ReadTranscript(r.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Event{}, nil
	}

	if err != nil {
		return nil, err
	}

	events := []Event{}

	for _, l := range lines {
		if json.Valid([]byte(l.Text)) {
			events = append(events, Event{AtMS: l.AtMS, Event: json.RawMessage(l.Text)})
		}
	}

	return events, nil
}

// Inputs is every file in inputs/, whatever its name, sorted.
func (r *evalRun) Inputs(context.Context) ([]Input, error) {
	root, err := os.OpenRoot(filepath.Join(r.dir, InputsDir))
	if errors.Is(err, fs.ErrNotExist) {
		return []Input{}, nil
	}

	if err != nil {
		return nil, err
	}
	defer root.Close()

	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}

	inputs := []Input{}

	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}

		body, err := root.ReadFile(e.Name())
		if err != nil {
			return nil, err
		}

		inputs = append(inputs, Input{Name: e.Name(), Text: string(body)})
	}

	return inputs, nil
}

func (r *evalRun) Diff(context.Context) ([]byte, error) {
	body, err := os.ReadFile(filepath.Join(r.dir, DiffFile)) //nolint:gosec // the folder the user opened
	if errors.Is(err, fs.ErrNotExist) {
		return []byte{}, nil
	}

	return body, err
}

func (r *evalRun) same(p string, b, a treeEntry) (bool, error) {
	if b.link != a.link || (!b.link && b.size != a.size) {
		return false, nil
	}

	bb, err := r.read(Before, p)
	if err != nil {
		return false, err
	}

	ab, err := r.read(After, p)
	if err != nil {
		return false, err
	}

	return bytes.Equal(bb, ab), nil
}

// read opens the tree as a root, so a path naming ../ or a link pointing
// out of the tree fails instead of reading past it. A link reads as its
// target.
func (r *evalRun) read(side Side, p string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Join(r.dir, string(side)))
	if err != nil {
		return nil, err
	}
	defer root.Close()

	name := filepath.FromSlash(p)

	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}

	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := root.Readlink(name)

		return []byte(target), err
	case info.IsDir():
		return nil, fmt.Errorf("%s: %w", p, fs.ErrNotExist)
	}

	return root.ReadFile(name)
}
