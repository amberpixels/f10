package edition

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// embeddedSource is the plugin source a release binary carries (embedded.go),
// nil in a binary built without the editionsource tag.
var embeddedSource fs.FS

// SourceTag is the build tag that embeds the plugin source.
const SourceTag = "editionsource"

// EmbeddedSource is the plugin source this binary carries, false for a
// binary built without SourceTag: a checkout, go run or the shim's dev build.
func EmbeddedSource() (fs.FS, bool) { return embeddedSource, embeddedSource != nil }

// MaterializeSource writes the source tree in fsys under dir. embed keeps no
// mode bits, so every file under bin/ is written executable, as each is in
// the source.
func MaterializeSource(fsys fs.FS, dir string) error {
	return fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}

		perm := fs.FileMode(0o644)
		if strings.HasPrefix(p, "bin/") {
			perm = 0o755
		}

		return writeFile(filepath.Join(dir, filepath.FromSlash(p)), data, perm)
	})
}

// CopySource copies the source dirs a build reads from src into dst, mode
// bits kept, so team steps can be added beside f10's own.
func CopySource(src, dst string) error {
	for _, d := range readTopDirs {
		root := filepath.Join(src, d)
		if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err := copyTree(os.DirFS(root), filepath.Join(dst, d)); err != nil {
			return err
		}
	}

	return nil
}

// copyTree copies fsys under dir with each file's own mode bits.
func copyTree(fsys fs.FS, dir string) error {
	return fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}

		return writeFile(filepath.Join(dir, filepath.FromSlash(path.Clean(p))), data, info.Mode().Perm())
	})
}

// SourceVersion is the version in a plugin source's plugin.json: the f10
// release that source is.
func SourceVersion(src string) (string, error) {
	data, err := os.ReadFile(filepath.Join(src, pluginFile))
	if err != nil {
		return "", err
	}

	m := versionRe.FindSubmatchIndex(data)
	if m == nil {
		return "", fmt.Errorf("%s holds no version", filepath.Join(src, pluginFile))
	}

	return string(data[m[3]:m[4]]), nil
}

// AddTeamStep writes a team's own step into the source tree at src as
// steps/<name>.md, with a ship entry that includes it. The build then carries
// it like any step a flow names. A name the source already uses fails.
func AddTeamStep(src, file string) (string, error) {
	name := StepName(file)
	step := filepath.Join(src, "steps", name+".md")
	entry := filepath.Join(src, "skills", "ship", EntriesDir, name+".md")

	for _, p := range []string{step, entry} {
		if _, err := os.Stat(p); err == nil {
			return "", fmt.Errorf("step %s: f10 already has a %s; name the file otherwise", file, name)
		}
	}

	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}

	if err := writeFile(step, data, 0o644); err != nil {
		return "", err
	}

	return name, writeFile(entry, []byte("<!-- edition: include steps/"+name+".md -->\n"), 0o644)
}
