// Package runwait settles a parked ship's wait where a run is read to be
// shown: a run keeps the wait it stopped on, and nothing rewrites it once the
// base is finished.
package runwait

import (
	"context"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// Settled is run as it stands now: a copy with no wait, saying that ship can
// go on, once the base it waited on is finished. A task whose lease under
// root is held stays as read, because its holder sends ship on by itself.
func Settled(ctx context.Context, main string, root storage.Root, branch string, run *state.Run) *state.Run {
	if run == nil || run.Wait == "" || run.Ask != "" || !state.Stopped(run.Ship) || run.Task == "" || branch == "" {
		return run
	}

	if _, held := drivestore.Probe(root.Path(), run.Task); held || !over(ctx, main, branch, run.Wait) {
		return run
	}

	out := *run
	out.Wait = ""
	out.Note = run.Wait + " is finished, so ship can go on"
	out.Next = nextaction.Resume.For(edition.Of(run.Edition), run.Task)

	return &out
}

// over reports the base finished: finish cleared it from the branch's record,
// or its branch is gone here and on origin. A failed read is no evidence.
func over(ctx context.Context, main, branch, base string) bool {
	after, err := branchmeta.Get(ctx, main, branch, branchmeta.After)
	if err != nil {
		return false
	}

	if after == "" {
		return true
	}

	landed, err := branchmeta.Get(ctx, main, branch, branchmeta.Landed)
	if err == nil && strings.EqualFold(landed, base) {
		return true
	}

	on, err := branchmeta.Get(ctx, main, branch, branchmeta.AfterBranch)
	if err != nil || on == "" || !strings.EqualFold(after, base) {
		return false
	}

	for _, ref := range []string{"refs/heads/", "refs/remotes/origin/"} {
		if head, err := gitx.Ref(ctx, main, ref+on); err != nil || head != "" {
			return false
		}
	}

	return true
}
