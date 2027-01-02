package finish

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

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
	kids, err := doneSubtasks(ctx, in)
	if err != nil {
		return err
	}

	if len(kids) == 0 {
		return gone.err
	}

	note, _, err := closeDelivered(ctx, in, in.Task, childIDs(kids))
	if err != nil {
		return err
	}

	recordFinished(ctx, in.Main, FinishedEvent(in.Task.ID, in.Caller.by(), time.Now()))

	if err := render.WriteReport(
		w,
		[]render.Fact{render.TaskFact(ctx, w, in.Main, in.Task.Label())},
		append([]string{note}, parentsAbove(ctx, in, in.Task)...),
	); err != nil {
		return err
	}

	finishRecords(w, in, in.Branch)

	return nil
}

// doneSubtasks is the task's subtasks, none for a task that is no parent. A
// subtask not done is a refusal naming it.
func doneSubtasks(ctx context.Context, in FinishInput) ([]stack.ChildRow, error) {
	if in.Subtasks == nil {
		return nil, nil
	}

	kids, err := in.Subtasks(ctx, in.Task)
	if errors.Is(err, tasksource.ErrNoParentLink) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("%s: reading its subtasks: %w", in.Task.ID, err)
	}

	left, err := unfinishedSubtasks(ctx, in, kids, nil)
	if err != nil {
		return nil, err
	}

	if unfinished := left.all(); len(unfinished) > 0 {
		return nil, fmt.Errorf("%s has subtasks not finished: %s; it stays open",
			in.Task.ID, strings.Join(unfinished, ", "))
	}

	return kids, nil
}
