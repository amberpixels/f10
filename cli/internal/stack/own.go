package stack

import (
	"context"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/lore"
	"github.com/amberpixels/f10/cli/internal/regression"
)

// OwnBase is where the task's own commits on branch begin, when that is
// not where branch leaves base: the f10-base-tip start recorded, else the
// merge base with the f10-after-branch base, else past the leading commits
// whose Task: trailer names another task that landed on base (a branch
// built on a sibling's head after the sibling squash-merged). A task that
// never landed keeps its commits in the range, so its code is never dropped.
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
		"--format=%H%x1f%(trailers:key="+lore.TrailerTask+",valueonly,separator=%x20)%x1e", base+".."+head, "--")

	own := ""
	landed := map[string]bool{}

	for rec := range strings.SplitSeq(log, "\x1e") {
		sha, tasks, ok := strings.Cut(strings.TrimSpace(rec), "\x1f")
		if !ok || !foreign(strings.Fields(tasks), ids) || !allLanded(ctx, dir, base, strings.Fields(tasks), landed) {
			break
		}

		own = sha
	}

	return own, nil
}

// allLanded says every task in tasks has a landing in base
// (regression.TaskLandings), remembering each answer in seen.
func allLanded(ctx context.Context, dir, base string, tasks []string, seen map[string]bool) bool {
	for _, t := range tasks {
		id := strings.ToUpper(t)
		if _, ok := seen[id]; !ok {
			prefix := id[:max(strings.LastIndexByte(id, '-'), 0)]
			seen[id] = len(regression.TaskLandings(ctx, dir, base,
				regression.LandingQuery{Prefix: prefix, IDs: map[string]bool{id: true}})) > 0
		}

		if !seen[id] {
			return false
		}
	}

	return true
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
