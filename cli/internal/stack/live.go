package stack

import (
	"context"
	"strings"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/seriesend"
)

// A LandedHead reads the request that decides branch (forge.Deciding): the
// head it merged at, and whether it merged. A nil one reads every branch as live.
type LandedHead func(ctx context.Context, branch string) (string, bool, error)

// LandedHeadVia reads it from the host.
func LandedHeadVia(h forge.Host) LandedHead {
	return func(ctx context.Context, branch string) (string, bool, error) {
		p, ok, err := h.DecidingPull(ctx, branch)
		if err != nil || !ok {
			return "", false, err
		}

		return p.HeadSHA, p.Status == forge.Merged, nil
	}
}

// A MergedRequest is the task's newest merged request, as the series end
// that closes its findings: its number, head and merge time.
type MergedRequest func(ctx context.Context, id string) (archive.SeriesEnd, bool, error)

// MergedRequestVia reads it from the host, one query for the task's requests.
func MergedRequestVia(h forge.Host, prefix string) MergedRequest {
	return func(ctx context.Context, id string) (archive.SeriesEnd, bool, error) {
		found, err := lookaround.TaskRequests(ctx, &h, prefix, []string{id})
		if err != nil {
			return archive.SeriesEnd{}, false, err
		}

		var end archive.SeriesEnd

		for _, p := range found[id] {
			if p.Status == forge.Merged && p.MergedAt.After(end.At) {
				end = archive.SeriesEnd{PR: p.Number, Head: p.HeadSHA, At: p.MergedAt, Outcome: seriesend.Merged}
			}
		}

		return end, !end.At.IsZero(), nil
	}
}

// LiveBranch reports a branch still carrying work. A branch whose request
// merged, with nothing past that request's head (WorkPast), is not, because
// origin's leftover copy of a merged head is no pending work. A lookup the
// host does not answer reads as live. branch is local or `origin/<name>`.
func LiveBranch(ctx context.Context, dir, branch string, landed LandedHead) (bool, error) {
	if landed == nil {
		return true, nil
	}

	name, r := branch, "refs/heads/"+branch
	if rest, ok := strings.CutPrefix(branch, "origin/"); ok {
		name, r = rest, "refs/remotes/"+branch
	}

	tip := RefSHA(ctx, dir, r)
	if tip == "" {
		return true, nil
	}

	// a host that did not answer leaves the git-only answer: live
	head, merged, err := landed(ctx, name)
	if err != nil || !merged || head == "" {
		return true, nil //nolint:nilerr // a failed lookup reads as live, as the callers' git-only paths did
	}

	def, err := LocalDefault(ctx, dir)
	if err != nil {
		return true, err
	}

	past, err := WorkPast(ctx, dir, def, tip, head)
	if err != nil {
		return true, err
	}

	return len(past) > 0, nil
}

// HasLiveTaskBranch reports a branch of the task, linked, local or on
// origin, that LiveBranch reads as live.
func HasLiveTaskBranch(ctx context.Context, dir, id string, landed LandedHead) (bool, error) {
	x, err := LoadBranchIndex(ctx, dir)
	if err != nil {
		return false, err
	}

	names, _, err := x.candidates(ctx, id)
	if err != nil {
		return false, err
	}

	for _, b := range names {
		live, err := LiveBranch(ctx, dir, b, landed)
		if err != nil || live {
			return true, err
		}
	}

	return false, nil
}

// RecordedLiveBase is RecordedBase reading a dead base (LiveBranch) as
// found nowhere. Its work is on the default branch, so pr and catchup
// target that, as they do once the base task finished.
func RecordedLiveBase(ctx context.Context, main, branch string, landed LandedHead) (string, string, error) {
	after, sha, err := RecordedBase(ctx, main, branch)
	if err != nil || after == "" || sha == "" {
		return after, sha, err
	}

	sha, err = liveBaseSHA(ctx, main, after, sha, landed)

	return after, sha, err
}

// liveBaseSHA is sha while the base branch after is live, else "".
func liveBaseSHA(ctx context.Context, main, after, sha string, landed LandedHead) (string, error) {
	if landed == nil {
		return sha, nil
	}

	b := after
	if RefSHA(ctx, main, "refs/heads/"+after) == "" {
		b = "origin/" + after
	}

	live, err := LiveBranch(ctx, main, b, landed)
	if err != nil || live {
		return sha, err
	}

	return "", nil
}
