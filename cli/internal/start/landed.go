package start

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
)

// A LandedLookup is the request that decides branch (forge.Deciding), when
// it is merged or closed, and false when there is none or one is open.
type LandedLookup func(ctx context.Context, branch string) (forge.PR, bool, error)

// LandedVia asks the host which request decides the head: an open one means
// the branch is in use, whatever landed on it before.
func LandedVia(h forge.Host) LandedLookup {
	return func(ctx context.Context, branch string) (forge.PR, bool, error) {
		p, ok, err := h.DecidingPull(ctx, branch)
		if err != nil || !ok {
			return forge.PR{}, false, err
		}

		return p, p.Status == forge.Merged || p.Status == forge.Closed, nil
	}
}

// LandedFor is LandedVia on the target's host, nil with no host CLI, which
// skips the check: start --plan runs without one.
func LandedFor(t *target.Target) LandedLookup {
	h, err := hostops.HostOf(t)
	if err != nil {
		return nil
	}

	return LandedVia(h.Host)
}

// Head is the lookup as stack.LiveBranch reads it, the head a merged
// request landed at. It is nil with no lookup.
func (l LandedLookup) Head() stack.LandedHead {
	if l == nil {
		return nil
	}

	return func(ctx context.Context, branch string) (string, bool, error) {
		p, ok, err := l(ctx, branch)

		return p.HeadSHA, ok && p.Status == forge.Merged, err
	}
}

// landedMax bounds the numbered names tried, so a host answering "landed"
// to everything ends in an error, not a loop.
const landedMax = 20

// avoided is what avoidLanded settled. Beside the branch and the existing
// one it keeps, it holds a note when the name was numbered, and the url of
// the plain name's request when that one merged.
type avoided struct {
	name     string
	existing stack.FoundBranch
	note     string
	merged   string
}

// avoidLanded keeps a new branch off a name a landed request used as its
// head. Finish, the watcher and the drive look requests up by head branch,
// so each would read that request as this branch's and finish the task.
func avoidLanded(ctx context.Context, in StartInput, name string, existing stack.FoundBranch) (avoided, error) {
	n, e, note, merged, err := avoidLandedName(ctx, in, name, existing)

	return avoided{name: n, existing: e, note: note, merged: merged}, err
}

func avoidLandedName(
	ctx context.Context,
	in StartInput,
	name string,
	existing stack.FoundBranch,
) (string, stack.FoundBranch, string, string, error) {
	if in.Landed == nil {
		return name, existing, "", "", nil
	}

	if existing.Name != "" {
		stale, p, err := staleLanded(ctx, in, existing)
		if err != nil || !stale {
			return name, existing, "", "", err
		}

		if !existing.Remote {
			// finish archives the merged PR's plan too, while deleting the
			// branch alone would leave it live for the next start to ship against
			return "", existing, "", "", fmt.Errorf(
				"%s is %s's branch, which merged, and carries nothing past it: "+
					"run %s to close that PR's work, then start again",
				existing.Name, p.URL, nextaction.Finish.For(edition.From(ctx), ref.JoinSuffix(in.Task.ID, in.Suffix)))
		}

		// Origin's copy of a landed head is stale, so a new name is made below.
		// A numbered copy is counted on from the plain name (`-rest-3`, never
		// `-rest-2-2`), so the suffix lookup still finds the new branch.
		if !numberedOf(existing.Name, name) {
			name = existing.Name
		}

		existing = stack.FoundBranch{}
	}

	took, merged := "", "" // the url of the request that landed on name itself, and again when it merged

	for i := 1; i <= landedMax; i++ {
		try := name
		if i > 1 {
			try = name + "-" + strconv.Itoa(i)

			if stack.RefSHA(ctx, in.Main, "refs/heads/"+try) != "" ||
				stack.RefSHA(ctx, in.Main, "refs/remotes/origin/"+try) != "" {
				continue
			}
		}

		p, landed, err := in.Landed(ctx, try)
		if err != nil {
			return "", existing, "", "", fmt.Errorf("reading the requests whose head is %s: %w", try, err)
		}

		if !landed {
			if i == 1 {
				return try, existing, "", "", nil
			}

			return try, existing, fmt.Sprintf("%s was %s's branch, which landed: the next PR's branch is %s",
				name, took, try), merged, nil
		}

		if i == 1 {
			took = p.URL
			if p.Status == forge.Merged {
				merged = p.URL
			}
		}
	}

	return "", existing, "", "", fmt.Errorf("%s and %s-2 to -%d are all heads of landed requests: pass a suffix",
		name, name, landedMax)
}

// numberedOf says b is name-<n>, a name start numbered after name landed.
func numberedOf(b, name string) bool {
	n, ok := strings.CutPrefix(b, name+"-")
	if !ok {
		return false
	}

	_, err := strconv.Atoi(n)

	return err == nil
}

// staleLanded says a found branch is a merged request's head with nothing
// past it, by stack.WorkPast. A tip that only merged main in is stale too.
// A closed request's head is in no default branch, so its branch is the only
// copy and is reused.
func staleLanded(ctx context.Context, in StartInput, b stack.FoundBranch) (bool, forge.PR, error) {
	p, landed, err := in.Landed(ctx, b.Name)
	if err != nil {
		return false, p, fmt.Errorf("reading the requests whose head is %s: %w", b.Name, err)
	}

	if !landed || p.Status != forge.Merged || p.HeadSHA == "" {
		return false, p, nil
	}

	r := "refs/heads/" + b.Name
	if b.Remote {
		r = "refs/remotes/origin/" + b.Name
	}

	tip := stack.RefSHA(ctx, in.Main, r)
	if tip == "" {
		return false, p, nil
	}

	if tip == p.HeadSHA {
		return true, p, nil
	}

	def := strings.TrimPrefix(stack.DefaultBranch(ctx, in.Main), "origin/")
	if def == "" {
		return false, p, nil // no default branch to compare with: reuse, as before any check
	}

	lost, err := stack.WorkPast(ctx, in.Main, def, tip, p.HeadSHA)
	if err != nil {
		return false, p, fmt.Errorf("reading what %s holds past %s: %w", b.Name, p.URL, err)
	}

	return len(lost) == 0, p, nil
}
