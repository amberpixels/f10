package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/edition"
)

func isPlumbing(c *cli.Command) bool { return command.IsPlumbing(c) }

func isInternal(c *cli.Command) bool { return c.Hidden && !command.IsPlumbing(c) }

// helpCommand replaces urfave's own, which it adds only when the root has no
// `help`; -h and --help still go through urfave's flag.
func helpCommand() *cli.Command {
	return &cli.Command{
		Name:      "help",
		Aliases:   []string{"h"},
		Usage:     "list the commands, or show help for one; --all adds the plumbing the steps call",
		ArgsUsage: "[command]",
		HideHelp:  true,
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "all", Usage: "also list the plumbing commands the steps and skills call"},
			&cli.BoolFlag{Name: "agent", Usage: "print the one-line-per-command reference agents read"},
		},
		Action: runHelp,
	}
}

func runHelp(ctx context.Context, cmd *cli.Command) error {
	root := cmd.Root()

	if cmd.Bool("agent") {
		writeAgentReference(root.Writer, newApp())
		return nil
	}

	if cmd.Bool("all") {
		showPlumbing(root)
		setRootTemplate(root)
	}

	if name := cmd.Args().First(); name != "" {
		if e := edition.Process(); e.CutsCommand(name) {
			return notInEdition(root.Name+" "+name, e)
		}

		return cli.ShowCommandHelp(ctx, root, name)
	}

	if err := cli.ShowRootCommandHelp(root); err != nil {
		return err
	}

	if cmd.Bool("all") {
		writeNestedPlumbing(root.Writer, root)
	}

	return nil
}

// writeNestedPlumbing lists the plumbing below the top level by full path,
// under its top-level command's group. The root listing shows one level, and
// urfave groups a subcommand's rows by category only once that command runs.
func writeNestedPlumbing(w io.Writer, root *cli.Command) {
	type row struct{ path, usage string }

	var (
		groups [][]row
		width  int
	)

	for _, tops := range grouped(root, func(*cli.Command) bool { return true }) {
		var rows []row

		for _, top := range tops {
			var walk func(path string, c *cli.Command)
			walk = func(path string, c *cli.Command) {
				for _, sub := range c.Commands {
					p := path + " " + sub.Name
					if isPlumbing(sub) {
						rows = append(rows, row{p, sub.Usage})
						width = max(width, len(p))
					}

					walk(p, sub)
				}
			}

			walk(top.Name, top)
		}

		if len(rows) > 0 {
			groups = append(groups, rows)
		}
	}

	if len(groups) == 0 {
		return
	}

	fmt.Fprint(w, "\nPLUMBING SUBCOMMANDS:")

	for _, rows := range groups {
		fmt.Fprintf(w, "\n   %s:\n", groupOfPath(root, "f10 "+rows[0].path))

		for _, r := range rows {
			fmt.Fprintf(w, "     %-*s  %s\n", width, r.path, strings.Join(strings.Fields(r.usage), " "))
		}
	}
}

// showPlumbing clears Hidden on every plumbing command in the tree; urfave
// then prints them under their category, below the uncategorised ones.
func showPlumbing(c *cli.Command) {
	for _, sub := range c.Commands {
		if isPlumbing(sub) {
			sub.Hidden = false
		}

		showPlumbing(sub)
	}
}

// writeAgentReference prints one line per runnable command, internal ones
// left out, under a line per group, generated from the definitions so it
// never names a missing verb.
func writeAgentReference(w io.Writer, root *cli.Command) {
	fmt.Fprintf(w, "%s %s commands, one per line: <command> <args> [flags] - what it does\n", root.Name, root.Version)

	var walk func(path string, c *cli.Command)
	walk = func(path string, c *cli.Command) {
		// a noun that only groups its subcommands runs nothing itself
		if c.Action != nil {
			fmt.Fprintln(w, referenceLine(path, c))
		}

		for _, sub := range c.Commands {
			if !isInternal(sub) {
				walk(path+" "+sub.Name, sub)
			}
		}
	}

	listed := func(c *cli.Command) bool { return !isInternal(c) && c.Name != "help" }

	for _, cmds := range grouped(root, listed) {
		fmt.Fprintln(w, cmds[0].Category+":")

		for _, c := range cmds {
			walk(root.Name+" "+c.Name, c)
		}
	}
}

func referenceLine(path string, c *cli.Command) string {
	// a multi-line ArgsUsage or Usage would split the command over lines
	args := strings.Join(strings.Fields(c.ArgsUsage), " ")
	usage := strings.Join(strings.Fields(c.Usage), " ")

	parts := []string{path}
	if args != "" {
		parts = append(parts, args)
	}

	// an ArgsUsage that spells out its flags already says more than their names
	if !strings.Contains(args, "--") {
		required, optional := flagNames(c)
		parts = append(parts, required...)

		if len(optional) > 0 {
			parts = append(parts, "["+strings.Join(optional, " ")+"]")
		}
	}

	return strings.Join(parts, " ") + " - " + usage
}

// flagNames splits the visible flags into required and optional, each with
// its aliases (--description|-m), so the reference spells a flag the way the
// steps do and never brackets one a run cannot omit.
func flagNames(c *cli.Command) ([]string, []string) {
	var required, optional []string

	for _, f := range c.Flags {
		if v, ok := f.(cli.VisibleFlag); ok && !v.IsVisible() {
			continue
		}

		var names []string

		for _, n := range f.Names() {
			if len(n) == 1 {
				names = append(names, "-"+n)
			} else {
				names = append(names, "--"+n)
			}
		}

		if r, ok := f.(cli.RequiredFlag); ok && r.IsRequired() {
			required = append(required, strings.Join(names, "|"))
		} else {
			optional = append(optional, strings.Join(names, "|"))
		}
	}

	return required, optional
}
