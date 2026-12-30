// Package config holds the commands that report and settle a project's setup:
// f10 config, f10 init, f10 flow, f10 agents and f10 doctor.
package config

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/projectload"
	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

func Command() *cli.Command {
	return &cli.Command{
		Name:      "config",
		Usage:     "print the effective configuration, with the origin of every value",
		ArgsUsage: "[verify]",
		Flags: []cli.Flag{
			ui.JSONFlag("emit the same view as JSON"),
		},
		Action: runConfig,
	}
}

func runConfig(ctx context.Context, cmd *cli.Command) error {
	// through the shared target, so -C answers here too: which project's
	// configuration you see is what this command is for
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	// the project load prints this one line, so a section selector stays
	// limited to it until another has a reader
	if cmd.Args().Len() > 0 {
		if cmd.Args().Len() > 1 || cmd.Args().First() != "verify" {
			return fmt.Errorf(
				"config: %q is not a section it prints alone (only verify)",
				strings.Join(cmd.Args().Slice(), " "),
			)
		}

		_, err := io.WriteString(cmd.Writer, projectload.ResolvedVerifyLine(ctx, t.Layout, t.Effective))

		return err
	}

	v := settings.Of(ctx, t)

	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, v)
	}

	RenderHuman(cmd.Writer, v, ui.Width(cmd.Writer))

	return nil
}
