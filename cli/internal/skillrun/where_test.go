package skillrun

import (
	"errors"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/state"
)

func TestWhere(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	run := Run{
		ID: "r", Skill: Audit, Started: ago(time.Hour), Branch: "audit/x", Worktree: "/w",
		Workspace: "ws:1", Agent: "audit-abc",
	}
	unborn := run
	unborn.Agent = ""
	fresh := unborn
	fresh.Started = ago(time.Second)
	young := run
	young.Started = ago(time.Second)

	agent := func(s agentctl.Status) []agentctl.AgentInfo {
		return []agentctl.AgentInfo{{Name: "audit-abc", Workspace: "ws:1", Status: s}}
	}
	idle, working := agent(agentctl.StatusIdle), agent(agentctl.StatusWorking)
	prompt := &state.Prompt{At: ago(30 * time.Minute)}
	wait := func(reason, tool string, left ...state.LeftTask) *state.Wait {
		if left == nil {
			left = []state.LeftTask{}
		}

		return &state.Wait{Reason: reason, Tool: tool, At: ago(time.Minute), Left: left}
	}
	turn := wait(observe.WaitTurn, "")

	for name, c := range map[string]struct {
		run  Run
		seen seen
		want State
		why  string
	}{
		"no agent yet":                  {fresh, seen{}, Starting, ""},
		"a start that died":             {unborn, seen{}, Stopped, "its agent never started"},
		"no host":                       {run, seen{hostErr: errors.New("no session")}, Unknown, "no session"},
		"asking":                        {run, seen{open: &asks.Ask{AskedAt: ago(time.Hour)}, agents: idle, wait: turn}, Asking, ""},
		"asking, no host":               {run, seen{open: &asks.Ask{}, hostErr: errors.New("x")}, Asking, ""},
		"asking, its agent gone":        {run, seen{open: &asks.Ask{AskedAt: ago(time.Hour)}}, Stopped, "its agent is gone"},
		"working":                       {run, seen{agents: working, prompt: prompt}, Working, ""},
		"working with a report":         {run, seen{agents: working, prompt: prompt, report: "a"}, Working, ""},
		"its first prompt not in yet":   {young, seen{agents: idle}, Working, ""},
		"reviewers still running":       {run, seen{agents: idle, prompt: prompt, wait: wait(observe.WaitTurn, "", state.LeftTask{Type: "subagent"})}, Working, ""},
		"only a shell left":             {run, seen{agents: idle, prompt: prompt, wait: wait(observe.WaitTurn, "", state.LeftTask{Type: "shell"})}, Stopped, "it ended its turn with no report"},
		"left work nobody listed":       {run, seen{agents: idle, prompt: prompt, left: ago(time.Hour), wait: &state.Wait{Reason: observe.WaitTurn}}, Working, ""},
		"left work from long ago":       {run, seen{agents: idle, prompt: prompt, left: ago(3 * time.Hour), wait: &state.Wait{Reason: observe.WaitTurn}}, Stopped, "it ended its turn with no report"},
		"reported":                      {run, seen{agents: idle, prompt: prompt, wait: turn, report: "a"}, Reported, ""},
		"reported, its agent closed":    {run, seen{prompt: prompt, wait: turn, report: "a"}, Reported, ""},
		"reported, its files pruned":    {run, seen{agents: idle, report: "a"}, Reported, ""},
		"no report":                     {run, seen{agents: idle, prompt: prompt, wait: turn}, Stopped, "it ended its turn with no report"},
		"its agent gone":                {run, seen{prompt: prompt}, Stopped, "its agent is gone"},
		"a usage limit in the capture":  {run, seen{agents: idle, prompt: prompt, report: "a", wait: wait(observe.WaitFailed, "rate_limit")}, Stopped, "it reached a usage limit"},
		"a dialog in the capture":       {run, seen{agents: agent("unknown"), prompt: prompt, report: "a", wait: wait(observe.WaitPermission, "Bash")}, Stopped, "it waits in its terminal for a permission"},
		"dead in the capture":           {run, seen{prompt: prompt, report: "a"}, Stopped, "its agent is gone"},
		"interrupted in the capture":    {run, seen{agents: idle, prompt: prompt, report: "a"}, Stopped, "its turn was interrupted"},
		"an answer on its way":          {run, seen{agents: idle, prompt: prompt, report: "a", wait: turn, last: &asks.Ask{AnsweredAt: ago(time.Second)}}, Working, ""},
		"an answer on its way, no slot": {run, seen{prompt: prompt, report: "a", wait: turn, last: &asks.Ask{AnsweredAt: ago(time.Second)}}, Working, ""},
		"an answer never taken up":      {run, seen{agents: idle, prompt: prompt, report: "a", wait: turn, last: &asks.Ask{AnsweredAt: ago(5 * time.Minute)}}, Stopped, "its agent did not take up the answer"},
		"an answer taken up and done":   {run, seen{agents: idle, prompt: &state.Prompt{At: ago(5 * time.Minute)}, report: "a", wait: turn, last: &asks.Ask{AnsweredAt: ago(5 * time.Minute)}}, Reported, ""},
		"a pane answer marked a second early": {
			run, seen{
				agents: idle, prompt: &state.Prompt{At: ago(5*time.Minute + 50*time.Millisecond)}, report: "a", wait: turn,
				last: &asks.Ask{By: asks.ByPane, AnsweredAt: ago(5*time.Minute - time.Second)},
			}, Reported, "",
		},
		"a question on its way to the inbox": {
			run, seen{agents: idle, prompt: prompt, report: "a", wait: turn, asked: ago(time.Second)}, Working, "",
		},
		"a question answered before": {
			run, seen{
				agents: idle, prompt: prompt, report: "a", wait: turn, asked: ago(time.Second),
				last: &asks.Ask{By: asks.ByPane, AskedAt: ago(time.Second), AnsweredAt: ago(time.Second)},
			}, Reported, "",
		},
		"declined at its first question": {
			run, seen{
				agents: idle, prompt: prompt, wait: turn,
				last: &asks.Ask{Answer: "1. stop - no reviewer runs", AnsweredAt: ago(40 * time.Minute)},
			}, Stopped, "you chose to stop it",
		},
	} {
		c.seen.now, c.seen.step = now, "capture"

		got := where(c.run, &c.seen)
		if got.State != c.want || got.Why != c.why {
			t.Errorf("%s: %s (%s), want %s (%s)", name, got.State, got.Why, c.want, c.why)
		}

		if got.Declined != (name == "declined at its first question") {
			t.Errorf("%s: declined = %v", name, got.Declined)
		}

		if got.Step != "capture" || got.Report != c.seen.report {
			t.Errorf("%s: step %q, report %q", name, got.Step, got.Report)
		}
	}

	// the host dropped the agent's name
	nameless := []agentctl.AgentInfo{{Name: "p1", Slot: "p1", Workspace: "ws:1", Status: agentctl.StatusWorking}}
	if got := where(run, &seen{now: now, agents: nameless}); got.State != Working {
		t.Errorf("an agent with no name = %s, want working", got.State)
	}
}
