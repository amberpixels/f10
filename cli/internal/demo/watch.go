package demo

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// clearScreen homes the cursor and erases the visible screen only. Erasing the
// scrollback too (ESC [3J) would lose the top of a script taller than the pane.
const clearScreen = "\x1b[H\x1b[2J"

// defaultWrap is the wrap width when the writer is not a terminal.
const defaultWrap = 80

// A Screen is where the script is drawn. Width is the terminal's width, 0
// when w is not one, read on every tick so a resized pane rewraps.
type Screen struct {
	W     io.Writer
	Width func() int
}

// stamp is what decides a redraw: the file as last seen, and the width.
type stamp struct {
	exists bool
	mod    time.Time
	size   int64
	width  int
}

func stampOf(path string, width int) stamp {
	fi, err := os.Stat(path)
	if err != nil {
		return stamp{width: width}
	}

	return stamp{exists: true, mod: fi.ModTime(), size: fi.Size(), width: width}
}

// Watch draws path, then draws it again on each tick where the file or the
// pane's width changed, until ctx ends. Polling, unlike a watch on the path,
// survives an editor that replaces the file. A missing or empty file shows
// a waiting line, because the agent may rewrite it by delete-then-create.
func Watch(ctx context.Context, path string, s Screen, ticks <-chan time.Time) error {
	p := newPainter(s.W)

	last := stampOf(path, s.Width())
	if err := p.draw(path, last); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticks:
			now := stampOf(path, s.Width())
			if now == last {
				continue
			}

			last = now
			if err := p.draw(path, now); err != nil {
				return err
			}
		}
	}
}

// A painter asks the terminal for its colours once, since each query can
// wait seconds for an answer, and rebuilds glamour only when the width moves.
type painter struct {
	w     io.Writer
	r     *lipgloss.Renderer
	style string
	faint lipgloss.Style
	md    *glamour.TermRenderer
	wrap  int
}

func newPainter(w io.Writer) *painter {
	r := lipgloss.NewRenderer(w)

	style := styles.NoTTYStyle
	if r.ColorProfile() != termenv.Ascii {
		style = styles.LightStyle
		if r.HasDarkBackground() {
			style = styles.DarkStyle
		}
	}

	return &painter{w: w, r: r, style: style, faint: r.NewStyle().Faint(true)}
}

func (p *painter) draw(path string, st stamp) error {
	body := ""
	if st.exists {
		raw, err := os.ReadFile(path)
		if err == nil {
			body = string(raw)
		}
	}

	var out strings.Builder
	if st.width > 0 {
		out.WriteString(clearScreen)
	} else {
		out.WriteString("\n")
	}

	if strings.TrimSpace(body) == "" {
		out.WriteString(p.faint.Render("waiting for " + path))
		out.WriteString("\n")
	} else {
		out.WriteString(p.render(body, st.width))
		out.WriteString("\n\n")
		// the file's time, so a resize redraw does not read as an edit
		out.WriteString(p.faint.Render("updated " + st.mod.Local().Format("15:04:05") + " · Ctrl+C closes"))
		out.WriteString("\n")
	}

	if _, err := io.WriteString(p.w, out.String()); err != nil {
		return fmt.Errorf("demo show: %w", err)
	}

	return nil
}

// render lays the markdown out for the pane, or returns it as is when
// glamour cannot, so a step is never lost to a styling failure.
func (p *painter) render(text string, width int) string {
	wrap := defaultWrap
	if width > 0 {
		wrap = width
	}

	if p.md == nil || p.wrap != wrap {
		md, err := glamour.NewTermRenderer(
			glamour.WithStandardStyle(p.style),
			glamour.WithColorProfile(p.r.ColorProfile()),
			glamour.WithWordWrap(wrap),
		)
		if err != nil {
			return text
		}

		p.md, p.wrap = md, wrap
	}

	out, err := p.md.Render(text)
	if err != nil {
		return text
	}

	return strings.Trim(out, "\n")
}
