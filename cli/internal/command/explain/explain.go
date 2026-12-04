// Package explain is the f10 explain noun: the reader pane of a paced
// explain (modes/paced.md), and the call that opens it in Herdr and waits.
package explain

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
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
		Usage:    "read a paced explain's draft in a Herdr pane, one beat per Enter",
		Commands: []*cli.Command{
			{
				Name:      "open",
				Hidden:    true,
				Category:  command.Plumbing,
				Usage:     "open the draft in a Herdr split that runs explain read; --wait blocks until the read ends and prints the record (exit 3: not here)",
				ArgsUsage: "<draft>",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "wait", Usage: "block until the reader exits, then print `record: <path>`"},
				},
				Action: runOpen,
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

// runOpen hands the draft to the reader, in a split beside the agent's pane
// so the chat stays usable. Every way it cannot open is exit 3, so the paced
// mode falls back to beats in chat.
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

	host := agents.Agents(dir)

	panes, ok := host.(agentctl.SidePanes)
	if !ok {
		return ui.Exit(ui.ExitDeclined, "explain open: %s has no side panes", host.Name())
	}

	// with no pane of its own to split, the reader opens as the manifest's popup
	target := host.Here().Slot

	pane, err := panes.OpenSidePane(ctx, agentctl.SidePane{
		Plugin: Plugin, Entrypoint: Entrypoint, Target: target, Direction: "right", Env: env,
	})
	if err != nil {
		return ui.Exit(ui.ExitDeclined, "explain open: %v", err)
	}

	if target != "" && pane != "" {
		resize(ctx, panes, target)
	}

	fmt.Fprintln(cmd.Writer, "reading beside the chat: Enter next, a question asks, q closes")

	if !cmd.Bool("wait") || pane == "" {
		return nil
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	record, err := explain.Wait(ctx, draft, func(ctx context.Context) (bool, error) {
		return panes.PaneExists(ctx, pane)
	}, time.Second)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("explain open: stopped waiting; the reader is still open")
		}

		return fmt.Errorf("explain open: %w", err)
	}

	fmt.Fprintln(cmd.Writer, "record: "+record)

	return nil
}

// DefaultWidth is the reader's share of the agent's pane, in percent.
// F10_EXPLAIN_WIDTH overrides it.
const DefaultWidth = 45

// resize moves the border between the agent's pane and the reader from
// Herdr's fixed half to the reader's width. It resizes the agent's pane,
// because the reader's right edge may be an outer split when the agent's
// pane had a neighbour there. A failed resize leaves the half.
func resize(ctx context.Context, panes agentctl.SidePanes, agent string) {
	width := DefaultWidth
	if n, err := strconv.Atoi(os.Getenv("F10_EXPLAIN_WIDTH")); err == nil && n >= 20 && n <= 80 {
		width = n
	}

	if width == 50 {
		return
	}

	direction, amount := ResizeFor(width)
	_ = panes.ResizePane(ctx, agent, direction, amount)
}

// ResizeFor is the move that takes a reader on the right from half the
// split to width percent: the border moves right to narrow it.
func ResizeFor(width int) (string, float64) {
	amount := float64(50-width) / 100
	if amount < 0 {
		return "left", -amount
	}

	return "right", amount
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

	// Ctrl+C cancels a waiting question, else it ends the read. A closed
	// pane ends it too. Every ending writes the record.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)

	defer signal.Stop(interrupts)

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	return explain.Read(ctx, os.Stdin, cmd.Writer, draft, asker, interrupts)
}
