package agentctl

import "strings"

// A KeptPane is a pane f10 opened, with the agent it opened beside. Herdr
// pane ids are short and reused, and f10's state is shared by every
// worktree, so the id alone cannot say the pane is still this one.
type KeptPane struct {
	Workspace string `json:"workspace"`
	Slot      string `json:"slot"`
	Pane      string `json:"pane"`
	// Terminal is the terminal the pane held when f10 opened it, kept in the
	// text form only: a pane run keeps its own beside the record
	Terminal string `json:"-"`
}

// ParseKeptPane reads what KeptPane.String wrote. Anything else is no pane.
func ParseKeptPane(raw string) KeptPane {
	f := strings.Split(strings.TrimSpace(raw), "\t")
	if len(f) < 3 || len(f) > 4 || f[2] == "" {
		return KeptPane{}
	}

	k := KeptPane{Workspace: f[0], Slot: f[1], Pane: f[2]}
	if len(f) == 4 {
		k.Terminal = f[3]
	}

	return k
}

func (k KeptPane) String() string {
	s := k.Workspace + "\t" + k.Slot + "\t" + k.Pane
	if k.Terminal != "" {
		s += "\t" + k.Terminal
	}

	return s + "\n"
}

// Beside reports whether k was opened beside the agent at here, the one
// case where its pane id, if the host still has it, is the pane f10 opened.
func (k KeptPane) Beside(here Place) bool {
	return k.Pane != "" && here.Slot != "" && k.Workspace == here.Workspace && k.Slot == here.Slot
}
