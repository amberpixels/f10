package asks

import (
	"os"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/state"
)

// CloseGone closes the open ask a with no answer, because nobody is left to
// take one. It moves through claims/ as a claim does, so an answer that lands
// meanwhile wins, and a newer ask under the key stays. The ledger's row tells
// an open page of it, and the history gets nothing.
func CloseGone(dir string, a Ask, now time.Time) bool {
	key := a.Key()

	held, err := hold(dir, key)
	if err != nil {
		return false
	}

	cur, err := read(held)
	if err != nil || !cur.AskedAt.Equal(a.AskedAt) {
		_ = os.Rename(held, openPath(dir, key))

		return false
	}

	_ = os.Remove(held)

	cur.By, cur.AnsweredAt = ByGone, now
	recordAnswered(editionOf(dir), *cur)

	return true
}

// CloseTasks closes the open asks of tasks in the project at root, once they
// are finished.
func CloseTasks(dir, root string, tasks []string, now time.Time) {
	for _, id := range tasks {
		if a, err := read(openPath(dir, Key(root, id))); err == nil {
			CloseGone(dir, *a, now)
		}
	}
}

// A Pane says whether the pane an ask came from is still there. known is
// false where the agent host cannot tell.
type Pane func(a Ask) (exists, known bool)

// Settle closes the open asks of the project at root, every project's when
// empty, that no answer can reach any more. runs are every run on record: one
// that waits on a question reports nothing, so its age says nothing.
func Settle(dir, root string, runs []*state.Run, pane Pane, now time.Time) []Ask {
	open, _ := OpenIn(dir, root)

	var closed []Ask

	for _, a := range open {
		if gone(a, runs, pane) && CloseGone(dir, a, now) {
			closed = append(closed, a)
		}
	}

	return closed
}

// gone reports an open ask whose agent went on without an answer, or is no
// longer there. A batch can still take an answer with no run left, and
// finish's own question is never a run's.
func gone(a Ask, runs []*state.Run, pane Pane) bool {
	if a.Skill == "finish" || a.Worktree == "" {
		return false
	}

	held, moved := false, false

	for _, r := range runs {
		if r.Root == "" || !gitx.SamePath(r.Root, a.Worktree) {
			continue
		}

		switch {
		case r.Ask != "" && (r.AskAt.Equal(a.AskedAt) || strings.TrimSpace(r.Ask) == a.Text):
			held = true
		// another session in the worktree says nothing of the one that asked
		case a.Session != "" && r.Session == a.Session && r.Updated.After(a.AskedAt):
			moved = true
		}
	}

	switch {
	case !held && moved:
		return true
	case a.Drive > 0:
		return false
	}

	if exists, known := pane(a); known {
		return !exists
	}

	return !held
}
