package stack

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
)

// A ChildRow is one open subtask. Rows come in tree order: a child whose
// After: base is a sibling follows that sibling one level deeper.
type ChildRow struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	URL      string   `json:"url,omitempty"`
	APIURL   string   `json:"api_url,omitempty"`
	State    string   `json:"state,omitempty"`
	Labels   []string `json:"labels"`
	Type     string   `json:"type,omitempty"` // the GitHub issue type's name
	After    string   `json:"after,omitempty"`
	Finished bool     `json:"finished"`
	Depth    int      `json:"depth"`

	Number int    `json:"-"`
	Suffix string `json:"-"` // a launched start's worktree suffix: the checkout read is that one
	Queued bool   `json:"-"` // a drive's cap holds it back
	Phase  string `json:"-"` // where its drive's record says it stands, a drivestore.Phase name
	// OnChecks: a waiting Phase holds finish on running checks, not on a base
	OnChecks bool `json:"-"`
	// Waits are a join's bases not yet merged, by its drive's record
	Waits []string `json:"-"`
	// WaitsPlan: its batch runs --plan, so Waits owe saved plans, not merges
	WaitsPlan bool `json:"-"`
	// Stated: State comes from the tracker, so an open one outranks a
	// ledger finish
	Stated bool `json:"-"`
	// Kind is the kind the task itself states, which wins over its labels
	Kind string `json:"-"`
	// Dropped: closed with nothing delivered, where the tracker says so
	Dropped bool `json:"-"`
}

// RawChildrenFor is the task's subtasks as the tracker holds them;
// ErrNoParentLink when it has no parent link to read.
func RawChildrenFor(ctx context.Context, t *target.Target, task ref.Ref) ([]tasksource.RawChild, error) {
	return tasksource.TasksFor(t).Children(ctx, task)
}

func ShapeChildren(
	ctx context.Context,
	tr Tracker,
	main string,
	raw []tasksource.RawChild,
	keepClosed bool,
) ([]ChildRow, error) {
	rows := []ChildRow{}

	for _, c := range raw {
		closed := tasksource.ClosedState(c.State)
		if closed && !keepClosed {
			continue
		}

		r, err := tr.Resolve(ctx, c.ID)
		if err != nil {
			return nil, fmt.Errorf("child %s: %w", c.ID, err)
		}

		row := ChildRow{
			ID:     r.ID,
			Title:  tr.titles.Strip(c.Title, r.ID, r.Number),
			URL:    c.URL,
			APIURL: c.APIURL,
			State:  c.State,
			Labels: c.Labels,
			Type:   c.Type,
			Stated: c.Stated,
			Kind:   c.Kind,

			Dropped: c.Dropped,
		}
		if row.Labels == nil {
			row.Labels = []string{}
		}

		row.Number, _ = strconv.Atoi(r.Number)

		if line := cmp.Or(c.After, hostops.AfterIn(c.Body)); line != "" {
			base, err := tr.Resolve(ctx, line)
			if err != nil {
				return nil, fmt.Errorf("%s's body says After: %s: %w", r.ID, line, err)
			}

			row.After = base.ID
		}

		if closed {
			row.Finished = true
			rows = append(rows, row)

			continue
		}

		branched, err := HasTaskBranch(ctx, main, r.ID)
		if err != nil {
			return nil, err
		}

		row.Finished = FinishedTask(tasksource.TaskInfo{Stated: row.Stated}, tr.Storage, r.ID, branched)
		rows = append(rows, row)
	}

	return ChildTree(rows), nil
}

// ChildTree orders rows under their After: base, siblings by number, else
// in the order given. Rows caught in a cycle come out at the top level, so
// the listing stays readable and drive refuses the cycle itself.
func ChildTree(rows []ChildRow) []ChildRow {
	sorted := slices.Clone(rows)
	slices.SortStableFunc(sorted, func(a, b ChildRow) int { return cmp.Compare(a.Number, b.Number) })

	ids := make(map[string]bool, len(sorted))
	for _, r := range sorted {
		ids[r.ID] = true
	}

	under := map[string][]ChildRow{}

	var roots []ChildRow

	for _, r := range sorted {
		if r.After != "" && r.After != r.ID && ids[r.After] {
			under[r.After] = append(under[r.After], r)
		} else {
			roots = append(roots, r)
		}
	}

	out := make([]ChildRow, 0, len(sorted))
	placed := map[string]bool{} // by id and suffix: two worktrees of a task are two rows

	var walk func(r ChildRow, depth int)
	walk = func(r ChildRow, depth int) {
		key := r.ID + "-" + strings.ToLower(r.Suffix)
		if placed[key] {
			return
		}

		placed[key] = true
		r.Depth = depth
		out = append(out, r)

		for _, c := range under[r.ID] {
			walk(c, depth+1)
		}
	}

	for _, r := range roots {
		walk(r, 0)
	}

	for _, r := range sorted {
		walk(r, 0)
	}

	return out
}
