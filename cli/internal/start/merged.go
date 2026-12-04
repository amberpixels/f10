package start

import (
	"cmp"
	"context"
	"strings"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// MergedStart refuses a flow start of a task whose own PR already merged
// and which has no live branch here, when no suffix was typed: the drive
// would number a new branch for it unasked, while the user may have meant
// to finish the task. A typed suffix is the answer. Like ClosedSwitch it
// skips a resume, a range, an answer and the daemon's own drive, and a
// failed read lets the start go on.
func MergedStart(ctx context.Context, t *target.Target, a drivectl.DriveArgs) error {
	if a.Resume > 0 || a.Span || len(a.Answers) > 0 || daemon.EnvOf(daemon.ResumeEnv) != "" {
		return nil
	}

	landed := LandedFor(t)
	if landed == nil {
		return nil
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	tr := stack.TrackerFor(t)

	for _, token := range a.Tasks {
		id, suffix := ref.SplitSuffix(strings.TrimSpace(token))
		if suffix != "" {
			continue
		}

		r, err := tr.Resolve(ctx, id)
		if err != nil {
			continue
		}

		if url := ownMerged(ctx, t, main, r.Head(), landed); url != "" {
			lead := r.Head().ID

			return ui.Exit(ui.ExitDeclined, "%s's PR %s already merged: run f10 finish %s to close the task, "+
				"or f10 start %s-2 to open a follow-up PR on a new branch", lead, url, lead, lead)
		}
	}

	return nil
}

// ownMerged is the url of the task's own merged request, read on the branch
// name a start would give it, "" when there is none or the task still has a
// live branch (a run being resumed).
func ownMerged(ctx context.Context, t *target.Target, main string, r ref.Ref, landed LandedLookup) string {
	if has, err := stack.HasLiveTaskBranch(ctx, main, r.ID, stack.TrackerFor(t).Landed); err != nil || has {
		return ""
	}

	name, _, err := stack.BranchName(ctx, t.Driver(), r, "", worktree.TitleLookup(t, r.Number))
	if err != nil {
		return ""
	}

	p, ok, err := landed(ctx, name)
	if err != nil || !ok || p.Status != forge.Merged {
		return ""
	}

	return p.URL
}
