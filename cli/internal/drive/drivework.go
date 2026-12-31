package drive

import (
	"cmp"
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/state"
)

// How a step ended, as its ledger row says. Only an ok one tells how long
// such a step takes.
const (
	workStarted = "started"
	workOK      = "ok"
	workRed     = "red"
	workFailed  = "failed"
	workLeft    = "left"
)

// begin records the step r is at from now, in place of any it was at. The
// step it is already at keeps its start, since a wait for CI is read again on
// every tick. w.Since is set only where the step began before now.
func (in *DriveInput) begin(ctx context.Context, r *DriveRun, w drivestore.Work) {
	if cur := r.work; cur != nil && cur.Step == w.Step && cur.Agent == w.Agent && cur.On == w.On && cur.Head == w.Head {
		moved := false

		// the host may name the checks' start only once they are registered
		if !r.workTimed && !w.Since.IsZero() {
			cur.Since, r.workTimed, moved = w.Since, true, true
		}

		// the check to look at is one still running
		if w.Look != "" && w.Look != cur.Look {
			cur.Look, moved = w.Look, true
		}

		if moved {
			in.keepWork(r)
		}

		return
	}

	in.finishWork(ctx, r, workLeft)

	// a wait whose start nobody knows is shown from now, and measures nothing
	r.workTimed = w.Step != drivestore.StepCI || !w.Since.IsZero()

	if w.Since.IsZero() {
		w.Since = in.Now()
	}

	if driveStep(w) {
		w.SlowAfter = slowAfter(w.Step, in.stepTimes(ctx, w.Step))
	}

	r.work = &w
	in.keepWork(r)
	in.recordWork(ctx, r, w, workStarted, 0)
}

// finishWork clears the step r is at, how it ended going to the ledger.
func (in *DriveInput) finishWork(ctx context.Context, r *DriveRun, how string) {
	w := r.work
	if w == nil {
		return
	}

	r.work = nil
	in.keepWork(r)

	took := time.Duration(0)
	if how == workOK && r.workTimed {
		took = in.Now().Sub(w.Since)
	}

	in.recordWork(ctx, r, *w, how, took)
}

// during runs one step that ends before it returns, cleared however it does.
func (in *DriveInput) during(ctx context.Context, r *DriveRun, w drivestore.Work, run func() (string, error)) error {
	in.begin(ctx, r, w)

	how := workFailed
	defer func() { in.finishWork(ctx, r, how) }()

	ended, err := run()
	if err == nil {
		how = ended
	}

	return err
}

// at reports r at a step.
func (r *DriveRun) at(step string) bool { return r.work != nil && r.work.Step == step }

func (in *DriveInput) keepWork(r *DriveRun) {
	var w *drivestore.Work

	if r.work != nil {
		saved := *r.work
		w = &saved
	}

	in.saveTask(r, func(t *drivestore.Task) { t.Work = w })
}

// driveStep is a step the drive itself takes, which is timed.
func driveStep(w drivestore.Work) bool {
	return !w.Agent && slices.Contains([]string{
		drivestore.StepIntegrate, drivestore.StepTest, drivestore.StepPush, drivestore.StepReady,
		drivestore.StepCI, drivestore.StepMerge, drivestore.StepCleanup,
	}, w.Step)
}

func (in *DriveInput) recordWork(ctx context.Context, r *DriveRun, w drivestore.Work, how string, took time.Duration) {
	if in.Record == nil || in.Rec == nil || !driveStep(w) {
		return
	}

	e := ledger.MustEvent(ledger.BatchStep, &ledger.BatchStepPayload{
		Batch: int32(in.Rec.Number), Step: w.Step, State: how, //nolint:gosec // a batch number
		Seconds: int32(took.Seconds()),
	})
	e.At, e.Task, e.Source = in.Now(), r.Task.Ref.Head().ID, ledger.Observed
	// main, since a finish removes the worktree under its last step
	in.Record(ctx, in.Main, e)
}

func (in *DriveInput) stepTimes(ctx context.Context, step string) []time.Duration {
	if in.StepTimes == nil {
		return nil
	}

	return in.StepTimes(ctx, step)
}

// The rule for a slow step: over twice what the project's latest ones took,
// and a fixed time until enough of them are known.
const (
	slowRuns  = 10 // how many are read
	slowKnown = 3  // how many it takes to go by them
	slowFloor = 5 * time.Minute
	slowLong  = 15 * time.Minute // for tests and CI
	slowShort = 3 * time.Minute  // for the rest
)

// slowAfter is how long a step may take before it counts as slow, from how
// long the latest ones took.
func slowAfter(step string, took []time.Duration) time.Duration {
	if len(took) < slowKnown {
		if step == drivestore.StepTest || step == drivestore.StepCI {
			return slowLong
		}

		return slowShort
	}

	took = slices.Sorted(slices.Values(took))

	return max(2*took[len(took)/2], slowFloor)
}

// LedgerStepTimes reads how long the latest runs of a step took in main's
// project, those that ended well and whose start was known.
func LedgerStepTimes(main string) func(ctx context.Context, step string) []time.Duration {
	return func(ctx context.Context, step string) []time.Duration {
		events, err := ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
			Project: ledger.Where(ctx, main).Project, Kind: ledger.BatchStep,
		})
		if err != nil {
			return nil // the fixed time stands in
		}

		var took []time.Duration

		for _, e := range slices.Backward(events) {
			p, err := ledger.Decode[*ledger.BatchStepPayload](e)
			if err != nil || p.GetStep() != step || p.GetState() != workOK || p.GetSeconds() <= 0 {
				continue
			}

			if took = append(took, time.Duration(p.GetSeconds())*time.Second); len(took) == slowRuns {
				break
			}
		}

		return took
	}
}

// showWork leaves the status line in r's checkout what the record says, as a
// file it reads with no call to the daemon. Every record write passes here, so
// the two never part. An agent's own step shows in its pane already.
func (in *DriveInput) showWork(r *DriveRun, t *drivestore.Task) {
	if in.StateDir == "" || r.O.Path == "" {
		return
	}

	// resolved while the checkout is there: finish removes it before the file
	if r.shownIn == "" || r.shownFor != r.O.Path {
		r.shownFor, r.shownIn = r.O.Path, state.WorkPath(in.StateDir, gitx.Resolved(r.O.Path))
	}

	var line state.WorkLine

	if d, ok := t.Doing(); ok && d.By != drivestore.ByAgent && r.opened() {
		line = state.WorkLine{PID: os.Getpid(), Since: d.Since, SlowAt: d.SlowAt, Text: d.Text}
	}

	if line == r.shown {
		return
	}

	r.shown = line
	_ = state.WriteWork(r.shownIn, line) // a view only: the record has it
}

// hideWork takes r's line off the status line, for a drive on its way out.
func (*DriveInput) hideWork(r *DriveRun) {
	if r.shownIn != "" && r.shown != (state.WorkLine{}) {
		r.shown = state.WorkLine{}
		_ = state.WriteWork(r.shownIn, r.shown)
	}
}

// catchupOnto is the base a catchup brings in, as its record names it.
func (r *DriveRun) catchupOnto() string {
	if r.LastCatchup == nil {
		return ""
	}

	return r.LastCatchup.Base
}

// testWork is the tests after a catchup: before the push where origin has the
// branch, since that push is what they hold back.
func (r *DriveRun) testWork(agent bool, look string) drivestore.Work {
	on := ""
	if c := r.LastCatchup; c != nil && c.Origin != "" {
		on = "the push"
	}

	return drivestore.Work{Step: drivestore.StepTest, Agent: agent, On: on, Look: look}
}

// ciWork is the wait for the checks on a head, timed from their own start.
func ciWork(hc forge.HeadChecks, url string) drivestore.Work {
	look := url
	for _, c := range hc.Running {
		if c.URL != "" {
			look = c.URL

			break
		}
	}

	return drivestore.Work{Step: drivestore.StepCI, Head: hc.SHA, Look: look, Since: hc.Started}
}

// signOffWords is who has to accept what, after the words waiting for.
func signOffWords(owed []finish.OwedSignOff) string {
	out := make([]string, 0, len(owed))
	for _, o := range owed {
		out = append(out, cmp.Or(o.Who, "someone")+" to accept "+o.Task)
	}

	return strings.Join(out, ", ")
}
