package edition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifest(t *testing.T, body string, files ...string) string {
	t.Helper()

	dir := t.TempDir()
	for _, f := range files {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte("# a step\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	path := filepath.Join(dir, "edition.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestReadManifest(t *testing.T) {
	t.Parallel()

	path := writeManifest(t, `name: acme
f10: 0.100.0
version: 1.2.0
skills: [plan, ship]
steps: [prose/e2e.md]
overlays: {plan: prose/plan.md}
facts: {visibility: public}
out: build/acme
`, "prose/e2e.md", "prose/plan.md")

	m, err := ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Dir(path)
	if m.Name != "acme" || m.F10 != "0.100.0" || m.Version != "1.2.0" {
		t.Errorf("got %+v", m)
	}

	// paths resolve against the manifest's directory, wherever the build runs
	if m.Steps[0] != filepath.Join(dir, "prose", "e2e.md") || m.Out != filepath.Join(dir, "build", "acme") ||
		m.Overlays["plan"] != filepath.Join(dir, "prose", "plan.md") {
		t.Errorf("paths not resolved against %s: %+v", dir, m)
	}

	if !m.HasFacts() {
		t.Error("facts read as empty")
	}

	if got := len(m.Files()); got != 3 {
		t.Errorf("Files() = %d files, want the manifest, the step and the overlay", got)
	}
}

func TestReadManifestRefuses(t *testing.T) {
	t.Parallel()

	cases := []struct{ name, body, want string }{
		{"unknown key", "name: acme\nf10: 0.1.0\nskils: [plan]\n", "skils"},
		{"no name", "f10: 0.1.0\n", "name: missing"},
		{"bad name", "name: Acme\nf10: 0.1.0\n", `name: "Acme"`},
		{"no pin", "name: acme\n", "pin a release"},
		{"bad pin", "name: acme\nf10: latest\n", "pin a release"},
		{"bad version", "name: acme\nf10: 0.1.0\nversion: v1\n", "version:"},
		{"missing step", "name: acme\nf10: 0.1.0\nsteps: [gone.md]\n", "gone.md: no such file"},
		{"not a step name", "name: acme\nf10: 0.1.0\nsteps: [E2E.md]\n", "is not a step name"},
		{"not markdown", "name: acme\nf10: 0.1.0\nsteps: [e2e.txt]\n", "a step is a .md file"},
		{"missing overlay", "name: acme\nf10: 0.1.0\noverlays: {plan: gone.md}\n", "overlays.plan"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			path := writeManifest(t, c.body, "E2E.md", "e2e.txt")
			if _, err := ReadManifest(path); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("ReadManifest = %v, want %q", err, c.want)
			}
		})
	}
}
