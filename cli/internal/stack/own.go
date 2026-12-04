package stack

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/lore"
	"github.com/amberpixels/f10/cli/internal/regression"
)

// OwnBase is where the task's own commits on branch begin, when that is
// not where branch leaves base: the f10-base-tip start recorded, else the
// merge base with the f10-after-branch base, else past the leading commits
// whose Task: trailer names another task and that base already carries (a
// branch built on a sibling's head after the sibling squash-merged): merging
// the commit into base changes nothing, or a landing of its task on base is
// newer than the commit, so the squash that landed it was cut after it. A
// commit of a task's later, unlanded PR stays in the range, so its code is
// never dropped.
// "" means every commit of base..branch is the task's own. ids are
// the task's members. A landing applies only own..branch, so a base's
// commits, squashed into the default branch already, never land twice.
func OwnBase(ctx context.Context, dir, branch, base string, ids []string) (string, error) {
	head := "refs/heads/" + branch

	if tip := branchmeta.Out(ctx, dir, branch, branchmeta.Tip); tip != "" {
		if in, err := gitx.IsAncestor(ctx, dir, tip, head); err == nil && in {
			return tip, nil
		}
	}

	if after := branchmeta.Out(ctx, dir, branch, branchmeta.AfterBranch); after != "" {
		for _, r := range []string{"refs/heads/" + after, "refs/remotes/origin/" + after} {
			if RefSHA(ctx, dir, r) == "" {
				continue
			}

			if mb, err := gitx.MergeBase(ctx, dir, head, r); err == nil && mb != "" {
				return mb, nil
			}
		}
	}

	log := gitx.Out(ctx, dir, "log", "--reverse",
		"--format=%H%x1f%(trailers:key="+lore.TrailerTask+",valueonly,separator=%x20)%x1f%ct%x1e", base+".."+head, "--")

	own := ""
	baseTree := gitx.Out(ctx, dir, "rev-parse", base+"^{tree}")

	for rec := range strings.SplitSeq(log, "\x1e") {
		f := strings.Split(strings.TrimSpace(rec), "\x1f")
		if len(f) < 3 || !foreign(strings.Fields(f[1]), ids) {
			break
		}

		sha, tasks := f[0], strings.Fields(f[1])
		if !onBase(ctx, dir, base, baseTree, sha) && !landedAfter(ctx, dir, base, tasks, f[2]) {
			break
		}

		own = sha
	}

	return own, nil
}

// landedAfter says every task in tasks has a landing on base committed
// after when (a commit time in seconds), the squash that carried it.
func landedAfter(ctx context.Context, dir, base string, tasks []string, when string) bool {
	written, err := strconv.ParseInt(when, 10, 64)
	if err != nil {
		return false
	}

	for _, t := range tasks {
		id := strings.ToUpper(t)
		prefix := id[:max(strings.LastIndexByte(id, '-'), 0)]
		q := regression.LandingQuery{Prefix: prefix, IDs: map[string]bool{id: true}}

		newer := slices.ContainsFunc(regression.TaskLandings(ctx, dir, base, q), func(l regression.Landing) bool {
			at, err := strconv.ParseInt(gitx.Out(ctx, dir, "log", "-1", "--format=%ct", l.SHA), 10, 64)

			return err == nil && at >= written
		})
		if !newer {
			return false
		}
	}

	return true
}

// onBase says base already holds everything up to sha: merging it into
// base changes nothing, the proof per commit that skipping it drops no code.
func onBase(ctx context.Context, dir, base, baseTree, sha string) bool {
	tree, err := gitx.MergeTree(ctx, dir, base, sha)

	return err == nil && baseTree != "" && tree == baseTree
}

// foreign says a commit's Task: ids name only other tasks.
func foreign(tasks, ids []string) bool {
	if len(tasks) == 0 {
		return false
	}

	for _, t := range tasks {
		if slices.ContainsFunc(ids, func(id string) bool { return strings.EqualFold(id, t) }) {
			return false
		}
	}

	return true
}
