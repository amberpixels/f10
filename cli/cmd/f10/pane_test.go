package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Outside an agent pane the command declines, so the caller runs it in place.
func TestPaneRunOutsideAnAgentPaneDeclines(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_PANE_ID", "")

	t.Chdir(testkit.TracedRepo(t, "PN-1/thing", ""))

	if _, err := runApp(t, "pane", "run", "--label", "tests", "--", "true").outErr(); demoExit(err) != ui.ExitDeclined {
		t.Fatalf("pane run outside Herdr = %v; want exit %d", err, ui.ExitDeclined)
	}
}

func TestPaneRunOnAHostWithoutCommandPanesDeclines(t *testing.T) {
	testkit.UseAgents(t)

	t.Chdir(testkit.TracedRepo(t, "PN-2/thing", ""))

	_, err := runApp(t, "pane", "run", "--label", "tests", "--", "true").outErr()
	if demoExit(err) != ui.ExitDeclined || !strings.Contains(err.Error(), "no command panes") {
		t.Fatalf("pane run on a host without command panes = %v; want exit %d naming it", err, ui.ExitDeclined)
	}
}

// Usage errors come before the host is looked for, so they read the same
// inside Herdr and out.
func TestPaneRunRefusesABadLabelOrNoCommand(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_PANE_ID", "")

	t.Chdir(testkit.TracedRepo(t, "PN-3/thing", ""))

	for _, args := range [][]string{
		{"pane", "run", "--label", "Bad Label", "--", "true"},
		{"pane", "run", "--label", "tests"},
		{"pane", "wait"},
	} {
		if _, err := runApp(t, args...).outErr(); demoExit(err) != ui.ExitUsage {
			t.Errorf("%v = %v; want exit %d", args, err, ui.ExitUsage)
		}
	}
}

// fakeHerdr answers the herdr CLI by the longest scripted prefix and passes
// every other command through, so the project still loads from real git.
type fakeHerdr struct {
	answers map[string]string
	calls   []string
}

func useFakeHerdr(t *testing.T, answers map[string]string) *fakeHerdr {
	t.Helper()

	f := &fakeHerdr{answers: answers}
	passThrough := shell.Capture

	seam.Swap(t, &shell.Has, func(string) bool { return true })
	seam.Swap(t, &shell.Capture, func(ctx context.Context, dir, name string, args ...string) (shell.Result, error) {
		if filepath.Base(name) != "herdr" {
			return passThrough(ctx, dir, name, args...)
		}

		key := "herdr " + strings.Join(args, " ")
		f.calls = append(f.calls, key)

		best := ""
		for p := range f.answers {
			if strings.HasPrefix(key, p) && len(p) > len(best) {
				best = p
			}
		}

		if best == "" {
			t.Fatalf("unscripted herdr call: %q", key)
		}

		// a leading ! is a refusal, its rest herdr's stderr
		if refusal, ok := strings.CutPrefix(f.answers[best], "!"); ok {
			return shell.Result{Code: 1, Stderr: refusal}, nil
		}

		return shell.Result{Stdout: f.answers[best]}, nil
	})

	return f
}

func (f *fakeHerdr) called(prefix string) bool {
	return slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

// A run splits beside the agent and types the wrapper; a second run under a
// label still running refuses until --replace closes the first pane.
func TestPaneRunThenALiveLabelNeedsReplace(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("HERDR_WORKSPACE_ID", "w1")

	t.Chdir(testkit.TracedRepo(t, "PN-4/thing", ""))

	f := useFakeHerdr(t, map[string]string{
		"herdr pane split --pane w1:p1 --direction down ": `{"result":{"pane":{"pane_id":"w1:p7","terminal_id":"term_a"}}}`,
		"herdr pane rename w1:p7 ":                        `{"result":{}}`,
		"herdr pane process-info --pane w1:p7": `{"result":{"process_info":` +
			`{"shell_pid":10,"foreground_process_group_id":10}}}`,
		"herdr pane run w1:p7 ":  "",
		"herdr pane get w1:p7":   `{"result":{"pane":{"pane_id":"w1:p7","terminal_id":"term_a"}}}`,
		"herdr pane close w1:p7": `{"result":{"type":"ok"}}`,
	})

	out, err := runApp(t, "pane", "run", "--label", "tests", "--below", "--", "make", "test").outErr()
	if err != nil || !strings.Contains(out, "tests: running in pane w1:p7") {
		t.Fatalf("pane run = %q, %v", out, err)
	}

	typed := slices.ContainsFunc(f.calls, func(c string) bool {
		return strings.HasPrefix(c, "herdr pane run w1:p7 ") && strings.Contains(c, " pane exec ")
	})
	if !typed {
		t.Errorf("no exec line typed into the pane: %q", f.calls)
	}

	if _, err := runApp(t, "pane", "run", "--label", "tests", "--", "true").outErr(); demoExit(err) != ui.ExitUsage {
		t.Fatalf("a second run under a live label = %v; want exit %d", err, ui.ExitUsage)
	}

	if _, err := runApp(t, "pane", "close", "tests").outErr(); err != nil {
		t.Fatal(err)
	}

	if !f.called("herdr pane close w1:p7") {
		t.Errorf("close left the pane: %q", f.calls)
	}

	if _, err := runApp(t, "pane", "read", "tests").outErr(); demoExit(err) != ui.ExitUsage {
		t.Errorf("read of a closed label = %v; want exit %d", err, ui.ExitUsage)
	}
}

// panes.commands: background answers every verb as a host with no panes does.
func TestPaneVerbsDeclineUnderBackground(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("HERDR_WORKSPACE_ID", "w1")

	repo := testkit.TracedRepo(t, "PN-5/thing", "")
	setPanes(t, repo, "  commands: background\n")
	t.Chdir(repo)

	f := useFakeHerdr(t, map[string]string{})

	for _, args := range [][]string{
		{"pane", "run", "--label", "tests", "--", "true"},
		{"pane", "wait", "tests"},
		{"pane", "close", "tests"},
	} {
		_, err := runApp(t, args...).outErr()
		if demoExit(err) != ui.ExitDeclined || !strings.Contains(err.Error(), "panes.commands: background") {
			t.Errorf("%v = %v; want exit %d naming the setting", args, err, ui.ExitDeclined)
		}
	}

	if len(f.calls) != 0 {
		t.Errorf("herdr called under background: %q", f.calls)
	}
}
