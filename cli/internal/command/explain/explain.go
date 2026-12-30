// Package explain is the f10 explain noun. It lists and opens the saved
// explains and holds the calls a run saves one with. It also opens and runs
// the reader pane of a paced one (modes/paced.md).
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

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/command"
	recordscmd "github.com/amberpixels/f10/cli/internal/command/records"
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
		Name:  "explain",
		Usage: "start an explain, and list and open the ones saved in this project; opening one calls no model",
		Commands: []*cli.Command{
			recordscmd.List(f10v1.RecordKind_RECORD_KIND_EXPLAIN),
			recordscmd.Show(f10v1.RecordKind_RECORD_KIND_EXPLAIN),
			startCommand(),
			stopCommand(),
			saveCommand(),
			draftCommand(),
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
		return "", ui.Refuse(ui.ExitUsage, "pass one draft path", "explain %s: name one <draft>", cmd.Name)
	}

	draft, err := filepath.Abs(cmd.Args().First())
	if err != nil {
		return "", err
	}

	if _, err := explain.KeyOf(draft); err != nil {
		return "", ui.Refuse(
			ui.ExitUsage,
			"pass the path of a draft under the storage root's explains/",
			"explain %s: %v",
			cmd.Name,
			err,
		)
	}

	if _, err := os.Stat(draft); err != nil {
		return "", ui.Refuse(
			ui.ExitUsage,
			"pass the path of a draft under the storage root's explains/",
			"explain %s: %v",
			cmd.Name,
			err,
		)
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
		return ui.Refuse(
			ui.ExitDeclined,
			"read the draft in chat instead",
			"explain open: %s has no side panes",
			host.Name(),
		)
	}

	// with no pane of its own to split, the reader opens as the manifest's popup
	target := host.Here().Slot

	pane, err := agentctl.OpenBeside(ctx, panes, agentctl.SidePane{
		Plugin: Plugin, Entrypoint: Entrypoint, Target: target, Env: env,
	}, width())
	if err != nil {
		return ui.Refuse(ui.ExitDeclined, "read the draft in chat instead", "explain open: %v", err)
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

func width() int {
	if n, err := strconv.Atoi(os.Getenv("F10_EXPLAIN_WIDTH")); err == nil && n >= 20 && n <= 80 {
		return n
	}

	return DefaultWidth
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
