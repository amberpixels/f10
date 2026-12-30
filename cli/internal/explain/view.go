package explain

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/amberpixels/f10/cli/internal/ui"
)

// defaultWrap is the wrap width when the writer is not a terminal.
const defaultWrap = 80

// view draws the reader's screen into the scrollback. Its styles come from
// a renderer bound to the writer, so a pipe or NO_COLOR gets plain text with
// no escapes, and only a terminal gets its prompt erased.
type view struct {
	w io.Writer
	// cols is the terminal's width, 0 when w is not one. wrap is the width
	// markdown and rules are laid out to.
	cols, wrap int
	md         *glamour.TermRenderer
	waitShown  bool
	saved      bool // a saved explain, which takes no question
	// ticker drives the waiting line's seconds, and a test swaps in its own.
	// stopWait stops the waiting line's goroutine and returns once it has.
	ticker   func() (<-chan time.Time, func())
	stopWait func()

	faint, title, beatRule, questionRule, questionText, answerRule lipgloss.Style
}

func newView(w io.Writer) *view {
	cols := 0
	if ui.IsTerminal(w) {
		cols = ui.Width(w)
	}

	return newViewCols(w, cols)
}

// newViewCols is newView at a given terminal width, 0 for none, so a test
// reaches the erasing a real terminal gets.
func newViewCols(w io.Writer, cols int) *view {
	r := lipgloss.NewRenderer(w)

	v := &view{w: w, cols: cols, wrap: defaultWrap, ticker: secondTicker}
	if v.cols > 0 {
		v.wrap = v.cols
	}

	style := styles.NoTTYStyle
	if r.ColorProfile() != termenv.Ascii {
		style = styles.LightStyle
		if r.HasDarkBackground() {
			style = styles.DarkStyle
		}
	}

	// a renderer that fails to build leaves md nil, and the text prints raw
	v.md, _ = glamour.NewTermRenderer(
		glamour.WithStandardStyle(style),
		glamour.WithColorProfile(r.ColorProfile()),
		glamour.WithWordWrap(v.wrap),
	)

	accent := lipgloss.AdaptiveColor{Light: "#5A56E0", Dark: "#8B87FF"}
	answer := lipgloss.AdaptiveColor{Light: "#0F7B6C", Dark: "#3FD1B5"}
	v.faint = r.NewStyle().Faint(true)
	v.title = r.NewStyle().Bold(true).Foreground(accent)
	v.beatRule = r.NewStyle().Foreground(accent)
	v.questionRule = r.NewStyle().Foreground(answer)
	v.questionText = r.NewStyle().Foreground(answer).Italic(true)
	v.answerRule = r.NewStyle().Foreground(answer).Faint(true)

	return v
}

// markdown renders text for the terminal, or returns it as is when glamour
// cannot, so a beat is never lost to a styling failure.
func (v *view) markdown(text string) string {
	if v.md == nil {
		return text
	}

	out, err := v.md.Render(text)
	if err != nil {
		return text
	}

	lines := strings.Split(strings.Trim(out, "\n"), "\n")
	for i, l := range lines {
		lines[i] = trimPadding(l)
	}

	return strings.Join(lines, "\n")
}

var padding = regexp.MustCompile(`(?: |\x1b\[[0-9;]*m)+$`)

// trimPadding drops the spaces glamour pads each line to the wrap width
// with, which a copy would carry. Under color each space sits in its own
// SGR codes, so those go too, and a reset closes what is left.
func trimPadding(line string) string {
	trimmed := padding.ReplaceAllString(line, "")
	if trimmed != line && strings.Contains(trimmed, "\x1b[") {
		trimmed += ansi.ResetStyle
	}

	return trimmed
}

// rule is `── label ───…` filled to the wrap width.
func (v *view) rule(style lipgloss.Style, label string) string {
	label = ansi.Truncate(label, max(v.wrap-8, 8), "…")
	fill := max(v.wrap-4-ansi.StringWidth(label), 2)

	return style.Render("── " + label + " " + strings.Repeat("─", fill))
}

func (v *view) intro(d Draft) {
	if d.Title != "" {
		fmt.Fprintln(v.w, v.title.Render(d.Title))
	}

	if d.Header != "" {
		fmt.Fprintln(v.w, v.markdown(d.Header))
	}
}

func (v *view) beat(n, total int, text string) {
	fmt.Fprintln(v.w)
	fmt.Fprintln(v.w, v.rule(v.beatRule, strconv.Itoa(n)+"/"+strconv.Itoa(total)))
	fmt.Fprintln(v.w, v.markdown(text))
}

func (v *view) prompt(done bool) {
	hint := "Enter next · type a question · q close"
	if done {
		hint = "the end · Enter close · type a question"
	}

	if v.saved {
		hint = "Enter next · q close"
		if done {
			hint = "the end · Enter close"
		}
	}

	fmt.Fprintln(v.w)
	fmt.Fprint(v.w, v.faint.Render(hint)+"\n> ")
}

// clearPrompt erases the blank line, the hint and the `> ` row, so the
// scrollback keeps only beats and answers. Unless echoed, the input showed
// elsewhere or not at all, and the cursor still sits on the prompt row.
func (v *view) clearPrompt(line string, echoed bool) {
	if v.cols == 0 {
		if !echoed {
			fmt.Fprintln(v.w)
		}

		return
	}

	up := 2
	if echoed {
		up += promptRows(strings.TrimRight(line, "\r\n"), v.cols)
	}

	fmt.Fprint(v.w, "\r"+ansi.CursorUp(up)+ansi.EraseScreenBelow)
}

// promptRows is how many terminal rows `> ` plus the echoed input took at
// width cols. A row filled exactly does not wrap until the next rune.
func promptRows(input string, cols int) int {
	n := 2 + ansi.StringWidth(input)

	return max((n+cols-1)/cols, 1)
}

func secondTicker() (<-chan time.Time, func()) {
	t := time.NewTicker(time.Second)

	return t.C, t.Stop
}

// waiting leaves the cursor on the `answering...` row and rewrites it in
// place each second, so clearWaiting erases that row alone and keys typed
// meanwhile cannot shift what it erases.
func (v *view) waiting() {
	if v.cols == 0 {
		fmt.Fprintln(v.w, v.faint.Render("answering..."))

		return
	}

	v.waitLine(0)
	v.waitShown = true

	ticks, stop := v.ticker()
	quit, done := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(done)
		defer stop()

		for n := 1; ; n++ {
			select {
			case <-quit:
				return
			case <-ticks:
				v.waitLine(n)
			}
		}
	}()

	v.stopWait = func() {
		close(quit)
		<-done
	}
}

func (v *view) waitLine(secs int) {
	fmt.Fprint(v.w, "\r"+v.faint.Render("answering... "+strconv.Itoa(secs)+"s")+ansi.EraseLineRight)
}

// clearWaiting joins the ticking goroutine before it erases, because both
// write to w and a tick after this would land under the answer.
func (v *view) clearWaiting() {
	if v.stopWait != nil {
		v.stopWait()
		v.stopWait = nil
	}

	if v.waitShown {
		fmt.Fprint(v.w, "\r"+ansi.EraseEntireLine)
	}

	v.waitShown = false
}

// question heads an answer or a failed ask with the question, because the
// prompt that showed it is erased. Its own color sets it apart from the
// answer under it.
func (v *view) question(q string) {
	v.clearWaiting()
	fmt.Fprintln(v.w)
	fmt.Fprintln(v.w, v.rule(v.questionRule, "Q"))

	for line := range strings.SplitSeq(ansi.Wordwrap(q, v.wrap, ""), "\n") {
		fmt.Fprintln(v.w, v.questionText.Render(line))
	}
}

func (v *view) answer(question, text string) {
	v.question(question)
	fmt.Fprintln(v.w)
	fmt.Fprintln(v.w, v.rule(v.answerRule, "A"))
	fmt.Fprintln(v.w, v.markdown(text))
}

// failedAsk reports a question that got no answer, the question included.
func (v *view) failedAsk(question string, err error) {
	v.question(question)
	v.failed(err)
}

func (v *view) failed(err error) {
	v.clearWaiting()
	fmt.Fprintln(v.w, v.faint.Render(ui.Prefixed(err.Error())))
}

func (v *view) end(path string, unread int) {
	fmt.Fprintln(v.w)

	if unread > 0 {
		noun := " beats"
		if unread == 1 {
			noun = " beat"
		}

		fmt.Fprintln(v.w, v.faint.Render(strconv.Itoa(unread)+noun+" left unread"))
	}

	if path != "" {
		fmt.Fprintln(v.w, "record: "+path)
	}
}

func (v *view) settled(text string) {
	fmt.Fprintln(v.w)
	fmt.Fprintln(v.w, v.rule(v.answerRule, "Settled"))
	fmt.Fprintln(v.w, v.markdown(text))
}
