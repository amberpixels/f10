package launch_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A bare-named agent, started before names carried the path hash, still
// gets the prompt: the backend's not-found is what turns to the bare name.
func TestPromptAgentFallsBackToTheBareName(t *testing.T) {
	m := testkit.UseAgents(t)
	m.Started = []string{agentctl.BareAgentName("GH-1", "")}

	name, err := launch.PromptAgentAs(t.Context(), testkit.FwdWT, "GH-1", "", "hi")
	if err != nil || name != agentctl.BareAgentName("GH-1", "") {
		t.Fatalf("took %q, %v; want the bare name", name, err)
	}

	if _, err := launch.PromptAgentAs(
		t.Context(),
		testkit.FwdWT,
		"GH-2",
		"",
		"hi",
	); !errors.Is(
		err,
		agentctl.ErrAgentNotFound,
	) {
		t.Errorf("unknown agent = %v, want ErrAgentNotFound", err)
	}
}

const fwdPane = "w1:p2"

// fwdHost is a host showing the checkout in a workspace, with one agent in
// it under name ("" for none).
func fwdHost(t *testing.T, name string) *testkit.MemHost {
	t.Helper()

	seam.Swap(t, &agents.NameWait, 200*time.Millisecond)
	seam.Swap(t, &agents.NamePoll, time.Millisecond)

	m := testkit.UseHost(t)
	m.Spaces = []agentctl.Workspace{{ID: "w1", Label: "GH-1", Path: testkit.FwdWT}}
	m.Slots[fwdPane], m.Homes[fwdPane] = name, "w1"

	return m
}

// An agent the host left with no name is found by its checkout's workspace
// and takes the task's name back, so the prompt reaches it.
func TestPromptAdoptsTheUnnamedAgentInTheWorkspace(t *testing.T) {
	m := fwdHost(t, "")
	want := agentctl.AgentName("GH-1", "", testkit.FwdWT)

	name, err := launch.PromptAgentAs(t.Context(), testkit.FwdWT, "GH-1", "", "hi")
	if err != nil || name != want {
		t.Fatalf("took %q, %v; want %q", name, err, want)
	}

	if m.Slots[fwdPane] != want || len(m.Prompts[want]) != 1 {
		t.Errorf("slot %q, prompts %q", m.Slots[fwdPane], m.Prompts)
	}
}

// Right after a release the workspace lists no agent at all: the prompt
// waits for it rather than give up.
func TestPromptWaitsForAnAgentTheHostLostSightOf(t *testing.T) {
	m := fwdHost(t, agentctl.AgentName("GH-1", "", testkit.FwdWT))
	m.DropName, m.Gone = true, 3

	if err := m.ReportStatus(t.Context(), fwdPane, agentctl.SlotReleased, ""); err != nil {
		t.Fatal(err)
	}

	if _, err := launch.PromptAgentAs(t.Context(), testkit.FwdWT, "GH-1", "", "hi"); err != nil {
		t.Fatalf("prompt after a release = %v", err)
	}
}

// A prompt never lands in a pane picked by guess: two unnamed agents, or
// an agent under another name, stay not found and say what is there.
func TestPromptAdoptsNothingItCannotTellApart(t *testing.T) {
	m := fwdHost(t, "")
	m.Slots["w1:p3"], m.Homes["w1:p3"] = "", "w1"

	_, err := launch.PromptAgentAs(t.Context(), testkit.FwdWT, "GH-1", "", "hi")
	if !errors.Is(err, agentctl.ErrAgentNotFound) || !strings.Contains(err.Error(), "2 agents with no name") {
		t.Errorf("two unnamed agents = %v", err)
	}

	m = fwdHost(t, "someone-else")

	_, err = launch.PromptAgentAs(t.Context(), testkit.FwdWT, "GH-1", "", "hi")
	if !errors.Is(err, agentctl.ErrAgentNotFound) || !strings.Contains(err.Error(), "holds only someone-else") {
		t.Errorf("an agent under another name = %v", err)
	}

	if len(m.Prompts) != 0 {
		t.Errorf("prompts = %q, want none", m.Prompts)
	}

	// an unnamed agent in another checkout's workspace is not this task's
	m = fwdHost(t, "")
	m.Homes[fwdPane] = "w9"

	_, err = launch.PromptAgentAs(t.Context(), testkit.FwdWT, "GH-1", "", "hi")
	if !errors.Is(err, agentctl.ErrAgentNotFound) || !strings.Contains(err.Error(), "holds no agent") {
		t.Errorf("an agent elsewhere = %v", err)
	}
}

// A read finds the unnamed agent by its slot and leaves it unnamed: the
// drive polls the screen, and a poll must not rename anything.
func TestAReadFindsTheUnnamedAgentAndRenamesNothing(t *testing.T) {
	m := fwdHost(t, "")
	m.Screens = []string{testkit.ScreenWith("❯ ")}

	ready, err := launch.InputReady(t.Context(), testkit.FwdWT, "GH-1", "")
	if err != nil || !ready {
		t.Fatalf("InputReady = %v, %v; want the agent's input box", ready, err)
	}

	if m.Slots[fwdPane] != "" {
		t.Errorf("a read named the agent %q", m.Slots[fwdPane])
	}
}
