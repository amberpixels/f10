package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
)

// groupOf puts each listed top-level command in its group. One list keeps the
// full set readable in one place. Internal commands such as hook and state
// are listed nowhere, so they have no group.
var groupOf = map[string]string{
	"task":      command.Workflow,
	"plan":      command.Workflow,
	"spike":     command.Workflow,
	"demo":      command.Workflow,
	"pane":      command.Workflow,
	"service":   command.Workflow,
	"pr":        command.Workflow,
	"refs":      command.Workflow,
	"review":    command.Workflow,
	"trace":     command.Workflow,
	"commit":    command.Workflow,
	"lore":      command.Workflow,
	"start":     command.Workflow,
	"resume":    command.Workflow,
	"stop":      command.Workflow,
	"forward":   command.Workflow,
	"finish":    command.Workflow,
	"status":    command.Workflow,
	"watch":     command.Workflow,
	"board":     command.Workflow,
	"dashboard": command.Workflow,
	"day":       command.Workflow,
	"bundle":    command.Workflow,
	"inbox":     command.Workflow,
	"standup":   command.Workflow,
	"explain":   command.Workflow,
	"history":   command.Workflow,
	"stats":     command.Workflow,
	"atlas":     command.Workflow,
	"audit":     command.Workflow,

	// each prints part of the procedure a run follows
	"workbook": command.Workbook,
	"flow":     command.Workbook,
	"agents":   command.Workbook,
	"preamble": command.Workbook,
	"project":  command.Workbook,

	"edition": command.Workshop,
	"lab":     command.Workshop,

	"init":    command.System,
	"config":  command.System,
	"doctor":  command.System,
	"daemon":  command.System,
	"remote":  command.System,
	"mcp":     command.System,
	"janitor": command.System,
	"ledger":  command.System,
	"help":    command.System,
}

// applyGroups sets each top-level command's category to its group. It runs
// after Mark, so the plumbing ones keep their mark.
func applyGroups(root *cli.Command) {
	for _, c := range root.Commands {
		if g, ok := groupOf[c.Name]; ok {
			c.Category = g
		}
	}
}

// grouped is root's top-level commands that keep accepts, by group in help's
// order. A group with none is left out.
func grouped(root *cli.Command, keep func(*cli.Command) bool) [][]*cli.Command {
	var out [][]*cli.Command

	for _, g := range command.Groups {
		var cmds []*cli.Command

		for _, c := range root.Commands {
			if c.Category == g && keep(c) {
				cmds = append(cmds, c)
			}
		}

		if len(cmds) > 0 {
			out = append(out, cmds)
		}
	}

	return out
}

// setRootTemplate writes the visible commands into the root help template by
// group: urfave sorts categories by name, so its own listing cannot keep
// help's order. Run it again once help --all unhides the plumbing.
func setRootTemplate(root *cli.Command) {
	var b strings.Builder

	for _, cmds := range grouped(root, func(c *cli.Command) bool { return !c.Hidden }) {
		fmt.Fprintf(&b, "\n\n   %s:", cmds[0].Category)

		for _, c := range cmds {
			fmt.Fprintf(&b, "\n     %s\t%s", strings.Join(c.Names(), ", "), c.Usage)
		}
	}

	// a quoted string constant prints as it is, whatever braces the usage holds
	rows := "{{" + strconv.Quote(b.String()) + "}}"
	root.CustomRootCommandHelpTemplate = strings.Replace(
		cli.RootCommandHelpTemplate, `{{template "visibleCommandCategoryTemplate" .}}`, rows, 1)
}

// groupOfPath is the group of the top-level command a path such as
// "f10 pr status" starts with.
func groupOfPath(root *cli.Command, path string) string {
	fields := strings.Fields(path)
	if len(fields) < 2 {
		return ""
	}

	i := slices.IndexFunc(root.Commands, func(c *cli.Command) bool { return c.Name == fields[1] })
	if i < 0 {
		return ""
	}

	return root.Commands[i].Category
}
