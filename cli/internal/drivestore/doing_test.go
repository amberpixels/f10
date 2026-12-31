package drivestore

import (
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ui"
)

// Every step has words, and none names a step of f10's own.
func TestDoingWords(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)

	for want, w := range map[string]Work{
		"bringing in main":                {Step: StepIntegrate, On: "origin/main"},
		"testing before the push":         {Step: StepTest, On: "the push"},
		"testing the branch":              {Step: StepTest, Agent: true},
		"pushing":                         {Step: StepPush},
		"checking that it can merge":      {Step: StepReady},
		"waiting for CI":                  {Step: StepCI, Head: "h3ad"},
		"merging":                         {Step: StepMerge},
		"cleaning up":                     {Step: StepCleanup},
		"settling a conflict with GH-1":   {Step: StepSettle, Agent: true, On: "GH-1"},
		"fixing what the tests found":     {Step: StepFix, Agent: true},
		"waiting for Ann to accept FT-12": {Step: StepSignOff, On: "Ann to accept FT-12"},
	} {
		w.Since = at
		task := Task{Skill: "catchup", Phase: PhaseRunning, Work: &w}

		d, ok := task.Doing()
		if !ok || d.Text != want || !d.Since.Equal(at) {
			t.Errorf("%s: %+v, %v; want %q", w.Step, d, ok, want)
		}

		if strings.Contains(d.Text, "catchup") || strings.Contains(d.Text, "verify") {
			t.Errorf("%q names an internal step", d.Text)
		}

		if got := d.Line(at.Add(4 * time.Minute)); got != want+", 4m" {
			t.Errorf("line = %q", got)
		}
	}
}

func TestDoingWaits(t *testing.T) {
	for want, task := range map[string]Task{
		"queued":                       {Queued: true, Phase: PhaseQueued},
		"waiting on GH-1":              {Phase: PhaseParked, After: "GH-1"},
		"waiting on its base":          {Phase: PhaseParked},
		"waiting for CI":               {Phase: PhaseWaiting, Checks: "h3ad"},
		"waiting to finish after GH-1": {Phase: PhaseWaiting, After: "GH-1"},
		"waiting: a draft":             {Phase: PhaseRunning, Skill: "ship", Held: "waiting: a draft"},
		"":                             {Phase: PhaseRunning, Skill: "ship"},
	} {
		if d, ok := task.Doing(); d.Text != want || ok != (want != "") {
			t.Errorf("%+v says %+v, want %q", task, d, want)
		}
	}

	ended := Task{Work: &Work{Step: StepMerge}, Outcome: &Outcome{Code: ui.ExitHalted}}
	if d, ok := ended.Doing(); ok {
		t.Errorf("an ended task is at %+v", d)
	}
}

func TestDoingSlow(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	task := Task{Work: &Work{Step: StepCI, Since: at, SlowAfter: 10 * time.Minute, Look: "https://gh/run/1"}}
	d, _ := task.Doing()

	if got := d.SlowLine(at.Add(9 * time.Minute)); got != "waiting for CI, 9m" {
		t.Errorf("before = %q", got)
	}

	if got := d.SlowLine(at.Add(10 * time.Minute)); got != "waiting for CI, 10m, slow: look at https://gh/run/1" {
		t.Errorf("after = %q", got)
	}
}
