// Package dashboard is the f10 dashboard command: it opens the web client
// in the browser at the project's home, signed in as this machine's user.
package dashboard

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

func Command() *cli.Command {
	return &cli.Command{
		Name:  "dashboard",
		Usage: "open the project's home in the browser: its tasks, each with its plan, verdicts, findings, demo and PR",
		Description: "The daemon serves the page on 127.0.0.1, from the first run of this command until it stops, " +
			"whether " + edition.CLI() + " remote is on or off. The link signs the browser in with a code that works " +
			"once and for a minute; the session ends when the daemon restarts, and running the command again " +
			"signs in again.",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "link", Usage: "print the link and open nothing"},
			&cli.BoolFlag{
				Name: "today", Aliases: []string{"day"},
				Usage: "open at Today, the project's plan for the date, instead of the home",
			},
		},
		Action: run,
	}
}

func run(ctx context.Context, cmd *cli.Command) error {
	dir := daemon.RunDir()
	if _, err := daemon.Ensure(ctx, dir, buildinfo.Version()); err != nil {
		return fmt.Errorf("dashboard: the daemon did not start: %w", err)
	}

	d, err := daemon.OpenDashboard(ctx, dir)
	if err != nil {
		return err
	}

	if d.Addr == "" {
		return fmt.Errorf("dashboard: the daemon serves no page on 127.0.0.1: %s\n"+
			"fix: free the port, or name another as local_port in the remote setting, then run %s dashboard again",
			cmp.Or(d.Reason, "no reason given"), edition.CLI())
	}

	link := Link(d.Addr, home(ctx, cmd), d.Code, cmd.Bool("today"))

	if _, err := fmt.Fprintln(cmd.Writer, link); err != nil {
		return err
	}

	if cmd.Bool("link") {
		return nil
	}

	// the link is printed, so a missing opener leaves the user a way in
	if err := ui.Open(ctx, "", link); err != nil {
		return errors.Join(errors.New("dashboard: the browser did not open"), err)
	}

	return nil
}

// home is the main checkout of the project the command runs in, which the
// page opens at. Outside a project it is "", and the page opens on its own
// landing.
func home(ctx context.Context, cmd *cli.Command) string {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return ""
	}

	return cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
}

// Link is the page's address for a project's main checkout, its home or
// with day its Today page, the code in its fragment: a fragment reaches no server
// and no Referer.
func Link(addr, main, code string, day bool) string {
	if main == "" {
		return webui.Link(addr, "/", nil, code)
	}

	path := webui.ProjectPath
	if day {
		path = webui.DayPath
	}

	return webui.Link(addr, path, url.Values{"p": {main}}, code)
}
