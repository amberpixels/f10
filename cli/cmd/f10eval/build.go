package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
)

// distDir is the built default edition a run loads, relative to the
// checkout: the plugin the marketplace installs, not the source, whose skills
// carry include fences instead of their steps.
const distDir = "dist/f10"

// buildEdition renders the plugin source at src into out with bin, the
// stamped f10 the shim built, so the command reference matches the release.
func buildEdition(ctx context.Context, bin, src, out string) error {
	cmd := exec.CommandContext(ctx, bin, "edition", "build", "--source", src, "--out", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("building the plugin from %s: %w: %s", src, err, lastLine(string(b)))
	}

	return nil
}

// checkDist refuses a dist/f10 that differs from a fresh build of the
// source, before any spend, because a run on it would measure stale prose.
func checkDist(ctx context.Context, root, bin string) error {
	tmp, err := os.MkdirTemp("", "f10eval-dist-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(tmp)

	fresh := filepath.Join(tmp, "f10")
	if err := buildEdition(ctx, bin, root, fresh); err != nil {
		return err
	}

	diff, err := treeDiff(filepath.Join(root, filepath.FromSlash(distDir)), fresh)
	if err != nil {
		return err
	}

	if diff != "" {
		return fmt.Errorf("%s is stale against the source (%s); run `just build`", distDir, diff)
	}

	return nil
}

// treeDiff names the first file that differs between the trees got and
// want, "" when they hold the same files with the same bytes.
func treeDiff(got, want string) (string, error) {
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
