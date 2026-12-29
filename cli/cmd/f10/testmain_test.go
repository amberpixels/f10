package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testenv"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// Under the detach marker this binary is Detach's middle process. It goes
// through the real main, ahead of testkit.Main's own hook, so the test of
// main's wiring tests main.
func TestMain(m *testing.M) {
	if os.Getenv(shell.DetachEnv) != "" {
		main()
	}

	// a service's wrapper is this binary's `service exec`, and the server a
	// test's service runs is this binary too
	if len(os.Args) > 2 && os.Args[1] == "service" && os.Args[2] == "exec" {
		main()
		os.Exit(0)
	}

	if len(os.Args) > 1 && os.Args[1] == testServer {
		serveForTest()
	}

	testkit.Main(m)
}

// A new default path that escapes the temp root fails here, not by writing
// to the developer's ~/.claude/f10 or ~/.f10. testenv names these dirs by
// their env vars alone, so this is where a renamed variable shows.
func TestUserDirsStayInTheTestRoot(t *testing.T) {
	userDir, err := storage.UserFilesDir()
	if err != nil {
		t.Fatal(err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	for name, path := range map[string]string{
		"home":            home,
		"state dir":       state.Dir(t.Context()),
		"asks dir":        asks.Dir(t.Context()),
		"ledger":          ledger.Path(t.Context()),
		"user f10 dir":    userDir,
		"claude settings": runplan.ClaudeSettingsPath(),
	} {
		if !strings.HasPrefix(path, testenv.Root+string(filepath.Separator)) {
			t.Errorf("%s = %q, outside the test root %q", name, path, testenv.Root)
		}
	}

	if dir := storage.UserDir(home); dir != testenv.UserDir() {
		t.Errorf("user dir = %q, want testenv's %q, where it turns notifications off", dir, testenv.UserDir())
	}

	if dir := daemon.RunDir(); !strings.HasPrefix(dir, "/tmp/f10r") {
		t.Errorf("daemon run dir = %q, want the short dir testenv made", dir)
	}

	for _, name := range []string{storage.UserDirEnv, daemon.NumberFileEnv, daemon.ReportFileEnv} {
		if !slices.Contains(testenv.Cleared, name) {
			t.Errorf("testenv.Cleared lacks %s", name)
		}
	}

	// Setup pins these outside the root, or a go build under a moved HOME
	// writes a read-only module cache t.TempDir cannot remove
	for _, name := range []string{"GOMODCACHE", "GOCACHE"} {
		if got := os.Getenv(name); got == "" || strings.HasPrefix(got, testenv.Root+string(filepath.Separator)) {
			t.Errorf("%s = %q, want the runner's own, pinned outside the test root", name, got)
		}
	}

	if got := os.Getenv(ledger.PathEnv); got != filepath.Join(testenv.Root, "f10.db") {
		t.Errorf("%s = %q, want the ledger testenv set", ledger.PathEnv, got)
	}
}
