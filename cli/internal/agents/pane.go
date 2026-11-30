package agents

import (
	"context"

	"github.com/amberpixels/f10/cli/internal/herdr"
)

// OpenPluginPane opens a Herdr plugin's pane in cwd with env set for its
// command. Outside Herdr it returns ErrNotInside without trying.
func OpenPluginPane(ctx context.Context, cwd, plugin, entrypoint string, env ...string) error {
	if err := herdr.Available(); err != nil {
		return err
	}

	return herdr.OpenPluginPane(ctx, cwd, plugin, entrypoint, env...)
}
