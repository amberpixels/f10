// Package command holds what every f10 command package shares; each command
// lives in a package of its own under it.
package command

import "github.com/urfave/cli/v3"

// Plumbing marks a verb the steps and skills call: Hidden from
// `f10 --help`, listed by `f10 help --all`. A command package declares it as
// the category; the root then moves it into Metadata (Mark), because a
// top-level command's category holds its group. A Hidden command with no
// mark is internal (hooks, the daemon) and never listed.
const Plumbing = "plumbing"

// The groups `f10 help`, the command reference and the docs list the
// top-level commands under, in this order.
const (
	Workflow = "workflow"
	Workbook = "workbook"
	Workshop = "workshop"
	System   = "system"
)

// Groups are the group names in the order help lists them.
var Groups = []string{Workflow, Workbook, Workshop, System}

const plumbingKey = "f10.plumbing"

// Mark records every command in the tree declared with the Plumbing category
// as plumbing, so the mark survives a group replacing the category and help
// --all clearing Hidden.
func Mark(c *cli.Command) {
	for _, sub := range c.Commands {
		if sub.Category == Plumbing {
			if sub.Metadata == nil {
				sub.Metadata = map[string]any{}
			}

			sub.Metadata[plumbingKey] = true
		}

		Mark(sub)
	}
}

// IsPlumbing reports whether Mark recorded c as plumbing.
func IsPlumbing(c *cli.Command) bool {
	v, _ := c.Metadata[plumbingKey].(bool)

	return v
}

// Unmark drops the plumbing mark, so help lists c nowhere.
func Unmark(c *cli.Command) { delete(c.Metadata, plumbingKey) }
