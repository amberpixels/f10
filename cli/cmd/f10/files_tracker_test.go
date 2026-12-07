package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A checkout with no remote and nothing declared keeps its tasks as files
// under .f10/tasks, and every task verb answers from them.
func TestTaskVerbsOnALocalOnlyCheckout(t *testing.T) {
	testkit.IsolateEnv(t)

	repo := filepath.Join(testkit.Canonical(t, t.TempDir()), "winkle")
	if err := os.MkdirAll(repo, 0o750); err != nil {
		t.Fatal(err)
	}

	testkit.Git(t, repo, "init", "-q")

	run := func(stdin string, args ...string) string {
		t.Helper()

		out, warn, err := runAppStdin(
			t,
			strings.NewReader(stdin),
			append([]string{"-C", repo, "task"}, args...)...).streams()
		if err != nil {
			t.Fatalf("task %s: %v\n%s", strings.Join(args, " "), err, warn)
		}

		return out
	}

	parent := strings.TrimSpace(run("# Ship the tracker\n", "create"))
	child := strings.TrimSpace(run("# Read files\n\nBody.\n", "create", "--parent", parent))

	if parent != "WIN-1" || child != "WIN-2" {
		t.Fatalf("created %q and %q, want WIN-1 and WIN-2", parent, child)
	}

	if _, err := os.Stat(filepath.Join(repo, ".f10", "tasks", "002-read-files.md")); err != nil {
		t.Fatal(err)
	}

	if doc := run(
		"",
		"read",
		"2",
	); !strings.HasPrefix(doc, "# WIN-2: Read files") ||
		!strings.Contains(doc, "Parent: WIN-1") {
		t.Errorf("read = %q", doc)
	}

	run("", "update", "WIN-2", "--status", "in-progress")
	run("looks right\n", "comment", "WIN-2")

	if doc := run("", "read", "002"); !strings.Contains(doc, "IN-PROGRESS") || !strings.Contains(doc, "looks right") {
		t.Errorf("read after update and comment = %q", doc)
	}

	if kids := run("", "children", "WIN-1", "--plain"); !strings.Contains(kids, "WIN-2") {
		t.Errorf("children = %q", kids)
	}

	if hits := run("", "search", "read"); !strings.Contains(hits, "WIN-2") || strings.Contains(hits, "WIN-1") {
		t.Errorf("search = %q", hits)
	}

	// retitle writes host titles. A files tracker with none declared has nothing to write.
	if _, warn, err := runApp(
		t,
		"-C",
		repo,
		"task",
		"retitle",
		"WIN-2",
	).streams(); err != nil ||
		!strings.Contains(warn, "nothing to retitle") {
		t.Errorf("retitle = %v, %q", err, warn)
	}
}
