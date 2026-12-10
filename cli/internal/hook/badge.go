package hook

import (
	"context"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/state"
)

// badge applies the observations that settle what the model would otherwise
// report itself. It only fills in: a stop state, a named task or a phase the
// model moved past is never overridden, since an async hook can land late.
type badge struct {
	env     *Env
	session string
	cwd     string
}

// planningSteps and entryParts never name the leaf: the first load before a
// pipeline runs, the second inside an entry. Both come from the flow's step
// table, so a new or split step is classed where its file lands.
var (
	planningSteps = flow.StepsOf(flow.Planning)
	entryParts    = flow.StepsOf(flow.Part)
)

func (b badge) Observe(ctx context.Context, o observe.Observation) error {
	if b.session == "" {
		return nil
	}

	// the id and url lookups run git and read the project, so they happen
	// before the session's lock is taken, never while holding it
	issueID, url := "", ""

	switch o := o.(type) {
	case *observe.IssueCreated:
		issueID, url = o.ID, o.URL
		if issueID == "" && b.env.TaskID != nil {
			issueID = b.env.TaskID(ctx, b.cwd, o.URL)
		}

		if url == "" && issueID != "" && b.env.TaskURL != nil {
			url = b.env.TaskURL(ctx, b.cwd, issueID)
		}
	case *observe.TaskRead:
		if b.env.TaskURL != nil {
			url = b.env.TaskURL(ctx, b.cwd, o.ID)
		}
	}

	apply := func(r *state.Run, loaded bool) (bool, error) { return b.apply(o, issueID, url, r, loaded) }

	return state.Update(ctx, b.env.StateDir, b.session, hookLockWait, b.env.now(), apply)
}

// apply is one observation's change to the run, under the session's lock.
func (b badge) apply(o observe.Observation, issueID, url string, r *state.Run, loaded bool) (bool, error) {
	switch o := o.(type) {
	case *observe.PlanWritten:
		// the plan file is the plan step's output, so writing one marks plan
		// done unreported
		r.PlanWritten(o.Task)
	case *observe.StepStarted:
		// ship loads each pipeline step alone, right before it runs; a
		// catchup's turn loads its step inside ship's run, never as an entry
		if !loaded || r.Skill != "ship" || r.Turn != "" || len(o.Steps) != 1 ||
			slices.Contains(planningSteps, o.Steps[0]) || slices.Contains(entryParts, o.Steps[0]) ||
			(r.Ship != state.Upcoming && r.Ship != "running") {
			return false, nil
		}

		if err := r.Set("ship", "running", o.Steps[0]); err != nil {
			return false, err
		}
	case *observe.IssueCreated:
		// capture creating the task closes capture. The first issue (a
		// parent) wins over the subtasks created after it.
		if !loaded || r.Capture != "running" || r.Task != "" || issueID == "" {
			return false, nil
		}

		// the url comes from the create or the ledger, so it is the task's own
		if err := r.SetTask(issueID, "", url); err != nil {
			return false, err
		}

		if err := r.Set("capture", "done", ""); err != nil {
			return false, err
		}

		// a plan or ship run goes on to plan the task it just captured
		if plans(r.Skill) && r.Plan == state.Upcoming {
			return true, r.Set("plan", "running", "")
		}
	case *observe.TaskRead:
		return readTask(r, loaded, o.ID, url)
	default:
		return false, nil
	}

	return true, nil
}

// plans reports whether a skill's run goes on to write a plan.
func plans(skill string) bool { return skill == "plan" || skill == "ship" || skill == "debug" }

// readTask is a fetch reading the run's task: it opens a plan still to come
// and sets the url recorded for the task, never overriding a task the run
// has. While capture runs the run's task is the one it creates, so a read
// then (debug reading a related task) names nothing.
func readTask(r *state.Run, loaded bool, id, url string) (bool, error) {
	if !loaded || !plans(r.Skill) || r.Capture == "running" {
		return false, nil
	}

	changed := false

	if r.Task == "" || strings.EqualFold(r.Task, id) {
		if r.Task == "" {
			r.Task, changed = strings.ToUpper(id), true
		}

		// the url is the one recorded for the id, so it corrects a url a
		// model claimed from a link to another task
		if url != "" && r.URL != url {
			r.URL, changed = url, true
		}
	}

	if r.Plan == state.Upcoming {
		if err := r.Set("plan", "running", ""); err != nil {
			return false, err
		}

		changed = true
	}

	return changed, nil
}
