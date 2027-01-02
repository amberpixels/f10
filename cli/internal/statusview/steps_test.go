package statusview

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/state"
)

var wholeFlow = flow.Of([]string{
	"plan", "judge", "implement", "pr", "review:local", "judge", "cleanup", "pr", "finish",
})

func shipRun(t *testing.T, at int, status, unit string) *state.Run {
	t.Helper()

	r := state.Fresh("s1")
	if err := r.SetPipeline(wholeFlow.Ship().Written()); err != nil {
		t.Fatal(err)
	}

	r.SetRoad(wholeFlow)
	r.Task, r.Capture, r.Plan, r.Ship = "FT-1", "prior", "done", status
	r.At, r.Leaf, r.Unit = at, r.Pipeline[at-1], unit

	return r
}

func stepsOf(in gateInput) []flowStep {
	in.Task, in.Now = "FT-1", time.Now()

	return flowSteps(in, taskGates(context.Background(), in))
}

func states(steps []flowStep) string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.State
	}

	return strings.Join(out, " ")
}

// One run has one step and one count, wherever somebody looks at it.
func TestEverySurfaceSaysTheSameStep(t *testing.T) {
	planning := state.Fresh("s1")
	planning.Plan = "running"
	planning.RecordRoad(wholeFlow)

	for name, c := range map[string]struct {
		run  *state.Run
		at   int
		want string // what a running run does, or the step a stopped one is on
	}{
		"the plan phase":   {planning, 1, "planning (1 of 9)"},
		"the plan judge":   {shipRun(t, 1, "running", "step"), 2, "judging the plan (2 of 9)"},
		"the build":        {shipRun(t, 2, "running", "step"), 3, "building (3 of 9)"},
		"a review's fixes": {shipRun(t, 4, "running", "resolve"), 5, "settling the findings (5 of 9)"},
		"the change judge": {shipRun(t, 5, "running", "step"), 6, "judging the change (6 of 9)"},
		"the second pr":    {shipRun(t, 7, "running", "step"), 8, "updating the PR (8 of 9)"},
		"a stopped run":    {shipRun(t, 5, "blocked", "step"), 6, "Judge the change (6 of 9)"},
	} {
		t.Run(name, func(t *testing.T) {
			running := c.run.Running()

			steps := stepsOf(gateInput{Run: c.run})
			if now := slices.IndexFunc(steps, func(s flowStep) bool {
				return s.State == gateRunning || state.Stopped(s.State)
			}); now != c.at-1 || len(steps) != 9 {
				t.Fatalf("the list stands at %d of %d, want %d of 9: %s", now+1, len(steps), c.at, states(steps))
			}

			if doing := state.Inline(
				steps[c.at-1].Doing,
			); running &&
				fmt.Sprintf("%s (%d of 9)", doing, c.at) != c.want {
				t.Errorf("the list says %q, want %q", doing, c.want)
			}

			rep := runsReport([]*state.Run{c.run}, [][]gate{nil}, [][]flowStep{steps}, nil, false, "")
			if r := rep.Runs[0]; r.StepAt != c.at || r.StepOf != 9 || running && state.Inline(r.Now) != c.want {
				t.Errorf("--json: %q, %d of %d, want %q", r.Now, r.StepAt, r.StepOf, c.want)
			}

			if got := currentPhase(c.run); !strings.HasSuffix(got, c.want) && c.run.Ship != state.Upcoming {
				t.Errorf("status: %q, want %q in it", got, c.want)
			}

			row := TaskRow{}
			row.Finish(lookaround.TaskFacts{Run: c.run}, false)

			if row.Words != c.want {
				t.Errorf("a parent's row: %q, want %q", row.Words, c.want)
			}

			if got := lookaround.AgentMove(c.run); running && got != c.want {
				t.Errorf("the board: %q, want %q", got, c.want)
			}

			dir := t.TempDir()
			if err := c.run.Save(t.Context(), dir, time.Now()); err != nil {
				t.Fatal(err)
			}

			line, _ := os.ReadFile(state.StepPath(dir, "s1"))
			if running != strings.HasSuffix(strings.TrimSpace(string(line)), c.want) {
				t.Errorf("the status line's file: %q, want %q only while it runs", line, c.want)
			}
		})
	}
}

// A claim read back after the session is gone names the same step.
func TestTheLastClaimKeepsTheStep(t *testing.T) {
	r := shipRun(t, 4, "running", "resolve")

	back := ledger.DecodeClaim(ledger.MustEvent(ledger.StateSet, ledger.EncodeClaim(r, nil))).Run
	if got := back.StepDoing(); got != "Settling the findings (5 of 9)" {
		t.Errorf("from the claim: %q", got)
	}
}

// Claims read by name pass over a judge the flow names twice, so the place
// the run recorded decides.
func TestStepsFollowTheRecordedPlace(t *testing.T) {
	t0 := time.Now().Add(-time.Hour)
	events := []ledger.Event{
		hookEvent(t0, "s1", ledger.RunStarted, &ledger.RunStartedPayload{Skill: "ship", Args: "FT-1"}),
		shipClaim(t0.Add(time.Minute), "s1", "judge"),
		shipClaim(t0.Add(2*time.Minute), "s1", "catchup"),
		shipClaim(t0.Add(3*time.Minute), "s1", "judge"),
	}

	in := gateInput{Run: shipRun(t, 1, "running", "step"), Events: events}
	if got := states(
		stepsOf(in),
	); got != "done running upcoming upcoming upcoming upcoming upcoming upcoming upcoming" {
		t.Errorf("steps = %s", got)
	}
}

// Each judge shows the run that is at it, and the other one does not.
func TestGatesTellTheTwoJudgesApart(t *testing.T) {
	for _, c := range []struct {
		at           int
		status       string
		plan, change string
	}{
		{1, "running", "running (in ship)", gateUpcoming},
		{1, "blocked", "blocked", gateUpcoming},
		{5, "running", gateUpcoming, "running (in ship)"},
		{5, "failed", gateUpcoming, "failed"},
	} {
		gates := taskGates(context.Background(), gateInput{
			Task: "FT-1", Run: shipRun(t, c.at, c.status, "step"), Now: time.Now(),
		})
		checkTexts(t, gates, map[string]string{"judge plan": "plan: " + c.plan, "judge change": "change: " + c.change})
	}
}

// The finish is the batch's: nothing ship claims passes it.
func TestStepsFinish(t *testing.T) {
	shipped := shipRun(t, 7, "done", "")
	shipped.Leaf, shipped.At = "", 0

	for name, c := range map[string]struct {
		in   gateInput
		want string
	}{
		"no batch":         {gateInput{Run: shipped}, gateUpcoming},
		"a batch queued":   {gateInput{Run: shipped, Finishes: true, Finish: queued("")}, gateQueued},
		"a batch on it":    {gateInput{Run: shipped, Finishes: true, Finish: running("merging")}, gateRunning},
		"finished":         {gateInput{Run: shipped, Finishes: true, Driven: "finish"}, gateDone},
		"ship still on it": {gateInput{Run: shipRun(t, 2, "running", ""), Finishes: true, Finish: branchmeta.DriveFinish{}}, gateUpcoming},
	} {
		steps := stepsOf(c.in)
		if got := steps[8]; got.State != c.want || got.Name != "Finish" {
			t.Errorf("%s: %+v, want %s", name, got, c.want)
		}
	}

	if at, of := shipped.Place(); at != 0 || of != 0 {
		t.Errorf("a shipped run counts %d of %d", at, of)
	}
}

// A gate tells more of an entry that is over, never of the one ship is at.
func TestStepsTakeWhatOnlyTheGatesKnow(t *testing.T) {
	open := outcomes{Local: []reviewRound{{Round: "1", Found: 2, Ask: 2}}}

	past := stepsOf(gateInput{Run: shipRun(t, 6, "running", ""), Outcomes: open})
	if past[4].State != gateOpen {
		t.Errorf("a review passed with findings open = %s", past[4].State)
	}

	at := stepsOf(gateInput{Run: shipRun(t, 4, "blocked", ""), Outcomes: open})
	if at[4].State != "blocked" {
		t.Errorf("the review ship stopped at = %s, want blocked", at[4].State)
	}
}

// A run from before roads were recorded still lists its flow, with no count.
func TestStepsWithNoRecordedRoad(t *testing.T) {
	r := shipRun(t, 2, "running", "")
	r.Road = nil

	steps := stepsOf(gateInput{Run: r, Road: wholeFlow})
	if got := states(steps); got != "done done running upcoming upcoming upcoming upcoming upcoming upcoming" {
		t.Errorf("steps = %s", got)
	}

	if steps[2].Doing != "Building" {
		t.Errorf("doing = %q", steps[2].Doing)
	}
}
