package demo_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/demo"
)

// frames records each draw as one frame, and signals it.
type frames struct {
	got chan string
}

func (f *frames) Write(p []byte) (int, error) {
	f.got <- string(p)

	return len(p), nil
}

type harness struct {
	t      *testing.T
	path   string
	out    *frames
	ticks  chan time.Time
	width  int
	cancel context.CancelFunc
	done   chan error
}

func start(t *testing.T, body string, width int) *harness {
	t.Helper()

	h := &harness{
		t:     t,
		path:  filepath.Join(t.TempDir(), "script.md"),
		out:   &frames{got: make(chan string, 8)},
		ticks: make(chan time.Time),
		width: width,
		done:  make(chan error, 1),
	}

	if body != "" {
		h.write(body)
	}

	ctx, cancel := context.WithCancel(t.Context())
	h.cancel = cancel

	screen := demo.Screen{
		W:     h.out,
		Width: func() int { return h.width },
	}

	go func() { h.done <- demo.Watch(ctx, h.path, screen, h.ticks) }()

	t.Cleanup(func() {
		cancel()

		if err := <-h.done; err != nil {
			t.Errorf("Watch: %v", err)
		}
	})

	return h
}

func (h *harness) write(body string) {
	h.t.Helper()

	if err := os.WriteFile(h.path, []byte(body), 0o600); err != nil {
		h.t.Fatal(err)
	}
	// a write inside the same mtime tick must still count, so the size or
	// the time has to move; bump the time explicitly
	future := time.Now().Add(time.Duration(len(body)) * time.Second)
	if err := os.Chtimes(h.path, future, future); err != nil {
		h.t.Fatal(err)
	}
}

// updated is the footer the file's current mtime gives.
func (h *harness) updated() string {
	h.t.Helper()

	fi, err := os.Stat(h.path)
	if err != nil {
		h.t.Fatal(err)
	}

	return "updated " + fi.ModTime().Local().Format("15:04:05")
}

func (h *harness) frame() string {
	h.t.Helper()

	select {
	case f := <-h.out.got:
		return f
	case <-time.After(5 * time.Second):
		h.t.Fatal("no frame drawn")

		return ""
	}
}

// tick sends one poll and reports the frame it drew, or "" when none.
func (h *harness) tick() string {
	h.t.Helper()

	h.ticks <- time.Now()
	// a second tick returns only once the first was handled
	h.ticks <- time.Now()

	select {
	case f := <-h.out.got:
		return f
	default:
		return ""
	}
}

func TestWatchDrawsOnStartAndRedrawsAfterAWrite(t *testing.T) {
	t.Parallel()

	h := start(t, "# Demo\n\n1. Open the page\n", 0)

	first := h.frame()
	if !strings.Contains(first, "Open the page") || !strings.Contains(first, h.updated()) {
		t.Fatalf("first frame = %q; want the script and the file's time", first)
	}

	if strings.Contains(first, "\x1b") {
		t.Errorf("frame to a non-terminal carries escapes: %q", first)
	}

	if f := h.tick(); f != "" {
		t.Errorf("redrew with nothing changed: %q", f)
	}

	h.write("# Demo\n\n1. Open the settings page instead\n")

	if f := h.tick(); !strings.Contains(f, "settings page instead") {
		t.Errorf("frame after a write = %q; want the new script", f)
	}
}

// A terminal redraw clears the visible screen but never the scrollback, so
// a script taller than the pane keeps its top reachable.
func TestWatchNeverErasesTheScrollback(t *testing.T) {
	t.Parallel()

	h := start(t, "# Demo\n\n1. Step\n", 60)

	first := h.frame()
	if !strings.HasPrefix(first, "\x1b[H\x1b[2J") || strings.Contains(first, "\x1b[3J") {
		t.Fatalf("frame = %q; want a visible clear and no scrollback erase", first)
	}

	h.width = 40
	if f := h.tick(); f == "" || strings.Contains(f, "\x1b[3J") {
		t.Errorf("resize frame = %q; want a redraw with no scrollback erase", f)
	} else if !strings.Contains(f, h.updated()) {
		t.Errorf("resize frame = %q; want the file's time kept, since nothing was edited", f)
	}
}

// A missing file waits for the agent to write it.
func TestWatchWaitsForAMissingFile(t *testing.T) {
	t.Parallel()

	h := start(t, "", 0)

	if f := h.frame(); !strings.Contains(f, "waiting for "+h.path) {
		t.Fatalf("frame = %q; want the waiting line", f)
	}

	h.write("1. Now it exists\n")

	if f := h.tick(); !strings.Contains(f, "Now it exists") {
		t.Errorf("frame after the file appeared = %q", f)
	}
}
