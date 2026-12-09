package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A build matches only with the same files and bytes; the diff names the
// first file that does not.
func TestTreeDiff(t *testing.T) {
	t.Parallel()

	tree := func(files map[string]string) string {
		dir := t.TempDir()
		for f, body := range files {
			writeFile(t, filepath.Join(dir, f), body)
		}

		return dir
	}

	fresh := tree(map[string]string{"skills/plan/SKILL.md": "plan", "bin/f10": "shim"})

	for _, c := range []struct {
		name string
		got  string
		want string
	}{
		{"same", tree(map[string]string{"skills/plan/SKILL.md": "plan", "bin/f10": "shim"}), ""},
		{"changed", tree(map[string]string{"skills/plan/SKILL.md": "old", "bin/f10": "shim"}), "skills/plan/SKILL.md differs"},
		{"missing", tree(map[string]string{"bin/f10": "shim"}), "skills/plan/SKILL.md missing"},
		{"extra", tree(map[string]string{"skills/plan/SKILL.md": "plan", "bin/f10": "shim", "skills/cut/SKILL.md": "x"}), "skills/cut/SKILL.md not in a fresh build"},
		{"no build", filepath.Join(t.TempDir(), "absent"), "no build"},
	} {
		got, err := treeDiff(c.got, fresh)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}

// checkDist builds the source with the binary it is given and refuses a
// dist/f10 that differs, naming the fix.
func TestCheckDist(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "skills", "plan", "SKILL.md"), "plan")
	writeFile(t, filepath.Join(root, "dist", "f10", "skills", "plan", "SKILL.md"), "plan")

	bin := filepath.Join(t.TempDir(), "f10")
	script := `#!/bin/sh
mkdir -p "$6" && cp -R "$4/skills" "$6/"
`

	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := checkDist(t.Context(), root, bin); err != nil {
		t.Errorf("a fresh dist/f10: %v", err)
	}

	writeFile(t, filepath.Join(root, "skills", "plan", "SKILL.md"), "edited")

	err := checkDist(t.Context(), root, bin)
	if err == nil || !strings.Contains(err.Error(), "dist/f10 is stale") ||
		!strings.Contains(err.Error(), "just build") {
		t.Errorf("a stale dist/f10: %v", err)
	}
}
