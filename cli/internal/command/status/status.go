// Package status is the f10 status command: where a run stands, read from
// the daemon's API and printed here.
package status

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/drive"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Command is the status noun, which reads what the badge reads and says the rest: which step
// a run stopped on, why, and what unblocks it. A task's run is read from the
// checkout holding its branch, so a session can relay a driven agent's ask.
func Command() *cli.Command {
	return &cli.Command{
		Name:      "status",
		Usage:     "where this session's " + edition.CLI() + " run is, what it started, a task's run in its own worktree, or every live run in this repo",
		ArgsUsage: "[task-id] | --follow",
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "all",
				Usage: "every live run on this machine, not only this repo's; with --batches, every batch, not only the newest 20",
			},
			&cli.BoolFlag{
				Name:  "batches",
				Usage: "this project's batches, the newest 20, each running, stopped, done or cancelled",
			},
			&cli.BoolFlag{
				Name: "follow",
				Usage: "follow every batch running in this project: print each one's progress and report, " +
					"and exit when the last one exits, with the highest exit code; Ctrl+C stops only the following",
			},
			&cli.BoolFlag{
				Name: "next",
				Usage: "print the line a driven ship that " + edition.CLI() + " finishes ends with: the daemon's finish " +
					"while a running batch holds the task, else the command that lands it",
			},
			&cli.IntFlag{Name: "pr", Usage: "with --next, the task's PR number"},
			ui.JSONFlag("emit the same runs as JSON"),
			&cli.BoolFlag{
				Name: "plain",
				Usage: "print a parent's or the launched-here tree as plain text, each url on a line of its own, " +
					"cut to $COLUMNS (else 100), for a skill to relay",
			},
		},
		Action: runStatus,
	}
}

func runStatus(ctx context.Context, cmd *cli.Command) error {
	all := cmd.Bool("all")
	token := strings.TrimSpace(cmd.Args().First())

	if cmd.Bool("follow") {
		return followAll(ctx, cmd, token)
	}

	if cmd.Bool("next") {
		return printNext(ctx, cmd, token)
	}

	if cmd.Bool("batches") {
		if token != "" {
			return errors.New("status --batches lists every batch: it takes no task id")
		}

		return listBatches(ctx, cmd, all)
	}

	if token != "" && all {
		return ui.Refuse(
			ui.ExitUsage,
			"pass a task id, or --all alone",
			"status takes a task id or --all, not both: the id already picks a checkout",
		)
	}

	c, err := apiclient.Dial(ctx)
	if err != nil {
		return err
	}

	caller, err := c.Caller(cmd)
	if err != nil {
		return err
	}

	res, err := c.Runs.GetRunStatus(ctx, connect.NewRequest(&f10v1.GetRunStatusRequest{
		Task: token, All: all, Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	apiclient.Print(cmd.Writer, cmd.ErrWriter, res.Msg.GetPrinted())

	var rep statusview.Report
	if err := apiclient.View(res.Msg.GetView(), &rep); err != nil {
		return err
	}

	if err := statusview.Render(
		statusview.StatusView{Out: cmd.Writer, Warn: cmd.ErrWriter, JSON: cmd.Bool("json"), Plain: cmd.Bool("plain")},
		rep,
	); err != nil {
		return err
	}

	// --json serves scripts and API clients, which is no user reading
	if !cmd.Bool("json") {
		statusview.UserRead(ctx, cmp.Or(caller.GetCheckout(), caller.GetCwd()))
	}

	// The daemon finishes its batches on its own release first. Under --json
	// the line goes to stderr, so stdout stays the report.
	if r := apiclient.Daemon().Refresh; r != nil {
		w := cmd.Writer
		if cmd.Bool("json") {
			w = cmd.ErrWriter
		}

		fmt.Fprintf(w, edition.CLI()+" daemon %s: %s\n", apiclient.Daemon().Version, r)
	}

	return nil
}

// followAll is status --follow. It runs here, not in the daemon, because
// it lives as long as the batches and reads their logs as a start does.
func followAll(ctx context.Context, cmd *cli.Command, token string) error {
	for _, other := range []string{"batches", "next", "json", "plain", "all"} {
		if cmd.Bool(other) {
			return fmt.Errorf("status --follow follows every running batch in this project: it takes no --%s", other)
		}
	}

	if token != "" {
		return errors.New("status --follow follows every running batch in this project: it takes no task id")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	return drive.FollowAll(ctx, cmd.Writer, t)
}

// printNext is status --next. It reads the batch records in this process,
// because a daemon that cannot see them would let the line promise a finish.
func printNext(ctx context.Context, cmd *cli.Command, token string) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	if token == "" {
		r, err := t.Reference(ctx, "")
		if err != nil {
			return fmt.Errorf("no current task: %w", err)
		}

		token = r.Label()
	}

	_, err = fmt.Fprintln(cmd.Writer, drivectl.NextLine(ctx, t, token, cmd.Int("pr")))

	return err
}

// listBatches is status --batches: the project's batches, as the daemon
// lists them.
func listBatches(ctx context.Context, cmd *cli.Command, all bool) error {
	c, err := apiclient.Dial(ctx)
	if err != nil {
		return err
	}

	caller, err := c.Caller(cmd)
	if err != nil {
		return err
	}

	res, err := c.Runs.ListBatches(ctx, connect.NewRequest(&f10v1.ListBatchesRequest{All: all, Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if !cmd.Bool("json") {
		apiclient.Print(cmd.Writer, cmd.ErrWriter, res.Msg.GetPrinted())

		return nil
	}

	out := make([]batchJSON, 0, len(res.Msg.GetBatches()))
	for _, d := range res.Msg.GetBatches() {
		row := batchJSON{
			Number: int(d.GetNumber()), Args: d.GetArgs(), State: d.GetState(), Tasks: d.GetTasks(),
			Followed: d.GetFollowed(),
		}
		if d.GetStarted() != nil {
			row.Started = d.GetStarted().AsTime().Format(time.RFC3339)
		}

		out = append(out, row)
	}

	return ui.JSON(cmd.Writer, out)
}

// batchJSON is one batch as status --batches --json prints it.
type batchJSON struct {
	Number  int      `json:"number"`
	Args    []string `json:"args"`
	State   string   `json:"state"`
	Started string   `json:"started,omitempty"`
	// Tasks are the batch's tasks as typed. Any of them names the batch to
	// stop, resume and daemon logs, which take no number.
	Tasks []string `json:"tasks"`
	// Followed marks a running batch some client follows, or one started
	// from a pane, whose end and halts the status line carries. A running
	// batch without it reports to nobody until status --follow picks it up.
	Followed bool `json:"followed"`
}
