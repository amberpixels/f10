package stack

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
)

// CheckGuard refuses an entry ship's guard never runs before.
func CheckGuard(step string) error {
	if step != "" && !slices.Contains(flow.Guarded, step) {
		return fmt.Errorf("--guard %q: want implement, pr or judge", step)
	}

	return nil
}

// Guard decides a catchup of the branch checked out at root: ship's guard
// before step, or with step "" one asked for by name. Everything resolves
// from root, never the process cwd. The warning names a failed fetch, which
// the decision went on without.
func Guard(ctx context.Context, root, step string, fetch bool) (CatchupPlan, string, error) {
	if err := CheckGuard(step); err != nil {
		return CatchupPlan{}, "", err
	}

	t, err := target.At(ctx, root, false, "catchup")
	if err != nil {
		return CatchupPlan{}, "", err
	}

	in := CatchupPolicyFor(t)
	in.Dir = t.Layout.CheckoutRoot
	in.Main = cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	in.Guard = step
	in.ShipStopped = ShipStopped(ctx)

	var warning string

	if fetch {
		if err := gitx.Fetch(ctx, in.Main); err != nil {
			warning = fmt.Sprintf("fetching origin failed, deciding on the refs at hand: %v", err)
		}
	}

	plan, err := ResolveCatchup(ctx, in)

	return plan, warning, err
}

// ShipStopped reads this session's ship status. No session or no run file
// is a ship that never stopped.
func ShipStopped(ctx context.Context) bool {
	session := state.Session()
	if session == "" {
		return false
	}

	r, err := state.Load(state.Path(state.Dir(ctx), session))
	if err != nil || r == nil {
		return false
	}

	s := r.Status("ship")

	return s == "failed" || s == "partial"
}
