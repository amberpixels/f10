package drive

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
)

// FT-422's catchup: the agent started go test in the background at
// 23:39:37 and went idle; the drive looked at 23:40:49, past the grace, with
// no catchup report.
func TestStalledReadsBackgroundWorkAsWorking(t *testing.T) {
	day := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	sent := day.Add(23*time.Hour + 38*time.Minute + 34*time.Second)
	launched := day.Add(23*time.Hour + 39*time.Minute + 37*time.Second)
	look := day.Add(23*time.Hour + 40*time.Minute + 49*time.Second)

	cases := map[string]struct {
		bg   time.Time
		now  time.Time
		want bool
	}{
		"background go test pending":  {bg: launched, now: look},
		"no background work":          {now: look, want: true},
		"background past verifyLimit": {bg: launched, now: launched.Add(stack.VerifyLimit), want: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := stalled(
				agentctl.StatusIdle,
				nil,
				"catchup",
				sent,
				look.Sub(launched),
				stallGrace,
				tc.bg,
				tc.now,
			)
			if got != tc.want {
				t.Errorf("stalled = %v, want %v", got, tc.want)
			}
		})
	}
}

// FT-932: a ci or catchup turn that ended on a question waits on it, also
// under a guard's stop, which an ask does not clear. A turn with neither a
// signal nor an ask, or with an ask older than its prompt, is still stalled.
func TestStalledLeavesAPhaselessTurnThatAsked(t *testing.T) {
	sent := time.Date(2026, 12, 28, 20, 19, 44, 0, time.UTC)
	asked := sent.Add(35 * time.Second)
	look := asked.Add(2 * time.Minute)
	ask := "1. CI is red. What now? [leave it red | fix it]"

	cases := map[string]struct {
		skill string
		run   *state.Run
		want  bool
	}{
		"ci asked":      {skill: "ci", run: &state.Run{Ship: "done", Ask: ask, AskAt: asked}},
		"catchup asked": {skill: "catchup", run: &state.Run{Ship: "done", Ask: ask, AskAt: asked}},
		"catchup asked under guard": {
			skill: "catchup",
			run:   &state.Run{Ship: "failed", Stop: state.StopGuard, Ask: ask, AskAt: asked},
		},
		"neither signal nor ask": {skill: "ci", run: &state.Run{Ship: "done"}, want: true},
		"ask older than the prompt": {
			skill: "ci",
			run:   &state.Run{Ship: "done", Ask: ask, AskAt: sent.Add(-time.Minute)},
			want:  true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := stalled(agentctl.StatusIdle, tc.run, tc.skill, sent, look.Sub(asked), stallGrace, time.Time{}, look)
			if got != tc.want {
				t.Errorf("stalled = %v, want %v", got, tc.want)
			}
		})
	}
}
