package edition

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
			p := filepath.Join(dir, filepath.FromSlash(f))
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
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
		got, err := TreeDiff(c.got, fresh)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", c.name, got, err, c.want)
		}

		if err := Stale(c.got, fresh); (err == nil) != (c.want == "") ||
			err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Stale = %v, want one naming %q", c.name, err, c.want)
		}
	}
}
