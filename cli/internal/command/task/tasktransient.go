package task

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// runTransientCreate writes the task itself, with no daemon call: the file
// is under the storage root, and nothing leaves the machine.
func runTransientCreate(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	size, err := readSize(cmd)
	if err != nil {
		return err
	}

	text := cmd.String("text")
	if text == "" {
		in, err := io.ReadAll(cmd.Reader)
		if err != nil {
			return fmt.Errorf("reading the task from stdin: %w", err)
		}

		text = string(in)
	}

	r, err := taskwrite.CreateTransient(ctx, t, text)
	if err != nil {
		return err
	}

	if err := taskwrite.SetSize(ctx, cmd.ErrWriter, t, r, size); err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, r.ID)

	return err
}

// runTaskPromote creates the tracker task for a transient one. A draft is
// read from stdin only when stdin is not a terminal, so the bare command
// promotes the transient's own text.
func runTaskPromote(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass the transient task's id", "task promote takes one transient id")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	p := taskwrite.Promotion{ID: cmd.Args().First(), As: cmd.String("as"), Clear: cmd.Bool("clear")}
	if cmd.IsSet("assignee") {
		if p.As != "" || p.Clear {
			return ui.Refuse(ui.ExitUsage, "assign the existing task with `"+edition.CLI()+" task update`",
				"--assignee is for the task promote creates, and --as and --clear create none")
		}

		p.Assignee = strings.TrimSpace(cmd.String("assignee"))
		p.Unassigned = p.Assignee == ""
	}

	if !terminal(cmd.Reader) {
		in, err := io.ReadAll(cmd.Reader)
		if err != nil {
			return fmt.Errorf("reading the draft from stdin: %w", err)
		}

		p.Doc = string(in)
	}

	r, url, err := taskwrite.Promote(ctx, cmd.ErrWriter, t, p)
	if err != nil {
		return err
	}

	if r.ID == "" {
		_, err = fmt.Fprintln(cmd.Writer, "cleared: the next promote creates the tracker task")

		return err
	}

	if url != "" {
		_, err = fmt.Fprintln(cmd.Writer, r.ID, url)
	} else {
		_, err = fmt.Fprintln(cmd.Writer, r.ID)
	}

	return err
}

// terminal reports a reader that is a person's terminal, or none at all.
func terminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return r == nil
	}

	st, err := f.Stat()

	return err != nil || st.Mode()&os.ModeCharDevice != 0
}
