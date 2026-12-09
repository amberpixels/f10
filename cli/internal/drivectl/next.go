package drivectl

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

// NamesOf are the ids a token may be held under: as typed, then the id it
// resolves to and its bundle's members.
func NamesOf(ctx context.Context, t *target.Target, token string) []string {
	names := []string{token}

	if r, err := t.Reference(ctx, token); err == nil {
		names = append(names, r.ID, r.Head().ID)
		names = append(names, r.Members()...)
	}

	return slices.Compact(names)
}

// NextLine is the line a driven ship that f10 finishes ends its report
// with. pr is the task's PR number, 0 for none.
func NextLine(ctx context.Context, t *target.Target, token string, pr int) string {
	return nextLine(t.Layout.StorageRoot.Path(), token, NamesOf(ctx, t, token), pr)
}

// nextLine reads the records here, never through the daemon, because a
// daemon that cannot see the records would let the line promise a finish
// nobody runs. The promise needs a running batch with the task's row open.
func nextLine(root, token string, names []string, pr int) string {
	e := edition.Process()
	finish := nextaction.Land.For(e, token)

	l, ok := drivestore.Live{}, false
	for _, id := range names {
		if l, ok = drivestore.Holding(root, id); ok {
			break
		}
	}

	if !ok {
		return "Next: no running batch holds this task, so nothing finishes it by itself: run " +
			finish + " to land it."
	}

	if !l.Running {
		return fmt.Sprintf(
			"Next: batch %d is stopped, so nothing finishes this task until it runs again: run %s, or %s to land it now.",
			l.Number,
			nextaction.Resume.For(e, cmp.Or(l.Name(root), l.Lead())),
			finish,
		)
	}

	for _, id := range names {
		if i := drivestore.HolderOf(l.Tasks, id); i >= 0 {
			if out := l.Tasks[i].Outcome; out != nil {
				return fmt.Sprintf(
					"Next: batch %d halted this task (%s), so nothing finishes it by itself: run %s to land it.",
					l.Number, out.Row, finish,
				)
			}

			break
		}
	}

	switch {
	case pr > 0:
		return fmt.Sprintf("Next: the daemon merges #%d and removes this worktree; nothing to do here.", pr)
	case isFile(storage.Root(root).Spike(token)):
		return "Next: the daemon closes the spike and removes this worktree; nothing to do here."
	}

	return "Next: the daemon finishes " + token + " and removes this worktree; nothing to do here."
}

func isFile(path string) bool {
	fi, err := os.Stat(path)

	return err == nil && fi.Mode().IsRegular()
}
