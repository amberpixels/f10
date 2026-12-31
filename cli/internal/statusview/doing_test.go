package statusview

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/state"
)

// A step under way comes before whatever the run and the request say, but
// for an open question and a finish on record.
func TestStageOfWhatABatchDoes(t *testing.T) {
	since := time.Now().Add(-2*time.Minute - 5*time.Second)
	at := func(by, text string) *drivestore.Doing { return &drivestore.Doing{By: by, Text: text, Since: since} }
	merged := &lookaround.PR{}
	merged.Status = forge.Merged

	for name, c := range map[string]struct {
		f           lookaround.TaskFacts
		stage, step string
	}{
		"tests over a stopped run": {
			lookaround.TaskFacts{
				Run: &state.Run{Ship: "failed", Leaf: "pr"}, Doing: at(drivestore.ByDrive, "testing before the push"),
			},
			stageDrive, "testing before the push, 2m",
		},
		"cleanup over a merged request": {
			lookaround.TaskFacts{
				PR: merged, Finished: true, FinishedFrom: lookaround.FinishedByTracker,
				Doing: at(drivestore.ByDrive, "cleaning up"),
			},
			stageDrive, "cleaning up, 2m",
		},
		"a finish on record": {
			lookaround.TaskFacts{
				Finished: true, FinishedFrom: lookaround.FinishedByLedger, Doing: at(drivestore.ByDrive, "cleaning up"),
			},
			StageDone, "finish",
		},
		"a question": {
			lookaround.TaskFacts{
				Run: &state.Run{Ship: "blocked", Leaf: "judge", Ask: "1. go on?"}, Doing: at(drivestore.ByDrive, "pushing"),
			},
			stageAsking, "judge",
		},
		"the agent": {
			lookaround.TaskFacts{Doing: at(drivestore.ByAgent, "settling a conflict with main")},
			stageAgent, "settling a conflict with main, 2m",
		},
		"a sign-off": {
			lookaround.TaskFacts{Doing: at(drivestore.ByWait, "waiting for Ann to accept FT-12")},
			stageWaiting, "for Ann to accept FT-12, 2m",
		},
		"queued": {
			lookaround.TaskFacts{Doing: &drivestore.Doing{By: drivestore.ByWait, Text: "queued"}}, stageQueued, "",
		},
	} {
		if stage, step := stageOf(c.f, false); stage != c.stage || step != c.step {
			t.Errorf("%s = %q %q, want %q %q", name, stage, step, c.stage, c.step)
		}
	}
}

// A task's own block has the step in a row, and where to look once it is slow.
func TestShipmentSaysWhatABatchDoes(t *testing.T) {
	d := &drivestore.Doing{
		By: drivestore.ByDrive, Text: "waiting for CI", Since: time.Now().Add(-30*time.Minute - 5*time.Second),
		SlowAt: time.Now().Add(-time.Minute), Look: "https://gh/run/1",
	}

	want := "waiting for CI, 30m, slow: look at https://gh/run/1"

	facts := (&Shipment{Doing: d}).stateFacts()
	if len(facts) != 1 || facts[0].Label != "now" || facts[0].Value != want {
		t.Errorf("facts = %+v", facts)
	}

	row := TaskRow{Doing: d}
	if subs := row.subLines(); len(subs) != 1 || subs[0] != [2]string{"slow", "look at https://gh/run/1"} {
		t.Errorf("lines under the row = %v", subs)
	}
}
