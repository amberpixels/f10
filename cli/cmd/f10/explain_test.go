package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

const beats = "## 1\n\nRetries were off.\n\n## 2\n\nThree retries now.\n"

func savedAt(t *testing.T, out, label string) string {
	t.Helper()

	path, ok := strings.CutPrefix(strings.TrimSpace(out), label+": ")
	if !ok {
		t.Fatalf("printed %q, want a %s: line", out, label)
	}

	return path
}

// A plain explain saved from a worktree is listed in the project, and reads
// whole or a beat at a time.
func TestExplainSaveListShow(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-1/retry", "")
	tree := filepath.Join(t.TempDir(), "tree")
	testkit.Git(t, repo, "worktree", "add", "-q", "-b", "DM-2/other", tree)
	t.Chdir(tree)
	t.Setenv("F10_SESSION_ID", "sess-1")

	if err := os.WriteFile(filepath.Join(tree, "a.go"), []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out := runAppStdin(t, strings.NewReader(beats), "explain", "save", "--subject", "a.go", "--asked", "very short",
		"--task", "DM-2", "--path", "a.go", "--path", "/etc/hosts").must(t)
	path := savedAt(t, out, "record")

	root, _ := filepath.EvalSymlinks(repo)
	if dir, _ := filepath.EvalSymlinks(filepath.Dir(path)); dir != filepath.Join(root, ".f10", "explains") {
		t.Errorf("saved in %s, want the main checkout's storage", dir)
	}

	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range []string{
		"subject: a.go", "asked: very short", "task: DM-2", "path: a.go", "branch: DM-2/other",
		"uncommitted: yes", "session: sess-1", "mode: plain",
	} {
		if !strings.Contains(string(text), line+"\n") {
			t.Errorf("header lacks %q:\n%s", line, text)
		}
	}

	if strings.Contains(string(text), "hosts") {
		t.Errorf("a path outside the repository was saved:\n%s", text)
	}

	name := strings.TrimSuffix(filepath.Base(path), ".md")

	if out := runApp(t, "explain", "list", "--task", "DM-2").must(t); !strings.Contains(out, name) ||
		!strings.Contains(out, "current") {
		t.Errorf("list:\n%s", out)
	}

	if out := runApp(t, "explain", "list", "--task", "DM-1").must(t); !strings.Contains(out, "no saved explain") {
		t.Errorf("another task's list:\n%s", out)
	}

	if out := runApp(t, "explain", "show", name).must(t); !strings.Contains(out, "Three retries now.") ||
		strings.Contains(out, "## 1") {
		t.Errorf("show:\n%s", out)
	}

	paced := runAppStdin(t, strings.NewReader("\n\n"), "explain", "show", name, "--paced").must(t)
	if !strings.Contains(paced, "── 2/2 ─") {
		t.Errorf("show --paced:\n%s", paced)
	}
}

func TestExplainSaveRefusals(t *testing.T) {
	t.Chdir(testkit.TracedRepo(t, "main2", ""))

	for name, args := range map[string][]string{
		"no subject": {"explain", "save"},
		"no beats":   {"explain", "save", "--subject", "x"},
	} {
		text := beats
		if name == "no beats" {
			text = "just prose\n"
		}

		if r := runAppStdin(t, strings.NewReader(text), args...); demoExit(r.err) != ui.ExitUsage {
			t.Errorf("%s = %v, want a usage refusal", name, r.err)
		}
	}
}

// The chat route ends a paced run by saving the draft the agent kept.
func TestExplainDraftSavedFromChat(t *testing.T) {
	t.Chdir(testkit.TracedRepo(t, "DM-1/retry", ""))

	draft := savedAt(
		t,
		runAppStdin(t, strings.NewReader(beats), "explain", "draft", "--subject", "Retry").must(t),
		"draft",
	)

	if r := runApp(t, "explain", "save", "--draft", draft); demoExit(r.err) != ui.ExitUsage {
		t.Errorf("no --read = %v, want a usage refusal", r.err)
	}

	record := savedAt(t, runApp(t, "explain", "save", "--draft", draft, "--read", "1").must(t), "record")
	if record != strings.TrimSuffix(draft, ".draft.md")+".md" {
		t.Errorf("record %s for draft %s", record, draft)
	}

	if text, _ := os.ReadFile(record); !strings.Contains(string(text), "read: 1 of 2\n") ||
		!strings.Contains(string(text), "Three retries now.") {
		t.Errorf("record:\n%s", text)
	}

	if _, err := os.Stat(draft); !os.IsNotExist(err) {
		t.Error("the draft is still there")
	}
}

// A path is found from a subfolder however it is spelled, and one that names
// nothing is left out with a warning. A bare number names the task. Text that
// looks like a header stays text.
func TestExplainSaveReadsWhatWasMeant(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-1/retry", "")
	sub := filepath.Join(repo, "cli")

	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(sub, "a.go"), []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Chdir(sub)

	for spelled, want := range map[string]string{"cli/a.go": "path: cli/a.go\n", "a.go": "path: cli/a.go\n", "nope.go": ""} {
		r := runAppStdin(t, strings.NewReader("subject: this branch\n"+beats),
			"explain", "save", "--subject", "a", "--task", "7", "--path", spelled)

		saved, err := os.ReadFile(savedAt(t, r.must(t), "record"))
		if err != nil {
			t.Fatal(err)
		}

		text := string(saved)
		if want == "" && (strings.Contains(text, "path:") || !strings.Contains(r.errOut, "nope.go")) ||
			!strings.Contains(text, want) {
			t.Errorf("--path %s saved (%s):\n%s", spelled, r.errOut, text)
		}

		if !strings.Contains(text, "task: DM-7\n") || !strings.Contains(text, "\nsubject: this branch\n\n## 1\n") {
			t.Errorf("task or opening line lost:\n%s", text)
		}
	}

	if out := runApp(t, "explain", "list", "--task", "7").must(t); strings.Count(out, "DM-7.") != 3 {
		t.Errorf("list --task 7:\n%s", out)
	}
}

// In a repository f10 was never set up in, the folder a save creates stays
// out of git, so the save is not what makes the work read as uncommitted.
func TestExplainSaveStaysUntracked(t *testing.T) {
	testkit.IsolateEnv(t)

	repo := testkit.MkRepo(t)
	testkit.Git(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	t.Chdir(repo)

	path := savedAt(t, runAppStdin(t, strings.NewReader(beats), "explain", "save", "--subject", "x").must(t), "record")

	if text, err := os.ReadFile(path); err != nil || strings.Contains(string(text), "uncommitted") {
		t.Errorf("saved %q, %v", text, err)
	}

	if out, err := exec.CommandContext(t.Context(), "git", "status", "--porcelain").
		Output(); err != nil ||
		len(out) > 0 {
		t.Errorf("git status after a save = %q, %v, want a clean tree", out, err)
	}
}

// The command and f10 web start the same run. Where no daemon runs, the
// command makes it itself and waits.
func TestExplainStart(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-1/retry", "")
	t.Chdir(repo)

	reply := shell.Result{Stdout: `{"structured_output":{"title":"T","intro":"","beats":["It retries."],"paths":[]}}`}

	seam.Swap(t, &shell.LookPath, func(string) (string, error) { return "/bin/claude", nil })
	seam.Swap(t, &shell.CaptureGroup,
		func(context.Context, string, string, string, ...string) (shell.Result, error) { return reply, nil })

	if out := runApp(t, "explain", "start", "retry", "budget").must(t); !strings.Contains(out, "It retries.\n") ||
		!strings.Contains(out, "\nexplain: retry-budget.") {
		t.Errorf("printed\n%s", out)
	}

	res := runApp(t, "explain", "start", "--detach", "x")
	if demoExit(res.err) != ui.ExitUsage {
		t.Errorf("--detach with no daemon: %v", res.err)
	}

	reply = shell.Result{Stdout: `{"is_error":true,"api_error":"no_credential","result":"Not logged in"}`, Code: 1}

	if res = runApp(
		t,
		"explain",
		"start",
		"other",
	); res.err == nil ||
		!strings.Contains(res.err.Error(), "nobody is signed in") {
		t.Errorf("a signed-out run: %v", res.err)
	}
}
