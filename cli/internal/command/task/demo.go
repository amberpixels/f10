package task

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/urfave/cli/v3"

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

	report, _ := root.DemoReport(id)
	if report == "" {
		dir := root.Demo(id)

		return nil, "", fmt.Errorf("no demo report for %s: neither %s nor %s",
			memberLabel(r), filepath.Join(dir, storage.DemoHTML), filepath.Join(dir, storage.DemoURL))
	}

	return t, report, nil
}
