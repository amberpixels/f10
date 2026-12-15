package hook

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// Each edition keeps its own status-line link, named for it, so two
// editions' status lines never point at each other's renderer. Not
// parallel: it sets the process edition.
func TestStatuslineLinkIsNamedForTheEdition(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	env := &Env{Home: t.TempDir(), PluginRoot: t.TempDir()}

	renderer := filepath.Join(env.PluginRoot, "bin", "acme-state.sh")
	if err := os.MkdirAll(filepath.Dir(renderer), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(renderer, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	linkStatusline(env)

	dest, err := os.Readlink(filepath.Join(env.Home, ".claude", "acme", "statusline"))
	if err != nil || dest != renderer {
		t.Errorf("acme's link = %q, %v, want %s", dest, err, renderer)
	}

	if _, err := os.Lstat(filepath.Join(env.Home, ".claude", "f10", "statusline")); !os.IsNotExist(err) {
		t.Errorf("an acme session linked f10's status line: %v", err)
	}
}
