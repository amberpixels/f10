package stack

import (
	"context"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

// A branch whose request merged and that holds nothing past the merged head
// is not live, locally or as origin's leftover copy; a commit past it, an
// unmerged request, or no lookup at all keeps it live.
func TestLiveBranch(t *testing.T) {
	r := gitxtest.Clone(t, "repo")
	r.Commit("2026-01-01T00:00:00Z", "a", "1", "first")
	r.Git("push", "-q", "origin", "main")
	r.Git("remote", "set-head", "origin", "main")

	r.Git("switch", "-q", "-c", "GH-1/thing")
	r.Commit("2026-01-02T00:00:00Z", "b", "1", "GH-1 work")
	r.Git("push", "-q", "origin", "GH-1/thing")
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))

	// the squash merge: main takes the change in one commit of its own
	r.Git("switch", "-q", "main")
	r.Commit("2026-01-03T00:00:00Z", "b", "1", "GH-1: thing (#9)")
	r.Git("push", "-q", "origin", "main")

	merged := LandedHead(func(context.Context, string) (string, bool, error) { return head, true, nil })
	open := LandedHead(func(context.Context, string) (string, bool, error) { return head, false, nil })

	for _, c := range []struct {
		name, branch string
		landed       LandedHead
		want         bool
	}{
		{"merged, nothing past", "GH-1/thing", merged, false},
		{"origin's leftover copy", "origin/GH-1/thing", merged, false},
		{"request still open", "GH-1/thing", open, true},
		{"no lookup", "GH-1/thing", nil, true},
	} {
		if got, err := LiveBranch(t.Context(), r.Dir, c.branch, c.landed); err != nil || got != c.want {
			t.Errorf("%s: live = %v, %v; want %v", c.name, got, err, c.want)
		}
	}

	r.Git("switch", "-q", "GH-1/thing")
	r.Commit("2026-01-04T00:00:00Z", "c", "1", "GH-1 follow-up")

	if live, err := LiveBranch(t.Context(), r.Dir, "GH-1/thing", merged); err != nil || !live {
		t.Errorf("a commit past the merge: live = %v, %v; want live", live, err)
	}

	if has, err := HasLiveTaskBranch(t.Context(), r.Dir, "GH-1", merged); err != nil || !has {
		t.Errorf("HasLiveTaskBranch = %v, %v; want the follow-up branch", has, err)
	}
}

// A request stacked on a base whose own request merged, with nothing past
// it, targets the default branch; an open base keeps the stack.
func TestPRTargetOfSkipsALandedBase(t *testing.T) {
	r := gitxtest.Clone(t, "repo")
	r.Commit("2026-01-01T00:00:00Z", "a", "1", "first")
	r.Git("push", "-q", "origin", "main")
	r.Git("remote", "set-head", "origin", "main")

	r.Git("switch", "-q", "-c", "GH-1/base")
	r.Commit("2026-01-02T00:00:00Z", "b", "1", "GH-1 work")
	r.Git("push", "-q", "origin", "GH-1/base")
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))

	r.Git("switch", "-q", "-c", "GH-2/next")
	r.Commit("2026-01-03T00:00:00Z", "c", "1", "GH-2 work")
	r.Git("config", "branch.GH-2/next.f10-after-branch", "GH-1/base")

	r.Git("switch", "-q", "main")
	r.Commit("2026-01-04T00:00:00Z", "b", "1", "GH-1: work (#9)")
	r.Git("push", "-q", "origin", "main")

	merged := LandedHead(func(context.Context, string) (string, bool, error) { return head, true, nil })
	open := LandedHead(func(context.Context, string) (string, bool, error) { return head, false, nil })

	for _, c := range []struct {
		name   string
		landed LandedHead
		want   string
	}{
		{"merged base", merged, "main"},
		{"open base", open, "GH-1/base"},
		{"no lookup", nil, "GH-1/base"},
	} {
		got, err := PRTargetOf(t.Context(), r.Dir, "GH-2/next", c.landed)
		if err != nil || got.Name != c.want {
			t.Errorf("%s: target = %+v, %v; want %s", c.name, got, err, c.want)
		}
	}
}
