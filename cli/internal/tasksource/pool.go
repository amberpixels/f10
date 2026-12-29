package tasksource

import (
	"context"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// pooler is a source that can list every open task in given statuses, past
// its list's first page.
type pooler interface {
	InStatus(ctx context.Context, statuses []string, limit int) ([]hostops.Row, error)
}

// InStatus is the tracker's open tasks in one of statuses, limit at most,
// each with its parent and the tasks its body names in the project's id
// format. No status asks for every open task. A source with no such read
// gives its list filtered, which is its first page. The transient tasks are
// left out: the tracker never hears of them.
func InStatus(ctx context.Context, t *target.Target, statuses []string, limit int) ([]hostops.Row, error) {
	src := TrackerFor(t)

	var (
		rows []hostops.Row
		err  error
	)

	if p, ok := src.(pooler); ok {
		rows, err = p.InStatus(ctx, statuses, limit)
	} else {
		rows, err = src.List(ctx, limit)
		rows = inStatuses(rows, statuses)
	}

	if err != nil {
		return nil, err
	}

	return hostops.SettleLinks(rows, t.Effective.IDPrefix, t.HostIssues()), nil
}

// inStatuses keeps the rows whose status is one of statuses, case ignored,
// and every row with none named.
func inStatuses(rows []hostops.Row, statuses []string) []hostops.Row {
	if len(statuses) == 0 {
		return rows
	}

	return slices.DeleteFunc(slices.Clone(rows), func(r hostops.Row) bool {
		return !slices.ContainsFunc(statuses, func(s string) bool {
			return strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(r.Status))
		})
	})
}

// InStatus reads every open issue, whatever statuses names: one paged read
// gives each issue's status, and the caller keeps the ones it wants.
func (s HostSource) InStatus(ctx context.Context, _ []string, limit int) ([]hostops.Row, error) {
	return s.h.OpenIssues(ctx, s.t.Effective.IDPrefix, s.t.Effective.PriorityLabels, limit)
}

// InStatus asks the driver's in-status verb. With no status to ask for it
// declines, as a driver without the verb does.
func (s driverSource) InStatus(ctx context.Context, statuses []string, _ int) ([]hostops.Row, error) {
	if len(statuses) == 0 {
		return nil, trackerdriver.ErrUnsupported
	}

	return s.rows(ctx, "in-status", trackerdriver.VerbInStatus, statuses...)
}

// InStatus asks the driver, then its list filtered by status, and the rest
// only when the driver declines both.
func (s FallbackSource) InStatus(ctx context.Context, statuses []string, limit int) ([]hostops.Row, error) {
	rows, err := s.first.InStatus(ctx, statuses, limit)
	if !declined(err) {
		return rows, err
	}

	rows, err = s.first.List(ctx, limit)
	if !declined(err) {
		return inStatuses(rows, statuses), err
	}

	if p, ok := s.Rest.(pooler); ok {
		return p.InStatus(ctx, statuses, limit)
	}

	rows, err = s.Rest.List(ctx, limit)

	return inStatuses(rows, statuses), err
}
