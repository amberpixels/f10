// Package runwait settles a run where it is read to be shown. A run keeps the
// wait it stopped on, though its base is finished since, and knows nothing of
// a batch that halted its task.
package runwait

import (
	"cmp"
	"context"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// Settled is run as it stands now, a copy where that differs. A wait on a
// finished base is dropped, and a run its halted batch does not finish says so
// in its note and next. A task whose lease under root is held stays as read,
// because its holder sends ship on and finishes it.
func Settled(ctx context.Context, main string, root storage.Root, branch string, run *state.Run) *state.Run {
	if root == "" {
		return run
	}

	if run.Running() && run.Task != "" && run.Note == "" {
		return outside(root.Path(), branch, run)
	}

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

// outside is run with a note once the newest batch with its task halted it
// before the run went on: that batch does not finish it until it is resumed.
func outside(root, branch string, run *state.Run) *state.Run {
	rec, row := drivestore.NewestOn(root, run.Task, branch)
	if rec == nil || rec.Cancelled != nil || !run.RunsAgain(row.HaltedAt()) {
		return run
	}

	if _, held := drivestore.Probe(root, run.Task); held {
		return run
	}

	out := *run
	out.Note = "it runs outside its halted batch, which does not finish it"
	out.Next = nextaction.Resume.For(edition.Of(run.Edition), run.Task)

	return &out
}

// SettledAt is Settled for a run of any project, placed by its own checkout.
func SettledAt(ctx context.Context, run *state.Run) *state.Run {
	if run == nil || run.Root == "" || run.Wait == "" && !run.Running() {
		return run
	}

	l := layout.Locate(ctx, run.Root)

	return Settled(ctx, cmp.Or(l.MainRoot, l.CheckoutRoot), l.StorageRoot, gitx.CurrentBranch(ctx, run.Root), run)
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
