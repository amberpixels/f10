package agentctl

import "strings"

// A KeptPane is a pane f10 opened, with the agent it opened beside. Herdr
// pane ids are short and reused, and f10's state is shared by every
// worktree, so the id alone cannot say the pane is still this one.
type KeptPane struct {
	Workspace string `json:"workspace"`
	Slot      string `json:"slot"`
	Pane      string `json:"pane"`
}

// ParseKeptPane reads what KeptPane.String wrote. Anything else is no pane.
func ParseKeptPane(raw string) KeptPane {
	f := strings.Split(strings.TrimSpace(raw), "\t")
	if len(f) != 3 || f[2] == "" {
		return KeptPane{}
	}

	return KeptPane{Workspace: f[0], Slot: f[1], Pane: f[2]}
}

func (k KeptPane) String() string { return k.Workspace + "\t" + k.Slot + "\t" + k.Pane + "\n" }

// Beside reports whether k was opened beside the agent at here, the one
// case where its pane id, if the host still has it, is the pane f10 opened.
func (k KeptPane) Beside(here Place) bool {
	return k.Pane != "" && here.Slot != "" && k.Workspace == here.Workspace && k.Slot == here.Slot
}
