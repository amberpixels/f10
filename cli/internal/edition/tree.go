package edition

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Stale refuses a built tree got that differs from want, a fresh build of
// the same source, naming the first file that differs.
func Stale(got, want string) error {
	diff, err := TreeDiff(got, want)
	if err != nil {
		return err
	}

	if diff != "" {
		return fmt.Errorf("%s is stale against the source (%s)", got, diff)
	}

	return nil
}

// TreeDiff names the first file that differs between the trees got and
// want, "" when they hold the same files with the same bytes.
func TreeDiff(got, want string) (string, error) {
	if _, err := os.Stat(got); errors.Is(err, fs.ErrNotExist) {
		return "no build", nil
	}

	g, err := readTree(got)
	if err != nil {
		return "", err
	}

	w, err := readTree(want)
	if err != nil {
		return "", err
	}

	for _, rel := range slices.Sorted(maps.Keys(w)) {
		have, ok := g[rel]
		switch {
		case !ok:
			return rel + " missing", nil
		case !bytes.Equal(have, w[rel]):
			return rel + " differs", nil
		}
	}

	for _, rel := range slices.Sorted(maps.Keys(g)) {
		if _, ok := w[rel]; !ok {
			return rel + " not in a fresh build", nil
		}
	}

	return "", nil
}

func readTree(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		body, err := os.ReadFile(path) //nolint:gosec // a file under the tree being compared
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(dir, path)
		files[filepath.ToSlash(rel)] = body

		return nil
	})

	return files, err
}
