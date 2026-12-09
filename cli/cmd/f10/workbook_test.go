package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/workbook"
)

// eachPart builds every procedure under every fixture and argument set, and
// hands over each command line part with where it came from.
func eachPart(t *testing.T, e edition.Edition, fn func(where string, p workbook.Part)) {
	t.Helper()

	for fname, f := range workbook.Fixtures() {
		f.Edition = e

		for aname, a := range workbook.ArgSets() {
			for _, name := range workbook.Names(e) {
				p, err := workbook.Lookup(name, f, a)
				if err != nil {
					t.Fatalf("%s/%s %s: %v", fname, aname, name, err)
				}

				for i, act := range p.Actions {
					for _, l := range act.Run {
						for _, part := range l.Parts {
							fn(name+" action "+strconv.Itoa(i+1), part)
						}
					}
				}
			}
		}
	}
}

// findCommand walks the tree by a command path.
func findCommand(root *cli.Command, path []string) *cli.Command {
	c := root

	for _, name := range path {
		i := slices.IndexFunc(c.Commands, func(s *cli.Command) bool {
			return s.Name == name || slices.Contains(s.Aliases, name)
		})
		if i < 0 {
			return nil
		}

		c = c.Commands[i]
	}

	return c
}

// declaresFlag reports a flag the command takes. A command that parses its
// own flags (start, resume) declares them in its usage line instead.
func declaresFlag(c *cli.Command, name string) bool {
	if c.SkipFlagParsing {
		return strings.Contains(c.ArgsUsage+" "+c.UsageText, "--"+name)
	}

	for _, f := range c.Flags {
		if slices.Contains(f.Names(), name) {
			return true
		}
	}

	return false
}

// TestWorkbookNamesOnlyRealCommands is the drift guard: every command a
// procedure names exists in the tree, runs, and declares every flag the
// procedure passes; every script exists under the plugin's bin/.
func TestWorkbookNamesOnlyRealCommands(t *testing.T) {
	root := buildApp()
	seen := map[string]bool{}

	eachPart(t, edition.Default, func(where string, p workbook.Part) {
		key := where + p.Render(edition.Default)
		if seen[key] {
			return
		}

		seen[key] = true

		switch p.Tool {
		case workbook.ToolScript:
			if _, err := os.Stat(filepath.Join("..", "..", "..", "bin", p.Path[0])); err != nil {
				t.Errorf("%s: script %s is not under bin/", where, p.Path[0])
			}
		case workbook.ToolCLI:
			c := findCommand(root, p.Path)
			if c == nil {
				t.Errorf("%s: no command %q", where, strings.Join(p.Path, " "))
				return
			}

			if isInternal(c) || c.Action == nil {
				t.Errorf("%s: %q is internal or runs nothing", where, strings.Join(p.Path, " "))
			}

			for _, f := range p.Flags {
				if !declaresFlag(c, f.Name) {
					t.Errorf("%s: %q declares no flag --%s", where, strings.Join(p.Path, " "), f.Name)
				}
			}
		}
	})
}

// Under an edition that cuts skills, the procedures of those skills and of
// the steps only they carry are gone, and no procedure left names a cut
// command. Not parallel: it sets the process edition.
func TestWorkbookUnderACutEdition(t *testing.T) {
	e := edition.Of("acme").WithCuts([]string{"demo", "standup", "audit"}, []string{"standup", "audit", "lab"})

	names := workbook.Names(e)
	for _, gone := range []string{"demo", "standup", "audit", "step:standup", "step:audit"} {
		if slices.Contains(names, gone) {
			t.Errorf("a cut edition still lists %s", gone)
		}
	}

	// demo's step rides in ship, which the edition keeps
	if !slices.Contains(names, "step:capture") || !slices.Contains(names, "step:demo") {
		t.Error("a step a kept skill carries was cut")
	}

	f := workbook.Fixtures()["github-stealth"]
	f.Edition = e

	if _, err := workbook.Lookup(
		"demo",
		f,
		workbook.Args{},
	); err == nil ||
		!strings.Contains(err.Error(), "acme edition") {
		t.Errorf("a cut skill's procedure built: %v", err)
	}

	eachPart(t, e, func(where string, p workbook.Part) {
		if p.Tool == workbook.ToolCLI && e.CutsCommand(p.Path[0]) {
			t.Errorf("%s names the cut command %s", where, p.Path[0])
		}

		if r := p.Render(e); p.Tool == workbook.ToolCLI && !strings.Contains(r, "acme "+p.Path[0]) {
			t.Errorf("%s renders under another name: %s", where, r)
		}
	})
}

// The command runs end to end: the listing, a procedure, JSON, and the
// refusal for a name that does not exist.
func TestWorkbookCommand(t *testing.T) {
	if out := runApp(
		t,
		"workbook",
	).must(t); !strings.Contains(out, "step:plan") ||
		!strings.Contains(out, "\n  ship\n") {
		t.Errorf("listing:\n%s", out)
	}

	out := runApp(t, "workbook", "step:plan", "--task", "ABC-9").must(t)
	if !strings.Contains(out, "lore add intent") || !strings.Contains(out, "--task ABC-9") {
		t.Errorf("plan procedure:\n%s", out)
	}

	if out := runApp(t, "workbook", "pr", "--json").must(t); !strings.Contains(out, `"kind": "step"`) {
		t.Errorf("json:\n%.300s", out)
	}

	if _, err := runApp(t, "workbook", "nope").outErr(); err == nil || !strings.Contains(err.Error(), "step:plan") {
		t.Errorf("unknown name: %v", err)
	}
}

// Every command the next-action table follows exists in the tree.
func TestNextActionPathsExist(t *testing.T) {
	root := buildApp()

	for _, p := range nextaction.Paths() {
		if findCommand(root, strings.Fields(p)) == nil {
			t.Errorf("the next-action table names %q, which the tree lacks", p)
		}
	}
}
