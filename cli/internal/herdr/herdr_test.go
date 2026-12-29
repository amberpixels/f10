package herdr

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// fake answers shell.Capture for herdr with scripted results, one per call
// with the last repeating, and records the arguments it was called with.
func fake(t *testing.T, res ...shell.Result) *[]string {
	t.Helper()

	var calls []string

	seam.Swap(t, &shell.Capture, func(_ context.Context, _, name string, args ...string) (shell.Result, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))

		next := res[0]
		if len(res) > 1 {
			res = res[1:]
		}

		return next, nil
	})

	return &calls
}

func TestAvailable(t *testing.T) {
	seam.Swap(t, &shell.Has, func(string) bool { return true })

	t.Setenv("HERDR_ENV", "")

	if err := Available(); !errors.Is(err, ErrNotInside) {
		t.Errorf("Available outside herdr = %v, want ErrNotInside", err)
	}

	t.Setenv("HERDR_ENV", "1")

	if err := Available(); err != nil {
		t.Errorf("Available inside herdr = %v", err)
	}

	seam.Swap(t, &shell.Has, func(string) bool { return false })

	if err := Available(); !errors.Is(err, ErrNotInside) {
		t.Errorf("Available without the binary = %v, want ErrNotInside", err)
	}
}

func TestOpenWorktreeReadsIds(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"id":"x","result":{"type":"worktree_opened",` +
		`"workspace":{"workspace_id":"ws:3","label":"GH-1"},"root_pane":{"pane_id":"pane:7"},"already_open":false}}`})

	ws, err := OpenWorktree(t.Context(), "/repo", "/repo.GH-1", "GH-1")
	if err != nil {
		t.Fatal(err)
	}

	if ws.ID != "ws:3" || ws.RootPane != "pane:7" || ws.AlreadyOpen {
		t.Errorf("OpenWorktree = %+v, want ws:3/pane:7, not already open", ws)
	}

	if want := "herdr worktree open --cwd /repo --path /repo.GH-1 --label GH-1"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}
}

func TestOpenWorktreeReportsAlreadyOpen(t *testing.T) {
	fake(
		t,
		shell.Result{
			Stdout: `{"result":{"workspace":{"workspace_id":"ws:3"},"root_pane":{"pane_id":"pane:7"},"already_open":true}}`,
		},
	)

	ws, err := OpenWorktree(t.Context(), "/repo", "/p", "l")
	if err != nil {
		t.Fatal(err)
	}

	if !ws.AlreadyOpen {
		t.Error("already_open was not read")
	}
}

func TestOpenWorktreeMissingField(t *testing.T) {
	fake(t, shell.Result{Stdout: `{"result":{"workspace":{"workspace_id":"ws:3"}}}`})

	_, err := OpenWorktree(t.Context(), "/repo", "/p", "l")
	if err == nil || !strings.Contains(err.Error(), "root_pane.pane_id") {
		t.Errorf("err = %v, want it to name the missing field", err)
	}
}

func TestFailureCarriesHerdrsMessage(t *testing.T) {
	fake(
		t,
		shell.Result{
			Code:   1,
			Stderr: `{"id":"x","error":{"code":"worktree_open_failed","message":"not a git worktree"}}`,
		},
	)

	err := StartAgent(t.Context(), "/repo", "gh-1", "claude", "pane:7", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "worktree_open_failed: not a git worktree") {
		t.Errorf("err = %v, want herdr's code and message", err)
	}

	fake(t, shell.Result{Code: 1, Stderr: "plain text"})

	err = Prompt(t.Context(), "/repo", "gh-1", "hi")
	if err == nil || !strings.Contains(err.Error(), "plain text") {
		t.Errorf("err = %v, want the raw stderr", err)
	}
}

func TestWorkspacesReadsTheListing(t *testing.T) {
	calls := fake(
		t,
		shell.Result{Stdout: `{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[` +
			`{"workspace_id":"wJA","label":"f10","focused":false,"agent_status":"done",` +
			`"worktree":{"checkout_path":"/code/f10","is_linked_worktree":false}},` +
			`{"workspace_id":"wJ2","label":"orb","focused":true}]}}`},
	)

	list, err := Workspaces(t.Context(), "/code/f10")
	if err != nil {
		t.Fatal(err)
	}

	if len(list) != 2 {
		t.Fatalf("Workspaces = %+v, want two", list)
	}

	if list[0] != (Listed{ID: "wJA", Label: "f10", Path: "/code/f10", Agent: "done"}) {
		t.Errorf("first = %+v", list[0])
	}

	if list[1] != (Listed{ID: "wJ2", Label: "orb", Focused: true}) {
		t.Errorf("second = %+v, want no path for a workspace without a worktree", list[1])
	}

	if want := "herdr workspace list"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}
}

func TestPanesReadsTheListing(t *testing.T) {
	calls := fake(
		t,
		shell.Result{Stdout: `{"id":"cli:pane:list","result":{"type":"pane_list","panes":[` +
			`{"pane_id":"wM6:p1","agent":"claude","agent_status":"idle","workspace_id":"wM6"},` +
			`{"pane_id":"wM6:p2","workspace_id":"wM6"}]}}`},
	)

	panes, err := Panes(t.Context(), "/code/f10", "wM6")
	if err != nil {
		t.Fatal(err)
	}

	want := []Pane{{ID: "wM6:p1", Agent: "claude"}, {ID: "wM6:p2"}}
	if len(panes) != len(want) || panes[0] != want[0] || panes[1] != want[1] {
		t.Errorf("Panes = %+v, want %+v", panes, want)
	}

	if want := "herdr pane list --workspace wM6"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}
}

func TestFocusAndCloseAddressTheWorkspace(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{}}`})

	if err := FocusWorkspace(t.Context(), "/repo", "ws:1"); err != nil {
		t.Fatal(err)
	}

	if err := CloseWorkspace(t.Context(), "/repo", "ws:9"); err != nil {
		t.Fatal(err)
	}

	if (*calls)[0] != "herdr workspace focus ws:1" || (*calls)[1] != "herdr workspace close ws:9" {
		t.Errorf("calls = %v", *calls)
	}

	fake(t, shell.Result{Code: 1, Stderr: `{"error":{"code":"workspace_not_found","message":"no workspace ws:9"}}`})

	err := CloseWorkspace(t.Context(), "/repo", "ws:9")
	if err == nil || !strings.Contains(err.Error(), "workspace_not_found: no workspace ws:9") {
		t.Errorf("err = %v, want herdr's code and message", err)
	}
}

// busy is herdr's answer while the pane's shell is still starting.
var busy = shell.Result{
	Code:   1,
	Stderr: `{"error":{"code":"agent_pane_busy","message":"agent target pane pane:7 is not an available shell"}}`,
}

// shortWait shrinks StartAgent's wait so a test never sits it out.
func shortWait(t *testing.T, deadline time.Duration) {
	t.Helper()

	seam.Swap(t, &StartDeadline, deadline)
	seam.Swap(t, &StartPoll, time.Millisecond)
}

func TestErrorCarriesCodeAndMessage(t *testing.T) {
	fake(t, busy)
	shortWait(t, 0)

	err := StartAgent(t.Context(), "/repo", "gh-1", "claude", "pane:7", nil, nil)

	var he *Error
	if !errors.As(err, &he) {
		t.Fatalf("err = %v, want an *Error", err)
	}

	if he.Code != CodePaneBusy || he.Op != "herdr agent start" || !IsCode(err, CodePaneBusy) {
		t.Errorf("Error = %+v", he)
	}

	if want := "herdr agent start: agent_pane_busy: agent target pane pane:7 is not an available shell"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}

	if IsCode(errors.New("agent_pane_busy"), CodePaneBusy) {
		t.Error("a plain error matched a herdr code")
	}
}

func TestStartAgentPassesAgentArgs(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{}}`}, shell.Result{Stdout: `{"result":{}}`})

	if err := StartAgent(
		t.Context(),
		"/repo",
		"gh-1",
		"claude",
		"pane:7",
		[]string{"--model", "opus"},
		nil,
	); err != nil {
		t.Fatal(err)
	}

	if err := StartAgent(t.Context(), "/repo", "gh-1", "claude", "pane:7", nil, nil); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"herdr agent start gh-1 --kind claude --pane pane:7 -- --model opus",
		"herdr agent start gh-1 --kind claude --pane pane:7",
	}
	if strings.Join(*calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls = %q, want %q", *calls, want)
	}
}

func TestStartAgentWaitsOutABusyPane(t *testing.T) {
	calls := fake(t, busy, busy, shell.Result{Stdout: `{"result":{}}`})
	shortWait(t, time.Minute)

	if err := StartAgent(t.Context(), "/repo", "gh-1", "claude", "pane:7", nil, nil); err != nil {
		t.Fatal(err)
	}

	if len(*calls) != 3 {
		t.Errorf("calls = %v, want three tries", *calls)
	}
}

// canonical is herdr's answer to a long start line while the pane's shell
// is still in its rc files, before its line editor leaves canonical mode.
var canonical = shell.Result{
	Code: 1,
	Stderr: `{"error":{"code":"agent_start_input_failed","message":"input contains a 1212-byte line ` +
		`but the terminal is in canonical mode with a 1024-byte limit; wait for the shell prompt and retry"}}`,
}

func TestStartAgentWaitsOutACanonicalShell(t *testing.T) {
	calls := fake(t, canonical, canonical, shell.Result{Stdout: `{"result":{}}`})
	shortWait(t, time.Minute)

	long := strings.Repeat("x", 1500)
	if err := StartAgent(t.Context(), "/repo", "gh-1", "claude", "pane:7", []string{long}, nil); err != nil {
		t.Fatal(err)
	}

	if len(*calls) != 3 || !strings.HasSuffix((*calls)[2], "-- "+long) {
		t.Errorf("calls = %d, want three tries with the prompt still on the command line", len(*calls))
	}
}

func TestStartAgentReturnsOtherInputFailuresAtOnce(t *testing.T) {
	calls := fake(t, shell.Result{
		Code:   1,
		Stderr: `{"error":{"code":"agent_start_input_failed","message":"pty actor closed"}}`,
	})
	shortWait(t, time.Minute)

	err := StartAgent(t.Context(), "/repo", "gh-1", "claude", "pane:7", nil, nil)
	if !IsCode(err, CodeStartInputFailed) || len(*calls) != 1 {
		t.Errorf("err = %v after %d calls, want the input failure after one", err, len(*calls))
	}
}

func TestAgentNotReadyMatchesTheBackendError(t *testing.T) {
	err := error(&Error{Op: "herdr agent prompt", Code: CodeAgentNotReady, Message: "not active"})
	if !errors.Is(err, agentctl.ErrAgentNotReady) || errors.Is(err, agentctl.ErrAgentNotFound) {
		t.Errorf("errors.Is mismatched %v", err)
	}
}

// On synctest's clock, so a goroutine held up past the deadline before its
// first retry cannot make the count come out as one.
func TestStartAgentGivesUpAtTheDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := fake(t, busy)
		shortWait(t, 20*time.Millisecond)

		err := StartAgent(t.Context(), "/repo", "gh-1", "claude", "pane:7", nil, nil)
		if !IsCode(err, CodePaneBusy) {
			t.Errorf("err = %v, want herdr's busy error", err)
		}

		if len(*calls) < 2 {
			t.Errorf("calls = %v, want it retried before giving up", *calls)
		}
	})
}

func TestStartAgentReturnsOtherErrorsAtOnce(t *testing.T) {
	calls := fake(t, shell.Result{Code: 1, Stderr: `{"error":{"code":"pane_not_found","message":"no pane pane:7"}}`})
	shortWait(t, time.Minute)

	err := StartAgent(t.Context(), "/repo", "gh-1", "claude", "pane:7", nil, nil)
	if !IsCode(err, "pane_not_found") || len(*calls) != 1 {
		t.Errorf("err = %v after %d calls, want pane_not_found after one", err, len(*calls))
	}
}

func TestStartAgentStopsWithTheContext(t *testing.T) {
	fake(t, busy)
	shortWait(t, time.Minute)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := StartAgent(ctx, "/repo", "gh-1", "claude", "pane:7", nil, nil)
	if !errors.Is(err, context.Canceled) || !IsCode(err, CodePaneBusy) {
		t.Errorf("err = %v, want the busy error joined with the cancellation", err)
	}
}

func TestAgentExists(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{"agent":{"name":"gh-1"}}}`})

	if ok, err := AgentExists(t.Context(), "/repo", "gh-1"); !ok || err != nil {
		t.Errorf("AgentExists = %v, %v, want true", ok, err)
	}

	if want := "herdr agent get gh-1"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}

	fake(t, shell.Result{
		Code:   1,
		Stderr: `{"error":{"code":"agent_not_found","message":"agent target gh-1 not found"}}`,
	})

	if ok, err := AgentExists(t.Context(), "/repo", "gh-1"); ok || err != nil {
		t.Errorf("AgentExists = %v, %v, want false with no error", ok, err)
	}

	fake(t, shell.Result{Code: 1, Stderr: "socket gone"})

	if _, err := AgentExists(t.Context(), "/repo", "gh-1"); err == nil {
		t.Error("AgentExists swallowed a failure other than agent_not_found")
	}
}

func TestPaneIdleShell(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{"process_info":{"foreground_process_group_id":56060,` +
		`"foreground_processes":[{"name":"zsh","pid":56060}],"pane_id":"pane:7","shell_pid":56060}}}`})

	if idle, err := PaneIdleShell(t.Context(), "/repo", "pane:7"); !idle || err != nil {
		t.Errorf("PaneIdleShell = %v, %v, want an idle shell", idle, err)
	}

	if want := "herdr pane process-info --pane pane:7"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}

	fake(t, shell.Result{Stdout: `{"result":{"process_info":{"foreground_process_group_id":6179,` +
		`"foreground_processes":[{"name":"claude","pid":6179}],"pane_id":"pane:7","shell_pid":6030}}}`})

	if idle, err := PaneIdleShell(t.Context(), "/repo", "pane:7"); idle || err != nil {
		t.Errorf("PaneIdleShell = %v, %v, want a busy pane", idle, err)
	}

	fake(t, shell.Result{Stdout: `{"result":{}}`})

	if idle, _ := PaneIdleShell(t.Context(), "/repo", "pane:7"); idle {
		t.Error("a pane with no process info read as an idle shell")
	}
}

// The clock is synctest's, so a gap between two reports is the code's own
// and never the scheduler's.
func TestStartAgentReportsTheWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake(t, busy)
		shortWait(t, 600*time.Millisecond)

		seam.Swap(t, &StartPoll, 5*time.Millisecond)
		seam.Swap(t, &StartReport, 100*time.Millisecond)

		var waits []time.Duration

		_ = StartAgent(
			t.Context(),
			"/repo",
			"gh-1",
			"claude",
			"pane:7",
			nil,
			func(d time.Duration) { waits = append(waits, d) },
		)

		if len(waits) < 3 || waits[0] != 0 {
			t.Fatalf("reported %v, want the first busy answer and one per StartReport after it", waits)
		}

		for i := 1; i < len(waits); i++ {
			if gap := waits[i] - waits[i-1]; gap > StartReport {
				t.Errorf("reports %v and %v are %v apart, want at most %v", waits[i-1], waits[i], gap, StartReport)
			}
		}

		fake(t, shell.Result{Stdout: `{"result":{}}`})

		waits = nil
		if err := StartAgent(
			t.Context(),
			"/repo",
			"gh-1",
			"claude",
			"pane:7",
			nil,
			func(d time.Duration) { waits = append(waits, d) },
		); err != nil {
			t.Fatal(err)
		}

		if len(waits) != 0 {
			t.Errorf("reported %v for a pane that was never busy", waits)
		}
	})
}

func TestAgentNotFoundMatchesTheBackendError(t *testing.T) {
	err := error(&Error{Op: "herdr agent prompt", Code: CodeAgentNotFound, Message: "no agent named x"})
	if !errors.Is(err, agentctl.ErrAgentNotFound) {
		t.Errorf("errors.Is(%v, ErrAgentNotFound) = false", err)
	}

	busy := error(&Error{Op: "herdr agent start", Code: CodePaneBusy, Message: "busy"})
	if errors.Is(busy, agentctl.ErrAgentNotFound) {
		t.Errorf("errors.Is(%v, ErrAgentNotFound) = true", busy)
	}
}

// Herdr answers report-agent and release-agent with exit 0 and no output.
func TestReportBlockedAndRelease(t *testing.T) {
	calls := fake(t, shell.Result{})

	if err := ReportBlocked(t.Context(), "/repo", "w1:p2", "-1. Merge?"); err != nil {
		t.Fatal(err)
	}

	if err := ReleaseAgent(t.Context(), "/repo", "w1:p2"); err != nil {
		t.Fatal(err)
	}

	report, release := (*calls)[0], (*calls)[1]
	if !strings.HasPrefix(
		report,
		"herdr pane report-agent w1:p2 --source f10:inbox --agent claude --state blocked --seq ",
	) ||
		!strings.HasSuffix(report, " --message=-1. Merge?") {
		t.Errorf("report = %q", report)
	}

	if !strings.HasPrefix(release, "herdr pane release-agent w1:p2 --source f10:inbox --agent claude --seq ") {
		t.Errorf("release = %q", release)
	}
}

func TestOpenPluginPaneAsASplit(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{"plugin_pane":{"pane":{"pane_id":"w1:p3"}}}}`})

	pane, err := OpenPluginPane(t.Context(), "/repo", PluginPane{
		Plugin: "p", Entrypoint: "e", Target: "w1:p1", Env: []string{"K=V"},
	})
	if pane != "w1:p3" || err != nil {
		t.Fatalf("OpenPluginPane = %q, %v", pane, err)
	}

	want := "herdr plugin pane open --plugin p --entrypoint e --cwd /repo" +
		" --placement split --target-pane w1:p1 --direction right --env K=V"
	if (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}

	// no target: the manifest's placement, so no split flags
	calls = fake(t, shell.Result{Stdout: `{"result":{"plugin_pane":{"pane":{"pane_id":"w1:p4"}}}}`})
	if _, err := OpenPluginPane(t.Context(), "/repo", PluginPane{Plugin: "p", Entrypoint: "e"}); err != nil {
		t.Fatal(err)
	}

	if strings.Contains((*calls)[0], "--placement") {
		t.Errorf("a popup open passed a placement: %q", (*calls)[0])
	}

	fake(t, shell.Result{Code: 1, Stderr: `{"error":{"code":"ui_busy","message":"a popup pane is already open"}}`})

	if _, err := OpenPluginPane(
		t.Context(),
		"/repo",
		PluginPane{Plugin: "p", Entrypoint: "e"},
	); !IsCode(
		err,
		"ui_busy",
	) {
		t.Errorf("refusal = %v, want ui_busy", err)
	}
}

func TestPaneExists(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{"pane":{"pane_id":"w1:p3"}}}`})

	if ok, err := PaneExists(t.Context(), "/repo", "w1:p3"); !ok || err != nil {
		t.Errorf("PaneExists = %v, %v, want true", ok, err)
	}

	if want := "herdr pane get w1:p3"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}

	fake(t, shell.Result{Code: 1, Stderr: `{"error":{"code":"pane_not_found","message":"pane w1:p3 not found"}}`})

	if ok, err := PaneExists(t.Context(), "/repo", "w1:p3"); ok || err != nil {
		t.Errorf("PaneExists = %v, %v, want false with no error", ok, err)
	}

	fake(t, shell.Result{Code: 1, Stderr: "socket gone"})

	if _, err := PaneExists(t.Context(), "/repo", "w1:p3"); err == nil {
		t.Error("PaneExists read a failure as a closed pane")
	}
}

func TestResizePane(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{"resize":{"changed":true}}}`})

	if err := ResizePane(t.Context(), "/repo", "w1:p1", "right", 0.05); err != nil {
		t.Fatal(err)
	}

	if want := "herdr pane resize --pane w1:p1 --direction right --amount 0.05"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}
}

func TestSplitPaneReadsTheNewPane(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{"pane":{"pane_id":"w1:p4","terminal_id":"term_a"}}}`})

	ref, err := SplitPane(t.Context(), "/repo", "w1:p1", "down")
	if ref != (agentctl.PaneRef{ID: "w1:p4", Terminal: "term_a"}) || err != nil {
		t.Fatalf("SplitPane = %+v, %v", ref, err)
	}

	if want := "herdr pane split --pane w1:p1 --direction down --cwd /repo --no-focus"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}

	fake(t, shell.Result{Stdout: `{"result":{}}`})

	if _, err := SplitPane(t.Context(), "/repo", "w1:p1", ""); err == nil {
		t.Error("an answer with no pane id was taken")
	}
}

const (
	shellBusy = `{"result":{"process_info":{"shell_pid":10,"foreground_process_group_id":11}}}`
	shellIdle = `{"result":{"process_info":{"shell_pid":10,"foreground_process_group_id":10}}}`
)

// A fresh split's shell is still in its rc files: the line waits for its
// prompt, then goes whole.
func TestRunInPaneWaitsForThePrompt(t *testing.T) {
	seam.Swap(t, &StartPoll, time.Millisecond)

	calls := fake(t, shell.Result{Stdout: shellBusy}, shell.Result{Stdout: shellIdle}, shell.Result{})

	if err := RunInPane(t.Context(), "/repo", "w1:p4", "'/bin/f10' pane exec '/s/spec.json'"); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"herdr pane process-info --pane w1:p4",
		"herdr pane process-info --pane w1:p4",
		"herdr pane run w1:p4 '/bin/f10' pane exec '/s/spec.json'",
	}
	if !slices.Equal(*calls, want) {
		t.Errorf("called %q, want %q", *calls, want)
	}
}

func TestRunInPaneGivesUpAtTheDeadline(t *testing.T) {
	seam.Swap(t, &StartPoll, time.Millisecond)
	seam.Swap(t, &ReadyDeadline, 5*time.Millisecond)

	calls := fake(t, shell.Result{Stdout: shellBusy})

	if err := RunInPane(t.Context(), "/repo", "w1:p4", "x"); err == nil {
		t.Fatal("RunInPane typed into a shell that never reached its prompt")
	}

	for _, c := range *calls {
		if strings.HasPrefix(c, "herdr pane run") {
			t.Errorf("typed blind: %q", c)
		}
	}
}

func TestReadPaneIsRawText(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: "line one\nline two\n"})

	out, err := ReadPane(t.Context(), "/repo", "w1:p4", 50)
	if out != "line one\nline two\n" || err != nil {
		t.Fatalf("ReadPane = %q, %v", out, err)
	}

	if want := "herdr pane read w1:p4 --source recent-unwrapped --lines 50"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}

	fake(t, shell.Result{Code: 1, Stderr: `{"error":{"code":"pane_not_found","message":"pane w1:p4 not found"}}`})

	if _, err := ReadPane(t.Context(), "/repo", "w1:p4", 50); !IsCode(err, CodePaneNotFound) {
		t.Errorf("err = %v, want pane_not_found", err)
	}
}

func TestBackendRunPaneRefusesOutsideHerdr(t *testing.T) {
	calls := fake(t, shell.Result{})

	b := Backend{Dir: "/repo", Env: []string{"PATH=/bin"}}
	if _, err := b.RunPane(t.Context(), agentctl.CommandPane{Target: "w1:p1", Line: "x"}); !errors.Is(
		err, ErrNotInside) {
		t.Errorf("RunPane err = %v, want ErrNotInside", err)
	}

	if len(*calls) != 0 {
		t.Errorf("called herdr outside it: %q", *calls)
	}
}

// The pane is split, named and run in order; a shell that never readies
// closes the pane rather than leave an empty split behind.
func TestBackendRunPane(t *testing.T) {
	seam.Swap(t, &StartPoll, time.Millisecond)
	seam.Swap(t, &shell.Has, func(string) bool { return true })

	calls := fake(t,
		shell.Result{Stdout: `{"result":{"pane":{"pane_id":"w1:p4"}}}`},
		shell.Result{Stdout: `{"result":{}}`},
		shell.Result{Stdout: shellIdle},
		shell.Result{},
	)

	b := Backend{Dir: "/repo", Env: []string{"HERDR_ENV=1"}}

	ref, err := b.RunPane(t.Context(), agentctl.CommandPane{
		Label: "tests", Target: "w1:p1", Direction: "right", Dir: "/repo", Line: "x",
	})
	if ref.ID != "w1:p4" || err != nil {
		t.Fatalf("RunPane = %+v, %v", ref, err)
	}

	want := []string{
		"herdr pane split --pane w1:p1 --direction right --cwd /repo --no-focus",
		"herdr pane rename w1:p4 tests",
		"herdr pane process-info --pane w1:p4",
		"herdr pane run w1:p4 x",
	}
	if !slices.Equal(*calls, want) {
		t.Errorf("called %q, want %q", *calls, want)
	}

	seam.Swap(t, &ReadyDeadline, 0)

	calls = fake(t,
		shell.Result{Stdout: `{"result":{"pane":{"pane_id":"w1:p5"}}}`},
		shell.Result{Stdout: `{"result":{}}`},
		shell.Result{Stdout: shellBusy},
		shell.Result{Stdout: `{"result":{"type":"ok"}}`},
	)

	if _, err := b.RunPane(t.Context(), agentctl.CommandPane{Target: "w1:p1", Dir: "/repo", Line: "x"}); err == nil {
		t.Fatal("RunPane succeeded on a shell that never readied")
	}

	if last := (*calls)[len(*calls)-1]; last != "herdr pane close w1:p5" {
		t.Errorf("last call %q, want the pane closed", last)
	}
}

func TestPaneTerminal(t *testing.T) {
	fake(t, shell.Result{Stdout: `{"result":{"pane":{"pane_id":"w1:p3","terminal_id":"term_a"}}}`})

	if got, err := PaneTerminal(t.Context(), "/repo", "w1:p3"); got != "term_a" || err != nil {
		t.Errorf("PaneTerminal = %q, %v", got, err)
	}

	fake(t, shell.Result{Code: 1, Stderr: `{"error":{"code":"pane_not_found","message":"no pane"}}`})

	if got, err := PaneTerminal(t.Context(), "/repo", "w1:p3"); got != "" || err != nil {
		t.Errorf("PaneTerminal of a gone pane = %q, %v", got, err)
	}
}
