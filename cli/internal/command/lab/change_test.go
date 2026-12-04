package lab

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/lab"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

func openTask(t *testing.T, dir, token, configDir string) (lab.RunInfo, map[string]lab.Status, lab.Run) {
	t.Helper()

	tg, err := target.At(t.Context(), dir, false, "lab")
	if err != nil {
		t.Fatal(err)
	}

	src, err := changeSource(t.Context(), tg, token, configDir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	runs, err := src.Runs(t.Context())
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %v, %v", runs, err)
	}

	run, err := src.Open(t.Context(), runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}

	files, err := run.Files(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	changed := map[string]lab.Status{}

	for _, f := range files {
		if f.Status != lab.Unchanged {
			changed[f.Path] = f.Status
		}
	}

	return runs[0], changed, run
}

// A task checked out in a worktree shows its uncommitted work, and the
// transcript comes from the session logs of that worktree.
func TestTaskInWorktree(t *testing.T) {
	dir := testkit.PrRepo(t)
	wt := worktree.SiblingPath(dir, "REPO-8")
	testkit.Git(t, dir, "worktree", "add", "-q", "-b", "REPO-8", wt)
	testkit.CommitFile(t, wt, "eight.txt")

	if err := os.WriteFile(filepath.Join(wt, "main.txt"), []byte("edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Claude Code names the folder by its working directory, which getcwd
	// gives resolved, as git lists the worktree
	cwd, err := filepath.EvalSymlinks(wt)
	if err != nil {
		t.Fatal(err)
	}

	config := t.TempDir()
	sessions := lab.SessionDir(config, cwd)

	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}

	line := `{"type":"user","timestamp":"2026-12-01T10:00:00Z","message":{"role":"user","content":"go"}}` + "\n"
	if err := os.WriteFile(filepath.Join(sessions, "s.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	info, changed, run := openTask(t, dir, "REPO-8", config)

	if info.ID != "REPO-8" || info.Note != "" {
		t.Errorf("info = %+v, want REPO-8 with no note", info)
	}

	if len(changed) != 2 || changed["eight.txt"] != lab.Added || changed["main.txt"] != lab.Modified {
		t.Errorf("changed = %v, want eight.txt added and the uncommitted main.txt modified", changed)
	}

	events, err := run.Transcript(t.Context())
	if err != nil || len(events) != 1 {
		t.Errorf("transcript = %v, %v; want the one session entry", events, err)
	}
}

// A branch with no worktree is read at its commit, and its run says why
// the transcript is empty.
func TestTaskWithoutWorktree(t *testing.T) {
	dir := testkit.PrRepo(t)
	testkit.Git(t, dir, "switch", "-q", "-c", "REPO-7")
	testkit.CommitFile(t, dir, "seven.txt")
	testkit.Git(t, dir, "switch", "-q", "main")

	info, changed, _ := openTask(t, dir, "REPO-7", t.TempDir())

	if len(changed) != 1 || changed["seven.txt"] != lab.Added {
		t.Errorf("changed = %v, want seven.txt added", changed)
	}

	if !strings.Contains(info.Note, "no Claude Code session") {
		t.Errorf("note = %q, want why the transcript is empty", info.Note)
	}
}

// A head ref that is gone, as a finished task's pruned branch, is read at
// the request's head; one git lacks is refused with the fetch to run.
func TestHeadCommit(t *testing.T) {
	dir := testkit.PrRepo(t)
	sha := strings.TrimSpace(testkit.Git(t, dir, "rev-parse", "HEAD"))
	ctx := context.Background()

	if got, err := headCommit(ctx, dir, "refs/remotes/origin/gone", sha, 12); err != nil || got != sha {
		t.Errorf("gone ref = %q, %v; want the request's head %s", got, err, sha)
	}

	_, err := headCommit(ctx, dir, "refs/remotes/origin/gone", strings.Repeat("a", 40), 12)
	if err == nil || !strings.Contains(err.Error(), "git fetch origin pull/12/head") {
		t.Errorf("missing head = %v, want the fetch hint", err)
	}
}
