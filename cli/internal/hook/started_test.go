package hook

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/amberpixels/f10/cli/internal/state"
)

// A started audit's session gets a run, so its waits and its reviewers are
// recorded. The same skill typed in another checkout leaves none.
func TestAStartedSkillsSessionHasARun(t *testing.T) {
	expand := func(command string) []byte {
		raw, err := json.Marshal(map[string]any{
			"session_id": "s1", "cwd": "/work/acme", "hook_event_name": "UserPromptExpansion",
			"command_name": command, "command_args": "--driven",
		})
		if err != nil {
			t.Fatal(err)
		}

		return raw
	}

	for _, tc := range []struct {
		name, started, command string
		want                   bool
	}{
		{"started here", "audit", "f10:audit", true},
		{"typed by a person", "", "f10:audit", false},
		{"another skill there", "audit", "f10:explain", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testEnv(t)
			env.StartedSkill = func(context.Context, string) string { return tc.started }

			Dispatch(t.Context(), expand(tc.command), env)
			Dispatch(t.Context(), event(t, "s1", "PreToolUse", "Agent"), env)
			Dispatch(t.Context(), event(t, "s1", "Stop", ""), env)

			r, err := state.Load(state.Path(env.StateDir, "s1"))
			if (err == nil) != tc.want {
				t.Fatalf("run = %+v, %v; want one: %v", r, err, tc.want)
			}

			_, waits := state.OpenWait(env.StateDir, "s1")
			_, left := state.PendingBackground(env.StateDir, "s1")

			if waits != tc.want || left != tc.want {
				t.Errorf("wait recorded %v, background recorded %v, want %v", waits, left, tc.want)
			}
		})
	}
}

// A started audit has no phase, so nothing but the answer itself ends its
// ask. A ci triage asks once ship is done too, and its drive reads the ask
// to follow the answered turn instead of sending the step again.
func TestAnAnswerEndsAStartedSkillsAsk(t *testing.T) {
	const ask = "1. Go? [go | stop]"

	for started, want := range map[string]string{"audit": "", "": ask} {
		env := testEnv(t)
		env.PromptTyped = func(context.Context, string, string) (string, func()) { return "", func() {} }
		env.StartedSkill = func(context.Context, string) string { return started }

		change := func(r *state.Run, _ bool) (bool, error) {
			r.Root, r.Ship = "/work/acme", "done"

			return true, r.SetAsk(ask, "", fixedNow)
		}
		if err := state.Update(t.Context(), env.StateDir, "s1", hookLockWait, fixedNow, change); err != nil {
			t.Fatal(err)
		}

		Dispatch(t.Context(), event(t, "s1", "UserPromptSubmit", ""), env)

		if r, err := state.Load(state.Path(env.StateDir, "s1")); err != nil || r.Ask != want {
			t.Errorf("started %q: the ask after the answer = %q, %v; want %q", started, r.Ask, err, want)
		}
	}
}
