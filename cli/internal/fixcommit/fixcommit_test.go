package fixcommit

import (
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

const (
	day1 = "2026-01-01T10:00:00Z"
	day2 = "2026-01-02T10:00:00Z"
	day3 = "2026-01-03T10:00:00Z"
)

// work is a clone whose branch holds the fix of a.txt, not pushed yet.
func work(t *testing.T) (gitxtest.Repo, string) {
	t.Helper()

	r := gitxtest.Clone(t, "work")
	r.Commit(day1, "a.txt", "one\ntwo\n", "First")
	r.Git("push", "-q", "origin", "main")
	r.Git("checkout", "-q", "-b", "feature")
	r.Commit(day2, "a.txt", "one\nfixed\n", "Fix a")

	return r, r.At(day2, "rev-parse", "HEAD")
}

func find(t *testing.T, r gitxtest.Repo, f Fix) Found {
	t.Helper()

	got, err := Find(t.Context(), r.Dir, "main", f)
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func want(t *testing.T, got Found, place Place, commit string, pushed bool) {
	t.Helper()

	if got.Place != place || got.Commit != commit || got.Pushed != pushed {
		t.Errorf(
			"found %d %q pushed %v, want %d %q pushed %v",
			got.Place,
			got.Commit,
			got.Pushed,
			place,
			commit,
			pushed,
		)
	}
}

func TestRecordedCommit(t *testing.T) {
	t.Parallel()

	r, sha := work(t)
	fix := Fix{Commit: sha, Paths: []string{"a.txt"}}

	got := find(t, r, fix)
	want(t, got, Recorded, sha, false)

	if !strings.Contains(got.Text, "-two\n+fixed") || got.Whole || got.Cut || got.Snapshot || got.Others != nil {
		t.Errorf("diff = %+v", got.Diff)
	}

	r.Git("push", "-q", "origin", "feature")
	want(t, find(t, r, fix), Recorded, sha, true)
}

// A rebase that settled a conflict changes the patch, and is still found.
// The link waits for the push.
func TestRewrittenCommit(t *testing.T) {
	t.Parallel()

	r, old := work(t)
	r.Git("push", "-q", "origin", "feature")
	r.Git("update-ref", "refs/reviewed/"+old, old)

	r.Git("checkout", "-q", "main")
	r.Commit(day3, "a.txt", "one\nother\n", "Change a too")
	r.Git("checkout", "-q", "feature")
	r.Git("checkout", "-q", "-B", "feature", "main")
	r.Git("cherry-pick", "-X", "theirs", old)

	sha := r.At(day3, "rev-parse", "HEAD")
	fix := Fix{Commit: old, Paths: []string{"a.txt"}}

	r.Git("push", "-q", "origin", "--delete", "feature")

	got := find(t, r, fix)
	want(t, got, Rewritten, sha, false)

	if got.Of != old {
		t.Errorf("the diff is of %s, want the pinned %s", got.Of, old)
	}

	r.Git("push", "-q", "origin", "feature")
	want(t, find(t, r, fix), Rewritten, sha, true)
}

func TestTwoLikelyCommitsAreNone(t *testing.T) {
	t.Parallel()

	r, old := work(t)
	r.Git("update-ref", "refs/reviewed/"+old, old)

	for _, b := range []string{"one", "two"} {
		r.Git("checkout", "-q", "-b", b, "main")
		r.Commit(day3, b+".txt", b, "Base "+b)
		r.Git("cherry-pick", old)
	}

	r.Git("branch", "-q", "-D", "feature")

	got := find(t, r, Fix{Commit: old, Paths: []string{"a.txt"}})
	want(t, got, NotFound, "", false)

	if !strings.Contains(got.Text, "+fixed") {
		t.Errorf("a pinned commit lost its diff: %+v", got.Diff)
	}
}

func TestLandedCommit(t *testing.T) {
	t.Parallel()

	r, old := work(t)
	r.Git("checkout", "-q", "main")
	r.Git("merge", "-q", "--squash", "feature")
	r.At(day3, "commit", "-q", "-m", "The whole task")
	head := r.At(day3, "rev-parse", "HEAD")
	r.Git("branch", "-q", "-D", "feature")

	fix := Fix{Commit: old, Paths: []string{"a.txt"}, End: head}
	want(t, find(t, r, fix), Landed, head, false)

	r.Git("push", "-q", "origin", "main")
	want(t, find(t, r, fix), Landed, head, true)

	// an older file names no commit, and a pruned one is as good as none
	for _, commit := range []string{"", strings.Repeat("ab", 20), "--output=x"} {
		got := find(t, r, Fix{Commit: commit, Paths: []string{"a.txt"}, End: head})
		want(t, got, Landed, head, true)

		if got.Of != head {
			t.Errorf("%q: the diff is of %q, want %s", commit, got.Of, head)
		}
	}
}

// A series that ended another way records the branch's head.
func TestBranchHeadIsNoLanding(t *testing.T) {
	t.Parallel()

	r, sha := work(t)

	got := find(t, r, Fix{End: sha})
	want(t, got, NotFound, "", false)

	if got.Of != "" {
		t.Errorf("a diff of %s came from nowhere", got.Of)
	}
}

func TestDiffStartsAtTheTreeTheReviewRead(t *testing.T) {
	t.Parallel()

	r := gitxtest.Clone(t, "work")
	r.Commit(day1, "a.txt", "one\n", "First")
	r.Git("checkout", "-q", "-b", "snapshot")
	r.Commit(day2, "a.txt", "one\nfeature\n", "the tree a review read")
	snap := r.At(day2, "rev-parse", "HEAD")
	r.Git("checkout", "-q", "main")
	r.Commit(day3, "a.txt", "one\nfeature, fixed\n", "Feature")
	sha := r.At(day3, "rev-parse", "HEAD")

	got := find(t, r, Fix{Commit: sha, Paths: []string{"a.txt"}, Snapshot: snap})
	if !got.Snapshot || !strings.Contains(got.Text, "-feature\n+feature, fixed") {
		t.Errorf("diff = %+v", got.Diff)
	}

	r.Commit(day3, "a.txt", "later\n", "Later")

	if got := find(t, r, Fix{Commit: "HEAD", Snapshot: snap}); got.Place != NotFound {
		t.Errorf("a ref passed as a sha: %+v", got)
	}

	later := r.At(day3, "rev-parse", "HEAD")
	if got := find(t, r, Fix{Commit: later, Paths: []string{"a.txt"}, Snapshot: snap}); got.Snapshot {
		t.Error("a snapshot of another parent was used")
	}
}

func TestDiffIsCutToTheFiles(t *testing.T) {
	t.Parallel()

	r := gitxtest.Clone(t, "work")
	r.Commit(day1, "a.txt", "one\n", "First")
	r.Commit(day1, "b[1].txt", "one\n", "Second")

	for name, text := range map[string]string{"a.txt": "two\n", "b[1].txt": "two\n"} {
		r.Commit(day2, name, text, "x")
	}

	r.Git("reset", "-q", "--soft", "HEAD~2")
	r.At(day2, "commit", "-q", "-m", "Both")
	sha := r.At(day2, "rev-parse", "HEAD")

	got := find(t, r, Fix{Commit: sha, Paths: []string{"b[1].txt"}})
	if strings.Contains(got.Text, "a.txt") || !strings.Contains(got.Text, "b[1].txt") ||
		!slices.Equal(got.Others, []string{"a.txt"}) {
		t.Errorf("diff = %+v", got.Diff)
	}

	got = find(t, r, Fix{Commit: sha, Paths: []string{"c.txt"}})
	if !got.Whole || got.Others != nil || !strings.Contains(got.Text, "a.txt") {
		t.Errorf("whole diff = %+v", got.Diff)
	}

	r.Commit(day3, "big.txt", strings.Repeat("a line\n", MaxDiff/4), "Big")

	got = find(t, r, Fix{Commit: r.At(day3, "rev-parse", "HEAD")})
	if !got.Cut || len(got.Text) > MaxDiff || !strings.HasSuffix(got.Text, "+a line") {
		t.Errorf("cut %v at %d bytes", got.Cut, len(got.Text))
	}
}
