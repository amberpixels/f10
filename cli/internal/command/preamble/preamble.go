// Package preamble is the preamble verb, which a step-running skill's `!`
// line runs before the model sees the skill (internal/preamble builds it).
package preamble

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/preamble"
	"github.com/amberpixels/f10/cli/internal/projectload"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/workbook"
)

// Command is the preamble verb.
func Command() *cli.Command {
	return &cli.Command{
		Name:      "preamble",
		Hidden:    true,
		Category:  command.Plumbing,
		Usage:     "print what a skill's facts line injects before its first turn: forward check, task and project load",
		ArgsUsage: "<skill> [-- <args>...]",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "root", Usage: "the plugin root, else F10_PLUGIN_ROOT or CLAUDE_PLUGIN_ROOT"},
			&cli.StringFlag{
				Name:  "created",
				Usage: "the task's created date as `YYYY-MM-DD`, for a task the fetch adapter read: prints the task facts alone",
			},
			&cli.StringFlag{Name: "kind", Usage: "the `KIND` that task's labels give, with --created"},
			&cli.BoolFlag{
				Name:  "adapter",
				Usage: "the rerun after the fetch adapter's read, with --created and --kind where the task shows them",
			},
			&cli.BoolFlag{
				Name:  "facts",
				Usage: "print the task and its facts alone, for a task taken after the skill's own preamble printed",
			},
		},
		Action: run,
	}
}

func run(ctx context.Context, cmd *cli.Command) error {
	skill := strings.TrimPrefix(cmd.Args().First(), "f10:")
	if skill == "" {
		return ui.Refuse(ui.ExitUsage, "pass the skill's name, such as plan", "preamble needs the skill's name")
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	root := edition.PluginRoot(cmd.String("root"))
	if root == "" {
		return ui.Refuse(
			ui.ExitUsage,
			"pass --root, or set F10_PLUGIN_ROOT or CLAUDE_PLUGIN_ROOT",
			"preamble needs the plugin root",
		)
	}

	now := time.Now()
	sid := state.Session()

	// the hook hands the arguments over; words after the skill are for a run by hand
	args := strings.Join(cmd.Args().Tail(), " ")
	handedOver := true

	if args == "" {
		args, handedOver = state.ReadArgs(state.Dir(ctx), sid, skill, now)
	}

	env := preamble.Env{
		Root:       root,
		Self:       self,
		Cwd:        cwd,
		StateDir:   state.Dir(ctx),
		Session:    sid,
		Skill:      skill,
		Args:       args,
		Now:        now,
		Run:        execRun,
		NoHandover: !handedOver,
		Created: cmd.String(
			"created",
		),
		Kind:      cmd.String("kind"),
		FactsOnly: cmd.Bool("facts"),
		Adapter:   cmd.Bool("adapter"),
		Load: func(ctx context.Context, steps []string) string {
			return projectload.Render(ctx, cwd, projectload.Args{Steps: steps})
		},
	}

	if t, err := target.At(ctx, cwd, false, "preamble"); err == nil {
		env.FlowByArea = len(t.Effective.FlowByArea) > 0
		env.Storage = t.Layout.StorageRoot
		env.Claimed = t.Effective.Edition
		env.OldOverlay = oldOverlay(t.Layout)
		env.StaleAfter, env.Debug = t.Effective.StaleAfter, t.Effective.Debug
		env.IDPrefix, env.IDOf = t.Effective.IDPrefix, t.IDOf(ctx)
		env.IDPrefixDerived = t.Effective.IDPrefixDerived
		env.Notion = t.Effective.TrackerKind == facts.TrackerNotion

		if slices.Contains([]facts.TrackerKind{"", facts.TrackerGitHub, facts.TrackerGitLab}, t.Effective.TrackerKind) {
			env.IssueRepo = ledger.NormalizeRemote(t.Probes.RemoteURL)
		}

		env.FetchCmd = workbook.FromEffective(edition.Process(), t.Effective, "").FetchCmd
		env.Untracked = t.Effective.UntrackedFlow
		env.Planless = func(name string) bool {
			fl, err := runplan.PacedFlow(t.Effective, "", name)

			return err == nil && fl.Planless
		}
		env.Road = func(ctx context.Context, name, pace string) flow.Flow { return roadOf(ctx, t, name, pace) }
		env.Procedure = Procedure(t)
	}

	_, err = fmt.Fprint(cmd.Writer, preamble.Build(ctx, env))

	return err
}

// roadOf is the flow a run here will follow under its pace: the one typed,
// else the one the branch records, else the default. It is nil where the
// task's area still picks the flow, and for a flow that does not resolve.
func roadOf(ctx context.Context, t *target.Target, name, pace string) flow.Flow {
	in := runplan.RunInput{
		Pace:   pace,
		Main:   cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot),
		Branch: gitx.CurrentBranch(ctx, t.Layout.CheckoutRoot),
	}

	if name == "" && in.Branch != "" {
		name = branchmeta.Out(ctx, in.Main, in.Branch, branchmeta.Flow)
	}

	if name == "" {
		if len(t.Effective.FlowByArea) > 0 {
			return nil
		}

		name = "default"
	}

	run, err := runplan.ResolveRun(ctx, t.Effective, in)
	if err != nil {
		return nil
	}

	road, err := run.Entries(strings.ToLower(name))
	if err != nil {
		return nil
	}

	return road
}

// Procedure builds a skill's procedure in process from the target, as
// `f10 workbook` does: a flow the project does not declare is refused.
func Procedure(t *target.Target) func(context.Context, string, workbook.Args) (string, error) {
	return func(_ context.Context, skill string, a workbook.Args) (string, error) {
		if a.Flow != "" {
			if _, err := runplan.PacedFlow(t.Effective, "", a.Flow); err != nil {
				return "", err
			}
		}

		f := workbook.FromEffective(edition.Process(), t.Effective, t.Layout.StorageRoot.Path())

		p, err := workbook.Lookup(skill, f, a)
		if err != nil {
			return "", err
		}

		return workbook.Render(p, f), nil
	}
}

// execRun runs a command for the preamble, its output and exit code kept.
func execRun(ctx context.Context, dir, name string, args ...string) (string, int, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir

	var out bytes.Buffer

	c.Stdout, c.Stderr = &out, &out
	err := c.Run()

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.String(), exitErr.ExitCode(), nil
	}

	if err != nil {
		return out.String(), -1, err
	}

	return out.String(), 0, nil
}

// oldOverlay is an overlay of the step now under the name it had before,
// "" for none.
func oldOverlay(lay *layout.Layout) string {
	for _, layer := range lay.ProjectLayers() {
		if old := filepath.Join(layer.Dir, "dashboard.md"); fsx.IsFile(old) {
			return old
		}
	}

	return ""
}
