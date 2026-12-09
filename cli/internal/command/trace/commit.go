package trace

import (
	"context"
	"errors"
	"os/exec"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/target"
)

// CommitCommand is `f10 commit`: git commit, or git merge with --merge, with
// the step's trailers appended by the command, so no step builds the call.
// A failed trailers lookup commits nothing.
func CommitCommand() *cli.Command {
	return &cli.Command{
		Name:   "commit",
		Hidden: true,
		// a message is prose, so a comma in it never splits the flag
		DisableSliceFlagSeparator: true,
		Category:                  command.Plumbing,
		Usage: "commit what is staged, or with --merge merge a base, with the step's Task:, Step: and Review: " +
			"trailers appended; git's output and exit code pass through",
		Flags: []cli.Flag{
			&cli.StringSliceFlag{
				Name:     "message",
				Aliases:  []string{"m"},
				Usage:    "a paragraph of the message, the subject first; repeat for the body",
				Required: true,
			},
			&cli.StringFlag{
				Name:     "step",
				Usage:    "the `STEP` whose work the commit carries: implement, resolve, judge, catchup, or a project-defined step",
				Required: true,
			},
			&cli.StringFlag{
				Name:  "task",
				Usage: "the task `ID`, or a bundle (id+id); the branch's task and riders when absent",
			},
			&cli.IntFlag{Name: "round", Usage: "a resolve fix commit: the review round it settled"},
			&cli.IntFlag{Name: "fixed", Usage: "a resolve fix commit: findings fixed"},
			&cli.IntFlag{Name: "skipped", Usage: "a resolve fix commit: findings skipped"},
			&cli.StringFlag{
				Name:  "merge",
				Usage: "merge this `BASE` into the branch with --no-edit instead of committing; a conflict exits as git does, and a later commit through this command concludes it",
			},
			&cli.BoolFlag{
				Name:    "all",
				Aliases: []string{"a"},
				Usage:   "stage every tracked change first, as git commit -a",
			},
		},
		Action: runCommit,
	}
}

func runCommit(ctx context.Context, cmd *cli.Command) error {
	var paragraphs []string

	for _, m := range cmd.StringSlice("message") {
		if m = strings.TrimSpace(m); m != "" {
			paragraphs = append(paragraphs, m)
		}
	}

	if len(paragraphs) == 0 {
		return errors.New("commit needs a subject: -m <subject>")
	}

	trailers, err := renderTrailers(ctx, cmd)
	if err != nil {
		return err
	}

	if trailers = strings.TrimSpace(trailers); trailers != "" {
		paragraphs = append(paragraphs, trailers)
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	return runGit(ctx, cmd, t.Dir, gitArgs(cmd.String("merge"), cmd.Bool("all"), paragraphs))
}

// gitArgs is the git call: a merge when base is set, else a commit; each
// paragraph is one -m, which git joins with a blank line.
func gitArgs(base string, all bool, paragraphs []string) []string {
	args := []string{"commit"}

	switch {
	case base != "":
		args = []string{"merge", "--no-edit", base}
	case all:
		args = append(args, "--all")
	}

	for _, p := range paragraphs {
		args = append(args, "-m", p)
	}

	return args
}

// runGit passes git's output through untouched, since the hook reads the
// commit line from it, and exits with git's code.
func runGit(ctx context.Context, cmd *cli.Command, dir string, args []string) error {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir, c.Stdout, c.Stderr = dir, cmd.Writer, errWriter(cmd)

	err := c.Run()

	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return cli.Exit("", exit.ExitCode())
	}

	return err
}
