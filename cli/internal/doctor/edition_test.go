package doctor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// An acme install wired to its own ~/.claude/acme/statusline is fine, and
// f10's link does not stand in for it. Not parallel: it sets the process
// edition.
func TestStatuslineCheckUsesTheEditionsLink(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	f := newFixture(t)
	f.settings["statusLine"] = map[string]any{"command": `acme=$("$HOME/.claude/acme/statusline")`}

	if r := f.run(CheckStatusline); r.Status != StatusProblem {
		t.Errorf("with only f10's link, status %q, want a problem", r.Status)
	}

	link := filepath.Join(f.home, ".claude", "acme", "statusline")
	must(t, os.MkdirAll(filepath.Dir(link), 0o755))
	must(t, os.Symlink(filepath.Join(f.root, "bin", "f10-state.sh"), link))

	if r := f.run(CheckStatusline); r.Status != StatusOK {
		t.Errorf("acme's own link: status %q (%s), want ok", r.Status, r.Detail)
	}
}

// An edition versions its plugin apart from the f10 it runs on, so the
// version check reads the build marker's runtime, as the shim does.
func TestVersionCheckReadsTheMarkersRuntime(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.write(filepath.Join(f.root, ".claude-plugin", "plugin.json"), `{"name":"f10","version":"1.2.0"}`)
	f.write(filepath.Join(f.root, ".edition"), "name: f10\nruntime: 0.34.0\n")

	if r := f.run(CheckVersion); r.Status != StatusOK {
		t.Errorf("status %q (%s), want ok: the binary is the marker's runtime", r.Status, r.Detail)
	}

	f.write(filepath.Join(f.root, ".edition"), "name: f10\n")

	if r := f.run(CheckVersion); r.Status != StatusProblem {
		t.Errorf(
			"with no runtime in the marker, status %q (%s), want plugin.json's 1.2.0 against 0.34.0",
			r.Status,
			r.Detail,
		)
	}
}
