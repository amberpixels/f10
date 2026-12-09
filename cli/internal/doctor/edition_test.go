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
