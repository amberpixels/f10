package agentsrpc_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	agentsv1 "github.com/amberpixels/f10/cli/gen/agents/v1"
	"github.com/amberpixels/f10/cli/gen/agents/v1/agentsv1connect"
	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/agents/agentsrpc"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

type clients struct {
	agents agentsv1connect.AgentServiceClient
	asks   agentsv1connect.InboxServiceClient
}

func serveAgents(t *testing.T, o agentsrpc.Options) clients {
	t.Helper()

	mux := http.NewServeMux()
	agentsrpc.Mount(mux, o)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return clients{
		agents: agentsv1connect.NewAgentServiceClient(srv.Client(), srv.URL),
		asks:   agentsv1connect.NewInboxServiceClient(srv.Client(), srv.URL),
	}
}

func TestAgentServiceReadsAndPromptsTheBackend(t *testing.T) {
	m := testkit.UseAgents(t)
	m.Spaces = []agentctl.Workspace{{ID: "w1", Label: "GH-1", Path: "/code/repo.GH-1", Status: agentctl.StatusWorking}}
	m.Started = []string{"gh-1-abc"}

	c := serveAgents(t, agentsrpc.Options{})

	res, err := c.agents.ListWorkspaces(t.Context(), connect.NewRequest(&agentsv1.ListWorkspacesRequest{}))
	if err != nil {
		t.Fatal(err)
	}

	if ws := res.Msg.GetWorkspaces(); len(ws) != 1 || ws[0].GetPath() != "/code/repo.GH-1" ||
		ws[0].GetAgentStatus() != agentsv1.AgentStatus_AGENT_STATUS_WORKING {
		t.Errorf("workspaces = %v", ws)
	}

	if _, err := c.agents.SendText(t.Context(), connect.NewRequest(&agentsv1.SendTextRequest{
		Name: "gh-1-abc", Text: "/f10:ship GH-1", Submit: true,
	})); err != nil {
		t.Fatal(err)
	}

	if got := m.Prompts["gh-1-abc"]; len(got) != 1 || got[0] != "/f10:ship GH-1" {
		t.Errorf("prompts = %v", got)
	}

	_, err = c.agents.SendText(t.Context(), connect.NewRequest(&agentsv1.SendTextRequest{
		Name: "nobody", Text: "hi", Submit: true,
	}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("an unknown agent = %v, want NotFound", err)
	}

	// the memory backend lists no agents, which the API says rather than
	// answering an empty list
	_, err = c.agents.ListAgents(t.Context(), connect.NewRequest(&agentsv1.ListAgentsRequest{}))
	if connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Errorf("ListAgents on a backend with no listing = %v, want Unimplemented", err)
	}
}

// An agent at a dialog waits, whether the host says so or the hooks do, and
// so does its workspace.
func TestAnAgentAtADialogWaits(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(
		state.WaitPath(dir, "s2"),
		[]byte(`{"reason":"permission","tool":"Bash"}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	m := testkit.UseHost(t)
	m.Spaces = []agentctl.Workspace{
		{ID: "w1", Status: "blocked"},
		{ID: "w2", Status: "idle"},
		{ID: "w3", Status: "odd"},
	}
	m.Slots = map[string]string{"p1": "a", "p2": "b", "p3": "c"}
	m.Homes = map[string]string{"p1": "w1", "p2": "w2", "p3": "w3"}
	m.States = map[string]agentctl.Status{"p1": "blocked", "p2": "idle", "p3": "odd"}
	m.Sessions = map[string]string{"p2": "s2"}

	c := serveAgents(t, agentsrpc.Options{StateDir: func(context.Context) string { return dir }})

	list, err := c.agents.ListAgents(t.Context(), connect.NewRequest(&agentsv1.ListAgentsRequest{}))
	if err != nil {
		t.Fatal(err)
	}

	spaces, err := c.agents.ListWorkspaces(t.Context(), connect.NewRequest(&agentsv1.ListWorkspacesRequest{}))
	if err != nil {
		t.Fatal(err)
	}

	const waiting, unknown = agentsv1.AgentStatus_AGENT_STATUS_WAITING, agentsv1.AgentStatus_AGENT_STATUS_UNKNOWN

	for i, want := range []agentsv1.AgentStatus{waiting, waiting, unknown} {
		if got := list.Msg.GetAgents()[i].GetStatus(); got != want {
			t.Errorf("agent %d = %v, want %v", i, got, want)
		}

		if got := spaces.Msg.GetWorkspaces()[i].GetAgentStatus(); got != want {
			t.Errorf("workspace %d = %v, want %v", i, got, want)
		}
	}
}

// The daemon closes a caller's workspace for it, and moves the focus to
// focus_id only when the closed workspace is the one the user looks at.
func TestCloseWorkspaceFocusesOnlyFromTheFocusedWorkspace(t *testing.T) {
	for name, tc := range map[string]struct {
		focused string
		want    []string
	}{
		"the user is elsewhere":        {focused: "w4", want: []string{"close w9"}},
		"the user watches the closing": {focused: "w9", want: []string{"focus w1", "close w9"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := testkit.UseAgents(t)
			for _, id := range []string{"w1", "w4", "w9"} {
				m.Spaces = append(m.Spaces, agentctl.Workspace{ID: id, Focused: id == tc.focused})
			}

			c := serveAgents(t, agentsrpc.Options{})

			if _, err := c.agents.CloseWorkspace(t.Context(), connect.NewRequest(&agentsv1.CloseWorkspaceRequest{
				Id: "w9", FocusId: "w1",
			})); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(m.Moves, tc.want) {
				t.Errorf("moves = %v, want %v", m.Moves, tc.want)
			}
		})
	}
}

func TestInboxServiceAnswersThroughTheDeliverer(t *testing.T) {
	dir := t.TempDir()
	a := testkit.Raised(t, dir, asks.Ask{Task: "FT-1", Root: "/r", Project: "r", Drive: 3})

	var resumed []int

	c := serveAgents(t, agentsrpc.Options{
		InboxDir: func(context.Context) string { return dir },
		Deliverer: agents.Deliverer{
			Live: func(asks.Ask) bool { return false },
			Resume: func(_ context.Context, _ io.Writer, a asks.Ask) error {
				resumed = append(resumed, a.Drive)

				return nil
			},
		},
	})

	list, err := c.asks.ListAsks(t.Context(), connect.NewRequest(&agentsv1.ListAsksRequest{}))
	if err != nil {
		t.Fatal(err)
	}

	open := list.Msg.GetOpen()
	if len(open) != 1 || open[0].GetId() != a.Key() || open[0].GetLabels()["task"] != "FT-1" ||
		open[0].GetLabels()["drive"] != "3" || len(open[0].GetQuestions()) != 2 {
		t.Fatalf("open asks = %v", open)
	}

	res, err := c.asks.AnswerAsk(t.Context(), connect.NewRequest(&agentsv1.AnswerAskRequest{
		Id:      a.Key(),
		Answers: []*agentsv1.Answer{{N: 2, Value: "8080"}},
	}))
	if err != nil {
		t.Fatal(err)
	}

	if got := res.Msg.GetAsk(); got.GetAnsweredBy() != agentsv1.AnswerSource_ANSWER_SOURCE_API ||
		got.GetAnswer() == "" || len(resumed) != 1 || resumed[0] != 3 {
		t.Errorf("answered %v, resumed %v; want the API's answer and batch 3 resumed", got, resumed)
	}

	_, err = c.asks.AnswerAsk(t.Context(), connect.NewRequest(&agentsv1.AnswerAskRequest{Id: a.Key()}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("a second answer = %v, want FailedPrecondition", err)
	}
}

// An answer its agent never got leaves the ask open, and the error says so
// instead of calling the answer recorded.
func TestInboxServiceSaysAnUnsentAnswerLeftTheAskOpen(t *testing.T) {
	testkit.UseAgents(t)

	dir := t.TempDir()
	a := testkit.Raised(t, dir, asks.Ask{Task: "FT-1", Root: "/r", Project: "r", Worktree: "/r.FT-1"})

	c := serveAgents(t, agentsrpc.Options{
		InboxDir: func(context.Context) string { return dir },
		Deliverer: agents.Deliverer{
			Live:   func(asks.Ask) bool { return false },
			Prompt: func(context.Context, io.Writer, asks.Ask) error { return agentctl.ErrAgentNotFound },
		},
	})

	_, err := c.asks.AnswerAsk(t.Context(), connect.NewRequest(&agentsv1.AnswerAskRequest{
		Id:      a.Key(),
		Answers: []*agentsv1.Answer{{N: 2, Value: "8080"}},
	}))
	if connect.CodeOf(err) != connect.CodeUnavailable ||
		!strings.Contains(err.Error(), "not delivered, the ask is open again") ||
		strings.Contains(err.Error(), "answer recorded") {
		t.Fatalf("AnswerAsk = %v", err)
	}

	if _, open, _ := asks.Get(dir, a.Key()); !open {
		t.Error("the ask is not open after a failed send")
	}
}
