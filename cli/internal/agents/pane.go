package agents

import (
	"context"

	"github.com/amberpixels/f10/cli/internal/herdr"
)

// PluginPane says where a plugin pane opens, as herdr.PluginPane does.
type PluginPane = herdr.PluginPane

// OpenPluginPane opens a Herdr plugin's pane in cwd and returns its id.
// Outside Herdr it returns ErrNotInside without trying.
func OpenPluginPane(ctx context.Context, cwd string, p PluginPane) (string, error) {
	if err := herdr.Available(); err != nil {
		return "", err
	}

	return herdr.OpenPluginPane(ctx, cwd, p)
}

// ResizePane moves a split's border by amount toward direction.
func ResizePane(ctx context.Context, dir, pane, direction string, amount float64) error {
	return herdr.ResizePane(ctx, dir, pane, direction, amount)
}

// PaneExists reports whether Herdr still has the pane.
func PaneExists(ctx context.Context, dir, pane string) (bool, error) {
	return herdr.PaneExists(ctx, dir, pane)
}
