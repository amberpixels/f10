package start

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// MergedStart refuses a flow start with no suffix of a task whose own PR
// merged and which has no live branch here. The drive would number a new
// branch unasked, while the user may have meant to finish the task, and a
// typed suffix is the answer. It skips what ClosedSwitch skips.
func MergedStart(ctx context.Context, t *target.Target, a drivectl.DriveArgs) error {
	if a.Resume > 0 || a.Span || len(a.Answers) > 0 || os.Getenv(daemon.ResumeEnv) != "" {
		return nil
	}

	landed := LandedFor(t)
	if landed == nil {
		return nil
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	tr := stack.TrackerFor(t)

	return mergedCheck{
		resolve: tr.Resolve,
		live: func(ctx context.Context, id string) (bool, error) {
			return stack.HasLiveTaskBranch(ctx, main, id, tr.Landed)
		},
		branch: func(ctx context.Context, r ref.Ref) (string, error) {
			name, _, err := stack.BranchName(ctx, t.Driver(), r, "", worktree.TitleLookup(t, r.Number))

			return name, err
		},
		landed: landed,
	}.refuse(ctx, a.Tasks)
}

// mergedCheck is what MergedStart reads, each a func so a test answers it.
type mergedCheck struct {
	resolve func(context.Context, string) (ref.Ref, error)
	live    func(context.Context, string) (bool, error) // the task has a live branch here
	branch  func(context.Context, ref.Ref) (string, error)
	landed  LandedLookup
}

func (c mergedCheck) refuse(ctx context.Context, tokens []string) error {
	for _, token := range tokens {
		id, suffix := ref.SplitSuffix(strings.TrimSpace(token))
		if suffix != "" {
			continue
		}

		r, err := c.resolve(ctx, id)
		if err != nil {
			continue
		}

		lead := r.Head()
		if url := c.ownMerged(ctx, lead); url != "" {
			return ui.Refuse(
				ui.ExitDeclined,
				fmt.Sprintf(
					"run %s finish %s to close the task, or %s start %s-2 to open a follow-up PR on a new branch",
					edition.From(ctx).CLI(),
					lead.ID,
					edition.From(ctx).CLI(),
					lead.ID,
				),
				"%s's PR %s already merged",
				lead.ID,
				url,
			)
		}
	}

	return nil
}

// ownMerged is the url of the task's own merged request, read on the branch
// name a start would give it. It is "" when there is none, or when the task
// still has a live branch, which is a run being resumed.
func (c mergedCheck) ownMerged(ctx context.Context, r ref.Ref) string {
	if has, err := c.live(ctx, r.ID); err != nil || has {
		return ""
	}

	name, err := c.branch(ctx, r)
	if err != nil {
		return ""
	}

	p, ok, err := c.landed(ctx, name)
	if err != nil || !ok || p.Status != forge.Merged {
		return ""
	}

	return p.URL
}
