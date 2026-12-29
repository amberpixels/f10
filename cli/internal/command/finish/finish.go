// Package finish is the f10 finish and f10 janitor commands: finish calls
// the daemon's API, and janitor sweeps this checkout in process.
package finish

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"

	agentsv1 "github.com/amberpixels/f10/cli/gen/agents/v1"
	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
)

// Command is the finish verb, start's inverse. Nothing local moves until the merge
// commit is in the local default branch, and the plan leaves the worktree
// before the worktree goes: by hand, those are the steps that get skipped.
func Command() *cli.Command {
	return &cli.Command{
		Name: "finish",
		Usage: "finish a task: merge its PR (or a branch never pushed, here), archive the plan, remove the worktree, " +
			"close the workspace, pull main; a spike with no PR closes without a merge",
		ArgsUsage: "[<task-id>[-suffix] | <any id of a bundle>] | --wont-do [duplicate|superseded] [<task-id>] [<other-id>]",
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "yes",
				Usage: "when run from inside the task's own workspace, close it after the report instead of refusing",
			},
			&cli.BoolFlag{Name: "merge", Usage: "merge the PR even when someone else opened it"},
			// kept so old scripts still parse: a branch that adds nothing now finishes unasked
			&cli.BoolFlag{Name: "empty", Hidden: true},
			&cli.BoolFlag{
				Name:  "ignore-checks",
				Usage: "merge even when the PR head's checks failed or are still running",
			},
			&cli.BoolFlag{
				Name:  "ignore-text",
				Usage: "merge even when the PR's head holds commits newer than its title and body",
			},
			&cli.BoolFlag{
				Name:  "ignore-signoffs",
				Usage: "merge even when somebody still has to accept a task the PR delivers",
			},
			&cli.BoolFlag{
				Name:  "local",
				Usage: "clean up the worktree, branch and workspace and leave the PR open: a review handed back",
			},
			&cli.BoolFlag{
				Name:  "keep",
				Usage: "for a spike, commit the experiment onto a kept/ branch instead of discarding it",
			},
			&cli.BoolFlag{
				Name:  "discard",
				Usage: "drop the branch of a task closed on the tracker that was never pushed, landing nothing",
			},
			&cli.BoolFlag{
				Name: "wont-do",
				Usage: "close the task without landing it: its open PR closes with a comment, the task closes " +
					"on the tracker (Not planned on GitHub), and the worktree, branch and workspace go; " +
					"a leading duplicate or superseded word takes the other task's id last",
			},
			// --drop is now a plain --wont-do. It stays so old scripts still parse
			&cli.BoolFlag{Name: "drop", Hidden: true},
			&cli.BoolFlag{
				Name:  "close-parent",
				Usage: "when the task is its parent's last open subtask, close the parent too",
			},
			&cli.BoolFlag{
				Name:  "keep-parent",
				Usage: "when the task is its parent's last open subtask, leave the parent open",
			},
			&cli.StringFlag{
				Name: "close",
				Usage: "for a bundle, the riders the PR delivers, closed with the lead: `IDS` (comma-separated), " +
					"all or none; the rest stay open",
			},
		},
		Action: runFinish,
	}
}

func runFinish(ctx context.Context, cmd *cli.Command) error {
	// the request's one merge mode cannot carry both, so this pair is refused
	// here. finish.Run refuses the rest
	if cmd.Bool("merge") && cmd.Bool("local") {
		return errors.New("--merge and --local are exclusive: one merges the PR, the other leaves it open")
	}

	if cmd.Bool("close-parent") && cmd.Bool("keep-parent") {
		return errors.New(
			"--close-parent and --keep-parent are exclusive: one closes the parent, the other keeps it open",
		)
	}

	parent := f10v1.ParentMode_PARENT_MODE_UNSPECIFIED

	switch {
	case cmd.Bool("close-parent"):
		parent = f10v1.ParentMode_PARENT_MODE_CLOSE
	case cmd.Bool("keep-parent"):
		parent = f10v1.ParentMode_PARENT_MODE_KEEP
	}

	c, err := apiclient.Dial(ctx)
	if err != nil {
		return err
	}

	caller, err := c.Caller(cmd)
	if err != nil {
		return err
	}

	task, reason, other := cmd.Args().First(), "", ""

	if cmd.Bool("wont-do") || cmd.Bool("drop") {
		if task, reason, other, err = wontDoArgs(cmd.Args().Slice()); err != nil {
			return err
		}
	} else if cmd.Args().Len() > 1 {
		return fmt.Errorf("finish takes one task, and got %s", strings.Join(cmd.Args().Slice(), " "))
	}

	merge := f10v1.MergeMode_MERGE_MODE_PR

	switch {
	case cmd.Bool("merge"):
		merge = f10v1.MergeMode_MERGE_MODE_FORCE
	case cmd.Bool("local"):
		merge = f10v1.MergeMode_MERGE_MODE_CLOSE
	}

	res, err := c.Runs.Finish(ctx, connect.NewRequest(&f10v1.FinishRequest{
		Task:           task,
		Merge:          merge,
		IgnoreChecks:   cmd.Bool("ignore-checks"),
		IgnoreText:     cmd.Bool("ignore-text"),
		IgnoreSignoffs: cmd.Bool("ignore-signoffs"),
		Keep:           cmd.Bool("keep"),
		Yes:            cmd.Bool("yes"),
		Close:          cmd.String("close"),
		Discard:        cmd.Bool("discard"),
		WontDo:         reason,
		// a daemon from before wont_do ignores that field and would merge.
		// With drop set, it refuses anything but an empty unpushed branch
		Drop:     reason != "", //nolint:staticcheck // set for daemons from before wont_do
		WontDoOf: other,
		Parent:   parent,
		Caller:   caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	m := res.Msg
	apiclient.Print(cmd.Writer, cmd.ErrWriter, m.GetPrinted())

	// the daemon leaves this workspace open: closing it ends this process,
	// so the close comes last, after the report
	if m.GetCloseWorkspaceId() == "" {
		return nil
	}

	_, err = c.Agents.CloseWorkspace(ctx, connect.NewRequest(&agentsv1.CloseWorkspaceRequest{
		Id: m.GetCloseWorkspaceId(), FocusId: m.GetFocusWorkspaceId(), Caller: c.AgentsCaller(cmd),
	}))

	return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
}

// wontDoArgs splits --wont-do's arguments. An optional reason word comes
// first, then the task. A duplicate or superseded close takes the other task
// last, so `--wont-do duplicate FT-12` closes the branch's task as FT-12's
// duplicate. The daemon checks the reason again, so the client only splits.
func wontDoArgs(args []string) (string, string, string, error) {
	reason := "wont-do"

	if len(args) > 0 && slices.Contains([]string{"wont-do", "duplicate", "superseded"}, strings.ToLower(args[0])) {
		reason, args = strings.ToLower(args[0]), args[1:]
	}

	if reason == "wont-do" {
		switch len(args) {
		case 0:
			return "", reason, "", nil
		case 1:
			return args[0], reason, "", nil
		}

		return "", "", "", fmt.Errorf("--wont-do takes one task, and got %s: "+
			"a duplicate or superseded close starts with that word", strings.Join(args, " "))
	}

	switch len(args) {
	case 1:
		return "", reason, args[0], nil
	case 2:
		return args[0], reason, args[1], nil
	}

	return "", "", "", fmt.Errorf("--wont-do %s takes the other task's id, after the task's own when you name it: "+
		"--wont-do %s [<task-id>] <other-id>", reason, reason)
}
