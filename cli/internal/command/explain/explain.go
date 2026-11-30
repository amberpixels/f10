// Package explain is the f10 explain noun: the popup reader of a paced
// explain (modes/paced.md), and the call that opens it in Herdr.
package explain

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Plugin and Entrypoint name the herdr-f10 pane that runs `explain read`.
const (
	Plugin     = "amberpixels.f10"
	Entrypoint = "explain"
)

// Command is the explain noun.
func Command() *cli.Command {
	return &cli.Command{
		Name:     "explain",
		Hidden:   true,
		Category: command.Plumbing,
		Usage:    "read a paced explain's draft in a Herdr popup, one beat per Enter",
		Commands: []*cli.Command{
			{
				Name:      "open",
				Hidden:    true,
				Category:  command.Plumbing,
				Usage:     "open the draft in a Herdr popup that runs explain read (exit 3: not here)",
				ArgsUsage: "<draft>",
				Action:    runOpen,
			},
			{
				Name:      "read",
				Hidden:    true,
				Category:  command.Plumbing,
				Usage:     "show the draft one beat per Enter; a question forks the explain session; writes the record",
				ArgsUsage: "<draft>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "session", Usage: "the explain session's `ID`, which a question forks"},
				},
				Action: runRead,
			},
		},
	}
}

func draftArg(cmd *cli.Command) (string, error) {
	if cmd.Args().Len() != 1 {
		return "", ui.Exit(ui.ExitUsage, "explain %s: name one <draft>", cmd.Name)
	}

	draft, err := filepath.Abs(cmd.Args().First())
	if err != nil {
		return "", err
	}

	if _, err := explain.KeyOf(draft); err != nil {
		return "", ui.Exit(ui.ExitUsage, "explain %s: %v", cmd.Name, err)
	}

	if _, err := os.Stat(draft); err != nil {
		return "", ui.Exit(ui.ExitUsage, "explain %s: %v", cmd.Name, err)
	}

	return draft, nil
}

// runOpen hands the draft to the popup. Every way it cannot is exit 3, so
// the paced mode falls back to beats in chat.
func runOpen(ctx context.Context, cmd *cli.Command) error {
	draft, err := draftArg(cmd)
	if err != nil {
		return err
	}

	// claude --resume finds a session by the directory it started in, which
	// is the checkout root, not wherever the shell has since moved
	dir, err := os.Getwd()
	if err != nil {
		return err
	}

	if top, err := gitx.Toplevel(ctx, dir); err == nil && top != "" {
		dir = top
	}

	env := []string{"F10_EXPLAIN_DRAFT=" + draft}
	if sid := cmp.Or(os.Getenv("F10_SESSION_ID"), os.Getenv("CLAUDE_CODE_SESSION_ID")); sid != "" {
		env = append(env, "F10_EXPLAIN_SESSION="+sid)
	}

	if err := agents.OpenPluginPane(ctx, dir, Plugin, Entrypoint, env...); err != nil {
		return ui.Exit(ui.ExitDeclined, "explain open: %v", err)
	}

	fmt.Fprintln(cmd.Writer, "reading in the popup: Enter next, a question asks, q closes")

	return nil
}

func runRead(ctx context.Context, cmd *cli.Command) error {
	draft, err := draftArg(cmd)
	if err != nil {
		return err
	}

	var asker explain.Asker
	if sid := cmd.String("session"); sid != "" {
		dir, err := os.Getwd()
		if err != nil {
			return err
		}

		asker = explain.Fork{Session: sid, Dir: dir}
	}

	// Ctrl+C cancels a waiting question, else ends the read; a closed popup
	// ends it too, and every ending writes the record
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)

	defer signal.Stop(interrupts)

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	return explain.Read(ctx, os.Stdin, cmd.Writer, draft, asker, interrupts)
}
