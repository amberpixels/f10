// Package edition is the f10 edition command: it renders the plugin source
// into a plugin directory under an edition's name and skill set
// (docs/editions.md).
package edition

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// Command is the edition noun. The command tree cannot be imported here, so
// it passes what the build needs from it. reference writes the
// `f10 help --agent` text with some commands cut. sets splits the top-level
// commands into the ones an edition may cut and the core it keeps.
func Command(reference func(w io.Writer, cut []string), sets func() ([]string, []string)) *cli.Command {
	return &cli.Command{
		Name:  "edition",
		Usage: "build f10's plugin under another name or skill set",
		Commands: []*cli.Command{
			{
				Name:  "build",
				Usage: "render the plugin source into a plugin directory: skills with their steps, conventions and modes inlined, subagent briefs, hooks, plugin.json and bin",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name: "manifest",
						Usage: "build the edition a manifest `FILE` describes: its name, the release it pins, " +
							"what it keeps and its own steps; not with --name, --skills or --commands",
					},
					&cli.StringFlag{
						Name:  "name",
						Value: edition.DefaultName,
						Usage: "the edition's `NAME`: plugin name, skill prefix and CLI name in the prose",
					},
					&cli.StringFlag{
						Name:  "skills",
						Usage: "the skills to keep, a comma `LIST`; every skill when absent",
					},
					&cli.StringFlag{
						Name: "commands",
						Usage: "the top-level commands to keep, a comma `LIST`; every command when absent. " +
							"The commands the plugin's own scripts run are always kept",
					},
					&cli.StringFlag{
						Name:  "source",
						Usage: "the plugin source `DIR`; the nearest directory up from here holding .claude-plugin/plugin.json and skills/ when absent",
					},
					&cli.StringFlag{
						Name:  "out",
						Usage: "the `DIR` to write, replaced whole; <source>/dist/<name> when absent",
					},
					&cli.BoolFlag{
						Name: "check",
						Usage: "write nothing: build into a temporary directory and fail when --out differs from it, " +
							"naming the first file that does; not with --manifest",
					},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					if cmd.Bool("check") && cmd.String("manifest") != "" {
						return errors.New("--check builds the source edition; it does not take --manifest")
					}

					if cmd.String("manifest") != "" {
						return runManifest(ctx, cmd, reference, sets)
					}

					return runBuild(ctx, cmd, reference, sets)
				},
			},
			publishCommand(reference, sets),
			{
				// the release workflow copies these into the binary it builds
				Name:   "source-dirs",
				Usage:  "print the top-level directories of the plugin source a build reads, one per line",
				Hidden: true,
				Action: func(_ context.Context, cmd *cli.Command) error {
					_, err := fmt.Fprintln(cmd.Root().Writer, strings.Join(edition.SourceDirs(), "\n"))

					return err
				},
			},
		},
	}
}

func runBuild(
	_ context.Context,
	cmd *cli.Command,
	reference func(io.Writer, []string),
	sets func() ([]string, []string),
) error {
	src := cmd.String("source")
	if src == "" {
		found, err := findSource()
		if err != nil {
			return err
		}

		src = found
	}

	e, err := edition.New(src, cmd.String("name"), listFlag(cmd, "skills"))
	if err != nil {
		return err
	}

	if e.Runtime, err = edition.SourceVersion(src); err != nil {
		return err
	}

	out := cmd.String("out")
	if out == "" {
		out = filepath.Join(src, "dist", e.Name)
	}

	if !cmd.Bool("check") {
		return build(cmd.Root().Writer, src, out, e, listFlag(cmd, "commands"), reference, sets, nil)
	}

	tmp, err := os.MkdirTemp("", "f10-edition-check-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(tmp)

	fresh := filepath.Join(tmp, e.Name)
	if err := build(io.Discard, src, fresh, e, listFlag(cmd, "commands"), reference, sets, nil); err != nil {
		return err
	}

	return edition.Stale(out, fresh)
}

// build checks e, cuts its commands, renders the command reference and
// writes the edition, then reports it to w with the notes given.
func build(
	w io.Writer,
	src, out string,
	e edition.Spec,
	keepCommands []string,
	reference func(io.Writer, []string),
	sets func() ([]string, []string),
	notes []string,
) error {
	if err := checkRequired(e); err != nil {
		return err
	}

	var err error

	cuttable, core := sets()
	if e.CutCommands, err = edition.CutCommands(keepCommands, cuttable, core); err != nil {
		return err
	}

	var ref bytes.Buffer

	reference(&ref, e.CutCommands)
	e.Commands = ref.Bytes()

	sum, err := edition.Build(src, out, e)
	if err != nil {
		return err
	}

	rows := []render.Fact{{Label: "edition", Value: e.Name}, {Label: "out", Value: sum.Out}}
	if e.PluginVersion != "" && e.PluginVersion != e.Runtime {
		rows = append(rows, render.Fact{Label: "version", Value: e.PluginVersion})
	}

	if e.Runtime != "" {
		rows = append(rows, render.Fact{Label: "runtime", Value: e.Runtime})
	}

	notes = append([]string{fmt.Sprintf("Rendered %d %s and copied %d, keeping %d %s.",
		sum.Rendered, textx.Plural(sum.Rendered, "file", "files"), sum.Copied,
		len(e.Skills), textx.Plural(len(e.Skills), "skill", "skills"))}, notes...)

	if len(sum.Cut) > 0 {
		notes = append(notes, "Cut: "+strings.Join(sum.Cut, ", ")+".")
	}

	if len(e.CutCommands) > 0 {
		notes = append(notes, "Cut commands: "+strings.Join(e.CutCommands, ", ")+".")
	}

	return render.WriteReport(w, rows, notes)
}

// listFlag is a comma-list flag's items, nil (keep everything) when the
// flag is absent or empty.
func listFlag(cmd *cli.Command, name string) []string { return edition.SplitList(cmd.String(name)) }

// requiredSkills are the skills the runtime prompts whatever a project's
// flows say, so no edition may cut them.
var requiredSkills = map[string]string{
	"ship":    "every flow runs through it",
	"ci":      "the daemon and the watcher send a red PR to it",
	"catchup": "the daemon and the watcher send a branch behind its base to it",
}

// checkRequired refuses an edition that cuts a skill the runtime prompts on
// its own, or one the built-in flow names, since a project that declares no
// flow runs that one.
func checkRequired(e edition.Spec) error {
	var bad []string

	for _, s := range slices.Sorted(maps.Keys(requiredSkills)) {
		if !e.Keeps(s) {
			bad = append(bad, s+": "+requiredSkills[s])
		}
	}

	for _, entry := range flow.Of(strings.Fields(facts.DefaultFlow)) {
		// a baked default flow replaces the built-in one in every repo, and
		// CheckBaked already held it to the cuts
		if !e.BakesDefaultFlow && slices.Contains(e.Cut(), entry.Step) {
			bad = append(bad, entry.Step+": the built-in flow ("+facts.DefaultFlow+") names it")
		}
	}

	if len(bad) > 0 {
		return errors.New("the edition cuts skills the runtime needs:\n" + strings.Join(bad, "\n"))
	}

	return nil
}

// findSource walks up from the working directory to the plugin source.
func findSource() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		if isSource(dir) {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New(
				"no plugin source (.claude-plugin/plugin.json and skills/) here or above; pass --source",
			)
		}

		dir = parent
	}
}

func isSource(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".claude-plugin", "plugin.json")); err != nil {
		return false
	}

	info, err := os.Stat(filepath.Join(dir, "skills"))

	return err == nil && info.IsDir()
}
