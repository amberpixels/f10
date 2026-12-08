package agentctl

import "context"

// OpenBeside opens p as a split right of p.Target and moves the border so the
// new pane takes width percent of the agent's pane. A failed resize leaves
// Herdr's half, which is still usable.
func OpenBeside(ctx context.Context, panes SidePanes, p SidePane, width int) (string, error) {
	p.Direction = "right"

	pane, err := panes.OpenSidePane(ctx, p)
	if err != nil {
		return "", err
	}

	// the agent's pane is resized, never the new one: its right edge may be
	// an outer split when the agent's pane had a neighbour there
	if p.Target != "" && pane != "" && width != 50 {
		direction, amount := ResizeFor(width)
		_ = panes.ResizePane(ctx, p.Target, direction, amount)
	}

	return pane, nil
}

// ResizeFor is the move that takes a pane on the right from half the split
// to width percent: the border moves right to narrow it.
func ResizeFor(width int) (string, float64) {
	amount := float64(50-width) / 100
	if amount < 0 {
		return "left", -amount
	}

	return "right", amount
}
