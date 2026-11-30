package explain

import (
	"bytes"
	"strings"
	"testing"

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

func TestWaitingErasesItsOwnRow(t *testing.T) {
	t.Parallel()

	var b bytes.Buffer

	v := newViewCols(&b, 80)
	v.waiting()
	v.answer("why?", "Because.")

	if out := b.String(); !strings.Contains(out, "asking...\r"+ansi.EraseEntireLine) ||
		!strings.Contains(out, "Q: why?") {
		t.Fatalf("screen %q", out)
	}
}

func TestLongQuestionGoesUnderTheRule(t *testing.T) {
	t.Parallel()

	var b bytes.Buffer

	q := strings.Repeat("why ", 30) + "end"
	newViewCols(&b, 0).answer(q, "Because.")

	if out := b.String(); !strings.Contains(out, "end") || strings.Contains(out, "…") {
		t.Fatalf("question cut:\n%s", out)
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
