package explain

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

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
	// cols is the terminal's width, 0 when w is not one; wrap is the width
	// markdown and rules are laid out to.
	cols, wrap int
	md         *glamour.TermRenderer
	waitShown  bool

	faint, title, beatRule, answerRule lipgloss.Style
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

	v := &view{w: w, cols: cols, wrap: defaultWrap}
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
	v.answerRule = r.NewStyle().Foreground(answer)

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

	fmt.Fprintln(v.w)
	fmt.Fprint(v.w, v.faint.Render(hint)+"\n> ")
}

// clearPrompt erases the blank line, the hint and the `> ` line once a line
// arrives, so the scrollback keeps only beats and answers. echoed says the
// terminal echoed line after the prompt; a line typed ahead was echoed
// earlier, and EOF or an interrupt echoed none, so the cursor still sits on
// the prompt row.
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

// waiting leaves the cursor on the `asking...` row, so clearWaiting erases
// that row in place and keys typed meanwhile cannot shift what it erases.
func (v *view) waiting() {
	if v.cols == 0 {
		fmt.Fprintln(v.w, v.faint.Render("asking..."))

		return
	}

	fmt.Fprint(v.w, v.faint.Render("asking..."))
	v.waitShown = true
}

func (v *view) clearWaiting() {
	if v.waitShown {
		fmt.Fprint(v.w, "\r"+ansi.EraseEntireLine)
	}

	v.waitShown = false
}

// question heads an answer or a failed ask with the question, because the
// prompt that showed it is erased. One too long for the rule goes under it.
func (v *view) question(q string) {
	v.clearWaiting()
	fmt.Fprintln(v.w)

	label := "Q: " + q
	if ansi.StringWidth(label) <= v.wrap-8 {
		fmt.Fprintln(v.w, v.rule(v.answerRule, label))

		return
	}

	fmt.Fprintln(v.w, v.rule(v.answerRule, "Q"))
	fmt.Fprintln(v.w, v.markdown(q))
}

func (v *view) answer(question, text string) {
	v.question(question)
	fmt.Fprintln(v.w, v.markdown(text))
}

// failedAsk reports a question that got no answer, the question included.
func (v *view) failedAsk(question string, err error) {
	v.question(question)
	v.failed(err)
}

func (v *view) failed(err error) {
	v.clearWaiting()
	fmt.Fprintln(v.w, v.faint.Render("f10: "+err.Error()))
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

	fmt.Fprintln(v.w, "record: "+path)
}
