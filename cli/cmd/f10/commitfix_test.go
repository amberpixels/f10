package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// fixRepo is a branch with a.txt and b.txt committed, and a round one that
// found something in each and skipped a third.
type fixRepo struct {
	t    *testing.T
	dir  string
	path string
	base string
}

func newFixRepo(t *testing.T, mark string) fixRepo {
	t.Helper()

	dir := testkit.TracedRepo(t, "DM-7/thing", "on")
	writeStaged(t, dir, "a.txt", "a\n")
	writeStaged(t, dir, "b.txt", "b\n")
	testkit.Git(t, dir, "commit", "-q", "-m", "work\n\nTask: DM-7\nStep: implement")

	r := fixRepo{t: t, dir: dir, base: strings.TrimSpace(testkit.Git(t, dir, "rev-parse", "HEAD"))}
	r.path = filepath.Join(dir, ".f10", "reviews", "DM-7", "1.md")

	r.round(r.path, mark)

	return r
}

func (r fixRepo) round(path, mark string) {
	r.t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		r.t.Fatal(err)
	}

	body := fmt.Sprintf(`task: DM-7
round: %s
reviewed: %s%s
reviewer: local
verdict: findings

## Findings

### 1.1 In a
where: a.txt:1
category: tests and docs
verdict: fix

### 1.2 In b
where: b.txt:1
category: tests and docs
verdict: fix

### 1.3 Skipped
where: a.txt:1
category: tests and docs
verdict: skip
reason: no

### 1.4 Asks
where: a.txt:1
category: tests and docs
verdict: ask
question: which?
`, strings.TrimSuffix(filepath.Base(path), ".md"), r.base, mark)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		r.t.Fatal(err)
	}

	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		r.t.Fatal(err)
	}
}

func (r fixRepo) edit(name, text string) {
	r.t.Helper()

	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// commit commits name through the command and returns the sha and stderr.
func (r fixRepo) commit(step, name string) (string, string) {
	r.t.Helper()

	testkit.Git(r.t, r.dir, "add", name)

	args := []string{"-C", r.dir, "commit", "--step", step, "-m", "Change " + name}
	if step == "resolve" {
		round := strings.TrimSuffix(filepath.Base(r.path), ".md")
		args = append(args, "--round", round, "--fixed", "1", "--skipped", "0")
	}

	_, errs, err := runApp(r.t, args...).streams()
	if err != nil {
		r.t.Fatal(err)
	}

	return strings.TrimSpace(testkit.Git(r.t, r.dir, "rev-parse", "HEAD")), errs
}

// want checks each finding's commit, in order.
func (r fixRepo) want(commits ...string) {
	r.t.Helper()

	raw, err := os.ReadFile(r.path)
	if err != nil {
		r.t.Fatal(err)
	}

	f, err := findings.Parse(string(raw))
	if err != nil {
		r.t.Fatal(err)
	}

	for i, want := range commits {
		if got := f.Findings[i].Commit; got != want {
			r.t.Errorf("%s names %q, want %q", f.Findings[i].ID, got, want)
		}
	}
}

func TestCommitNamesItselfUnderTheFixes(t *testing.T) {
	r := newFixRepo(t, "")
	before, _ := os.Stat(r.path)

	r.edit("a.txt", "fixed\n")

	sha, _ := r.commit("resolve", "a.txt")
	r.want(sha, sha, "", "")

	if after, _ := os.Stat(r.path); !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the file's time moved from %s to %s", before.ModTime(), after.ModTime())
	}

	kept := testkit.Git(t, r.dir, "for-each-ref", "--format=%(refname)", "refs/reviewed")
	if !strings.Contains(kept, sha) {
		t.Errorf("the commit is not pinned: %q", kept)
	}
}

func TestCommitSplitFixesNameTheirOwnCommit(t *testing.T) {
	r := newFixRepo(t, "")
	r.edit("a.txt", "fixed\n")
	r.edit("b.txt", "fixed\n")

	one, _ := r.commit("resolve", "a.txt")
	r.want(one, "", "", "")

	two, _ := r.commit("resolve", "b.txt")
	r.want(one, two, "", "")
}

// Fixes a review of uncommitted work left in the tree are in the commits a
// later step makes.
func TestCommitOfALaterStepNamesTheFixesThatWaited(t *testing.T) {
	r := newFixRepo(t, " dirty")
	r.edit("a.txt", "fixed\n")
	r.edit("b.txt", "fixed\n")
	r.edit("c.txt", "more\n")

	r.commit("implement", "c.txt")
	r.want("", "", "", "")

	one, _ := r.commit("implement", "b.txt")
	r.want("", one, "", "")

	two, _ := r.commit("implement", "a.txt")
	r.want(two, one, "", "")
}

func TestCommitNeverClaimsAFixMadeByHand(t *testing.T) {
	r := newFixRepo(t, " dirty")
	r.edit("a.txt", "fixed\n")
	testkit.Git(t, r.dir, "commit", "-qam", "Fix by hand")

	r.edit("a.txt", "judged\n")
	r.commit("judge", "a.txt")
	r.want("", "", "", "")
}

// A fix that changed no code leaves nothing for a later step's commit.
func TestCommitOfALaterStepLeavesACleanRoundsRest(t *testing.T) {
	r := newFixRepo(t, "")
	r.edit("c.txt", "judged\n")
	r.commit("judge", "c.txt")
	r.want("", "", "", "")
}

// A series resolved before commits were recorded holds fixes an earlier
// resolve commit made.
func TestCommitLeavesAnOlderSeriesAlone(t *testing.T) {
	r := newFixRepo(t, " dirty")
	r.edit("a.txt", "fixed\n")
	testkit.Git(t, r.dir, "commit", "-qam", "Fix\n\nTask: DM-7\nStep: resolve")

	r.edit("a.txt", "judged\n")
	r.commit("judge", "a.txt")
	r.want("", "", "", "")
}

func TestCommitRecordsRoundTwoBesideRoundOne(t *testing.T) {
	r := newFixRepo(t, "")
	r.edit("a.txt", "fixed\n")
	one, _ := r.commit("resolve", "a.txt")

	first := r.path
	r.path = filepath.Join(filepath.Dir(first), "2.md")
	r.round(r.path, "")

	r.edit("b.txt", "fixed\n")
	two, _ := r.commit("resolve", "b.txt")
	r.want(two, two, "", "")

	r.path = first
	r.want(one, one, "", "")
}

func TestCommitStandsWhenTheFindingsCannotBeWritten(t *testing.T) {
	r := newFixRepo(t, "")
	dir := filepath.Dir(r.path)

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	r.edit("a.txt", "fixed\n")

	sha, errs := r.commit("resolve", "a.txt")
	if sha == r.base || !strings.Contains(errs, "the commit is made") {
		t.Errorf("sha %s, stderr %q", sha, errs)
	}
}

func TestCommitMergeNamesNoFix(t *testing.T) {
	r := newFixRepo(t, " dirty")
	testkit.Git(t, r.dir, "checkout", "-q", "-b", "base", "HEAD~1")
	writeStaged(t, r.dir, "base.txt", "base\n")
	testkit.Git(t, r.dir, "commit", "-q", "-m", "base work")
	testkit.Git(t, r.dir, "checkout", "-q", "DM-7/thing")

	if _, _, err := runApp(t, "-C", r.dir, "commit", "--step", "catchup", "--merge", "base", "-m", "Merge base").
		streams(); err != nil {
		t.Fatal(err)
	}

	r.want("", "", "", "")

	// the merged base's commits are not the branch's own, so they block nothing
	r.edit("a.txt", "fixed\n")
	sha, _ := r.commit("implement", "a.txt")
	r.want(sha, sha, "", "")
}

// A fix can be in another file than the one its finding names. Resolve marks
// the fixes it leaves uncommitted, so they are told from one with no code.
func TestCommitOfALaterStepTakesAMarkedFix(t *testing.T) {
	r := newFixRepo(t, "")

	raw, err := os.ReadFile(r.path)
	if err != nil {
		t.Fatal(err)
	}

	marked := strings.Replace(string(raw), "verdict: fix\n", "verdict: fix\ncommit: working tree\n", 1)
	if err := os.WriteFile(r.path, []byte(marked), 0o600); err != nil {
		t.Fatal(err)
	}

	r.edit("c.txt", "the fix\n")
	sha, _ := r.commit("implement", "c.txt")
	r.want(sha, "", "", "")
}

func TestCommitOfARoundTwoResolveClaimsNoHandMadeFix(t *testing.T) {
	r := newFixRepo(t, "")
	r.edit("a.txt", "fixed\n")
	testkit.Git(t, r.dir, "commit", "-qam", "Fix by hand")

	first := r.path
	r.path = filepath.Join(filepath.Dir(first), "2.md")
	r.round(r.path, "")

	r.edit("c.txt", "fixed\n")
	sha, _ := r.commit("resolve", "c.txt")
	r.want(sha, sha, "", "")

	r.path = first
	r.want("", "", "", "")
}
