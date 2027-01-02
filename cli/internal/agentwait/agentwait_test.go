package agentwait_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agentwait"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/state"
)

const (
	dialog = "Bash command\n  rm x\nDo you want to proceed?\n❯ 1. Yes"
	rule   = "────────────────────"
	box    = "done\n" + rule + "\n❯ \n" + rule + "\n  ? for shortcuts"
)

// host is a backend whose listings and screens a test sets.
type host struct {
	agentctl.Backend

	key    string
	spaces []agentctl.Workspace
	agents []agentctl.AgentInfo
	screen string
	err    error
	hang   bool
	reads  int
	looks  int
}

func (h *host) SessionKey(context.Context) string { return h.key }

func (h *host) Workspaces(ctx context.Context) ([]agentctl.Workspace, error) {
	h.reads++

	if h.hang {
		<-ctx.Done()

		return nil, ctx.Err()
	}

	return h.spaces, nil
}

func (h *host) Agents(context.Context) ([]agentctl.AgentInfo, error) { return h.agents, nil }

func (h *host) Screen(context.Context, string) (string, error) {
	h.looks++

	return h.screen, h.err
}

func record(t *testing.T, dir, session, reason, tool string) {
	t.Helper()

	raw, err := json.Marshal(state.Wait{Reason: reason, Tool: tool})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(state.WaitPath(dir, session), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func waits(t *testing.T, h *host, dir string) map[string]agentwait.Wait {
	t.Helper()
	t.Cleanup(agentwait.Forget)

	l, err := agentwait.List(t.Context(), h)
	if err != nil {
		t.Fatal(err)
	}

	return l.Waits(t.Context(), dir)
}

func TestWaitsByTheHostAndTheRecord(t *testing.T) {
	permission := agentwait.Wait{Kind: observe.WaitPermission, Tool: "Bash"}
	unreadable := errors.New("no screen")

	for name, c := range map[string]struct {
		status agentctl.Status
		reason string // the open record's, "" for none
		screen string
		err    error
		want   *agentwait.Wait
		looks  int
	}{
		"blocked with no record":         {status: "blocked", want: &agentwait.Wait{}},
		"blocked with one":               {status: "blocked", reason: observe.WaitPermission, want: &permission},
		"blocked after an ended turn":    {status: "blocked", reason: observe.WaitTurn, want: &agentwait.Wait{}},
		"working through an approval":    {status: "working", reason: observe.WaitPermission},
		"idle with a dialog on screen":   {status: "idle", reason: observe.WaitPermission, screen: dialog, want: &permission, looks: 1},
		"done with a dialog on screen":   {status: "done", reason: observe.WaitPermission, screen: dialog, want: &permission, looks: 1},
		"unknown with one":               {status: "unknown", reason: observe.WaitPermission, screen: dialog, want: &permission, looks: 1},
		"a dialog closed with Esc":       {status: "idle", reason: observe.WaitPermission, screen: box, looks: 1},
		"a screen that cannot be read":   {status: "idle", reason: observe.WaitPermission, err: unreadable, want: &permission, looks: 1},
		"idle between turns":             {status: "idle", reason: observe.WaitTurn},
		"idle with nothing on record":    {status: "idle"},
		"unknown with nothing on record": {status: "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if c.reason != "" {
				record(t, dir, "s1", c.reason, "Bash")
			}

			h := &host{
				key: t.Name(), screen: c.screen, err: c.err,
				agents: []agentctl.AgentInfo{{Name: "ft-1", Slot: "p1", Status: c.status, Session: "s1"}},
			}

			got, ok := waits(t, h, dir)["p1"]
			if ok != (c.want != nil) || ok && got != *c.want {
				t.Errorf("wait = %+v, %v; want %+v", got, ok, c.want)
			}

			if h.looks != c.looks {
				t.Errorf("screen read %d times, want %d", h.looks, c.looks)
			}
		})
	}
}

// Two agents in one checkout: the one whose session has the dialog waits, and
// with no session to tell them apart neither is guessed at.
func TestADialogIsOneAgentsOwn(t *testing.T) {
	dir, path := t.TempDir(), t.TempDir()
	record(t, dir, "s2", observe.WaitQuestion, "AskUserQuestion")

	if err := os.WriteFile(
		state.Path(dir, "s2"),
		[]byte("task FT-1\nroot "+path+"\nship running\nupdated "+strconv.FormatInt(time.Now().Unix(), 10)+"\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	h := &host{
		key: t.Name(), screen: dialog,
		spaces: []agentctl.Workspace{{ID: "w1", Path: path}, {ID: "w2", Path: path}},
		agents: []agentctl.AgentInfo{
			{Slot: "p1", Workspace: "w1", Status: "idle", Session: "s1"},
			{Slot: "p2", Workspace: "w2", Status: "idle", Session: "s2"},
		},
	}

	if got := waits(t, h, dir); len(got) != 1 || got["p2"].Kind != observe.WaitQuestion {
		t.Errorf("by session = %v", got)
	}

	agentwait.Forget()

	h.agents[0].Session, h.agents[1].Session = "", ""
	if got := waits(t, h, dir); len(got) != 0 {
		t.Errorf("two with no session = %v", got)
	}

	agentwait.Forget()

	h.agents = h.agents[1:]
	if got := waits(t, h, dir); got["p2"].Kind != observe.WaitQuestion {
		t.Errorf("one alone in its checkout = %v", got)
	}
}

func TestListIsSharedAndGivesUpOnAHostThatHangs(t *testing.T) {
	seam.Swap(t, &agentwait.Deadline, 20*time.Millisecond)
	t.Cleanup(agentwait.Forget)

	h := &host{key: t.Name()}
	for range 3 {
		if _, err := agentwait.List(t.Context(), h); err != nil {
			t.Fatal(err)
		}
	}

	if h.reads != 1 {
		t.Errorf("the host was read %d times", h.reads)
	}

	slow := &host{key: t.Name() + "slow", hang: true}
	for range 2 {
		if _, err := agentwait.List(t.Context(), slow); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a host that hangs = %v", err)
		}
	}

	if slow.reads != 1 {
		t.Errorf("a host that hangs was asked %d times", slow.reads)
	}

	if _, err := agentwait.List(t.Context(), nil); !errors.Is(err, agentwait.ErrNoListing) {
		t.Errorf("no host = %v", err)
	}
}

func TestInputBox(t *testing.T) {
	t.Parallel()

	if text, ok := agentwait.InputBox(box); !ok || strings.TrimSpace(text) != "❯" {
		t.Errorf("box = %q, %v", text, ok)
	}

	if _, ok := agentwait.InputBox(dialog); ok {
		t.Error("a dialog has no input box")
	}
}
