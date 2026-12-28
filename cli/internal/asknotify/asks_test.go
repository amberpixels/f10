package asknotify_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func TestNotifyArgv(t *testing.T) {
	ask := asks.Ask{Task: "FT-1", URL: "https://x/1", Questions: asks.Parse("1. It's ready? [yes | no]")}
	a := asknotify.EventOf(ask)
	none := func(string) (string, error) { return "", errors.New("absent") }
	found := func(string) (string, error) { return "/usr/bin/notify-send", nil }

	if got, _ := asknotify.NotifyArgv("off", a, "darwin", found); got != nil {
		t.Errorf("off = %q", got)
	}

	if got, _ := asknotify.NotifyArgv("", a, "darwin", none); len(got) != 3 || got[0] != "osascript" {
		t.Errorf("darwin = %q", got)
	}

	if got, _ := asknotify.NotifyArgv("", a, "linux", found); len(got) != 3 || got[0] != "notify-send" {
		t.Errorf("linux = %q", got)
	}

	if got, _ := asknotify.NotifyArgv("", a, "linux", none); got != nil {
		t.Errorf("linux without notify-send = %q", got)
	}
}

// A halt and an end reach a custom command through {event}, and the default
// notifier's title names what happened.
func TestNotifyArgvEvents(t *testing.T) {
	halt := asknotify.Event{Task: "FT-2", What: asknotify.Halted, Text: "verify stayed red"}

	argv, env := asknotify.NotifyArgv(`printf '%s' "{task} {event}: {question}"`, halt, "linux", nil)

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), env...)

	if out, err := cmd.Output(); err != nil || string(out) != "FT-2 halted: verify stayed red" {
		t.Errorf("template printed %q, %v", out, err)
	}

	none := func(string) (string, error) { return "", errors.New("absent") }

	got, _ := asknotify.NotifyArgv("", halt, "darwin", none)
	if len(got) != 3 || !strings.Contains(got[2], "FT-2 halted") || !strings.Contains(got[2], "verify stayed red") {
		t.Errorf("darwin halt = %q", got)
	}

	end := asknotify.Event{Task: "FT-2", What: asknotify.Ended}
	if got, _ := asknotify.NotifyArgv("off", end, "darwin", none); got != nil {
		t.Errorf("off = %q", got)
	}
}

// An agent's question reaches the notify command as text, never as shell,
// whether the template quotes the placeholder or not.
func TestNotifyTemplateRunsNoQuestion(t *testing.T) {
	question := "Ship it? `touch pwned1` $(touch pwned2) 'quoted' \"double\""
	a := asks.Ask{Task: "FT-1", URL: "https://x/1", Questions: []asks.Question{{N: 1, Text: question}}}

	for _, tmpl := range []string{
		`printf '%s\n' "{task} asks: {question}" {url}`,
		`printf '%s\n' {question}`,
	} {
		dir := t.TempDir()
		argv, env := asknotify.NotifyArgv(tmpl, asknotify.EventOf(a), "linux", nil)

		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", tmpl, err)
		}

		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s ran the question: %v", tmpl, left)
		}

		if !strings.Contains(string(out), "`touch") || !strings.Contains(string(out), "$(touch") {
			t.Errorf("%s printed %q", tmpl, out)
		}
	}
}

// Notify reads its command from ~/.f10/inbox.md.
func TestNotifyReadsInboxConfig(t *testing.T) {
	user, out := t.TempDir(), t.TempDir()
	t.Setenv("F10_USER_DIR", user)

	marker := out + "/notified"
	cfg := "---\nnotify: printf '%s' {task} > '" + marker + "'\n---\n"

	if err := os.WriteFile(user+"/inbox.md", []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := asknotify.Notify(context.Background(), asks.Ask{Task: "FT-1"}); err != nil {
		t.Fatal(err)
	}

	if got, err := os.ReadFile(marker); err != nil || string(got) != "FT-1" {
		t.Errorf("notify wrote %q, %v", got, err)
	}
}

// A prompt typed in the asking agent's checkout answers its ask; one typed
// in another checkout does not.
func TestPaneAnswered(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("F10_INBOX_DIR", dir)

	repo := t.TempDir()
	testkit.Git(t, repo, "init", "-q")

	root := layout.Locate(context.Background(), repo).CheckoutRoot
	a := testkit.Raised(t, dir, asks.Ask{Task: "FT-1", Root: "/r", Worktree: root})
	testkit.Raised(
		t,
		dir,
		asks.Ask{Task: "FT-2", Root: "/r", Worktree: root, Skill: "finish", Text: "1. x? [local | merge]"},
	)

	asknotify.PaneAnswered(context.Background(), t.TempDir(), "elsewhere")

	if open, _ := asks.Open(dir); len(open) != 2 {
		t.Fatalf("a prompt in another checkout answered: %+v", open)
	}

	asknotify.PaneAnswered(context.Background(), repo, "1. wait")

	got, isOpen, _ := asks.Get(dir, a.Key())
	if isOpen || got.By != asks.ByPane || got.Answer != "1. wait" || got.DeliveredAt.IsZero() || got.TakenAt.IsZero() {
		t.Errorf("ask = %+v, open %v", got, isOpen)
	}

	// a letter typed in the pane is stored as the option it names
	b := testkit.Raised(
		t,
		dir,
		asks.Ask{Task: "FT-3", Root: "/r", Worktree: root, Text: "1. Merge? [wait | merge now]"},
	)
	asknotify.PaneAnswered(context.Background(), repo, "b")

	if got, _, _ := asks.Get(dir, b.Key()); got.Answer != "1. merge now" {
		t.Errorf("letter stored as %q", got.Answer)
	}

	// finish's question is the drive's: a prompt in the pane leaves it open
	if open, _ := asks.Open(dir); len(open) != 1 || open[0].Task != "FT-2" {
		t.Errorf("open = %+v", open)
	}
}

// A typed reply that only looks like a daemon report still answers.
func TestInjectedLeavesLookalikeReplies(t *testing.T) {
	for _, prompt := range []string{
		"reshape",
		"f10 batch 3 ended",
		"f10 · batch three ended",
		"f10 · batch 3 finished",
		"f10 · batch 3 ended, now what?",
		"keep\nf10 · batch 3 ended",
		"F10 · batch 3 ended",
		"/f10:ci FT-1",
		"leave it red, the --driven run can wait",
	} {
		if asknotify.Injected(prompt) {
			t.Errorf("%q read as injected", prompt)
		}
	}

	for _, what := range []string{"ended", "ended (exit 2)", "halted FT-1", "asks FT-1", "asks "} {
		if got := asknotify.Marker("f10", 3, what); !asknotify.Injected(got) {
			t.Errorf("Marker %q is not read as injected", got)
		}
	}
}

// A message the harness puts in the pane is no answer, such as a subagent's
// hand-back. Only what the user typed answers an ask (FT-685).
func TestPaneAnsweredSkipsInjectedPrompts(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("F10_INBOX_DIR", dir)

	repo := t.TempDir()
	testkit.Git(t, repo, "init", "-q")

	root := layout.Locate(context.Background(), repo).CheckoutRoot
	a := testkit.Raised(
		t,
		dir,
		asks.Ask{Task: "FT-1", Root: "/r", Worktree: root, Text: "1. Take it? [reshape | keep]"},
	)

	for _, prompt := range []string{
		"<agent-message from=\"aeb0dcb56f6190f90\">\n[Subagent hand-back] the report",
		"  <task-notification>\n<task-id>x</task-id>",
		"<system-reminder>note</system-reminder>",
		"<f10-event kind=\"batch_ended\" batch=\"3\">\nbatch 3 ended\n</f10-event>",
		"f10 · batch 3 ended\nFT-1  merged",
		"f10 · batch 3 ended (exit 2)\nFT-1  halted",
		"f10 · batch 3 halted FT-1\nreason: red",
		"f10 · batch 3 asks FT-1\n1. Take it? [reshape | keep]",
		"  f10-dev · batch 12 ended\n",
	} {
		if closed := asknotify.PaneAnswered(context.Background(), repo, prompt); len(closed) != 0 {
			t.Errorf("%q answered %+v", prompt, closed)
		}
	}

	if _, isOpen, _ := asks.Get(dir, a.Key()); !isOpen {
		t.Fatal("an injected prompt closed the ask")
	}

	if closed := asknotify.PaneAnswered(context.Background(), repo, "reshape"); len(closed) != 1 {
		t.Errorf("a typed answer closed %+v", closed)
	}
}

// FT-932: a skill the daemon or the watcher sends is not a reply typed in
// the pane, so it never answers the ask open there.
func TestInjectedReadsADrivenSkillPrompt(t *testing.T) {
	for _, prompt := range []string{
		"/f10:ci FT-916 --driven",
		"/acme:ship FT-1 resume at pr --driven",
		"/f10:ci FT-916 --driven && sent by the watcher at 5cc287a: ci is red",
	} {
		if !asknotify.Injected(prompt) {
			t.Errorf("%q read as a typed answer", prompt)
		}
	}
}
