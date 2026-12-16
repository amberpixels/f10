package stack_test

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
)

func TestShipStopped(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("F10_STATE_DIR", dir)
	t.Setenv("F10_SESSION_ID", "sess-1")

	if stack.ShipStopped(t.Context()) {
		t.Error("no run file read as stopped")
	}

	for status, want := range map[string]bool{"failed": true, "partial": true, "running": false, "blocked": false} {
		if err := (&state.Run{Session: "sess-1", Ship: status}).Save(t.Context(), dir, time.Now()); err != nil {
			t.Fatal(err)
		}

		if got := stack.ShipStopped(t.Context()); got != want {
			t.Errorf("ship %s: stopped %v, want %v", status, got, want)
		}
	}
}
