package statusview

import (
	"context"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/layout"
)

// UserRead clears the finished-batch notices of the project at cwd from the
// status line, once the user read its status. Only a read in the main
// checkout counts, because a task's worktree holds a driven agent, whose
// status calls say nothing about what the user saw. Halts stay.
func UserRead(ctx context.Context, cwd string) {
	lay := layout.Locate(ctx, cwd)
	if lay.MainRoot == "" || lay.CheckoutRoot != lay.MainRoot || lay.StorageRoot == "" {
		return
	}

	asks.ClearDoneNotices(asks.Dir(ctx), lay.StorageRoot.Path())
}
