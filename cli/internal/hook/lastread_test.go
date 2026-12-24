package hook

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/state"
)

// A read skill's task is remembered beside the run and never on it, and a
// run that starts later has a newer task.
func TestReadSkillIsRemembered(t *testing.T) {
	env := testEnv(t)
	now := fixedNow
	env.Now = func() time.Time { now = now.Add(time.Second); return now }

	skill := func(name, args string) {
		Dispatch(context.Background(), fmt.Appendf(nil,
			`{"session_id":"s1","hook_event_name":"UserPromptExpansion","command_name":"f10:%s","command_args":%q}`,
			name, args), env)
	}
	read := func(id string) {
		Dispatch(context.Background(), fmt.Appendf(nil,
			`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Bash",`+
				`"tool_input":{"command":"f10 task read %[1]s"},"tool_response":{"stdout":"# %[1]s: A task\\n\\nOPEN\\n"}}`,
			id), env)
	}
	want := func(when, id string) {
		t.Helper()

		if got := state.LastRead(env.StateDir, "s1"); got != id {
			t.Errorf("%s: last read %q, want %q", when, got, id)
		}
	}

	start := state.Run{Skill: "ship", Task: "FT-9", Capture: "prior", Plan: "done", Ship: "done"}
	startState(t, env, &start)

	skill("read", "FT-1")
	read("FT-1")
	want("after the read", "FT-1")

	if r := loadS1(t, env); r.Task != "FT-9" {
		t.Errorf("the read renamed the run's task to %q", r.Task)
	}

	read("FT-2")
	want("after a related read in the chat", "FT-1")

	skill("read", "FT-T3")
	read("FT-T3")
	want("after a transient's read", "FT-T3")

	skill("brainstorm", "how should this look?")
	want("as a brainstorm starts", "FT-T3")

	skill("plan", "FT-4")
	want("once a plan starts", "")
}

// A driver's text may name no id, so the reference as typed is looked up. It
// is remembered, and the run keeps its task.
func TestAnUntitledReadIsRemembered(t *testing.T) {
	env := testEnv(t)
	env.TaskID = func(_ context.Context, _, ref string) string { return "FT-" + ref }

	start := state.Run{Skill: "plan", Capture: "prior", Plan: "done", Ship: "upcoming"}
	startState(t, env, &start)

	if err := state.WriteArgs(env.StateDir, "s1", "read", "2", fixedNow); err != nil {
		t.Fatal(err)
	}

	Dispatch(context.Background(), []byte(
		`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Bash",`+
			`"tool_input":{"command":"f10 task read 2"},"tool_response":{"stdout":"# Rate limits\\n\\nBody\\n"}}`), env)

	if got := state.LastRead(env.StateDir, "s1"); got != "FT-2" {
		t.Errorf("last read %q, want FT-2", got)
	}

	if r := loadS1(t, env); r.Task != "" {
		t.Errorf("the run took the task %q", r.Task)
	}
}
