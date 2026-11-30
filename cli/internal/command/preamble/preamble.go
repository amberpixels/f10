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
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/preamble"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
)

// Command is the preamble verb.
func Command() *cli.Command {
	return &cli.Command{
		Name:      "preamble",
		Hidden:    true,
		Category:  command.Plumbing,
		Usage:     "print what a skill loads before its first turn: forward check, conventions, modes, task and steps",
		ArgsUsage: "<skill> [-- <args>...]",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "root", Usage: "the plugin root, else F10_PLUGIN_ROOT or CLAUDE_PLUGIN_ROOT"},
		},
		Action: run,
	}
}

func run(ctx context.Context, cmd *cli.Command) error {
	skill := strings.TrimPrefix(cmd.Args().First(), "f10:")
	if skill == "" {
		return errors.New("preamble needs the skill's name")
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	root := cmp.Or(cmd.String("root"), os.Getenv("F10_PLUGIN_ROOT"), os.Getenv("CLAUDE_PLUGIN_ROOT"))
	if root == "" {
		return errors.New("preamble needs the plugin root: --root, F10_PLUGIN_ROOT or CLAUDE_PLUGIN_ROOT")
	}

	now := time.Now()
	sid := state.Session()

	// the hook hands the arguments over; words after the skill are for a run by hand
	args := strings.Join(cmd.Args().Tail(), " ")
	handedOver := true

	if args == "" {
		args, handedOver = state.ReadArgs(state.Dir(), sid, skill, now)
	}

	env := preamble.Env{
		Root: root, Self: self, Cwd: cwd, StateDir: state.Dir(), Session: sid,
		Skill: skill, Args: args, Now: now, Run: execRun, NoHandover: !handedOver,
	}

	if t, err := target.At(ctx, cwd, false, "preamble"); err == nil {
		env.FlowByArea = len(t.Effective.FlowByArea) > 0
		env.PlanExists = func(lead string) bool { return t.Layout.StorageRoot.PlanLive(strings.ToUpper(lead)) }
	}

	_, err = fmt.Fprint(cmd.Writer, preamble.Build(ctx, env))

	return err
}

// execRun runs a command for the preamble, its output and exit code kept.
func execRun(ctx context.Context, dir, name string, args ...string) (string, int, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir

	var out bytes.Buffer

	c.Stdout, c.Stderr = &out, &out
	if filepath.Base(name) == "f10-load-project.sh" || filepath.Base(name) == "f10-load-conventions.sh" {
		c.Env = append(os.Environ(), "PATH="+filepath.Dir(name)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}

	err := c.Run()

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.String(), exitErr.ExitCode(), nil
	}

	if err != nil {
		return out.String(), -1, err
	}

	return out.String(), 0, nil
}
