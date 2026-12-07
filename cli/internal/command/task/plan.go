package task

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

// PlanCommand is the plan noun. A plan is a markdown file named after its task, so the reference that
// reaches a task reaches its plan; no driver, network or host CLI behind it.
func PlanCommand() *cli.Command {
	return &cli.Command{
		Name:  "plan",
		Usage: "read or open the plan saved for a task",
		Commands: []*cli.Command{
			{
				Name:      "read",
				Usage:     "write the plan to stdout",
				ArgsUsage: "[task-id]",
				Action:    runPlanRead,
			},
			{
				Name:      "open",
				Usage:     "open the plan in your editor",
				ArgsUsage: "[task-id]",
				Flags:     []cli.Flag{render.LinkFlag()},
				Action:    runPlanOpen,
			},
		},
	}
}

// runPlanRead writes the plan. Members of a bundle planned one by one keep a
// plan each, so every one of them is written, lead first, since a judge or
// implement reading the lead's alone would drop a rider's work.
func runPlanRead(ctx context.Context, cmd *cli.Command) error {
	t, r, path, err := planFile(ctx, cmd)
	if err != nil {
		return err
	}

	doc, several, err := BundlePlanDoc(t.Layout.StorageRoot, r)
	if err != nil {
		return err
	}

	if several {
		return render.WriteDoc(ctx, cmd.Writer, t.Dir, doc)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}

	return render.WriteDoc(ctx, cmd.Writer, t.Dir, string(data))
}

func runPlanOpen(ctx context.Context, cmd *cli.Command) error {
	t, _, path, err := planFile(ctx, cmd)
	if err != nil {
		return err
	}

	if cmd.Bool("link") {
		if render.LinkTerminal(cmd.Writer) {
			path = render.FileLink(path)
		}

		_, err := fmt.Fprintln(cmd.Writer, path)

		return err
	}

	editor := shell.Editor()
	if len(editor) == 0 {
		return fmt.Errorf("no editor: set $EDITOR, or use --link to get the path (%s)", path)
	}

	return shell.Passthrough(ctx, t.Dir, editor[0], append(editor[1:], path)...)
}

// BundlePlanDoc is every plan of a bundle whose members were planned one by
// one, each under a line naming its task and path, and a line per rider with
// none. A task alone, or a bundle planned whole, is not several.
func BundlePlanDoc(root storage.Root, r ref.Ref) (string, bool, error) {
	b := root.BundlePlans(r.Members())
	if len(r.Riders()) == 0 || !b.Several() {
		return "", false, nil
	}

	var doc strings.Builder

	for _, id := range b.Plans {
		data, err := os.ReadFile(root.Plan(id))
		if err != nil {
			return "", true, fmt.Errorf("reading %s: %w", root.Plan(id), err)
		}

		fmt.Fprintf(&doc, "=== plan %s: %s ===\n\n%s\n", id, root.Plan(id), data)
	}

	if len(b.Unplanned) > 0 {
		fmt.Fprintf(&doc, "=== no plan of their own: %s ===\n", strings.Join(b.Unplanned, ", "))
	}

	return doc.String(), true, nil
}

// planFile never falls back to another plan: that is how a run ends up
// reading the wrong task's work.
func planFile(ctx context.Context, cmd *cli.Command) (*target.Target, ref.Ref, string, error) {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return nil, ref.Ref{}, "", err
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return nil, ref.Ref{}, "", err
	}

	// a bundle's plan is the lead's file, whichever member was named
	path := filepath.Join(t.Probes.PlansDir, r.Head().ID+".md")
	if _, err := os.Stat(path); err != nil {
		return nil, ref.Ref{}, "", fmt.Errorf("no plan for %s at %s", memberLabel(r), path)
	}

	return t, r, path, nil
}

// memberLabel names what was typed, and the lead it was read through when
// that was a rider.
func memberLabel(r ref.Ref) string {
	if lead := r.Head().ID; lead != r.ID {
		return r.ID + " (bundle lead " + lead + ")"
	}

	return r.ID
}
