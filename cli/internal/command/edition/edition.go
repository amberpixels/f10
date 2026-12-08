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
	"os"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// Command is the edition noun. reference writes the command reference the
// skills include, the text `f10 help --agent` prints; it lives with the
// command tree, which this package cannot import.
func Command(reference func(io.Writer)) *cli.Command {
	return &cli.Command{
		Name:  "edition",
		Usage: "build f10's plugin under another name or skill set",
		Commands: []*cli.Command{
			{
				Name:  "build",
				Usage: "render the plugin source into a plugin directory: skills with their steps, conventions and modes inlined, subagent briefs, hooks, plugin.json and bin",
				Flags: []cli.Flag{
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
						Name:  "source",
						Usage: "the plugin source `DIR`; the nearest directory up from here holding .claude-plugin/plugin.json and skills/ when absent",
					},
					&cli.StringFlag{
						Name:  "out",
						Usage: "the `DIR` to write, replaced whole; <source>/dist/<name> when absent",
					},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					var ref bytes.Buffer

					reference(&ref)

					return runBuild(ctx, cmd, ref.Bytes())
				},
			},
		},
	}
}

func runBuild(_ context.Context, cmd *cli.Command, reference []byte) error {
	src := cmd.String("source")
	if src == "" {
		found, err := findSource()
		if err != nil {
			return err
		}

		src = found
	}

	var skills []string

	if list := cmd.String("skills"); list != "" {
		for s := range strings.SplitSeq(list, ",") {
			if s = strings.TrimSpace(s); s != "" {
				skills = append(skills, s)
			}
		}
	}

	e, err := edition.New(src, cmd.String("name"), skills)
	if err != nil {
		return err
	}

	e.Commands = reference

	out := cmd.String("out")
	if out == "" {
		out = filepath.Join(src, "dist", e.Name)
	}

	sum, err := edition.Build(src, out, e)
	if err != nil {
		return err
	}

	rows := []render.Fact{{Label: "edition", Value: e.Name}, {Label: "out", Value: sum.Out}}
	notes := []string{fmt.Sprintf("Rendered %d %s and copied %d, keeping %d %s.",
		sum.Rendered, textx.Plural(sum.Rendered, "file", "files"), sum.Copied,
		len(e.Skills), textx.Plural(len(e.Skills), "skill", "skills"))}

	if len(sum.Cut) > 0 {
		notes = append(notes, "Cut: "+strings.Join(sum.Cut, ", ")+".")
	}

	return render.WriteReport(cmd.Root().Writer, rows, notes)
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
