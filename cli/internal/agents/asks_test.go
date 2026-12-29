package agents_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

const (
	askPane = "w1:p2"
	askWT   = "/code/repo.GH-1"
)

// hosted is a host with GH-1's agent named in askPane, and its open ask.
func hosted(t *testing.T) (*testkit.MemHost, string, asks.Ask, string) {
	t.Helper()

	seam.Swap(t, &agents.NameWait, 200*time.Millisecond)
	seam.Swap(t, &agents.NamePoll, time.Millisecond)

	name := agentctl.AgentName("GH-1", "", askWT)

	m := testkit.UseHost(t)
	m.Slots[askPane] = name

	dir := t.TempDir()

	a, _, err := asks.Raise(dir, asks.Ask{
		Task: "GH-1", Root: "/code/repo", Worktree: askWT, Pane: askPane, Text: "1. Merge? [yes | no]",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	return m, dir, a, name
}

// byName sends an answer the way f10 does: to the agent's name.
func byName(m *testkit.MemHost, name string) agents.Deliverer {
	return agents.Deliverer{
		Prompt: func(ctx context.Context, _ io.Writer, a asks.Ask) error { return m.Prompt(ctx, name, a.Answer) },
		Live:   func(asks.Ask) bool { return false },
	}
}

// Herdr drops the agent's name with the release and lists no agent in the
// pane for a moment after it. The answer still arrives, by the name f10
// gave back.
func TestAnswerReachesAnAgentTheReleaseUnnamed(t *testing.T) {
	m, dir, a, name := hosted(t)
	m.DropName, m.Gone = true, 3

	var out strings.Builder

	_, sent, err := agents.Answer(t.Context(), &out, dir, a, []string{"1=yes"}, asks.BySkill, byName(m, name))
	if err != nil || !sent {
		t.Fatalf("Answer = sent %v, %v\n%s", sent, err, out.String())
	}

	if m.Slots[askPane] != name {
		t.Errorf("the agent's name after the release = %q, want %q", m.Slots[askPane], name)
	}

	if got := m.Prompts[name]; len(got) != 1 || !strings.Contains(got[0], "yes") {
		t.Errorf("prompts = %q", got)
	}

	if strings.Contains(out.String(), "naming") || strings.Contains(out.String(), "clearing") {
		t.Errorf("output reports a failure:\n%s", out.String())
	}
}

// A release that keeps the name costs one listing and no rename.
func TestReleaseLeavesANamedAgentAlone(t *testing.T) {
	m, dir, a, name := hosted(t)

	if _, sent, err := agents.Answer(
		t.Context(), io.Discard, dir, a, []string{"1=yes"}, asks.BySkill, byName(m, name),
	); err != nil || !sent {
		t.Fatalf("Answer = sent %v, %v", sent, err)
	}

	if m.Slots[askPane] != name || !slices.Equal(m.Statuses, []string{askPane + " released"}) {
		t.Errorf("name %q, statuses %q", m.Slots[askPane], m.Statuses)
	}
}

// The pane never hosts an agent again: the wait ends, the send fails, and
// the ask is open and blocked again instead of reading as settled.
func TestAnAnswerNotSentLeavesTheAskOpen(t *testing.T) {
	m, dir, a, name := hosted(t)
	m.DropName, m.Gone = true, 1<<30

	var out strings.Builder

	_, sent, err := agents.Answer(t.Context(), &out, dir, a, []string{"1=yes"}, asks.BySkill, byName(m, name))
	if sent || !errors.Is(err, agentctl.ErrAgentNotFound) {
		t.Fatalf("Answer = sent %v, %v; want ErrAgentNotFound", sent, err)
	}

	if !strings.Contains(err.Error(), "inbox answer GH-1") || !strings.Contains(err.Error(), "1. yes") {
		t.Errorf("error does not say how to send it again: %v", err)
	}

	if !strings.Contains(out.String(), "naming GH-1's agent again") {
		t.Errorf("output does not report the name:\n%s", out.String())
	}

	open, err := agents.FindOpen(dir, "GH-1")
	if err != nil || open.Answer != "" {
		t.Fatalf("the ask after a failed send = %+v, %v; want it open", open, err)
	}

	if want := []string{askPane + " released", askPane + " blocked"}; !slices.Equal(m.Statuses, want) {
		t.Errorf("statuses = %q, want %q", m.Statuses, want)
	}

	// the agent is back: the same answer goes through
	m.Gone = 0

	if _, sent, err := agents.Answer(
		t.Context(), io.Discard, dir, open, []string{"1=yes"}, asks.BySkill, byName(m, name),
	); err != nil || !sent {
		t.Errorf("the second Answer = sent %v, %v", sent, err)
	}
}

// The prompt hook and a drive release a pane with no wait: the name comes
// back with their next prompt, not inside the hook's few seconds.
func TestReleasePaneAloneDoesNotWaitForTheName(t *testing.T) {
	m, _, a, _ := hosted(t)
	m.DropName, m.Gone = true, 1<<30

	seam.Swap(t, &agents.NameWait, time.Hour)

	agents.ReleasePane(t.Context(), io.Discard, a)

	if !slices.Equal(m.Statuses, []string{askPane + " released"}) || m.Slots[askPane] != "" {
		t.Errorf("statuses %q, name %q", m.Statuses, m.Slots[askPane])
	}
}
