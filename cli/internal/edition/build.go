package edition

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The plugin's parts under the source root. Skills are listed apart, because
// only the kept ones are written.
var (
	proseDirs  = []string{"steps", "conventions", "modes"}
	copiedDirs = []string{"bin"}
	hooksFile  = filepath.Join("hooks", "hooks.json")
	pluginFile = filepath.Join(".claude-plugin", "plugin.json")
	// markerFile marks a directory as a build, so a rebuild may replace it
	// whole. Any other non-empty directory is refused.
	markerFile  = ".edition"
	readTopDirs = []string{"skills", "steps", "conventions", "modes", "bin", "hooks", ".claude-plugin"}
)

// Summary is what one build wrote.
type Summary struct {
	Out      string
	Edition  Edition
	Rendered int
	Copied   int
	Cut      []string // skills the source has and the edition left out
}

// Build writes the edition's plugin into out, replacing a previous build
// there whole. A failed build leaves the previous one as it was.
func Build(src, out string, e Edition) (Summary, error) {
	src, out, err := checkOut(src, out)
	if err != nil {
		return Summary{}, err
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
		return Summary{}, err
	}

	tmp, err := os.MkdirTemp(filepath.Dir(out), "."+filepath.Base(out)+".build-")
	if err != nil {
		return Summary{}, err
	}

	defer os.RemoveAll(tmp)

	sum := Summary{Out: out, Edition: e}

	for _, s := range e.known {
		if !e.Keeps(s) {
			sum.Cut = append(sum.Cut, s)

			continue
		}

		if err := writeTree(src, tmp, filepath.Join("skills", s), e, true, &sum); err != nil {
			return Summary{}, err
		}
	}

	for _, d := range proseDirs {
		if err := writeTree(src, tmp, d, e, true, &sum); err != nil {
			return Summary{}, err
		}
	}

	for _, d := range copiedDirs {
		if err := writeTree(src, tmp, d, e, false, &sum); err != nil {
			return Summary{}, err
		}
	}

	if err := writeJSON(src, tmp, hooksFile, e, &sum, nil); err != nil {
		return Summary{}, err
	}

	if err := writeJSON(src, tmp, pluginFile, e, &sum, func(v map[string]any) error {
		if v["name"] != e.Name {
			return fmt.Errorf("%s: name renders as %v, want %q", pluginFile, v["name"], e.Name)
		}

		return nil
	}); err != nil {
		return Summary{}, err
	}

	if err := os.WriteFile(filepath.Join(tmp, markerFile), []byte(e.Name+"\n"), 0o600); err != nil {
		return Summary{}, err
	}

	if err := swap(tmp, out); err != nil {
		return Summary{}, err
	}

	return sum, nil
}

// checkOut refuses an out that would hold the source, sit inside a part the
// build reads, or replace a directory that is not a previous build. Paths are
// compared by file identity too, so a symlink or a case-insensitive
// filesystem cannot slip the source past the string checks.
func checkOut(src, out string) (string, string, error) {
	src, err := filepath.Abs(src)
	if err != nil {
		return "", "", err
	}

	out, err = filepath.Abs(out)
	if err != nil {
		return "", "", err
	}

	if within(src, out) || sameAsAncestor(out, src) {
		return "", "", fmt.Errorf("out %s holds the source %s; pick a directory outside it or under it", out, src)
	}

	for _, d := range readTopDirs {
		if dir := filepath.Join(src, d); within(out, dir) || sameAsAncestor(dir, out) {
			return "", "", fmt.Errorf("out %s is inside the source's %s/, which the build reads", out, d)
		}
	}

	entries, err := os.ReadDir(out)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}

	if len(entries) > 0 {
		if _, err := os.Stat(filepath.Join(out, markerFile)); err != nil {
			return "", "", fmt.Errorf(
				"out %s is not empty and holds no %s, so it is not a previous build; not replacing it",
				out,
				markerFile,
			)
		}
	}

	return src, out, nil
}

// within reports whether path is dir or lies under it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// sameAsAncestor reports whether target is the same directory as path or one
// of the existing directories above it.
func sameAsAncestor(target, path string) bool {
	t, err := os.Stat(target)
	if err != nil {
		return false
	}

	for p := path; ; p = filepath.Dir(p) {
		if info, err := os.Stat(p); err == nil && os.SameFile(t, info) {
			return true
		}

		if filepath.Dir(p) == p {
			return false
		}
	}
}

// writeTree writes src/dir into dst/dir, rendering markdown when render is set
// and copying every other file as it is, mode bits kept.
func writeTree(src, dst, dir string, e Edition, render bool, sum *Summary) error {
	return filepath.WalkDir(filepath.Join(src, dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		data, err := os.ReadFile(path) //nolint:gosec // the plugin source the caller named, read to be copied
		if err != nil {
			return err
		}

		if render && filepath.Ext(path) == ".md" {
			if data, err = Render(rel, data, e); err != nil {
				return err
			}

			sum.Rendered++
		} else {
			sum.Copied++
		}

		return writeFile(filepath.Join(dst, rel), data, info.Mode().Perm())
	})
}

// writeJSON renders a JSON file as text, then parses it, so a render that
// breaks it fails the build. check sees the parsed object.
func writeJSON(src, dst, rel string, e Edition, sum *Summary, check func(map[string]any) error) error {
	data, err := os.ReadFile(filepath.Join(src, rel))
	if err != nil {
		return err
	}

	if data, err = Render(rel, data, e); err != nil {
		return err
	}

	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("%s does not parse once rendered: %w", rel, err)
	}

	if check != nil {
		if err := check(v); err != nil {
			return err
		}
	}

	sum.Rendered++

	return writeFile(filepath.Join(dst, rel), data, 0o644)
}

func writeFile(path string, data []byte, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	// under the build's own temporary directory, with the source file's mode
	return os.WriteFile(path, data, perm) //nolint:gosec // see above
}

// swap moves the finished build into out, then drops the previous one.
func swap(tmp, out string) error {
	old := tmp + ".old"

	if err := os.Rename(out, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := os.Rename(tmp, out); err != nil {
		_ = os.Rename(old, out)
		return err
	}

	return os.RemoveAll(old)
}
