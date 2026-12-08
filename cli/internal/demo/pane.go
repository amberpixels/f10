package demo

import (
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
)

// Plugin and Entrypoint name the herdr-f10 pane that runs `demo show`.
const (
	Plugin     = "amberpixels.f10"
	Entrypoint = "demo"
)

// Width is the script pane's share of the agent's pane, in percent.
const Width = 40

// A Kept pane is the script pane a demo opened, with the agent it opened
// beside. Herdr pane ids are short and reused, and the demo dir is shared by
// every worktree, so the id alone cannot say the pane is still this one.
type Kept struct {
	Workspace, Slot, Pane string
}

// ParseKept reads what Kept.String wrote; anything else is no pane.
func ParseKept(raw string) Kept {
	f := strings.Split(strings.TrimSpace(raw), "\t")
	if len(f) != 3 || f[2] == "" {
		return Kept{}
	}

	return Kept{Workspace: f[0], Slot: f[1], Pane: f[2]}
}

func (k Kept) String() string { return k.Workspace + "\t" + k.Slot + "\t" + k.Pane + "\n" }

// Beside reports whether k was opened beside the agent at here, the one
// case where its pane id, if the host still has it, is the script pane.
func (k Kept) Beside(here agentctl.Place) bool {
	return k.Pane != "" && here.Slot != "" && k.Workspace == here.Workspace && k.Slot == here.Slot
}
