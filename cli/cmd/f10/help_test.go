package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/edition"
)

// listed reports whether a help listing has a command row named name.
func listed(help, name string) bool {
	for line := range strings.SplitSeq(help, "\n") {
		if f := strings.Fields(line); len(f) > 0 && strings.TrimSuffix(f[0], ",") == name {
			return true
		}
	}

	return false
}

func walkCommands(c *cli.Command, path string, fn func(path string, c *cli.Command)) {
	for _, sub := range c.Commands {
		p := path + " " + sub.Name
		fn(p, sub)
		walkCommands(sub, p, fn)
	}
}

func TestHelpTiers(t *testing.T) {
	human := runApp(t, "--help").must(t)
	all := runApp(t, "help", "--all").must(t)

	for _, c := range newApp().Commands {
		switch {
		case isPlumbing(c):
			if listed(human, c.Name) {
				t.Errorf("f10 --help lists plumbing %q", c.Name)
			}

			if !listed(all, c.Name) {
				t.Errorf("f10 help --all misses plumbing %q", c.Name)
			}
		case isInternal(c):
			if listed(human, c.Name) || listed(all, c.Name) {
				t.Errorf("internal %q is listed", c.Name)
			}
		default:
			if !listed(human, c.Name) {
				t.Errorf("f10 --help misses %q", c.Name)
			}
		}
	}

	// nested plumbing has no category heading of its own, so its full path is listed
	walkCommands(newApp(), "", func(path string, c *cli.Command) {
		if p := strings.TrimSpace(path); strings.Contains(p, " ") && isPlumbing(c) &&
			!strings.Contains(all, "   "+p+"  ") {
			t.Errorf("f10 help --all misses nested plumbing %q", p)
		}
	})

	if !strings.Contains(all, "PLUMBING SUBCOMMANDS:") {
		t.Errorf("f10 help --all has no PLUMBING SUBCOMMANDS: section:\n%s", all)
	}
}

// A plumbing verb is Hidden and marked together: Hidden alone makes it
// internal, and a mark alone would list it beside the human commands. Below
// the top level the category is plumbing or none. At the top it is the group.
func TestPlumbingMarkedWhole(t *testing.T) {
	root := newApp()

	walkCommands(root, "f10", func(path string, c *cli.Command) {
		if command.IsPlumbing(c) && !c.Hidden {
			t.Errorf("%s: plumbing but not Hidden", path)
		}

		if strings.Count(path, " ") > 1 && c.Category != "" && c.Category != command.Plumbing {
			t.Errorf("%s: category %q, want none or %q", path, c.Category, command.Plumbing)
		}
	})

	for _, c := range root.Commands {
		if !isInternal(c) && !slices.Contains(command.Groups, c.Category) {
			t.Errorf("f10 %s: group %q, want one of %v", c.Name, c.Category, command.Groups)
		}
	}

	for name := range groupOf {
		if !slices.ContainsFunc(root.Commands, func(c *cli.Command) bool { return c.Name == name }) {
			t.Errorf("groupOf names %q, which the tree does not have", name)
		}
	}
}

// headings is the group headings of a listing, in order, and the group each
// command row sits under.
func headings(listing string) ([]string, map[string]string) {
	var order []string

	under := map[string]string{}
	cur := ""

	for line := range strings.SplitSeq(listing, "\n") {
		f := strings.Fields(line)
		if len(f) == 1 && slices.Contains(command.Groups, strings.TrimSuffix(f[0], ":")) {
			cur = strings.TrimSuffix(f[0], ":")
			order = append(order, cur)

			continue
		}

		if len(f) > 0 && cur != "" {
			if _, ok := under[f[0]]; !ok {
				under[strings.TrimSuffix(f[0], ",")] = cur
			}
		}
	}

	return order, under
}

// f10 help and f10 help --agent list the four groups in their order, each
// command under its own group.
func TestHelpGroups(t *testing.T) {
	root := newApp()

	human := runApp(t, "help").must(t)
	commandsPart, _, _ := strings.Cut(human, "GLOBAL OPTIONS:")

	order, under := headings(commandsPart)
	if !slices.Equal(order, command.Groups) {
		t.Errorf("f10 help groups = %v, want %v", order, command.Groups)
	}

	for _, c := range root.Commands {
		if !c.Hidden && under[c.Name] != c.Category {
			t.Errorf("f10 help lists %s under %q, want %q", c.Name, under[c.Name], c.Category)
		}
	}

	ref := runApp(t, "help", "--agent").must(t)

	order, _ = headings(ref)
	if !slices.Equal(order, command.Groups) {
		t.Errorf("f10 help --agent groups = %v, want %v", order, command.Groups)
	}

	cur := ""

	for line := range strings.SplitSeq(ref, "\n") {
		if g, ok := strings.CutSuffix(line, ":"); ok && slices.Contains(command.Groups, g) {
			cur = g

			continue
		}

		if f := strings.Fields(line); len(f) > 1 && cur != "" {
			if want := groupOf[f[1]]; want != cur {
				t.Errorf("f10 help --agent lists %q under %q, want %q", line, cur, want)
			}
		}
	}
}

func TestAgentReference(t *testing.T) {
	ref := runApp(t, "help", "--agent").must(t)

	lines := map[string]bool{}
	for line := range strings.SplitSeq(ref, "\n") {
		if cmd, _, ok := strings.Cut(line, " - "); ok {
			lines[cmd] = true
		}
	}

	has := func(path string) bool {
		for l := range lines {
			if l == path || strings.HasPrefix(l, path+" ") {
				return true
			}
		}

		return false
	}

	var internal []string

	walkCommands(newApp(), "f10", func(path string, c *cli.Command) {
		if isInternal(c) {
			internal = append(internal, path)
			return
		}

		for _, p := range internal {
			if strings.HasPrefix(path, p+" ") {
				return
			}
		}

		if c.Action != nil && c.Name != "help" && !has(path) {
			t.Errorf("f10 help --agent has no line for %q", path)
		}
	})

	for _, p := range internal {
		if has(p) {
			t.Errorf("f10 help --agent lists internal %q", p)
		}
	}

	// a required flag stands outside the brackets, an alias beside its name
	want := "f10 pr status [PR | task-id] --name --state --description|-m [--sha]"
	if !lines[want] {
		t.Errorf("f10 help --agent has no line %q", want)
	}
}

// A cut noun's nested plumbing leaves help --all with it, and a group whose
// every command is cut prints no heading. Not parallel: it sets the process
// edition.
func TestCutNounTakesItsPlumbing(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme").WithCuts(nil, []string{"pr", "review", "edition", "lab"}))

	// a cut command and everything under it is internal, plumbing or not
	for _, c := range newApp().Commands {
		if c.Name == "pr" || c.Name == "review" {
			walkCommands(c, "acme "+c.Name, func(path string, sub *cli.Command) {
				if !isInternal(sub) {
					t.Errorf("%s is cut but not internal", path)
				}
			})
		}
	}

	all := runApp(t, "help", "--all").must(t)
	for _, gone := range []string{"pr status", "pr comment", "workshop:"} {
		if strings.Contains(all, gone) {
			t.Errorf("help --all lists %q under an edition that cuts it:\n%s", gone, all)
		}
	}

	if ref := runApp(t, "help", "--agent").must(t); strings.Contains(ref, "workshop:") {
		t.Errorf("help --agent prints an empty workshop heading:\n%.400s", ref)
	}
}
