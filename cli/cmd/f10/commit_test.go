package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func writeStaged(t *testing.T, repo, name, text string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	testkit.Git(t, repo, "add", name)
}

func lastMessage(t *testing.T, repo string) string {
	t.Helper()

	return strings.TrimSpace(testkit.Git(t, repo, "log", "-1", "--format=%B"))
}

func TestCommitAddsTrailers(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")
	writeStaged(t, repo, "a.txt", "a\n")

	out, _, err := runApp(
		t,
		"-C",
		repo,
		"commit",
		"--step",
		"implement",
		"-m",
		"Add a, with commas",
		"-m",
		"Why it is here.",
	).
		streams()
	if err != nil {
		t.Fatal(err)
	}

	// git's own line passes through, so the hook still sees the commit
	if !strings.Contains(out, "Add a, with commas") {
		t.Errorf("git's output did not pass through: %q", out)
	}

	want := "Add a, with commas\n\nWhy it is here.\n\nTask: DM-7\nStep: implement"
	if got := lastMessage(t, repo); got != want {
		t.Errorf("message %q, want %q", got, want)
	}
}

func TestCommitTracesOff(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "off")
	writeStaged(t, repo, "a.txt", "a\n")

	if _, _, err := runApp(t, "-C", repo, "commit", "--step", "implement", "-m", "Add a").streams(); err != nil {
		t.Fatal(err)
	}

	if got := lastMessage(t, repo); got != "Add a" {
		t.Errorf("message %q, want the subject alone", got)
	}
}

func TestCommitResolveCounts(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")
	writeStaged(t, repo, "a.txt", "a\n")

	_, _, err := runApp(t, "-C", repo, "commit", "--step", "resolve", "--round", "1", "--fixed", "2", "--skipped", "0",
		"-m", "Fix the findings").streams()
	if err != nil {
		t.Fatal(err)
	}

	if got := lastMessage(t, repo); !strings.HasSuffix(got, "Step: resolve\nReview: round=1 fixed=2 skipped=0") {
		t.Errorf("message %q lacks the review trailer", got)
	}
}

func TestCommitNothingStagedFailsAsGit(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")
	before := testkit.Git(t, repo, "rev-parse", "HEAD")

	if _, _, err := runApp(t, "-C", repo, "commit", "--step", "implement", "-m", "Nothing").streams(); err == nil {
		t.Fatal("an empty commit succeeded")
	}

	if after := testkit.Git(t, repo, "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved: %s -> %s", before, after)
	}
}

func TestCommitBadTrailersCommitsNothing(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")
	writeStaged(t, repo, "a.txt", "a\n")
	before := testkit.Git(t, repo, "rev-parse", "HEAD")

	// a negative count is refused before git runs
	if _, _, err := runApp(
		t,
		"-C",
		repo,
		"commit",
		"--step",
		"resolve",
		"--round",
		"-1",
		"-m",
		"Fix",
	).streams(); err == nil {
		t.Fatal("a bad review count committed")
	}

	if after := testkit.Git(t, repo, "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved: %s -> %s", before, after)
	}
}

func TestCommitMerge(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")
	writeStaged(t, repo, "branch.txt", "b\n")
	testkit.Git(t, repo, "commit", "-q", "-m", "branch work")

	testkit.Git(t, repo, "checkout", "-q", "-b", "base", "HEAD~1")
	writeStaged(t, repo, "base.txt", "base\n")
	testkit.Git(t, repo, "commit", "-q", "-m", "base work")
	testkit.Git(t, repo, "checkout", "-q", "DM-7/thing")

	if _, _, err := runApp(
		t,
		"-C",
		repo,
		"commit",
		"--step",
		"catchup",
		"--merge",
		"base",
		"-m",
		"Merge base",
	).streams(); err != nil {
		t.Fatal(err)
	}

	if got := lastMessage(t, repo); got != "Merge base\n\nTask: DM-7\nStep: catchup" {
		t.Errorf("merge message %q", got)
	}

	if parents := strings.Fields(testkit.Git(t, repo, "log", "-1", "--format=%P")); len(parents) != 2 {
		t.Errorf("not a merge commit: %v", parents)
	}
}

func TestCommitMergeConflictThenConclude(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")
	writeStaged(t, repo, "f.txt", "branch\n")
	testkit.Git(t, repo, "commit", "-q", "-m", "branch side")

	testkit.Git(t, repo, "checkout", "-q", "-b", "base", "HEAD~1")
	writeStaged(t, repo, "f.txt", "base\n")
	testkit.Git(t, repo, "commit", "-q", "-m", "base side")
	testkit.Git(t, repo, "checkout", "-q", "DM-7/thing")

	if _, _, err := runApp(
		t,
		"-C",
		repo,
		"commit",
		"--step",
		"catchup",
		"--merge",
		"base",
		"-m",
		"Merge base",
	).streams(); err == nil {
		t.Fatal("a conflicting merge reported success")
	}

	gitDir := strings.TrimSpace(testkit.Git(t, repo, "rev-parse", "--absolute-git-dir"))
	if _, err := os.Stat(filepath.Join(gitDir, "MERGE_HEAD")); err != nil {
		t.Fatalf("the merge is not left in progress: %v", err)
	}

	writeStaged(t, repo, "f.txt", "both\n")

	if _, _, err := runApp(t, "-C", repo, "commit", "--step", "catchup", "-m", "Merge base").streams(); err != nil {
		t.Fatal(err)
	}

	if parents := strings.Fields(testkit.Git(t, repo, "log", "-1", "--format=%P")); len(parents) != 2 {
		t.Errorf("the conclusion is not a merge commit: %v", parents)
	}

	if got := lastMessage(t, repo); !strings.HasSuffix(got, "Step: catchup") {
		t.Errorf("message %q lacks the trailers", got)
	}
}

func committedRows(t *testing.T, db string) []ledger.Event {
	t.Helper()

	ctx := context.Background()
	if err := ledger.SyncAt(ctx, db); err != nil {
		t.Fatal(err)
	}

	l, err := ledger.OpenRead(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	rows, err := l.List(ctx, ledger.Filter{Kind: ledger.Committed})
	if err != nil {
		t.Fatal(err)
	}

	return rows
}

// The commit records itself, however its output was cut, and only inside an
// f10 run, as the hook's commits do: a terminal with no session records none.
func TestCommitRecordsItselfInsideARun(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-7/thing", "on")
	db := filepath.Join(t.TempDir(), "f10.db")
	t.Setenv(ledger.PathEnv, db)

	writeStaged(t, repo, "a.txt", "a\n")

	if _, _, err := runApp(
		t,
		"-C",
		repo,
		"commit",
		"--step",
		"implement",
		"-m",
		"From a terminal",
	).streams(); err != nil {
		t.Fatal(err)
	}

	t.Setenv("F10_SESSION_ID", "s1")

	start, err := ledger.NewEvent(ledger.RunStarted, &ledger.RunStartedPayload{Skill: "ship"})
	if err != nil {
		t.Fatal(err)
	}

	start.Session = "s1"
	ledger.Record(context.Background(), start)

	writeStaged(t, repo, "b.txt", "b\n")

	if _, _, err := runApp(t, "-C", repo, "commit", "--step", "implement", "-m", "Add b").streams(); err != nil {
		t.Fatal(err)
	}

	rows := committedRows(t, db)
	if len(rows) != 1 {
		t.Fatalf("committed rows: %d, want 1", len(rows))
	}

	p, _ := ledger.Decode[*ledger.CommittedPayload](rows[0])
	if head := testkit.Git(t, repo, "rev-parse", "HEAD"); p.GetSha() == "" || !strings.HasPrefix(head, p.GetSha()) ||
		p.GetSubject() != "Add b" || p.GetBranch() != "DM-7/thing" || rows[0].Session != "s1" {
		t.Errorf("committed %+v in session %q, want Add b at %s on DM-7/thing in s1", p, rows[0].Session, head)
	}
}
