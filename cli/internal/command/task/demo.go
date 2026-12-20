package task

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/demo"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// DemoCommand is the demo noun: no driver and no network behind it, like plan. A report is
// HTML, so it opens in the browser and there is no `read`.
func DemoCommand() *cli.Command {
	return &cli.Command{
		Name:  "demo",
		Usage: "open the demo report saved for a task",
		Commands: []*cli.Command{
			{
				Name:      "open",
				Usage:     "open the demo report in the browser: the local page, else its published url",
				ArgsUsage: "[task-id]",
				Flags:     []cli.Flag{render.LinkFlag()},
				Action:    runDemoOpen,
			},
			{
				Name:      "script",
				Usage:     "show a hands-on demo's script in a split beside the agent, redrawn as it changes (exit 3: no side pane here)",
				ArgsUsage: "[task-id]",
				Action:    runDemoScript,
			},
			{
				Name:      "show",
				Hidden:    true,
				Category:  command.Plumbing,
				Usage:     "draw a demo script and redraw it whenever the file changes, until Ctrl+C",
				ArgsUsage: "<script.md>",
				Action:    runDemoShow,
			},
		},
	}
}

func runDemoOpen(ctx context.Context, cmd *cli.Command) error {
	t, path, err := demoReport(ctx, cmd)
	if err != nil {
		return err
	}

	if cmd.Bool("link") {
		_, err := fmt.Fprintln(cmd.Writer, path)

		return err
	}

	return ui.Open(ctx, t.Dir, path)
}

// demoReport is the page or the published url to open. It refuses a missing
// report rather than falling back to whatever else the directory holds, which
// is how a reader opens another task's demo.
func demoReport(ctx context.Context, cmd *cli.Command) (*target.Target, string, error) {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return nil, "", err
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return nil, "", err
	}

	root := t.Layout.StorageRoot
	id := r.Head().ID

	report := root.DemoReport(id)
	if report == "" {
		return nil, "", noDemoReport(root, id, memberLabel(r))
	}

	return t, report, nil
}

// noDemoReport names the report it looked for, and a hands-on run's script
// when one is there, without ever opening the script in its place.
func noDemoReport(root storage.Root, id, label string) error {
	dir := root.Demo(id)
	err := fmt.Errorf("no demo report for %s: neither %s nor %s",
		label, filepath.Join(dir, storage.DemoHTML), filepath.Join(dir, storage.DemoURL))

	if fsx.Exists(filepath.Join(dir, storage.DemoScript)) {
		return fmt.Errorf("%w\nfix: %s demo script %s shows the hands-on script this demo wrote",
			err, edition.CLI(), id)
	}

	return err
}

// runDemoScript opens the script pane beside the agent, or over it when the
// project sets panes.demo_script: popup. Every way it cannot is exit 3, so
// the demo step keeps the script in chat. A popup is never the fallback,
// because it covers the chat the script sits beside.
func runDemoScript(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return err
	}

	dir := t.Layout.StorageRoot.Demo(r.Head().ID)

	script := filepath.Join(dir, storage.DemoScript)
	if !fsx.Exists(script) {
		return ui.Refuse(
			ui.ExitUsage,
			"write the script to "+script+" first",
			"demo script: no script for %s: %s",
			memberLabel(r),
			script,
		)
	}

	show := t.Effective.PaneDemoScript
	if show == facts.PaneChat {
		return ui.Refuse(ui.ExitDeclined, "print the script in chat",
			"demo script: project.md sets panes.demo_script: %s", facts.PaneChat)
	}

	host := agents.Agents(t.Dir)

	panes, ok := host.(agentctl.SidePanes)
	if !ok {
		return ui.Refuse(ui.ExitDeclined, "open "+script+" yourself", "demo script: %s has no side panes", host.Name())
	}

	here := host.Here()
	if here.Slot == "" {
		return ui.Refuse(ui.ExitDeclined, "open "+script+" yourself", "demo script: no agent pane here to open beside")
	}

	// a popup is closed every time the chat is wanted back, and herdr hands its
	// id to the next pane, so the terminal says whether it is still ours
	terminals, _ := host.(paneTerminals)

	kept := filepath.Join(dir, storage.DemoPane)
	if raw, err := os.ReadFile(kept); err == nil {
		if k := agentctl.ParseKeptPane(string(raw)); k.Beside(here) && stillOpen(ctx, panes, terminals, k) {
			_, err := fmt.Fprintln(cmd.Writer, "already open: "+script)

			return err
		}
	}

	p := agentctl.SidePane{
		Plugin: demo.Plugin, Entrypoint: demo.Entrypoint, Env: []string{"F10_DEMO_SCRIPT=" + script},
	}

	var (
		pane   string
		popped bool
	)

	// no target opens the manifest's popup, and a refused one falls back to the split
	if show == facts.PanePopup {
		pane, err = panes.OpenSidePane(ctx, p)
		popped = err == nil
	}

	where := "over the chat: "
	if !popped {
		where = "beside the chat: "
		p.Target = here.Slot
		pane, err = agentctl.OpenBeside(ctx, panes, p, demo.Width)
	}

	if err != nil {
		return ui.Refuse(
			ui.ExitDeclined,
			"install that plugin, or open "+script+" yourself",
			"demo script: %v (needs the %s plugin's %q pane)",
			err,
			demo.Plugin,
			demo.Entrypoint,
		)
	}

	if pane != "" {
		k := agentctl.KeptPane{Workspace: here.Workspace, Slot: here.Slot, Pane: pane}
		if terminals != nil {
			k.Terminal, _ = terminals.PaneTerminal(ctx, pane)
		}

		if err := os.WriteFile(kept, []byte(k.String()), 0o600); err != nil {
			return err
		}
	}

	_, err = fmt.Fprintln(cmd.Writer, where+script)

	return err
}

// paneTerminals is a host that can name the terminal a pane holds.
type paneTerminals interface {
	PaneTerminal(ctx context.Context, pane string) (string, error)
}

// stillOpen reports whether k's pane is the one f10 opened. A record with no
// terminal, or a host that cannot name one, falls back to the id alone.
func stillOpen(ctx context.Context, panes agentctl.SidePanes, terminals paneTerminals, k agentctl.KeptPane) bool {
	if k.Terminal == "" || terminals == nil {
		open, err := panes.PaneExists(ctx, k.Pane)

		return err == nil && open
	}

	terminal, err := terminals.PaneTerminal(ctx, k.Pane)

	return err == nil && terminal == k.Terminal
}

// pollEvery is how often the pane checks the script for an edit.
const pollEvery = 500 * time.Millisecond

func runDemoShow(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass one script path", "demo show: name one <script.md>")
	}

	path, err := filepath.Abs(cmd.Args().First())
	if err != nil {
		return err
	}

	// closing the pane hangs the process up, and Ctrl+C ends it too
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()

	w := cmd.Writer
	screen := demo.Screen{
		W: w,
		Width: func() int {
			if ui.IsTerminal(w) {
				return ui.Width(w)
			}

			return 0
		},
	}

	return demo.Watch(ctx, path, screen, ticker.C)
}
