package explain

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestPromptRows(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		input string
		cols  int
		want  int
	}{
		{"", 80, 1},
		{"why?", 80, 1},
		{strings.Repeat("a", 78), 80, 1}, // `> ` plus 78 fills the row exactly
		{strings.Repeat("a", 79), 80, 2},
		{"日本語", 6, 2}, // wide runes count two columns each
	} {
		if got := promptRows(c.input, c.cols); got != c.want {
			t.Errorf("promptRows(%d bytes, %d) = %d, want %d", len(c.input), c.cols, got, c.want)
		}
	}
}

func TestClearPromptOnTerminal(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name, line string
		echoed     bool
		want       string
	}{
		{"echoed under the prompt", "why?\n", true, "\r" + ansi.CursorUp(3) + ansi.EraseScreenBelow},
		{"typed ahead", "\n", false, "\r" + ansi.CursorUp(2) + ansi.EraseScreenBelow},
		{"wrapped echo", strings.Repeat("a", 79) + "\n", true, "\r" + ansi.CursorUp(4) + ansi.EraseScreenBelow},
	} {
		var b bytes.Buffer
		newViewCols(&b, 80).clearPrompt(c.line, c.echoed)

		if b.String() != c.want {
			t.Errorf("%s: wrote %q, want %q", c.name, b.String(), c.want)
		}
	}
}

func TestWaitingCountsAndErasesItsOwnRow(t *testing.T) {
	t.Parallel()

	var b bytes.Buffer

	ticks := make(chan time.Time)
	stopped := false

	v := newViewCols(&b, 80)
	v.ticker = func() (<-chan time.Time, func()) { return ticks, func() { stopped = true } }

	v.waiting()
	ticks <- time.Time{}
	ticks <- time.Time{}
	v.answer("why?", "Because.")

	out := b.String()
	for _, s := range []string{"answering... 0s", "answering... 2s" + ansi.EraseLineRight} {
		if !strings.Contains(out, s) {
			t.Errorf("screen lacks %q: %q", s, out)
		}
	}

	// the erase follows the last tick, and nothing ticks after the answer
	erase := strings.Index(out, "\r"+ansi.EraseEntireLine)
	if erase < strings.LastIndex(out, "answering...") || strings.Count(out, "answering...") != 3 {
		t.Errorf("waiting row not erased after its last tick: %q", out)
	}

	if !stopped {
		t.Error("the ticker was not stopped")
	}
}

func TestQuestionAndAnswerAreSetApart(t *testing.T) {
	t.Parallel()

	var b bytes.Buffer

	q := strings.Repeat("why ", 30) + "end"
	newViewCols(&b, 0).answer(q, "Because.")

	out := b.String()
	if !strings.Contains(out, "end") || strings.Contains(out, "…") {
		t.Fatalf("question cut:\n%s", out)
	}

	qRule, aRule := strings.Index(out, "── Q ─"), strings.Index(out, "── A ─")
	if qRule < 0 || aRule < strings.Index(out, "end") || aRule > strings.Index(out, "Because.") {
		t.Fatalf("want Q rule, question, A rule, answer:\n%s", out)
	}

	for line := range strings.SplitSeq(out, "\n") {
		if ansi.StringWidth(line) > defaultWrap {
			t.Errorf("line wider than %d: %q", defaultWrap, line)
		}
	}
}

func TestFailedAskHasNoAnswerRule(t *testing.T) {
	t.Parallel()

	var b bytes.Buffer
	newViewCols(&b, 0).failedAsk("why?", errors.New("claude exited 1"))

	if out := b.String(); strings.Contains(out, "── A ─") || !strings.Contains(out, "claude exited 1") {
		t.Fatalf("screen:\n%s", out)
	}
}

func TestTrimPadding(t *testing.T) {
	t.Parallel()

	colored := "\x1b[38;5;252mtext\x1b[0m\x1b[38;5;252m \x1b[0m\x1b[38;5;252m \x1b[0m"
	if got, want := trimPadding(colored), "\x1b[38;5;252mtext"+ansi.ResetStyle; got != want {
		t.Errorf("colored: %q, want %q", got, want)
	}

	if got := trimPadding("  plain   "); got != "  plain" {
		t.Errorf("plain: %q", got)
	}
}
