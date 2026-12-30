// Package bundle is the f10 bundle command. It prints the tasks one request
// delivers, adds a task to them or takes one out, and records who has to
// accept a task and whether they did.
package bundle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	nowcmd "github.com/amberpixels/f10/cli/internal/command/now"
	"github.com/amberpixels/f10/cli/internal/edition"
)

func of() cli.Flag {
	return &cli.StringFlag{
		Name:  "of",
		Usage: "the `TASK` whose bundle it is, its lead or any member (default: the task of the branch checked out here)",
	}
}

func Command() *cli.Command {
	return &cli.Command{
		Name:  "bundle",
		Usage: "the tasks one request delivers: each with its own progress and who has to accept it",
		Description: "A bundle is a lead and the tasks that ship with it: the riders recorded at start, the tasks " +
			"of the requests merged into its branch, and the tasks added here. The list lives in the branch's " +
			"record, which the request's text and finish read.",
		ArgsUsage: " ",
		Flags:     []cli.Flag{of()},
		Action:    show,
		Commands: []*cli.Command{
			{
				Name:      "add",
				Usage:     "record a task as shipping with the bundle: the agent that brings its work into the branch runs it",
				ArgsUsage: "<task>",
				Flags:     []cli.Flag{of()},
				Action:    addCmd,
			},
			{
				Name:      "remove",
				Usage:     "take a task out of the bundle; one whose own request merged into the branch stays",
				ArgsUsage: "<task>",
				Flags:     []cli.Flag{of()},
				Action:    removeCmd,
			},
			{
				Name:      "sync",
				Usage:     "add the tasks of the requests merged into the bundle's branch, read from the host",
				ArgsUsage: " ",
				Flags:     []cli.Flag{of()},
				Action:    syncCmd,
			},
			{
				Name:      "signoff",
				Usage:     "say who has to accept a task, or that they did",
				ArgsUsage: "<task>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "by", Usage: "the `PERSON` who has to accept the task"},
					&cli.BoolFlag{Name: "none", Usage: "nobody has to accept the task"},
					&cli.BoolFlag{Name: "given", Usage: "the person accepted it"},
					&cli.BoolFlag{Name: "withdraw", Usage: "take the acceptance back"},
				},
				Action: signoffCmd,
			},
		},
	}
}

// dial is the daemon's clients and where cmd runs.
func dial(ctx context.Context, cmd *cli.Command) (*apiclient.Clients, *f10v1.CallerContext, error) {
	c, err := apiclient.Dial(ctx)
	if err != nil {
		return nil, nil, err
	}

	caller, err := c.Caller(cmd)
	if err != nil {
		return nil, nil, err
	}

	return c, caller, nil
}

func one(cmd *cli.Command, verb string) (string, error) {
	if cmd.Args().Len() != 1 {
		return "", fmt.Errorf("bundle %s takes one task\nusage: %s bundle %s <task>", verb, edition.CLI(), verb)
	}

	return cmd.Args().First(), nil
}

func edit(ctx context.Context, cmd *cli.Command, req *f10v1.EditBundleRequest) error {
	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	req.Lead, req.Caller = cmd.String("of"), caller

	res, err := c.Bundle.EditBundle(ctx, connect.NewRequest(req))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if added := res.Msg.GetAdded(); len(added) > 0 {
		fmt.Fprintf(cmd.ErrWriter, "added %s: merged into the bundle's branch\n", strings.Join(added, ", "))
	}

	Render(cmd.Writer, res.Msg)

	return nil
}

func show(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() > 0 {
		return fmt.Errorf("bundle takes no argument: %q is not a subcommand (add, remove, sync, signoff)",
			cmd.Args().First())
	}

	return edit(ctx, cmd, &f10v1.EditBundleRequest{})
}

func addCmd(ctx context.Context, cmd *cli.Command) error {
	task, err := one(cmd, "add")
	if err != nil {
		return err
	}

	return edit(ctx, cmd, &f10v1.EditBundleRequest{Change: &f10v1.EditBundleRequest_Add{Add: task}})
}

func removeCmd(ctx context.Context, cmd *cli.Command) error {
	task, err := one(cmd, "remove")
	if err != nil {
		return err
	}

	return edit(ctx, cmd, &f10v1.EditBundleRequest{Change: &f10v1.EditBundleRequest_Remove{Remove: task}})
}

func syncCmd(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() > 0 {
		return errors.New("bundle sync takes no argument: --of names the bundle")
	}

	return edit(ctx, cmd, &f10v1.EditBundleRequest{Change: &f10v1.EditBundleRequest_Sync{Sync: true}})
}

func signoffCmd(ctx context.Context, cmd *cli.Command) error {
	task, err := one(cmd, "signoff")
	if err != nil {
		return err
	}

	req := &f10v1.SignOffRequest{Task: task}
	by := strings.TrimSpace(cmd.String("by"))

	picked := 0
	for _, on := range []bool{by != "", cmd.Bool("none"), cmd.Bool("given"), cmd.Bool("withdraw")} {
		if on {
			picked++
		}
	}

	switch {
	case picked != 1:
		return errors.New("bundle signoff takes one of --by <person>, --none, --given and --withdraw")
	case by != "":
		req.Change = &f10v1.SignOffRequest_Needs{Needs: by}
	case cmd.Bool("none"):
		req.Change = &f10v1.SignOffRequest_Needs{}
	default:
		req.Change = &f10v1.SignOffRequest_Given{Given: cmd.Bool("given")}
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	req.Caller = caller

	res, err := c.Bundle.SignOff(ctx, connect.NewRequest(req))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	named := nowcmd.Named(res.Msg.GetTask())

	switch {
	case by != "":
		fmt.Fprintf(cmd.Writer, "%s waits for %s to accept it\n", named, by)
	case cmd.Bool("none"):
		fmt.Fprintf(cmd.Writer, "nobody has to accept %s\n", named)
	case cmd.Bool("given"):
		fmt.Fprintf(cmd.Writer, "%s is accepted\n", named)
	default:
		fmt.Fprintf(cmd.Writer, "%s is no longer accepted\n", named)
	}

	return nil
}

// Render prints a bundle a line per member: its id, how far it is by
// itself, its sign-off and its title. Before the board's next read holds
// the bundle, the ids alone are printed.
func Render(w io.Writer, res *f10v1.EditBundleResponse) {
	members := res.GetBundle().GetMembers()

	// the board may be older than the change just made: the ids are the record's
	if len(members) != len(res.GetMembers()) {
		for i, id := range res.GetMembers() {
			if i == 0 {
				id += "  (lead)"
			}

			fmt.Fprintln(w, id)
		}

		return
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)

	for _, m := range members {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
			m.GetTask().GetId(), m.GetProgress().GetStep(), nowcmd.SignOffText(m.GetSignOff()), m.GetTask().GetTitle())
	}

	_ = tw.Flush()
}
