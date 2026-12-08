package launch_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// screen is a capture of a Claude Code pane through `herdr agent read
// --source visible --format ansi`, its status line below the box trimmed.
func screen(t *testing.T, name string) string {
	t.Helper()

	b, err := os.ReadFile(filepath.Join("testdata", "screens", name+".ansi"))
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

// spliced edits a real capture, once, for a box the scratch session could
// not draw: no prompt suggestion appeared, and an unfocused pane draws no cursor.
func spliced(t *testing.T, name, old, repl string) string {
	t.Helper()

	s := screen(t, name)
	if !strings.Contains(s, old) {
		t.Fatalf("%s holds no %q", name, old)
	}

	return strings.Replace(s, old, repl, 1)
}

func TestInputDraft(t *testing.T) {
	cases := map[string]struct {
		screen string
		draft  string
		box    bool
	}{
		"an empty box":                {screen(t, "empty"), "", true},
		"a suggestion only":           {screen(t, "suggestion"), "", true},
		"a draft":                     {screen(t, "draft"), "fix the flaky tests", true},
		"a typed command, menu above": {screen(t, "slash-menu"), "/stat", true},
		"a dialog":                    {screen(t, "dialog"), "", false},
		"a prefix, then a dimmed completion": {
			spliced(t, "draft", "fix the flaky tests", "fix the\x1b[2m flaky tests\x1b[0m"), "fix the", true,
		},
		"the cursor in an empty box": {
			spliced(t, "empty", "❯ ", "❯ \x1b[7m \x1b[27m"), "", true,
		},
		"the cursor on a suggestion": {
			spliced(t, "suggestion", "\x1b[2mTry", "\x1b[2m\x1b[7mT\x1b[27mry"), "", true,
		},
		"the cursor, plain, on a suggestion's first letter": {
			spliced(t, "suggestion", "\x1b[0m\x1b[2mTry", "\x1b[0m\x1b[7mT\x1b[0m\x1b[2mry"), "", true,
		},
		"the cursor inside a draft": {
			spliced(t, "draft", "fix the flaky tests", "fix the \x1b[7mf\x1b[0mlaky tests"),
			"fix the flaky tests", true,
		},
		"the cursor after a draft": {
			spliced(t, "draft", "fix the flaky tests", "fix the flaky tests\x1b[7m \x1b[0m"),
			"fix the flaky tests", true,
		},
	}

	for name, c := range cases {
		draft, box := launch.InputDraft(c.screen)
		if draft != c.draft || box != c.box {
			t.Errorf("%s: InputDraft = %q, %v, want %q, %v", name, draft, box, c.draft, c.box)
		}
	}
}

// A draft in the box holds the prompt back: Enter would submit both.
func TestPromptAgentAsHoldsBackForADraft(t *testing.T) {
	for name, c := range map[string]struct {
		screen string
		sent   bool
	}{
		"a draft":           {screen(t, "draft"), false},
		"a suggestion only": {screen(t, "suggestion"), true},
		"an empty box":      {screen(t, "empty"), true},
		"a dialog":          {screen(t, "dialog"), true},
	} {
		m := testkit.UseDraftAgents(t)
		m.Started = []string{testkit.AgentOf("GH-1")}
		m.ANSI = []string{c.screen}

		_, err := launch.PromptAgentAs(t.Context(), testkit.FwdWT, "GH-1", "", testkit.SentText)

		sent := len(m.Prompts[testkit.AgentOf("GH-1")]) == 1
		if sent != c.sent {
			t.Errorf("%s: prompt sent = %v, want %v", name, sent, c.sent)
		}

		if held := errors.Is(err, launch.ErrDraftPending); held == c.sent {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// A screen the check cannot read holds the prompt back too, saying why.
func TestPromptAgentAsHoldsBackUnread(t *testing.T) {
	m := testkit.UseDraftAgents(t)
	m.Started = []string{testkit.AgentOf("GH-1")}
	m.ANSIErr = errors.New("herdr agent read: boom")

	_, err := launch.PromptAgentAs(t.Context(), testkit.FwdWT, "GH-1", "", testkit.SentText)
	if !errors.Is(err, launch.ErrDraftPending) || !strings.Contains(launch.DraftNote(err), "boom") {
		t.Fatalf("err = %v", err)
	}

	if len(m.Prompts) != 0 {
		t.Errorf("prompts = %v, want none", m.Prompts)
	}
}
