package statusview

import (
	"cmp"
	"context"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// LaunchesHead heads the tree of what this session launched.
const LaunchesHead = "launched here"

// dropRows leaves out the rows drop picks, in tree order: what hung under a
// dropped row moves up to its level.
func dropRows(rows []TaskRow, drop func(TaskRow) bool) []TaskRow {
	var (
		out []TaskRow
		cut []int // the depths of the dropped rows above this one
	)

	for _, r := range rows {
		for len(cut) > 0 && cut[len(cut)-1] >= r.Depth {
			cut = cut[:len(cut)-1]
		}

		if drop(r) {
			cut = append(cut, r.Depth)

			continue
		}

		r.Depth -= len(cut)
		out = append(out, r)
	}

	return out
}

// launchKids is the session's launches as rows, nested under their bases
// as a parent's children are. A finished task is left out, and so is the
// session run's own task, which may be the parent the launches split.
func launchKids(ctx context.Context, warn io.Writer, t *target.Target, sid string) []stack.ChildRow {
	launches, err := state.Launches(state.Dir(ctx), sid)
	if err != nil {
		ui.Warnf(warn, "reading this session's launches: %v", err)
	}

	if len(launches) == 0 {
		return nil
	}

	// a start's task has a branch from the start: none left is done with
	type token struct {
		text    string
		after   string   // the base the drive recorded
		waits   []string // a join's bases the drive's record has not seen finish
		plans   bool     // its batch runs --plan, so the join waits for plans
		started bool
		queued  bool
		phase   string
		checks  bool
		done    bool // the drive's own record says finished
		waiting bool // the drive has not opened it yet
	}

	var tokens []token

	for _, l := range launches {
		switch l.Kind {
		case state.LaunchStart:
			tokens = append(tokens, token{text: l.Value, started: true})
		case state.LaunchDrive:
			root := t.Layout.StorageRoot.Path()
			tasks, unopened, planOnly := driveTasks(root, l.Value)
			planned := drivectl.JoinPlanned(planOnly, root)

			for i, task := range tasks {
				waits := drivectl.JoinWaits(task, tasks, planned)
				if !unopened[i] {
					waits = nil
				}

				tokens = append(
					tokens,
					token{
						text:    task.ID,
						after:   task.After,
						waits:   waits,
						plans:   planned != nil,
						queued:  task.Queued,
						phase:   task.Phase,
						checks:  task.Checks != "",
						done:    drivectl.RowDone(task),
						waiting: unopened[i],
					},
				)
			}
		}
	}

	var (
		kids []stack.ChildRow
		refs []ref.Ref
	)

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	root := stack.TrackerFor(t).Storage
	bases := map[string]string{} // siblings share a base: resolve it once

	// live is every task a drive has yet to open: a base among them is not
	// finished, whatever its archive holds
	live := map[string]bool{}
	for _, tok := range tokens {
		if tok.waiting && !tok.done {
			id, _ := ref.SplitSuffix(tok.text)
			live[strings.ToUpper(id)] = true
		}
	}

	for _, tok := range tokens {
		id, suffix := ref.SplitSuffix(tok.text)

		r, err := t.Reference(ctx, id)
		if err != nil {
			continue
		}

		r = r.Head()
		k := stack.ChildRow{
			ID: r.ID, Suffix: suffix, Queued: tok.queued, Phase: tok.phase, OnChecks: tok.checks, Waits: tok.waits,
			WaitsPlan: tok.plans,
		}

		if slices.ContainsFunc(
			kids,
			func(o stack.ChildRow) bool { return o.ID == k.ID && strings.EqualFold(o.Suffix, k.Suffix) },
		) {
			continue
		}

		// a finished task reads nothing further: its row would only drop. A
		// task its drive has not opened yet is the drive's to judge, since
		// status asks no tracker and its archived plan is an earlier PR's
		branched, err := stack.HasTaskBranch(ctx, main, r.ID)
		if tok.done || err == nil && (tok.started && !branched ||
			!tok.waiting && stack.FinishedTask(tasksource.TaskInfo{}, root, r.ID, branched)) {
			continue
		}

		k.After = launchBase(ctx, t, main, r.ID, suffix, tok.after, branched, bases, live)
		kids = append(kids, k)
		refs = append(refs, r)
	}

	// titles from the ledger, the tracker only on a miss: the typed status
	// answers inside a hook with a short timeout, and a row with no title
	// still reads, so a failed lookup says nothing
	known := TaskRefsFor(t, ctx, refs, false, false, io.Discard)
	for i := range kids {
		kids[i].Title, kids[i].URL = tasktitle.Clean(known[kids[i].ID].Title, kids[i].ID), known[kids[i].ID].URL
	}

	return stack.ChildTree(kids)
}

// launchBase is the base a launched task waits on, as an id: its branch's
// recorded one, else the one its drive recorded, "" once that base finished.
// seen holds each base as written against its answer.
func launchBase(
	ctx context.Context,
	t *target.Target,
	main, id, suffix, recorded string,
	branched bool,
	seen map[string]string,
	live map[string]bool,
) string {
	base := recorded
	if branched {
		if x, err := stack.LoadBranchIndex(ctx, main); err == nil {
			if b, err := x.Find(ctx, "", id, suffix, stack.PolicyLocal); err == nil && b.Name != "" {
				base = cmp.Or(branchmeta.Out(ctx, main, b.Name, branchmeta.After), base)
			}
		}
	}

	if base == "" {
		return ""
	}

	if out, ok := seen[base]; ok {
		return out
	}

	out := ""
	if r, err := t.Reference(ctx, base); err == nil {
		out = r.Head().ID

		has, err := stack.HasTaskBranch(ctx, main, out)
		if err != nil || !live[strings.ToUpper(out)] &&
			stack.FinishedTask(tasksource.TaskInfo{}, stack.TrackerFor(t).Storage, out, has) {
			out = ""
		}
	}

	seen[base] = out

	return out
}

// driveTasks is drive n's tasks as typed, none once the drive is done or
// cancelled, or its record is gone. Queued, parked and waiting hold only
// while the driver runs: a stopped drive holds no task back. unopened says,
// per task, that the drive never opened it, read before that reset.
func driveTasks(root, n string) ([]drivestore.Task, []bool, bool) {
	num, err := strconv.Atoi(n)
	if err != nil {
		return nil, nil, false
	}

	d, ok := drivestore.ActiveOne(root, num)
	if !ok {
		return nil, nil, false
	}

	unopened := make([]bool, len(d.Tasks))
	for i, task := range d.Tasks {
		unopened[i] = task.Phase == drivestore.PhasePending || task.Phase == drivestore.PhaseQueued
	}

	if !d.Running {
		for i := range d.Tasks {
			d.Tasks[i].Queued, d.Tasks[i].Phase = false, ""
		}
	}

	return d.Tasks, unopened, drivectl.PlanOnly(d.Record)
}
