package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
