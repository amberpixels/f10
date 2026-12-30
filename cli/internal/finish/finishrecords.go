package finish

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
)

// recordFinish writes the task's finish once its work landed, whatever the
// cleanup after it does. A merge found already done may be a rerun's, so it
// writes only when no finish since the PR opened is on record; an empty
// attempt at a task that landed before adds none, since that landing did.
// closes is leadCloses: a landing that leaves the lead open is marked a part.
func recordFinish(ctx context.Context, in FinishInput, d finishDecision, closes func() bool) {
	// an absorbed task is not finished: its bundle's merge finishes it
	if d.kind == landingLeftOpen || (d.kind == landingNothing && d.landedAt != "") || d.absorbed != "" {
		return
	}

	merged := d.kind == landingGone || (d.kind == landingPull && d.pull.Status == forge.Merged)

	var reason WontDo
	if d.kind == landingWontDo {
		reason = in.Flags.WontDo
	}

	// every member the landing closes is finished by it, not the lead alone
	ids := []string{in.Task.ID}
	if d.kind.landed() {
		for _, id := range finishingIDs(in, d) {
			if slices.Contains(in.Task.Riders(), id) && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}

	for _, id := range ids {
		if merged && finishedSince(ctx, in.Main, id, d.pull.CreatedAt) {
			continue
		}

		part := id == in.Task.ID && !closes()
		recordFinished(ctx, in.Main, finishedEvent(id, in.Caller.by(), reason, part, time.Now()))
	}
}

// recordFinished puts a finish's row in the ledger; a test swaps it.
var recordFinished = func(ctx context.Context, dir string, e ledger.Event) { ledger.Record(ctx, placed(ctx, dir, e)) }

// placed fills e's place from dir, keeping a branch the row already names.
func placed(ctx context.Context, dir string, e ledger.Event) ledger.Event {
	place := ledger.Where(ctx, dir)
	e.Project, e.ProjectLocal, e.Checkout = place.Project, place.ProjectLocal, place.Checkout
	e.Branch = cmp.Or(e.Branch, place.Branch)

	return e
}

// finishedSince reports a task_finished for id at or after since in dir's
// project. It keys on the PR's opening, not its merge: the merge time is the
// host's clock and the row the local one. A failed read is no row.
var finishedSince = func(ctx context.Context, dir, id string, since time.Time) bool {
	events, err := ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
		Project: ledger.Where(ctx, dir).Project, Kind: ledger.TaskFinished, Since: since,
	})
	if err != nil {
		return false
	}

	return slices.ContainsFunc(events, func(e ledger.Event) bool { return strings.EqualFold(e.FinishedTask(), id) })
}

// finishRecords marks the task finished in every stopped drive record that
// lists it, so f10 status --batches shows it finished with no rerun. A
// failure is a line, because the merge already landed.
func finishRecords(w io.Writer, in FinishInput, branch string) {
	if in.Root == "" {
		return
	}

	recs, err := drivestore.List(in.Root)
	if err != nil {
		fmt.Fprintf(w, "  marking batch records: %v\n", err)

		return
	}

	for _, rec := range recs {
		match := attemptRows(in, branch, rec.Tasks)
		if !slices.ContainsFunc(rec.Tasks, func(t drivestore.Task) bool { return !drivectl.RowDone(t) && match(t) }) {
			continue
		}

		if err := drivectl.MarkFinished(in.Root, rec.Number, match); err != nil {
			fmt.Fprintf(w, "  marking batch %d: %v\n", rec.Number, err)
		}
	}
}

// attemptRows matches the rows of the attempt finish acted on, since one
// attempt finished leaves the task's others alive. A bare finish, or one
// that found the lone <id>-* branch, types no suffix: the branch's ending
// names the attempt, the same way the branch index finds it.
func attemptRows(in FinishInput, branch string, rows []drivestore.Task) func(drivestore.Task) bool {
	ofTask := func(row string) (string, bool) {
		id, suffix := ref.SplitSuffix(row)

		return suffix, strings.EqualFold(id, in.Task.Label()) ||
			slices.ContainsFunc(in.Task.Members(), func(m string) bool { return strings.EqualFold(id, m) })
	}

	acted := in.Suffix
	if acted == "" {
		for _, t := range rows {
			if suffix, ok := ofTask(t.ID); ok && suffix != "" &&
				strings.HasSuffix(strings.ToLower(branch), "-"+strings.ToLower(suffix)) {
				acted = suffix
			}
		}
	}

	return func(t drivestore.Task) bool {
		suffix, ok := ofTask(t.ID)

		return ok && strings.EqualFold(suffix, acted)
	}
}

// checkLore runs only right before a merge lands (a merged request, --local
// and a spike's close merge nothing). An unreadable store is a reason; under
// block it is the error, before anything changed.
func checkLore(in FinishInput, merging bool) (string, error) {
	if in.LoreStore == nil || !merging {
		return "", nil
	}

	in.step("checking lore")

	var reasons string

	switch res, err := in.LoreStore.Check(in.loreChange()); {
	case err != nil:
		reasons = err.Error()
	case res.Pass():
		return "", nil
	default:
		reasons = strings.Join(res.Reasons, "; ")
	}

	if in.Gate == "block" {
		return "", fmt.Errorf(
			"lore check %s: %s (lore_gate: block): add the entries, or declare lore_gate: warn to merge anyway",
			in.loreChange(),
			reasons,
		)
	}

	return fmt.Sprintf("lore check %s: %s (lore_gate: warn): merged anyway", in.loreChange(), reasons), nil
}

// loreChange is the change the merge closes; a FinishInput built without
// finish (a test, mergeBody alone) reads the task id.
func (in FinishInput) loreChange() string {
	return cmp.Or(in.Change, in.Task.ID)
}
