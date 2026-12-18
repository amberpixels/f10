package deliver_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/deliver"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// host is an agent host in memory. It holds its agents and their
// workspaces, each input box's draft, and the prompts it took.
type host struct {
	agents  []agentctl.AgentInfo
	spaces  []agentctl.Workspace
	drafts  map[string]bool
	prompts []string // "<name>: <first line>"
	onSend  func()
	fail    error
	noBox   bool // the screen shows a dialog, no input box
}

func (h *host) Agents(context.Context) ([]agentctl.AgentInfo, error) { return h.agents, nil }

func (h *host) Workspaces(context.Context) ([]agentctl.Workspace, error) { return h.spaces, nil }

func (h *host) Prompt(_ context.Context, name, text string) error {
	if h.onSend != nil {
		h.onSend()
	}

	if h.fail != nil {
		return h.fail
	}

	first, _, _ := strings.Cut(text, "\n")
	h.prompts = append(h.prompts, name+": "+first)

	return nil
}

func (h *host) ScreenANSI(_ context.Context, name string) (string, error) {
	if h.noBox {
		return "Do you want to proceed?\n❯ 1. Yes\n  2. No\n", nil
	}

	if h.drafts[name] {
		return "────────────\n❯ half a thought\n────────────\n", nil
	}

	return "────────────\n❯ \n────────────\n", nil
}

// starting sets the starting pane w1:p1's status.
func (h *host) starting(s agentctl.Status) {
	for i := range h.agents {
		if h.agents[i].Name == "w1:p1" {
			h.agents[i].Status = s
		}
	}
}

type fixture struct {
	root, main string
	h          *host
	r          *deliver.Router
	now        time.Time
}

// setup makes batch 1 started from pane w1:p1, a second agent on the main
// worktree, and a router whose first pass has set its cursor.
func setup(t *testing.T) *fixture {
	t.Helper()

	f := &fixture{root: t.TempDir(), main: t.TempDir(), now: time.Now()}
	f.h = &host{
		agents: []agentctl.AgentInfo{
			{Name: "w1:p1", Slot: "w1:p1", Workspace: "w1", Status: agentctl.StatusIdle},
			{Name: "w2:p1", Slot: "w2:p1", Workspace: "w2", Status: agentctl.StatusIdle},
			{Name: "t-1-abc", Slot: "w3:p1", Workspace: "w3", Status: agentctl.StatusIdle},
		},
		spaces: []agentctl.Workspace{
			{ID: "w3", Path: t.TempDir()}, // the task's worktree
			{ID: "w1", Path: f.main},
			{ID: "w2", Path: f.main},
		},
		drafts: map[string]bool{},
	}

	rec := &drivestore.Record{Created: f.now, Pane: "w1:p1", Tasks: []drivestore.Task{{ID: "T-1"}}}
	if err := drivestore.Create(f.root, rec); err != nil {
		t.Fatal(err)
	}

	f.r = &deliver.Router{
		Dir:     t.TempDir(),
		Ledgers: func() []string { return []string{ledger.Path(t.Context())} },
		Sinks:   []deliver.Sink{deliver.PaneSink{Host: func() (deliver.Host, error) { return f.h, nil }}},
		Now:     func() time.Time { return f.now },
	}

	f.pass(t)

	return f
}

func (f *fixture) pass(t *testing.T) {
	t.Helper()

	if err := f.r.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) record(t *testing.T, kind, task string, payload any) {
	t.Helper()

	e, err := ledger.NewEvent(kind, payload)
	if err != nil {
		t.Fatal(err)
	}

	e.At, e.Task = f.now, task
	ledger.Record(t.Context(), e)
}

func (f *fixture) end(t *testing.T) {
	t.Helper()
	f.record(t, ledger.BatchEnded, "", &ledger.BatchEndedPayload{
		Batch: 1, Report: "T-1  finished", Root: f.root, Main: f.main,
	})
}

func (f *fixture) want(t *testing.T, prompts ...string) {
	t.Helper()

	if strings.Join(f.h.prompts, "\n") != strings.Join(prompts, "\n") {
		t.Fatalf("prompts = %q, want %q", f.h.prompts, prompts)
	}
}

func TestIdleStartingPaneGetsTheEnd(t *testing.T) {
	f := setup(t)
	f.end(t)
	f.pass(t)
	f.pass(t)

	f.want(t, "w1:p1: f10 · batch 1 ended")

	if f.r.Pending() {
		t.Error("a delivered end still pending")
	}
}

func TestBusyStartingPaneWaitsThenGetsIt(t *testing.T) {
	f := setup(t)
	f.h.starting(agentctl.StatusWorking)
	f.end(t)
	f.pass(t)
	f.want(t)

	if !f.r.Pending() {
		t.Fatal("a waiting end is not pending, so the daemon could idle out")
	}

	f.h.starting(agentctl.StatusDone)
	f.pass(t)
	f.want(t, "w1:p1: f10 · batch 1 ended")
}

func TestDraftHoldsLikeABusyPane(t *testing.T) {
	f := setup(t)
	f.h.drafts["w1:p1"] = true
	f.end(t)
	f.pass(t)
	f.want(t)

	delete(f.h.drafts, "w1:p1")
	f.pass(t)
	f.want(t, "w1:p1: f10 · batch 1 ended")
}

func TestBusyPastTheWaitFallsBackToTheMainWorktree(t *testing.T) {
	f := setup(t)
	f.h.starting(agentctl.StatusWorking)
	f.end(t)
	f.pass(t)

	f.now = f.now.Add(deliver.PaneWait)
	f.pass(t)
	f.pass(t)

	// the task's own agent is on its worktree, never the main one
	f.want(t, "w2:p1: f10 · batch 1 ended")
}

func TestClosedPaneFallsBackAtOnce(t *testing.T) {
	f := setup(t)
	f.h.agents = f.h.agents[1:]
	f.end(t)
	f.pass(t)

	f.want(t, "w2:p1: f10 · batch 1 ended")
}

func TestNoPaneAtAllDropsIt(t *testing.T) {
	f := setup(t)
	f.h.agents = f.h.agents[2:]
	f.end(t)
	f.pass(t)
	f.want(t)

	if f.r.Pending() {
		t.Error("an end no pane can take still pending")
	}
}

func TestHaltFoldsIntoItsBatchEnd(t *testing.T) {
	f := setup(t)
	f.record(t, ledger.TaskHalted, "T-1", &ledger.TaskHaltedPayload{
		Skill: "ship", Reason: "red", Batch: 1, Root: f.root, Main: f.main,
	})
	f.end(t)
	f.pass(t)

	f.now = f.now.Add(deliver.HaltGrace)
	f.pass(t)

	f.want(t, "w1:p1: f10 · batch 1 ended")
}

func TestHaltAloneIsDeliveredAfterItsGrace(t *testing.T) {
	f := setup(t)
	f.record(t, ledger.TaskHalted, "T-1", &ledger.TaskHaltedPayload{
		Skill: "ship", Reason: "red", Batch: 1, Root: f.root, Main: f.main,
	})
	f.pass(t)
	f.want(t)

	f.now = f.now.Add(deliver.HaltGrace)
	f.pass(t)
	f.want(t, "w1:p1: f10 · batch 1 halted T-1")
}

func TestBatchlessAskFindsItsBatchByTask(t *testing.T) {
	f := setup(t)
	// the Stop hook raises first, with no batch label
	f.record(t, ledger.AskRaised, "T-1", &ledger.AskRaisedPayload{Ask: &ledger.Ask{
		Id: "ask-1", Text: "merge now?",
		Labels: map[string]string{"root": f.root, "task": "T-1", "main": f.main},
	}})
	f.pass(t)

	f.want(t, "w1:p1: f10 · batch 1 asks T-1")
}

func TestAnsweredAskIsNotDelivered(t *testing.T) {
	f := setup(t)
	f.h.starting(agentctl.StatusWorking)
	f.record(t, ledger.AskRaised, "T-1", &ledger.AskRaisedPayload{Ask: &ledger.Ask{
		Id: "ask-1", Labels: map[string]string{"root": f.root, "task": "T-1", "batch": "1", "main": f.main},
	}})
	f.pass(t)
	f.record(t, ledger.AskAnswered, "T-1", &ledger.AskAnsweredPayload{Id: "ask-1"})
	f.h.starting(agentctl.StatusIdle)
	f.pass(t)

	f.want(t)
}

func TestARestartMidSendNeverSendsTwice(t *testing.T) {
	f := setup(t)
	f.end(t)

	// a second daemon reading the same state while the first one sends
	again := *f.r
	f.h.onSend = func() {
		f.h.onSend = nil
		if err := again.Pass(t.Context()); err != nil {
			t.Error(err)
		}
	}

	f.pass(t)
	f.want(t, "w1:p1: f10 · batch 1 ended")
}

func TestAFailedSendWaitsThenMovesOn(t *testing.T) {
	f := setup(t)
	f.h.fail = errors.New("pane gone")
	f.end(t)

	for range 3 {
		f.pass(t)
	}

	f.h.fail = nil
	f.pass(t)

	f.want(t, "w2:p1: f10 · batch 1 ended")
}

// Every kind of delivery is read as injected, so it never answers the
// pane's own ask, and shows as a few plain lines with no tag frame.
func TestADeliveryReadsAsInjected(t *testing.T) {
	f := setup(t)

	var got []string

	f.r.Sinks = []deliver.Sink{deliver.PaneSink{Host: func() (deliver.Host, error) {
		return &recorder{host: f.h, got: &got}, nil
	}}}
	f.record(t, ledger.AskRaised, "T-1", &ledger.AskRaisedPayload{Ask: &ledger.Ask{
		Id: "ask-1", Text: "merge now?",
		Labels: map[string]string{"root": f.root, "task": "T-1", "main": f.main, "batch": "1"},
	}})
	f.record(t, ledger.TaskHalted, "T-1", &ledger.TaskHaltedPayload{
		Skill: "ship", Reason: "red", Batch: 1, Root: f.root, Main: f.main,
	})
	f.pass(t)
	f.now = f.now.Add(deliver.HaltGrace)
	f.pass(t)
	f.end(t)
	f.pass(t)

	if len(got) != 3 {
		t.Fatalf("delivered %d prompts, want 3: %q", len(got), got)
	}

	for _, text := range got {
		if !asknotify.Injected(text) {
			t.Errorf("a delivery would be read as a typed answer:\n%s", text)
		}

		if strings.Contains(text, "<") || strings.Count(text, "\n") > 4 {
			t.Errorf("a delivery is not a few plain lines:\n%s", text)
		}
	}

	if want := "f10 · batch 1 ended\nT-1  finished\nreply: "; !strings.HasPrefix(got[2], want) {
		t.Errorf("batch end = %q, want it to open %q", got[2], want)
	}
}

type recorder struct {
	*host

	got *[]string
}

func (r *recorder) Prompt(_ context.Context, _, text string) error {
	*r.got = append(*r.got, text)

	return nil
}

func TestABlockedPaneIsBusy(t *testing.T) {
	f := setup(t)
	f.h.starting("blocked")
	f.end(t)
	f.pass(t)
	f.want(t)

	f.h.starting(agentctl.StatusIdle)
	f.pass(t)
	f.want(t, "w1:p1: f10 · batch 1 ended")
}

func TestAScreenWithNoInputBoxIsBusy(t *testing.T) {
	f := setup(t)
	f.h.noBox = true
	f.end(t)
	f.pass(t)
	f.want(t)
}

// a batch with no starting pane was followed in its own shell: nobody asked
// for a report, so no agent on the main worktree gets one
func TestABatchWithNoPaneIsNeverDelivered(t *testing.T) {
	f := setup(t)

	if _, err := drivestore.Update(f.root, 1, func(r *drivestore.Record) { r.Pane = "" }); err != nil {
		t.Fatal(err)
	}

	f.end(t)
	f.pass(t)
	f.want(t)

	if f.r.Pending() {
		t.Error("an unreported batch's end still pending")
	}
}

// another edition's batch records into its own ledger, which the router
// reads from its first row once it appears
func TestAnotherEditionsLedgerIsRead(t *testing.T) {
	f := setup(t)
	own := ledger.Path(t.Context())
	other := filepath.Join(t.TempDir(), "acme.db")
	f.r.Ledgers = func() []string { return []string{own, other} }

	// the test env pins every edition to one file: point acme's at its own
	t.Setenv(ledger.PathEnv, other)

	e, err := ledger.NewEvent(ledger.BatchEnded, &ledger.BatchEndedPayload{Batch: 1, Root: f.root, Main: f.main})
	if err != nil {
		t.Fatal(err)
	}

	e.At = f.now
	ledger.RecordAs(edition.Of("acme"), e)
	f.pass(t)

	f.want(t, "w1:p1: acme · batch 1 ended")
}
