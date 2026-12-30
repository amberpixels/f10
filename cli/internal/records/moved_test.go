package records

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

const at = "2026-12-30T10:00:00"

func head(r gitxtest.Repo, ref string) string { return strings.TrimSpace(r.Git("rev-parse", ref)) }

func check(t *testing.T, dir, name string, r Record, want Moved) {
	t.Helper()

	r.Kind = Explain

	got := NewMover(t.Context(), dir).Of(t.Context(), r)
	if want.Reason != "" && strings.Contains(got.Reason, want.Reason) {
		got.Reason = want.Reason
	}

	if got != want {
		t.Errorf("%s = %+v, want %+v", name, got, want)
	}
}

func TestMoved(t *testing.T) {
	t.Parallel()

	r := gitxtest.Clone(t, "widgets")
	r.Commit(at, "a.txt", "a", "first")
	r.Git("push", "-q", "-u", "origin", "main")
	r.Git("remote", "set-head", "origin", "main")

	first := head(r, "HEAD")

	r.Git("switch", "-q", "-c", "topic")
	r.Commit(at, "b[1].txt", "b", "topic one")
	one := head(r, "HEAD")
	r.Commit(at, "c.txt", "c", "topic two")
	two := head(r, "HEAD")

	check(t, r.Dir, "nothing since", Record{Branch: "topic", Commit: two}, Moved{State: Counted, Against: "topic"})
	check(
		t,
		r.Dir,
		"a branch",
		Record{Branch: "topic", Commit: first},
		Moved{State: Counted, Commits: 2, Against: "topic"},
	)
	check(t, r.Dir, "a path, its brackets a name and no pattern",
		Record{Branch: "topic", Commit: first, Paths: []string{"b[1].txt"}},
		Moved{State: Counted, Commits: 1, Against: "topic"})
	check(t, r.Dir, "a path nobody touched", Record{Branch: "topic", Commit: first, Paths: []string{"a.txt"}},
		Moved{State: Counted, Against: "topic"})
	check(t, r.Dir, "no commit", Record{Branch: "topic"}, Moved{State: Unknown, Reason: "names no commit"})
	check(t, r.Dir, "an option for a commit", Record{Branch: "topic", Commit: "--all"},
		Moved{State: Unknown, Reason: "names no commit"})
	check(t, r.Dir, "detached", Record{Commit: first}, Moved{State: Unknown, Reason: "no branch was checked out"})
	check(t, r.Dir, "a fork's branch",
		Record{Branch: "fork", Commit: first, Explain: explain.Meta{BranchRef: explain.RefNone}},
		Moved{State: Unknown, Reason: "never in this clone"})
	check(t, r.Dir, "a commit pruned", Record{Branch: "topic", Commit: strings.Repeat("ab", 20)},
		Moved{State: Unknown, Against: "topic", Reason: "no longer holds the commit"})

	// main takes the branch as one commit, and a commit of its own first
	r.Git("switch", "-q", "main")
	r.Commit(at, "a.txt", "a2", "main moves")
	r.Git("merge", "-q", "--squash", "topic")
	r.At(at, "commit", "-q", "-m", "topic (#1)")

	// only origin still has the branch
	r.Git("push", "-q", "origin", "topic", "main")
	r.Git("branch", "-q", "-D", "topic")
	check(
		t,
		r.Dir,
		"only on origin",
		Record{Branch: "topic", Commit: one},
		Moved{State: Counted, Commits: 1, Against: "topic"},
	)

	// a local branch left behind what was fetched
	r.Git("branch", "-q", "topic", one)
	check(
		t,
		r.Dir,
		"ahead on origin",
		Record{Branch: "topic", Commit: one},
		Moved{State: Counted, Commits: 1, Against: "topic"},
	)
	r.Git("branch", "-q", "-D", "topic")

	r.Git("push", "-q", "origin", "--delete", "topic")
	check(
		t,
		r.Dir,
		"gone",
		Record{Branch: "topic", Commit: one},
		Moved{State: BranchGone, Gone: true, Against: "topic"},
	)
	check(t, r.Dir, "gone and pruned", Record{Branch: "topic", Commit: strings.Repeat("ab", 20)},
		Moved{State: BranchGone, Gone: true, Against: "topic"})
	check(t, r.Dir, "a path landed by a squash", Record{Branch: "topic", Commit: two, Paths: []string{"c.txt"}},
		Moved{State: Counted, Gone: true, Against: "main"})
	check(t, r.Dir, "a path changed on main", Record{Branch: "topic", Commit: two, Paths: []string{"a.txt"}},
		Moved{State: Counted, Commits: 1, Gone: true, Against: "main"})

	// an audit names no branch before it had the line
	audit := NewMover(t.Context(), r.Dir).Of(t.Context(), Record{Kind: Audit, Commit: first})
	if want := (Moved{State: Counted, Commits: 2, Against: "main"}); audit != want {
		t.Errorf("audit = %+v, want %+v", audit, want)
	}

	r.Git("commit", "-q", "--amend", "-m", "rewritten")
	r.Git("push", "-q", "--force", "origin", "main")

	was := head(r, "main@{1}")
	check(t, r.Dir, "rewritten", Record{Branch: "main", Commit: was}, Moved{State: Rewritten, Against: "main"})

	shallow := filepath.Join(t.TempDir(), "shallow")
	gitxtest.Run(
		t,
		t.TempDir(),
		"clone",
		"-q",
		"--depth",
		"1",
		"file://"+filepath.Join(filepath.Dir(r.Dir), "origin.git"),
		shallow,
	)
	check(t, shallow, "a shallow clone", Record{Branch: "main", Commit: first},
		Moved{State: Unknown, Against: "main", Reason: "no longer holds the commit"})

	none := t.TempDir()
	if err := os.WriteFile(filepath.Join(none, "a"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	check(t, none, "no repository", Record{Branch: "main", Commit: first},
		Moved{State: Unknown, Reason: "could not read the branches"})
}

// Nobody commits to a started audit's branch, so it is the default branch
// that says how far the code moved, before the worktree goes and after.
func TestAStartedAuditIsComparedWithTheDefaultBranch(t *testing.T) {
	t.Parallel()

	r := gitxtest.Clone(t, "widgets")
	r.Commit(at, "a.txt", "a", "first")
	r.Git("push", "-q", "-u", "origin", "main")
	r.Git("remote", "set-head", "origin", "main")
	r.Git("branch", "audit/20260101-1200")

	rec := Record{Kind: Audit, Branch: "audit/20260101-1200", Commit: head(r, "HEAD")}

	r.Commit(at, "a.txt", "b", "second")

	want := Moved{State: Counted, Commits: 1, Against: "main"}
	if got := NewMover(t.Context(), r.Dir).Of(t.Context(), rec); got != want {
		t.Errorf("with its branch = %+v, want %+v", got, want)
	}

	r.Git("branch", "-D", rec.Branch)

	if got := NewMover(t.Context(), r.Dir).Of(t.Context(), rec); got != want {
		t.Errorf("once closed = %+v, want %+v", got, want)
	}
}
