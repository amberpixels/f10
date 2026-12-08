package agentctl

import (
	"context"
	"math"
	"testing"
)

func TestResizeFor(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		width     int
		direction string
		amount    float64
	}{
		{45, "right", 0.05},
		{30, "right", 0.2},
		{60, "left", 0.1},
	} {
		dir, amount := ResizeFor(c.width)
		if dir != c.direction || math.Abs(amount-c.amount) > 1e-9 {
			t.Errorf("ResizeFor(%d) = %s %v, want %s %v", c.width, dir, amount, c.direction, c.amount)
		}
	}
}

type fakePanes struct {
	opened  SidePane
	resized string
}

func (f *fakePanes) OpenSidePane(_ context.Context, p SidePane) (string, error) {
	f.opened = p

	return "p9", nil
}

func (f *fakePanes) ResizePane(_ context.Context, pane, _ string, _ float64) error {
	f.resized = pane

	return nil
}

func (*fakePanes) PaneExists(context.Context, string) (bool, error) { return true, nil }

// The agent's pane is the one resized, never the pane just opened.
func TestOpenBesideResizesTheAgentsPane(t *testing.T) {
	t.Parallel()

	f := &fakePanes{}

	pane, err := OpenBeside(t.Context(), f, SidePane{Plugin: "x", Entrypoint: "y", Target: "agent"}, 40)
	if err != nil || pane != "p9" {
		t.Fatalf("OpenBeside = %q, %v", pane, err)
	}

	if f.opened.Direction != "right" || f.resized != "agent" {
		t.Errorf("opened %+v, resized %q; want a right split and the agent's pane resized", f.opened, f.resized)
	}
}
