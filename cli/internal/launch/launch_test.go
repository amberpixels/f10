package launch_test

import (
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func TestHoldsPrompt(t *testing.T) {
	cases := map[string]struct {
		screen string
		want   bool
	}{
		"the prompt in the box": {testkit.ScreenWith("❯ " + testkit.SentText), true},
		"the prompt wrapped":    {testkit.ScreenWith("❯ /f10:ship GH-1 resume\n  at pr (entry 4) --driven"), true},
		"an empty box":          {testkit.ScreenWith("❯ "), false},
		"the user's own text":   {testkit.ScreenWith("❯ what about the tests"), false},
		"the user's own paste":  {testkit.ScreenWith("❯ [Pasted text #1 +12 lines]"), false},
		"no box on screen":      {"❯ " + testkit.SentText + "\n", false},
		"the prompt above the box": {
			"❯ " + testkit.SentText + "\n" + testkit.BoxRule + "\n❯ \n" + testkit.BoxRule + "\n",
			false,
		},
	}

	for name, c := range cases {
		if got := launch.HoldsPrompt(c.screen, testkit.SentText); got != c.want {
			t.Errorf("%s: holdsPrompt = %v, want %v", name, got, c.want)
		}
	}

	if !launch.HoldsPrompt(testkit.ScreenWith("❯ [Pasted text #1 +2 lines]"), "first\nsecond") {
		t.Error("a multi-line prompt pasted as a block reads as submitted")
	}
}

// A typed prompt still in the input box gets Enter once; one that went
// through gets none.
func TestPromptCheckedResendsEnterOnce(t *testing.T) {
	for name, c := range map[string]struct {
		screens []string
		enters  int
		note    bool
	}{
		"held":      {[]string{testkit.ScreenWith("❯ " + testkit.SentText)}, 1, true},
		"submitted": {[]string{testkit.ScreenWith("❯ ")}, 0, false},
	} {
		m := testkit.UseAgents(t)
		m.Started = []string{testkit.AgentOf("GH-1")}
		m.Screens = c.screens

		note, err := launch.PromptChecked(t.Context(), testkit.FwdWT, "GH-1", "", testkit.SentText)
		if err != nil {
			t.Fatal(err)
		}

		if len(m.Enters) != c.enters || (note != "") != c.note {
			t.Errorf("%s: %d Enters, note %q", name, len(m.Enters), note)
		}
	}
}

// A discussion of a parent and a list reads every task, shows each parent's
// tree, how the tasks depend on each other and the drive's proposal, then
// waits; it names the start that ends it and where its first group runs.
func TestDiscussionPrompt(t *testing.T) {
	got := launch.DiscussionPrompt(edition.Default,
		launch.Discussion{Tasks: []string{"GH-1", "GH-2+GH-3"}, Parents: []string{"GH-1"}},
		"judge it",
	)

	for _, want := range []string{
		"`f10 task read GH-1` and `f10 task read GH-2+GH-3`",
		"`f10 task children GH-1 --plain`",
		"from their After: lines",
		"`/f10:start GH-1 GH-2+GH-3 --propose`",
		"its first group continues in this worktree",
		"Then, as the user asks: judge it.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q:\n%s", want, got)
		}
	}

	if !strings.HasSuffix(got, "Then stop and wait.") {
		t.Errorf("prompt does not end waiting:\n%s", got)
	}

	if strings.Contains(
		launch.DiscussionPrompt(
			edition.Default,
			launch.Discussion{Tasks: []string{"GH-1"}, Parents: []string{"GH-1"}},
			"",
		),
		"After: lines",
	) {
		t.Error("a lone parent's prompt compares it with no other task")
	}
}

// A prompt the hooks saw submitted is never checked on screen, whether its
// mark lands while the check polls or by its deadline.
func TestPromptCheckedTrustsThePromptMark(t *testing.T) {
	for name, retry := range map[string]time.Duration{"polled": time.Second, "at the deadline": 0} {
		m := testkit.UseAgents(t)
		m.Started = []string{testkit.AgentOf("GH-1")}
		m.Screens = []string{testkit.ScreenWith("❯ " + testkit.SentText)}
		seam.Swap(t, &launch.EnterRetry, retry)

		dir := t.TempDir()
		t.Setenv("F10_STATE_DIR", dir)

		if err := state.MarkPrompt(dir, "s", testkit.FwdWT, "", time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}

		note, err := launch.PromptChecked(t.Context(), testkit.FwdWT, "GH-1", "", testkit.SentText)
		if err != nil {
			t.Fatal(err)
		}

		if m.Reads != 0 || len(m.Enters) != 0 || note != "" {
			t.Errorf("%s: %d screen reads, %d Enters, note %q", name, m.Reads, len(m.Enters), note)
		}
	}
}
