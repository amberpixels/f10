package start

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// StopCommand is the stop verb: it stops a batch from prompting further and
// closes its asks. A task id stops the batch holding it, whole, since a
// batch's tasks wait on one another.
func StopCommand() *cli.Command {
	return &cli.Command{
		Name:      "stop",
		Usage:     "stop the batch a task belongs to, for good: no agent is prompted further, and its " + edition.CLI() + " start line starts a new one",
		ArgsUsage: "<task-id>",
		Action:    runStop,
	}
}

func runStop(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(
			ui.ExitUsage,
			edition.CLI()+" stop <task-id>, with any task of the batch",
			"stop takes one task id",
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

	token := strings.TrimSpace(cmd.Args().First())

	res, err := c.Runs.StopBatch(ctx, connect.NewRequest(&f10v1.StopBatchRequest{Task: token, Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	apiclient.Print(cmd.Writer, cmd.ErrWriter, res.Msg.GetPrinted())

	return nil
}
