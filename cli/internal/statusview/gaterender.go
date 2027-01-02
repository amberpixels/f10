package statusview

import (
	"strings"

	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/state"
)

// gateFacts is the gates as the indented step rows under a block's ship row.
func gateFacts(gates []gate) []render.Fact {
	out := make([]render.Fact, len(gates))
	names := gateNames(gates)

	for i, g := range gates {
		out[i] = RunFact("  "+names[i], g.rowText(), statusStyle(g.style()))
	}

	return out
}

// gateNames are the gates in the words every list of steps has.
func gateNames(gates []gate) []string {
	entries := make(flow.Flow, len(gates))
	for i, g := range gates {
		entries[i] = flow.Parse(g.Step)
		entries[i].Label = g.Label
	}

	out := make([]string, len(gates))

	for i, g := range gates {
		name := entries.WordsAt(i).Name

		if g.Step == "judge" {
			name = flow.WordsOf(entries[i]).Name
			if g.Judged != "" {
				name = flow.JudgeWords(g.Judged).Name
			}
		}

		if g.Label == "" {
			name = state.Inline(name)
		}

		out[i] = name
	}

	return out
}

// rowText is the gate's state beside its name, which says what a judge judges.
func (g gate) rowText() string {
	if g.Judged != "" {
		return g.StateText()
	}

	return g.Text()
}

// compactGates is the parent rows' gate column.
func compactGates(gates []gate) string {
	var parts []string

	for _, g := range gates {
		switch {
		case g.State == GateOff:
			// a step the flow leaves out has no column to fill
		case g.Step == "review":
			parts = append(parts, statusGlyph(glyphReview)+" L "+g.Local.compact(), "R "+g.Remote.compact())
		case g.Step == "judge":
			j := statusGlyph(glyphJudge) + " J "
			switch g.Judged {
			case "task":
				j = statusGlyph(glyphJudge) + " TJ "
			case "plan":
				j = statusGlyph(glyphJudge) + " PJ "
			}

			parts = append(parts, j+g.CompactState())
		}
	}

	return strings.Join(parts, " · ")
}
