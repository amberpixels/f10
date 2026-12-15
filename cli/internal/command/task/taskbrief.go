package task

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/ready"
	"github.com/amberpixels/f10/cli/internal/target"
)

// runTaskBrief prints the path of the task's debug brief. A raw report's
// brief is keyed by a slug, so --from moves it to the task capture made from
// it. The file under the task's id is what reads the task as debugged.
func runTaskBrief(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return err
	}

	root, id := t.Layout.StorageRoot, r.Head().ID

	path := root.DebugBrief(id)
	if from := cmd.String("from"); from != "" {
		if path, err = ready.Bind(root, from, id); err != nil {
			return err
		}
	}

	_, err = fmt.Fprintln(cmd.Writer, path)

	return err
}
