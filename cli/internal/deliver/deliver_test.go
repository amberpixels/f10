package deliver_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/deliver"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/testenv"
	"github.com/amberpixels/f10/cli/internal/ui"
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
	inbox      string
	told       []string // "<task> <what>: <text>"
}

// setup makes batch 1 started from pane w1:p1 under reports: pane, a second
// agent on the main worktree, and a router whose first pass has set its cursor.
func setup(t *testing.T) *fixture {
	t.Helper()

	return setupMode(t, facts.ReportsPane)
}

func setupMode(t *testing.T, mode string) *fixture {
	t.Helper()

	f := &fixture{root: t.TempDir(), main: t.TempDir(), now: time.Now(), inbox: t.TempDir()}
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

	rec := &drivestore.Record{Created: f.now, Pane: "w1:p1", Reports: mode, Tasks: []drivestore.Task{{ID: "T-1"}}}
	if err := drivestore.Create(f.root, rec); err != nil {
		t.Fatal(err)
	}

	f.r = &deliver.Router{
		Dir:     t.TempDir(),
		Ledgers: func() []string { return []string{ledger.Path(t.Context())} },
		Sinks:   []deliver.Sink{deliver.PaneSink{Host: func() (deliver.Host, error) { return f.h, nil }}},
		Now:     func() time.Time { return f.now },
		Inbox:   func(edition.Edition) string { return f.inbox },
		Tell: func(_ context.Context, ev asknotify.Event) error {
			f.told = append(f.told, ev.Task+" "+ev.What+": "+ev.Text)

			return nil
		},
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

// endHalted ends batch 1 with the halt code, T-1 halted in its record.
func (f *fixture) endHalted(t *testing.T) {
	t.Helper()

	if _, err := drivestore.Update(f.root, 1, func(r *drivestore.Record) {
		r.Tasks[0].Outcome = &drivestore.Outcome{Row: "halted at ship", Code: ui.ExitHalted}
	}); err != nil {
		t.Fatal(err)
	}

	f.record(t, ledger.BatchEnded, "", &ledger.BatchEndedPayload{
		Batch: 1, Code: ui.ExitHalted, Report: "T-1  halted at ship", Root: f.root, Main: f.main,
	})
}

func (f *fixture) halt(t *testing.T) {
	t.Helper()
	f.record(t, ledger.TaskHalted, "T-1", &ledger.TaskHaltedPayload{
		Skill: "ship", Reason: "red", Batch: 1, Root: f.root, Main: f.main,
	})
}

func (f *fixture) ask(t *testing.T) {
	t.Helper()
	f.record(t, ledger.AskRaised, "T-1", &ledger.AskRaisedPayload{Ask: &ledger.Ask{
		Id: "ask-1", Text: "merge now?",
		Labels: map[string]string{"root": f.root, "task": "T-1", "main": f.main, "batch": "1"},
	}})
}

func (f *fixture) wantTold(t *testing.T, told ...string) {
	t.Helper()

	if strings.Join(f.told, "\n") != strings.Join(told, "\n") {
		t.Fatalf("notified %q, want %q", f.told, told)
	}
}

// wantNotices checks the notice files of batch 1, as "<kind>[.<task>]: <text>".
func (f *fixture) wantNotices(t *testing.T, want ...string) {
	t.Helper()

	entries, _ := os.ReadDir(asks.NoticesDir(f.inbox))

	var got []string

	for _, e := range entries {
		text, _ := os.ReadFile(filepath.Join(asks.NoticesDir(f.inbox), e.Name()))
		_, kind, _ := strings.Cut(e.Name(), ".1.")
		got = append(got, kind+": "+strings.TrimSpace(string(text)))
	}

	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("notices = %q, want %q", got, want)
	}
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

// No other pane ever gets a prompt: a starting pane busy for the whole wait,
// or gone, drops it, with an idle agent on the main worktree left alone.
func TestBusyPastTheWaitPromptsNobodyElse(t *testing.T) {
	f := setup(t)
	f.h.starting(agentctl.StatusWorking)
	f.end(t)
	f.pass(t)

	f.now = f.now.Add(deliver.PaneWait)
	f.pass(t)
	f.pass(t)

	f.want(t)

	if f.r.Pending() {
		t.Error("an end past its pane's wait still pending")
	}
}

func TestClosedPanePromptsNobodyElse(t *testing.T) {
	f := setup(t)
	f.h.agents = f.h.agents[1:]
	f.end(t)
	f.halt(t)
	f.pass(t)
	f.now = f.now.Add(deliver.HaltGrace)
	f.pass(t)

	f.want(t)
	f.wantTold(t, "T-1 halted: ship: red")

	if f.r.Pending() {
		t.Error("an end no pane can take still pending")
	}
}

// With no setting nothing is typed into any pane, the idle starting one
// included: an end shows as a notice, a halt as a notice and a notification.
func TestStatusModeTypesNothing(t *testing.T) {
	f := setupMode(t, "")
	f.ask(t)
	f.halt(t)
	f.pass(t)
	f.now = f.now.Add(deliver.HaltGrace)
	f.pass(t)

	f.want(t)
	f.wantTold(t, "T-1 halted: ship: red")
	f.wantNotices(t, "halt.T-1: T-1 halted")

	f.end(t)
	f.pass(t)
	f.pass(t)

	f.want(t)
	f.wantTold(t, "T-1 halted: ship: red")
	f.wantNotices(t, "done: T-1 done")

	if f.r.Pending() {
		t.Error("a status batch left a delivery pending")
	}
}

func TestNotifyModeNotifiesAnEndOnce(t *testing.T) {
	f := setupMode(t, facts.ReportsNotify)
	f.end(t)
	f.pass(t)
	f.pass(t)

	f.want(t)
	f.wantTold(t, "T-1 ended: T-1 done")
}

// A parent that closed shows on the status line and prompts and notifies
// nobody. Any other outcome shows nothing.
func TestAClosedParentIsShown(t *testing.T) {
	f := setup(t)

	for _, outcome := range []string{ledger.ParentLeft, ledger.ParentKept, ledger.ParentSettled, ledger.ParentClosed} {
		f.record(t, ledger.ParentDelivered, "T-9", &ledger.ParentDeliveredPayload{
			Parent: "T-9", Outcome: outcome, Root: f.root,
		})

		if outcome != ledger.ParentClosed {
			f.pass(t)
			f.wantNotices(t)
		}
	}

	f.pass(t)
	f.pass(t)
	f.want(t)
	f.wantTold(t)

	name := filepath.Join(asks.NoticesDir(f.inbox), asks.ProjectHash(f.root)+".0.done.T-9")
	if text, err := os.ReadFile(name); err != nil || string(text) != "T-9 closed\n" {
		t.Errorf("notice = %q, %v", text, err)
	}
}

// A halt notifies when it happens, from its row here or from the drive for
// a halt that writes none, so a halted end never notifies, in any mode.
func TestAHaltedEndNeverNotifies(t *testing.T) {
	for _, mode := range []string{"", facts.ReportsNotify, facts.ReportsPane} {
		f := setupMode(t, mode)
		f.endHalted(t)
		f.pass(t)
		f.pass(t)

		f.wantTold(t)
		f.wantNotices(t, "halt: T-1 halted")
	}
}

// A task's halt already on the status line is not counted again by its
// batch's halted end.
func TestAHaltedEndKeepsItsTasksHalts(t *testing.T) {
	f := setupMode(t, facts.ReportsNotify)
	f.halt(t)
	f.pass(t)
	f.endHalted(t)
	f.pass(t)

	f.wantTold(t, "T-1 halted: ship: red")
	f.wantNotices(t, "halt.T-1: T-1 halted")
}

// A batch the user stopped ends with the halt code, but it is no halt: it
// shows as finished, which a status read clears, and notifies nobody.
func TestAStoppedBatchIsNoHalt(t *testing.T) {
	f := setupMode(t, facts.ReportsNotify)
	now := f.now

	if _, err := drivestore.Update(f.root, 1, func(r *drivestore.Record) { r.Cancelled = &now }); err != nil {
		t.Fatal(err)
	}

	f.endHalted(t)
	f.pass(t)

	f.wantTold(t)
	f.wantNotices(t, "done: T-1 stopped")
}

// A notice names every task it tells of and a notification counts them, a
// bundle's entry as each task in it. A batch the user stopped tells of the
// tasks still open, one waiting on an ask included.
func TestAnEndCountsTasks(t *testing.T) {
	halted := &drivestore.Outcome{Row: "halted at ship", Code: ui.ExitHalted}
	cancelled := &drivestore.Outcome{Row: "cancelled", Code: ui.ExitHalted}
	asking := &drivestore.Outcome{Row: "asking", Code: ui.ExitAsk}
	finished := &drivestore.Outcome{Row: "finished"}

	for name, c := range map[string]struct {
		tasks []drivestore.Task
		stop  bool
		want  string
		told  string
	}{
		"a bundle among the others": {
			tasks: []drivestore.Task{{ID: "T-1"}, {ID: "T-2+T-3"}, {ID: "T-4"}}, want: "done: T-1+T-2+T-3+T-4 done", told: "T-1 ended: T-1 done +3",
		},
		"a bundle leading": {
			tasks: []drivestore.Task{{ID: "T-1+T-2"}, {ID: "T-3"}}, want: "done: T-1+T-2+T-3 done", told: "T-1+T-2 ended: T-1+T-2 done +1",
		},
		"halted": {
			tasks: []drivestore.Task{
				{ID: "T-1", Outcome: finished}, {ID: "T-2", Outcome: halted}, {ID: "T-3+T-4", Outcome: halted},
			},
			want: "halt: T-2+T-3+T-4 halted",
		},
		"stopped by the user": {
			tasks: []drivestore.Task{
				{ID: "T-1", Outcome: finished}, {ID: "T-2", Outcome: cancelled}, {ID: "T-3+T-4", Outcome: cancelled},
			},
			stop: true, want: "done: T-2+T-3+T-4 stopped",
		},
		"stopped while a task asks": {
			tasks: []drivestore.Task{{ID: "T-1", Outcome: asking}, {ID: "T-2", Outcome: cancelled}},
			stop:  true, want: "done: T-1+T-2 stopped",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setupMode(t, facts.ReportsNotify)

			if _, err := drivestore.Update(f.root, 1, func(r *drivestore.Record) {
				r.Tasks = c.tasks
				if c.stop {
					r.Cancelled = &f.now
				}
			}); err != nil {
				t.Fatal(err)
			}

			code := 0
			for _, task := range c.tasks {
				if task.Outcome != nil {
					code = max(code, task.Outcome.Code)
				}
			}

			f.record(t, ledger.BatchEnded, "", &ledger.BatchEndedPayload{
				Batch: 1, Code: int32(code), Root: f.root, Main: f.main,
			})
			f.pass(t)
			f.wantNotices(t, c.want)

			if c.told == "" {
				f.wantTold(t)
			} else {
				f.wantTold(t, c.told)
			}
		})
	}
}

// Under pane a busy starting pane holds the prompt, never the notification.
func TestPaneModeNotifiesAHaltAtOnce(t *testing.T) {
	f := setup(t)
	f.h.starting(agentctl.StatusWorking)
	f.halt(t)
	f.pass(t)

	f.want(t)
	f.wantTold(t, "T-1 halted: ship: red")
}

func TestAnAskNeverNotifiesFromTheRouter(t *testing.T) {
	for _, mode := range []string{"", facts.ReportsNotify, facts.ReportsPane} {
		f := setupMode(t, mode)
		f.ask(t)
		f.pass(t)
		f.wantTold(t)
	}
}

// A delivery kept from a release that always prompted types nothing once
// the batch's mode is not pane.
func TestAKeptDeliveryIsDroppedOnceTheModeIsNotPane(t *testing.T) {
	f := setup(t)
	f.h.starting(agentctl.StatusWorking)
	f.end(t)
	f.pass(t)

	if _, err := drivestore.Update(f.root, 1, func(r *drivestore.Record) { r.Reports = "" }); err != nil {
		t.Fatal(err)
	}

	f.h.starting(agentctl.StatusIdle)
	f.pass(t)
	f.want(t)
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

func TestAFailedSendIsDroppedAfterThreeTries(t *testing.T) {
	f := setup(t)
	f.h.fail = errors.New("pane gone")
	f.end(t)

	for range 3 {
		f.pass(t)
	}

	f.h.fail = nil
	f.pass(t)

	// three failures on the starting pane drop it, and no other pane gets it
	f.want(t)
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

// A halted task that runs again is left out of its batch's end. With no
// other halt the end shows none.
func TestAHaltedEndLeavesOutATaskThatRunsAgain(t *testing.T) {
	for _, c := range []struct {
		name  string
		tasks []string
		want  []string
	}{
		{"alone", []string{"T-1"}, nil},
		{"beside another halt", []string{"T-1", "T-2"}, []string{"halt: T-2 halted"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := setupMode(t, facts.ReportsNotify)
			f.r.RunsAgain = func(string) func(string, time.Time) bool {
				return func(row string, since time.Time) bool { return row == "T-1" && !since.IsZero() }
			}

			f.endHalted(t)

			if _, err := drivestore.Update(f.root, 1, func(r *drivestore.Record) {
				r.Tasks = nil
				for _, id := range c.tasks {
					r.Tasks = append(r.Tasks, drivestore.Task{
						ID: id, Outcome: &drivestore.Outcome{Row: "halted at ship", Code: ui.ExitHalted, At: f.now},
					})
				}
			}); err != nil {
				t.Fatal(err)
			}

			f.pass(t)
			f.wantNotices(t, c.want...)
		})
	}
}
