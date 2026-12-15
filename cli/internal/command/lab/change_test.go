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
	// the machine's own plugin-root record must not reach the facts read
	testkit.IsolateEnv(t)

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
	testkit.IsolateEnv(t)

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
// the request's head. A head git lacks is refused with the fetch to run.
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

// A PR named by number is read at its own head, never at a local branch of
// the same name. Its worktree counts only when it holds that head.
func TestChangeHeadOfAPR(t *testing.T) {
	dir := testkit.PrRepo(t)
	ctx := context.Background()
	wt := worktree.SiblingPath(dir, "feat")
	testkit.Git(t, dir, "worktree", "add", "-q", "-b", "feat", wt)
	testkit.CommitFile(t, wt, "local.txt")
	local := strings.TrimSpace(testkit.Git(t, wt, "rev-parse", "HEAD"))

	// the PR's head: another commit, as a fork's branch named feat would be
	testkit.Git(t, dir, "switch", "-q", "-c", "other")
	testkit.CommitFile(t, dir, "pr.txt")
	pr := strings.TrimSpace(testkit.Git(t, dir, "rev-parse", "HEAD"))

	head, after, err := changeHead(ctx, dir, wt, "refs/heads/feat", pr, 7, true)
	if err != nil || head != pr || after != (lab.Tree{Commit: pr}) {
		t.Errorf("another head = %q %+v %v; want the PR's commit, not the worktree", head, after, err)
	}

	head, after, err = changeHead(ctx, dir, wt, "refs/heads/feat", local, 7, true)
	if err != nil || head != local || after != (lab.Tree{Dir: wt}) {
		t.Errorf("checked-out head = %q %+v %v; want the worktree", head, after, err)
	}

	_, _, err = changeHead(ctx, dir, wt, "refs/heads/feat", strings.Repeat("b", 40), 7, true)
	if err == nil || !strings.Contains(err.Error(), "git fetch origin pull/7/head") {
		t.Errorf("missing head = %v, want the fetch hint", err)
	}
}

// A head main took in with a merge commit forks where that merge's first
// parent left it, so its change is not empty.
func TestLandedForkPoint(t *testing.T) {
	dir := testkit.PrRepo(t)
	fork := strings.TrimSpace(testkit.Git(t, dir, "rev-parse", "HEAD"))
	testkit.Git(t, dir, "switch", "-q", "-c", "feat")
	testkit.CommitFile(t, dir, "feat.txt")
	head := strings.TrimSpace(testkit.Git(t, dir, "rev-parse", "HEAD"))
	testkit.Git(t, dir, "switch", "-q", "main")
	testkit.CommitFile(t, dir, "moved.txt")
	testkit.Git(t, dir, "merge", "-q", "--no-ff", "--no-edit", "feat")
	testkit.Git(t, dir, "push", "-q", "origin", "main")

	if got := landedForkPoint(context.Background(), dir, head, "main"); got != fork {
		t.Errorf("fork point = %s, want %s where feat left main", got, fork)
	}
}
