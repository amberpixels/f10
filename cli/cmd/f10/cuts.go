package main

import (
	"context"
	"io"
	"slices"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	configcmd "github.com/amberpixels/f10/cli/internal/command/config"
	editioncmd "github.com/amberpixels/f10/cli/internal/command/edition"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// coreCommands run under every edition, because the plugin's own scripts and
// hooks call them: `config verify`, `agents` and `inbox hook`. Start spawns
// the daemon. A ship run walks its flow with `flow next` and reads its
// procedures with `workbook`, and the compaction line names both. Every
// hidden command is core too.
var coreCommands = []string{"agents", "config", "daemon", "flow", "help", "inbox", "workbook"}

// commandSets splits the top-level commands into the ones an edition may
// cut and the core it always keeps.
func commandSets(root *cli.Command) ([]string, []string) {
	var cuttable, core []string

	for _, c := range root.Commands {
		if c.Hidden || slices.Contains(coreCommands, c.Name) {
			core = append(core, c.Name)
		} else {
			cuttable = append(cuttable, c.Name)
		}
	}

	return cuttable, core
}

// cutCommands hides each cut top-level command and makes it, and every
// command under it, refuse to run. Hidden without the plumbing mark is what
// help, help --agent and completion already skip, so the help an agent
// reads and the commands that run cannot disagree.
func cutCommands(root *cli.Command, e edition.Edition, cut []string) {
	for _, c := range root.Commands {
		if slices.Contains(cut, c.Name) {
			refuse(c, root.Name+" "+c.Name, e)
		}
	}
}

func refuse(c *cli.Command, path string, e edition.Edition) {
	c.Hidden, c.Category = true, ""
	command.Unmark(c)
	// no help of its own, and --help reaches the refusal like any argument
	c.HideHelp, c.SkipFlagParsing = true, true
	c.Usage, c.UsageText, c.Description, c.ArgsUsage = "", "", "", ""
	c.Action = func(context.Context, *cli.Command) error { return notInEdition(path, e) }

	for _, sub := range c.Commands {
		refuse(sub, path+" "+sub.Name, e)
	}
}

func notInEdition(path string, e edition.Edition) error {
	return ui.Refuse(ui.ExitUsage, "run `"+e.CLI()+" help` for the commands this edition keeps",
		"%s is not part of the %s edition", path, e.Name())
}

// editionCommand is the edition noun, given what the build needs from the
// tree: the reference with the build's cuts applied to a fresh tree, and
// the command sets.
func editionCommand() *cli.Command {
	reference := func(w io.Writer, cut []string) {
		root := buildApp()
		cutCommands(root, edition.Process(), cut)
		writeAgentReference(w, root)
	}

	// doctor compares a built plugin's reference with this binary's
	configcmd.Reference = reference

	return editioncmd.Command(
		reference,
		func() ([]string, []string) { return commandSets(buildApp()) },
	)
}
