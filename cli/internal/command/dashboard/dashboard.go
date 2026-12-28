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
			&cli.BoolFlag{Name: "day", Usage: "open at today's Day, the plan for the date, instead of the home"},
			&cli.BoolFlag{
				Name:  "all",
				Usage: "open every project's Day on one page: each project under F10_ROOTS that has a Day or an agent waiting",
			},
			&cli.StringSliceFlag{
				Name:  "group",
				Usage: "open that page for the projects of `NAME`, a group in ~/.f10/board.md; repeatable",
			},
		},
		Action: run,
	}
}

func run(ctx context.Context, cmd *cli.Command) error {
	groups := cmd.StringSlice("group")
	every := cmd.Bool("all") || len(groups) > 0

	if every && cmd.Bool("day") {
		return errors.New("dashboard: --day opens one project's Day, so it takes neither --all nor --group")
	}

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

	link := Link(d.Addr, home(ctx, cmd), d.Code, cmd.Bool("day"))
	if every {
		link = MeLink(d.Addr, d.Code, groups)
	}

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
// with day its Day, the code in its fragment: a fragment reaches no server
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

// MeLink is the address of the page of every project's Day, narrowed to
// groups when it names any.
func MeLink(addr, code string, groups []string) string {
	var q url.Values
	if len(groups) > 0 {
		q = url.Values{"g": groups}
	}

	return webui.Link(addr, webui.MePath, q, code)
}
