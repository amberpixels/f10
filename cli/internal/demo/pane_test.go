package demo_test

import (
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/demo"
)

// A kept pane id counts only beside the agent that opened it: from another
// workspace or slot the same id may name some other pane.
func TestKeptPaneCountsOnlyBesideItsAgent(t *testing.T) {
	t.Parallel()

	k := demo.ParseKept(demo.Kept{Workspace: "w1", Slot: "w1:p1", Pane: "w1:p3"}.String())
	if k.Pane != "w1:p3" {
		t.Fatalf("round trip lost the pane: %+v", k)
	}

	for _, c := range []struct {
		here agentctl.Place
		want bool
	}{
		{agentctl.Place{Workspace: "w1", Slot: "w1:p1"}, true},
		{agentctl.Place{Workspace: "w2", Slot: "w1:p1"}, false},
		{agentctl.Place{Workspace: "w1", Slot: "w1:p2"}, false},
		{agentctl.Place{Workspace: "w1"}, false},
	} {
		if got := k.Beside(c.here); got != c.want {
			t.Errorf("Beside(%+v) = %v, want %v", c.here, got, c.want)
		}
	}

	if demo.ParseKept("w1:p3\n").Pane != "" {
		t.Error("a bare pane id with no agent was taken as a kept pane")
	}
}
