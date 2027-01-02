// Package web is the f10 web command: it opens f10's web UI
// in the browser at the project's Tasks page, signed in as this machine's user.
package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/buildinfo"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/webui"
)

// nameOf asks the daemon for a project's name. A test swaps it.
var nameOf = daemon.NameOf

func Command() *cli.Command {
	return &cli.Command{
		Name:  "web",
		Usage: "open " + edition.CLI() + " web in the browser at the project's Tasks page: its tasks, each with its plan, verdicts, findings, demo and PR",
		Description: "The daemon serves it on 127.0.0.1, from the first run of this command until it stops, " +
			"whether " + edition.CLI() + " remote is on or off. The link signs the browser in with a code that works " +
			"once and for a minute; the session ends when the daemon restarts, and running the command again " +
			"signs in again.",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "link", Usage: "print the link and open nothing"},
			&cli.BoolFlag{
				Name:  "now",
				Usage: "open at Home, with the tasks on the project's table, instead of Tasks",
			},
		},
		Action: run,
	}
}

func run(ctx context.Context, cmd *cli.Command) error {
	main, err := home(ctx, cmd)
	if err != nil {
		return err
	}

	dir := daemon.RunDir()
	if _, err := daemon.Ensure(ctx, dir, buildinfo.Version()); err != nil {
		return fmt.Errorf("web: the daemon did not start: %w", err)
	}

	d, err := daemon.OpenDashboard(ctx, dir)
	if err != nil {
		return err
	}

	if d.Addr == "" {
		return fmt.Errorf("web: the daemon serves no page on 127.0.0.1: %s\n"+
			"fix: free the port, or name another as local_port in the remote setting, then run %s web again",
			cmp.Or(d.Reason, "no reason given"), edition.CLI())
	}

	to, err := link(ctx, dir, d, main, cmd.Bool("now"))
	if err != nil {
		return err
	}

	if _, err := fmt.Fprintln(cmd.Writer, to); err != nil {
		return err
	}

	if cmd.Bool("link") {
		return nil
	}

	// the link is printed, so a missing opener leaves the user a way in
	if err := ui.Open(ctx, "", to); err != nil {
		return errors.Join(errors.New("web: the browser did not open"), err)
	}

	return nil
}

// home is the main checkout of the project the command runs in, which the
// browser opens at. A project whose settings are refused is an error, because
// a page opened with no project would hide which setting to fix.
func home(ctx context.Context, cmd *cli.Command) (string, error) {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return "", err
	}

	return cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot), nil
}

// link is the page's address for a project's main checkout: its Tasks
// page, or Home with now. With no project it is the page's own landing.
func link(ctx context.Context, runDir string, d daemon.Dashboard, main string, now bool) (string, error) {
	page, old := webui.TasksPage, webui.OldTasksPage
	if now {
		page, old = webui.HomePage, webui.OldHomePage
	}

	switch {
	case main == "":
		return webui.Link(d.Addr, d.Code), nil
	case !d.NamesProjects:
		return webui.OldLink(d.Addr, d.Code, "/"+old, url.Values{"p": {main}}), nil
	}

	name, err := nameOf(ctx, runDir, main)
	if err != nil || name == "" {
		return webui.Link(d.Addr, d.Code), err
	}

	return webui.Link(d.Addr, d.Code, name, page), nil
}
