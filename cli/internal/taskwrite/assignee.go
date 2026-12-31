package taskwrite

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// DefaultAssignee is who tracker.create gives a new task to, in the
// tracker's own name for them, "" when it names no one.
func DefaultAssignee(ctx context.Context, t *target.Target) (string, error) {
	who := t.Effective.CreateAssignee
	if strings.EqualFold(who, facts.AssigneeMe) {
		return tasksource.Me(ctx, t)
	}

	return who, nil
}

// assignDefault gives the created task r to tracker.create's assignee. It is
// a write of its own, after the task exists, so a failure is a warning and
// never loses the task.
func assignDefault(ctx context.Context, warn io.Writer, t *target.Target, r ref.Ref) {
	who, err := DefaultAssignee(ctx, t)
	if err == nil && who != "" {
		err = tasksource.Assign(ctx, t, r, who)
	}

	switch {
	case errors.Is(err, tasksource.ErrUnconfirmed):
		ui.Warnf(warn, "%s was created, but its assignee %s is %v; check it on the tracker", r.ID, who, err)
	case err != nil:
		ui.Warnf(warn, "%s was created, but it has no assignee: %v; set it by hand", r.ID, err)
	}
}
