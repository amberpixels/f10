package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
