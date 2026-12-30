package drive

import (
	"context"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
)

// A RunsAgain reports whether the task of a batch's row, an id as typed, runs
// again since a time: its batch's halt is then no longer where it stands.
type RunsAgain func(row string, since time.Time) bool

// RunsAgainIn is RunsAgain over the live runs in main's worktrees, every
// edition's. They are read once, at the first row that asks.
func RunsAgainIn(ctx context.Context, main string) RunsAgain {
	type run struct {
		*state.Run

		branch string
	}

	var runs []run

	read := false
	load := func() {
		read = true

		wts, err := gitx.Worktrees(ctx, main)
		if err != nil {
			return
		}

		for _, d := range state.Dirs() {
			live, _ := state.List(d.Dir, time.Now(), state.TTL()) // unread runs leave the halt standing
			for _, r := range live {
				for _, wt := range wts {
					if r.Root != "" && gitx.SamePath(r.Root, wt.Path) {
						runs = append(runs, run{Run: r, branch: wt.Branch})

						break
					}
				}
			}
		}
	}

	return func(row string, since time.Time) bool {
		if since.IsZero() {
			return false
		}

		if !read {
			load()
		}

		id, suffix := ref.SplitSuffix(row)
		lead, _, _ := strings.Cut(id, ref.Separator)

		var newest *state.Run

		for _, r := range runs {
			if !strings.EqualFold(r.Task, lead) || suffix != "" && !stack.HasSuffix(r.branch, suffix) {
				continue
			}

			if newest == nil || r.Updated.After(newest.Updated) {
				newest = r.Run
			}
		}

		return newest.RunsAgain(since)
	}
}

// again asks f about t's halt; a nil f knows of no run.
func (f RunsAgain) again(row string, halted time.Time) bool { return f != nil && f(row, halted) }
