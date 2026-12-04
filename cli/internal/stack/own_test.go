package stack

import (
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

// A branch started on a sibling's head before the sibling squash-merged
// carries the sibling's commits first. Its own range starts past them, so a
// landing from there finds nothing to land, where the whole branch would
// conflict with main's later change to the sibling's file.
func TestOwnBasePastAnotherTasksCommits(t *testing.T) {
	r := gitxtest.Init(t, t.TempDir(), "main")
	r.Commit("2026-01-01T00:00:00Z", "a", "1", "first")

	r.Git("switch", "-q", "-c", "GH-1/sibling")
	r.Commit("2026-01-02T00:00:00Z", "s", "s", "sibling work\n\nTask: GH-1")
	sibling := strings.TrimSpace(r.Git("rev-parse", "HEAD"))

	// the attempt is cut from the sibling's head and adds nothing of its own
	r.Git("switch", "-q", "-c", "GH-2-2")

	r.Git("switch", "-q", "main")
	r.Commit("2026-01-03T00:00:00Z", "s", "s", "GH-1: sibling (#1)")
	r.Commit("2026-01-04T00:00:00Z", "s", "s2", "GH-3: change the sibling's file (#4)")

	own, err := OwnBase(t.Context(), r.Dir, "GH-2-2", "main", []string{"GH-2"})
	if err != nil || own != sibling {
		t.Fatalf("own base = %q, %v; want the sibling's head %s", own, err, sibling)
	}

	mainTree := strings.TrimSpace(r.Git("rev-parse", "main^{tree}"))

	if tree, err := gitx.MergeTreeFrom(t.Context(), r.Dir, own, "main", "refs/heads/GH-2-2"); err != nil ||
		tree != mainTree {
		t.Errorf("own range: tree %q, %v; want main's, nothing to land", tree, err)
	}

	if _, err := gitx.MergeTree(t.Context(), r.Dir, "main", "refs/heads/GH-2-2"); err == nil {
		t.Error("the whole branch merged cleanly; the test no longer shows the sibling's commits landing again")
	}

	// a recorded base tip wins over the walk
	r.Git("config", "branch.GH-2-2.f10-base-tip", sibling)

	if own, err := OwnBase(t.Context(), r.Dir, "GH-2-2", "main", []string{"GH-1"}); err != nil || own != sibling {
		t.Errorf("with a tip: own base = %q, %v; want %s", own, err, sibling)
	}

	// a task that never landed keeps its commits in the range, so a squash
	// never drops its code
	r.Git("switch", "-q", "-c", "GH-5/spike", "main")
	r.Commit("2026-01-05T00:00:00Z", "k", "k", "spike work\n\nTask: GH-5")
	r.Git("switch", "-q", "-c", "GH-6")
	r.Commit("2026-01-06T00:00:00Z", "x", "x", "GH-6 work\n\nTask: GH-6")

	if own, err := OwnBase(t.Context(), r.Dir, "GH-6", "main", []string{"GH-6"}); err != nil || own != "" {
		t.Errorf("an unlanded task's commits: own base = %q, %v; want the whole branch", own, err)
	}

	// a sibling task's later PR, cut after its first PR landed, never landed:
	// its commits stay in the range
	r.Git("switch", "-q", "main")
	r.Commit("2026-01-07T00:00:00Z", "m", "1", "GH-8: first part (#7)")
	r.Git("switch", "-q", "-c", "GH-8-2")
	r.Commit("2026-01-08T00:00:00Z", "m", "2", "second part\n\nTask: GH-8")
	r.Git("switch", "-q", "-c", "GH-9")

	if own, err := OwnBase(t.Context(), r.Dir, "GH-9", "main", []string{"GH-9"}); err != nil || own != "" {
		t.Errorf("a later, unlanded PR's commits: own base = %q, %v; want the whole branch", own, err)
	}
}
