package finish

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/tasksource"
)

// A goneError is a checkout a finish that stopped halfway left: no branch,
// or a branch with no worktree.
type goneError struct {
	err    error
	branch string // "" for no branch
}

func (e goneError) Error() string { return e.err.Error() }

func (e goneError) Unwrap() error { return e.err }

// finishBranchless ends a task with no branch here: already finished when
// its plan is archived, else a parent its subtasks delivered.
func finishBranchless(ctx context.Context, w io.Writer, in FinishInput, gone goneError) error {
	if !in.Storage.PlanArchived(in.Task.ID) {
		return finishParent(ctx, w, in, gone)
	}

	if err := render.WriteReport(w, []render.Fact{render.TaskFact(ctx, w, in.Main, in.Task.Label())},
		[]string{in.Task.ID + " has no branch and its plan is archived: already finished"}); err != nil {
		return err
	}

	finishRecords(w, in, in.Branch)

	return nil
}

// finishParent closes a parent its subtasks delivered: it never had a branch
// or a plan of its own, so every subtask closed and branchless is the proof.
// A task with no subtasks keeps the refusal.
func finishParent(ctx context.Context, w io.Writer, in FinishInput, gone goneError) error {
	if in.Subtasks == nil {
		return gone.err
	}

	kids, err := in.Subtasks(ctx, in.Task)
	if errors.Is(err, tasksource.ErrNoParentLink) || (err == nil && len(kids) == 0) {
		return gone.err
	}

	if err != nil {
		return fmt.Errorf("%s: reading its subtasks: %w", in.Task.ID, err)
	}

	var (
		unfinished, ids []string
		x               *stack.BranchIndex // read once, at the first closed subtask
	)

	for _, k := range kids {
		ids = append(ids, k.ID)

		// a tracker with no state leaves drive to count an archived plan as
		// finished, so the refusal says only the row disagrees
		if !tasksource.ClosedState(k.State) {
			reason := k.ID + " is open"
			if k.Finished {
				reason += " in the tracker though its plan is archived"
			}

			unfinished = append(unfinished, reason)

			continue
		}

		// a tracking ref the host deleted but this clone never pruned counts too,
		// so the ref is named for the user to prune
		if x == nil {
			if x, err = stack.LoadBranchIndex(ctx, in.Main); err != nil {
				return err
			}
		}

		branch, err := x.Any(ctx, k.ID)
		if err != nil {
			return err
		}

		if branch != "" {
			unfinished = append(unfinished, k.ID+" still has branch "+branch)
		}
	}

	if len(unfinished) > 0 {
		return fmt.Errorf("%s has subtasks not finished: %s; it stays open", in.Task.ID, strings.Join(unfinished, ", "))
	}

	note := "closed: delivered by " + strings.Join(ids, ", ")

	switch {
	case in.CloseTask != nil:
		in.step("closing " + in.Task.ID)

		if err := in.CloseTask(ctx, in.Task); err != nil {
			return fmt.Errorf("closing %s: %w", in.Task.ID, err)
		}
	case in.Finished != nil:
		in.step("marking " + in.Task.ID + " finished")

		if err := in.Finished(ctx, in.Task); err != nil {
			return fmt.Errorf("marking %s finished on the tracker: %w", in.Task.ID, err)
		}

		note = "marked finished: delivered by " + strings.Join(ids, ", ")
	default:
		note = "every subtask is done (" + strings.Join(ids, ", ") + "), and the tracker is not the host: close " +
			in.Task.ID + " there"
	}

	if err := render.WriteReport(
		w,
		[]render.Fact{render.TaskFact(ctx, w, in.Main, in.Task.Label())},
		[]string{note},
	); err != nil {
		return err
	}

	finishRecords(w, in, in.Branch)

	return nil
}
