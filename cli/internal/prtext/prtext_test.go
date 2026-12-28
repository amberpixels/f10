package prtext

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

type originFetch struct{}

func (originFetch) Fetch(ctx context.Context, dir string) error { return gitx.Fetch(ctx, dir) }

// describedRepo is a clone with main and a task branch pushed, the branch
// one commit past main; it returns the clone and the branch's head.
func describedRepo(t *testing.T) (gitxtest.Repo, string) {
	t.Helper()

	r := gitxtest.Clone(t, "work")
	r.Commit("2026-01-01T00:00:00Z", "a", "1\n", "first")
	r.Git("push", "-q", "-u", "origin", "main")

	r.Git("switch", "-q", "-c", "GH-1/task")
	r.Commit("2026-01-02T00:00:00Z", "t", "t\n", "the task's work")
	r.Git("push", "-q", "-u", "origin", "GH-1/task")

	return r, head(r)
}

func head(r gitxtest.Repo) string {
	return strings.TrimSpace(r.Git("rev-parse", "HEAD"))
}

// moveMain puts one commit on origin's main and fetches it.
func moveMain(r gitxtest.Repo) {
	r.Git("switch", "-q", "main")
	r.Commit("2026-01-03T00:00:00Z", "m", "m\n", "main moves")
	r.Git("push", "-q", "origin", "main")
	r.Git("switch", "-q", "GH-1/task")
}

func newer(t *testing.T, r gitxtest.Repo, tip, described string, mayFetch bool) (int, bool) {
	t.Helper()

	var fetch Fetcher
	if mayFetch {
		fetch = originFetch{}
	}

	got, known, err := NewerThan(t.Context(), r.Dir, "main", tip, described, fetch)
	if err != nil {
		t.Fatal(err)
	}

	return len(got), known
}

func TestNewerThanCountsTheBranchsOwnCommits(t *testing.T) {
	r, described := describedRepo(t)

	if n, known := newer(t, r, described, described, false); n != 0 || !known {
		t.Errorf("the described head itself: %d, %v", n, known)
	}

	r.Commit("2026-01-04T00:00:00Z", "t", "t2\n", "one more")
	r.Commit("2026-01-05T00:00:00Z", "u", "u\n", "and another")

	for _, mayFetch := range []bool{false, true} {
		if n, known := newer(t, r, head(r), described, mayFetch); n != 2 || !known {
			t.Errorf("two commits on top, fetch %v: %d, %v", mayFetch, n, known)
		}
	}
}

func TestNewerThanLeavesOutAMergeOfTheBase(t *testing.T) {
	r, described := describedRepo(t)
	moveMain(r)

	r.Git("merge", "-q", "--no-edit", "origin/main")

	for _, mayFetch := range []bool{false, true} {
		if n, known := newer(t, r, head(r), described, mayFetch); n != 0 || !known {
			t.Errorf("a merge of the base, fetch %v: %d, %v; want nothing new", mayFetch, n, known)
		}
	}
}

func TestNewerThanLeavesOutARebase(t *testing.T) {
	r, described := describedRepo(t)
	moveMain(r)

	r.Git("rebase", "-q", "origin/main")

	if n, known := newer(t, r, head(r), described, true); n != 0 || !known {
		t.Errorf("a rebase onto the base: %d, %v; want nothing new", n, known)
	}

	r.Commit("2026-01-06T00:00:00Z", "u", "u\n", "one more")

	if n, known := newer(t, r, head(r), described, true); n != 1 || !known {
		t.Errorf("a rebase and one commit: %d, %v; want 1", n, known)
	}
}

// A base merge made on the host brings commits the local base ref lacks.
// Before a fetch that cannot be told from new work; after it, it is nothing.
func TestNewerThanABaseMergeMadeElsewhere(t *testing.T) {
	r, described := describedRepo(t)

	other := gitxtest.Repo{T: t, Dir: filepath.Join(filepath.Dir(r.Dir), "other")}
	gitxtest.Run(t, filepath.Dir(r.Dir), "clone", "-q", filepath.Join(filepath.Dir(r.Dir), "origin.git"), other.Dir)
	other.Identity("you@x.io", "You")
	other.Commit("2026-01-03T00:00:00Z", "m", "m\n", "main moves")
	other.Git("push", "-q", "origin", "main")
	other.Git("switch", "-q", "GH-1/task")
	other.Git("merge", "-q", "--no-edit", "origin/main")
	other.Git("push", "-q", "origin", "GH-1/task")

	tip := head(other)

	// the host names the new head, and this clone holds neither it nor main's move
	if n, known := newer(t, r, tip, described, false); n != 0 || known {
		t.Errorf("without a fetch: %d, %v; want cannot tell", n, known)
	}

	// the head alone, as a pull of the branch brings it, with main's ref left
	// stale: the base's commit came through the merge's other parent, so it
	// is not the branch's own, whatever the local base ref holds
	r.Git("fetch", "-q", "origin", tip)

	if n, known := newer(t, r, tip, described, false); n != 0 || !known {
		t.Errorf("the head fetched, the base ref stale: %d, %v; want nothing new", n, known)
	}

	if n, known := newer(t, r, tip, described, true); n != 0 || !known {
		t.Errorf("after the fetch: %d, %v; want nothing new", n, known)
	}
}

// A branch started on another task's branch merges that base in after its
// text was written. Once the base lands by squash, no patch on main matches
// the base's commit, and it still is not this branch's own work.
func TestNewerThanLeavesOutAMergedBaseThatLandedBySquash(t *testing.T) {
	r := gitxtest.Clone(t, "work")
	r.Commit("2026-01-01T00:00:00Z", "a", "1\n", "first")
	r.Git("push", "-q", "-u", "origin", "main")

	r.Git("switch", "-q", "-c", "GH-1/base")
	r.Commit("2026-01-02T00:00:00Z", "b", "b1\n", "the base task's work")

	r.Git("switch", "-q", "-c", "GH-2/task")
	r.Commit("2026-01-03T00:00:00Z", "t", "t\n", "the task's work")
	described := head(r)

	r.Git("switch", "-q", "GH-1/base")
	r.Commit("2026-01-04T00:00:00Z", "b", "b1\nb2\n", "the base task's fix")
	r.Git("switch", "-q", "GH-2/task")
	r.Git("merge", "-q", "--no-edit", "GH-1/base")

	// the base lands as one squash commit, which no patch id ties to its commits
	r.Git("switch", "-q", "main")
	r.Git("merge", "-q", "--squash", "GH-1/base")
	r.Git("commit", "-q", "-m", "GH-1: the base task (#1)")
	r.Git("push", "-q", "origin", "main")
	r.Git("switch", "-q", "GH-2/task")

	if n, known := newer(t, r, head(r), described, true); n != 0 || !known {
		t.Errorf("a merged base that landed by squash: %d, %v; want nothing new", n, known)
	}

	r.Commit("2026-01-05T00:00:00Z", "t", "t\nt2\n", "one more of the task's own")

	if n, known := newer(t, r, head(r), described, true); n != 1 || !known {
		t.Errorf("and one commit of its own: %d, %v; want 1", n, known)
	}
}
