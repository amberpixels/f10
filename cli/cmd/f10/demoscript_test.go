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

// setPanes declares a panes block in the repo's project.md.
func setPanes(t *testing.T, repo, block string) {
	t.Helper()

	path := filepath.Join(repo, ".f10", "instructions", "project.md")

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	body := "---\npanes:\n" + block + strings.TrimPrefix(string(raw), "---\n")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// panes.demo_script: chat declines before any host is looked for.
func TestDemoScriptChatDeclines(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "")
	setPanes(t, repo, "  demo_script: chat\n")
	t.Chdir(repo)
	writeDemoScript(t, repo, "DM-7")

	_, err := runApp(t, "demo", "script", "DM-7").outErr()
	if demoExit(err) != ui.ExitDeclined || !strings.Contains(err.Error(), "panes.demo_script: chat") {
		t.Fatalf("demo script under chat = %v; want exit %d naming the setting", err, ui.ExitDeclined)
	}
}

// panes.demo_script: popup opens the plugin pane with no split flags, so the
// manifest's popup places it, and nothing is resized.
func TestDemoScriptPopupOpensOverTheChat(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("HERDR_WORKSPACE_ID", "w1")

	repo := testkit.TracedRepo(t, "DM-8/thing", "")
	setPanes(t, repo, "  demo_script: popup\n")
	t.Chdir(repo)
	writeDemoScript(t, repo, "DM-8")

	answers := map[string]string{
		"herdr plugin pane open ": `{"result":{"plugin_pane":{"pane":{"pane_id":"w1:p9"}}}}`,
		"herdr pane get w1:p9":    `{"result":{"pane":{"pane_id":"w1:p9","terminal_id":"term_a"}}}`,
	}
	f := useFakeHerdr(t, answers)

	out, err := runApp(t, "demo", "script", "DM-8").outErr()
	if err != nil || !strings.Contains(out, "over the chat: ") {
		t.Fatalf("demo script under popup = %q, %v", out, err)
	}

	open := f.calls[0]
	if !strings.HasPrefix(open, "herdr plugin pane open ") || strings.Contains(open, "--placement") ||
		strings.Contains(open, "--target-pane") || f.called("herdr pane resize") {
		t.Errorf("popup calls = %q; want an open with no split flags and no resize", f.calls)
	}

	if raw, err := os.ReadFile(filepath.Join(repo, ".f10", "demo", "DM-8", "script.pane")); err != nil ||
		!strings.Contains(string(raw), "w1:p9\tterm_a") {
		t.Errorf("kept pane = %q, %v", raw, err)
	}

	// the same pane still open is reused
	out, err = runApp(t, "demo", "script", "DM-8").outErr()
	if err != nil || !strings.Contains(out, "already open: ") {
		t.Errorf("second demo script = %q, %v; want the open popup reused", out, err)
	}

	// a closed popup whose id now holds another terminal opens again
	answers["herdr pane get w1:p9"] = `{"result":{"pane":{"pane_id":"w1:p9","terminal_id":"term_b"}}}`
	out, err = runApp(t, "demo", "script", "DM-8").outErr()
	if err != nil || !strings.Contains(out, "over the chat: ") {
		t.Errorf("demo script after a reused id = %q, %v; want a new popup", out, err)
	}
}

// A refused popup falls back to the split beside the agent.
func TestDemoScriptRefusedPopupFallsBackToTheSplit(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("HERDR_WORKSPACE_ID", "w1")

	repo := testkit.TracedRepo(t, "DM-9/thing", "")
	setPanes(t, repo, "  demo_script: popup\n")
	t.Chdir(repo)
	writeDemoScript(t, repo, "DM-9")

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	open := "herdr plugin pane open --plugin amberpixels.f10 --entrypoint demo --cwd " + cwd
	f := useFakeHerdr(t, map[string]string{
		open + " --env ":             `!{"error":{"code":"ui_busy","message":"a popup pane is already open"}}`,
		open + " --placement split ": `{"result":{"plugin_pane":{"pane":{"pane_id":"w1:p9"}}}}`,
		"herdr pane resize":          `{"result":{}}`,
		"herdr pane get w1:p9":       `{"result":{"pane":{"pane_id":"w1:p9","terminal_id":"term_a"}}}`,
	})

	out, err := runApp(t, "demo", "script", "DM-9").outErr()
	if err != nil || !strings.Contains(out, "beside the chat: ") {
		t.Fatalf("demo script after a refused popup = %q, %v (calls %q)", out, err, f.calls)
	}

	if !f.called(open + " --placement split --target-pane w1:p1 ") {
		t.Errorf("no split after the refused popup: %q", f.calls)
	}
}
