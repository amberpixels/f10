package config

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/projectload"
	"github.com/amberpixels/f10/cli/internal/target"
)

func ProjectCommand() *cli.Command {
	return &cli.Command{
		Name:     "project",
		Usage:    "print what a run reads about this repo",
		Hidden:   true,
		Category: command.Plumbing,
		Commands: []*cli.Command{
			{
				Name:      "load",
				Usage:     "print the project load: the instruction layers, the named steps' overlays, the agent profiles, verify and the inferred signals",
				ArgsUsage: "[" + projectload.OverlaysFlag + "] [<step>...]",
				Description: "With steps, each layer's project.md and those steps' overlays, later winning. " +
					"With none, the facts alone. " + projectload.OverlaysFlag + " prints only the steps' overlays, " +
					"for a step that reads another checkout's. It never fails: absence is a result.",
				// an unknown flag from a stale caller is noted in the load, never refused
				SkipFlagParsing: true,
				Action: func(ctx context.Context, cmd *cli.Command) error {
					args := cmd.Args().Slice()
					if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
						return cli.ShowSubcommandHelp(cmd)
					}

					dir, _, err := target.RootDir(cmd)
					if err != nil {
						return err
					}

					_, err = fmt.Fprint(cmd.Root().Writer, projectload.Render(ctx, dir, projectload.ParseArgs(args)))

					return err
				},
			},
		},
	}
}
