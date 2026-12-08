package hook

import (
	"context"
	"slices"
	"testing"

	"github.com/amberpixels/f10/cli/internal/state"
)

type nudgeCall struct {
	root, cwd, event string
	pass             bool
}

func nudgeEnv(t *testing.T) (*Env, *[]nudgeCall) {
	t.Helper()

	env := testEnv(t)
	env.StorageRoot = func(context.Context, string) string { return "/work/acme/.f10" }

	var calls []nudgeCall

	env.Nudge = func(_ context.Context, root, cwd, event string, pass bool) {
		calls = append(calls, nudgeCall{root, cwd, event, pass})
	}

	return env, &calls
}

// A turn end wakes the drives at once, and asks for a watch pass only when
// the run stopped, since a pass reports nothing about a run still going.
func TestStopNudgesTheDaemon(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  *state.Run
		pass bool
	}{
		{"running", &state.Run{Skill: "ship", Plan: "prior", Ship: "running", Leaf: "implement", Final: "pr"}, false},
		{"blocked", &state.Run{Skill: "ship", Plan: "prior", Ship: "blocked", Leaf: "judge"}, true},
		{"done", &state.Run{Skill: "plan", Plan: "done"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, calls := nudgeEnv(t)
			startState(t, env, tc.run)

			Dispatch(t.Context(), event(t, "s1", "Stop", ""), env)

			want := nudgeCall{"/work/acme/.f10", "/work/acme", "stop", tc.pass}
			if len(*calls) != 1 || (*calls)[0] != want {
				t.Errorf("nudges = %+v, want [%+v]", *calls, want)
			}
		})
	}
}

// A session f10 runs nothing in has no drive or pass to wake.
func TestStopWithoutARunNudgesNothing(t *testing.T) {
	env, calls := nudgeEnv(t)

	Dispatch(t.Context(), event(t, "s1", "Stop", ""), env)

	if len(*calls) != 0 {
		t.Errorf("nudges = %+v, want none", *calls)
	}
}

// A turn that ends on an ask raises it, and only then wakes the daemon, so a
// woken drive finds the ask in the inbox. A run with no ask raises nothing.
func TestStopRaisesTheAskBeforeTheNudge(t *testing.T) {
	for _, tc := range []struct {
		name string
		ask  string
		want []string
	}{
		{"asking", "1. Deploy? [yes | no]", []string{"raise 1. Deploy? [yes | no]", "nudge"}},
		{"no ask", "", []string{"nudge"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := nudgeEnv(t)

			var order []string

			env.Nudge = func(context.Context, string, string, string, bool) { order = append(order, "nudge") }
			env.RaiseAsk = func(_ context.Context, cwd string, r state.Run) {
				if cwd != "/work/acme" {
					t.Errorf("raised from %q", cwd)
				}

				order = append(order, "raise "+r.Ask)
			}

			startState(t, env, &state.Run{Skill: "ship", Plan: "prior", Ship: "blocked", Leaf: "judge", Ask: tc.ask})

			Dispatch(t.Context(), event(t, "s1", "Stop", ""), env)

			if !slices.Equal(order, tc.want) {
				t.Errorf("calls = %q, want %q", order, tc.want)
			}
		})
	}
}

// A session with no run has no ask to raise.
func TestStopWithoutARunRaisesNothing(t *testing.T) {
	env, _ := nudgeEnv(t)
	env.RaiseAsk = func(context.Context, string, state.Run) { t.Error("raised an ask with no run") }

	Dispatch(t.Context(), event(t, "s1", "Stop", ""), env)
}
