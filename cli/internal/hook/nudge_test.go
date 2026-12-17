package hook

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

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
// woken drive finds the ask in the inbox. The ask itself decides, not a
// stopped phase: an agent can record one without marking its phase blocked.
func TestStopRaisesTheAskBeforeTheNudge(t *testing.T) {
	asked := fixedNow.Add(-time.Minute)

	for _, tc := range []struct {
		name string
		run  state.Run
		want []string
	}{
		{
			"asking",
			state.Run{Skill: "ship", Plan: "prior", Ship: "blocked", Leaf: "judge", Ask: "1. Deploy? [yes | no]"},
			[]string{"raise 1. Deploy? [yes | no]", "nudge"},
		},
		{"no ask", state.Run{Skill: "ship", Plan: "prior", Ship: "blocked", Leaf: "judge"}, []string{"nudge"}},
		// FT-825: a watcher-sent ci asked with ship still done from its last turn
		{
			"ship done",
			state.Run{Skill: "ci", Plan: "prior", Ship: "done", Ask: "1. Rerun? [yes | no]", AskAt: asked},
			[]string{"raise 1. Rerun? [yes | no]", "nudge"},
		},
		// a batch agent asked at a leaf and dropped its `set ship blocked`
		{
			"asking at a running leaf",
			state.Run{Skill: "ship", Plan: "prior", Ship: "running", Leaf: "judge", Ask: "1. Go? [yes | no]", AskAt: asked},
			[]string{"raise 1. Go? [yes | no]", "nudge"},
		},
		// the answer set the run running again, which clears its ask
		{"running", state.Run{Skill: "ship", Plan: "prior", Ship: "running", Leaf: "judge"}, []string{"nudge"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := nudgeEnv(t)

			var order []string

			env.Nudge = func(context.Context, string, string, string, bool) { order = append(order, "nudge") }
			env.RaiseAsk = func(_ context.Context, cwd string, r state.Run, tell bool) {
				if cwd != "/work/acme" || !tell {
					t.Errorf("raised from %q, tell %v", cwd, tell)
				}

				order = append(order, "raise "+r.Ask)
			}

			run := tc.run
			startState(t, env, &run)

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
	env.RaiseAsk = func(context.Context, string, state.Run, bool) { t.Error("raised an ask with no run") }

	Dispatch(t.Context(), event(t, "s1", "Stop", ""), env)
}

// A reply typed before the Stop hook raised the ask still finds it: the
// prompt raises the run's ask quietly before it is read as an answer.
func TestPromptRaisesTheAskQuietlyBeforeItAnswers(t *testing.T) {
	env, _ := nudgeEnv(t)

	var order []string

	env.RaiseAsk = func(_ context.Context, _ string, r state.Run, tell bool) {
		order = append(order, fmt.Sprintf("raise %s tell=%v", r.Ask, tell))
	}
	env.PromptTyped = func(context.Context, string, string) (string, func()) {
		order = append(order, "answer")

		return "", nil
	}

	// ship done, as a watcher-sent ci leaves it: the ask alone counts
	asking := &state.Run{Skill: "ci", Plan: "prior", Ship: "done", Ask: "1. Go? [yes | no]", AskAt: fixedNow}
	startState(t, env, asking)

	raw := []byte(`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/work/acme","prompt":"b"}`)
	Dispatch(t.Context(), raw, env)

	if want := []string{"raise 1. Go? [yes | no] tell=false", "answer"}; !slices.Equal(order, want) {
		t.Errorf("calls = %q, want %q", order, want)
	}
}
