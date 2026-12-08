package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

func demoExit(err error) int {
	if code, ok := errors.AsType[cli.ExitCoder](err); ok {
		return code.ExitCode()
	}

	return -1
}

func writeDemoScript(t *testing.T, repo, id string) {
	t.Helper()

	dir := filepath.Join(repo, ".f10", "demo", id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "script.md"), []byte("1. Open the page\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// With no script written, the command names the file it looked for.
func TestDemoScriptNamesAMissingScript(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-4/thing", "")
	t.Chdir(repo)

	_, err := runApp(t, "demo", "script", "DM-4").outErr()
	if demoExit(err) != ui.ExitUsage || !strings.Contains(err.Error(), filepath.Join("DM-4", "script.md")) {
		t.Fatalf("demo script with no file = %v; want a usage error naming script.md", err)
	}
}

// Outside an agent pane there is nothing to open beside, so the step keeps
// the script in chat. No popup opens over it.
func TestDemoScriptOutsideAnAgentPaneDeclines(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_PANE_ID", "")

	repo := testkit.TracedRepo(t, "DM-5/thing", "")
	t.Chdir(repo)
	writeDemoScript(t, repo, "DM-5")

	if _, err := runApp(t, "demo", "script", "DM-5").outErr(); demoExit(err) != ui.ExitDeclined {
		t.Fatalf("demo script outside Herdr = %v; want exit %d", err, ui.ExitDeclined)
	}
}

func TestDemoScriptOnAHostWithoutSidePanesDeclines(t *testing.T) {
	testkit.UseAgents(t)

	repo := testkit.TracedRepo(t, "DM-6/thing", "")
	t.Chdir(repo)
	writeDemoScript(t, repo, "DM-6")

	_, err := runApp(t, "demo", "script", "DM-6").outErr()
	if demoExit(err) != ui.ExitDeclined || !strings.Contains(err.Error(), "no side panes") {
		t.Fatalf("demo script on a host without side panes = %v; want exit %d naming it", err, ui.ExitDeclined)
	}
}
