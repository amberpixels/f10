package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drive"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/target"
)

// handBackTask is the task a bare resume in its own worktree hands back,
// the branch's or a discussion's one task. It is "" outside a linked
// worktree. A typed id, its own included, resumes its batch on that batch's
// flow as before, because a driven catchup's next line types one.
func handBackTask(ctx context.Context, t *target.Target, token string) (string, string, error) {
	l := t.Layout
	if token != "" || l.MainRoot == "" || l.MainRoot == l.CheckoutRoot {
		return "", "", nil
	}

	branch, err := gitx.Branch(ctx, l.CheckoutRoot)
	if err != nil || branch == "" {
		return "", "", err
	}

	id := ""
	if r, err := t.BranchReference(ctx, ""); err == nil {
		id = r.ID
	} else if ids := strings.Fields(branchmeta.Out(ctx, l.CheckoutRoot, branch, branchmeta.Discuss)); len(ids) == 1 {
		id = ids[0]
	}

	return id, branch, nil
}

// handBack gives the task in this worktree back to the daemon, which
// prompts this same agent once the turn that ran it ends. It says so in one
// line when a batch runs the task now, or waits on its ask.
func handBack(ctx context.Context, w io.Writer, t *target.Target, id, branch string, ra drivectl.ResumeArgs) error {
	if ra.Fore || !daemon.Supported {
		return errors.New("a task's own worktree hands it back to the " + edition.CLI() +
			" daemon, which prompts this agent once this turn ends: run it without --foreground")
	}

	if err := agents.RequireAgents(); err != nil {
		return err
	}

	run, err := runplan.ResolveRun(ctx, t.Effective, runplan.RunInput{})
	if err != nil {
		return err
	}

	fl, err := run.Flow(ra.Flow)
	if err != nil {
		return err
	}

	root := t.Layout.StorageRoot.Path()
	hb := drivectl.HandBackOf(root, drivectl.NamesOf(ctx, t, id), cmp.Or(ra.Flow, "default"), ra.Flow != "")

	links, project := render.LinksFor(w, false), ""
	if links.On {
		project = t.RefProject(ctx)
	}

	links.Load(ctx, project, id)
	shown := links.ID(project, id)

	switch hb.Kind {
	case drivectl.HandBackDriven:
		_, err := fmt.Fprintf(w, "batch %d runs %s already; nothing changed\n", hb.Number, shown)

		return err
	case drivectl.HandBackAsking:
		_, err := fmt.Fprintf(w,
			"batch %d waits on the answer to %s's ask: type it in this pane, or answer it with %s\n",
			hb.Number, shown, edition.Process().Skill("inbox"))

		return err
	case drivectl.HandBackOnBase:
		_, err := fmt.Fprintf(w, "%s is halted on its base %s in batch %d, and comes back with it: %s\n",
			shown, hb.Base, hb.Number, nextaction.Resume.For(edition.Process(), hb.Base))

		return err
	case drivectl.HandBackRejoin:
		return rejoin(ctx, w, t, branch, id, shown, hb.Number, ra)
	case drivectl.HandBackResume:
		return handBackBatch(ctx, w, t, branch, id, append([]string{"--resume", strconv.Itoa(hb.Number)}, ra.Flags...))
	case drivectl.HandBackNew:
		if hb.Leaves > 0 {
			fmt.Fprintf(
				w,
				"%s runs on another flow in a batch of its own: the tasks waiting on it in batch %d stay halted\n",
				shown, hb.Leaves,
			)
		}
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)

	undoFlow, err := reflow(ctx, main, branch, fl)
	if err != nil {
		return err
	}

	argv := []string{id}
	if ra.Flow != "" {
		argv = append(argv, "--flow", ra.Flow)
	}

	if err := handBackBatch(ctx, w, t, branch, id, append(argv, ra.Flags...)); err != nil {
		return errors.Join(err, undoFlow(ctx))
	}

	return nil
}

// rejoin asks running batch n to take the halted task back, then hands the
// pane over as a resume does. The branch is marked first, so a batch that
// reads the request at once still waits for this turn to end.
func rejoin(
	ctx context.Context, w io.Writer, t *target.Target, branch, id, shown string, n int, ra drivectl.ResumeArgs,
) error {
	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	if err := branchmeta.Set(ctx, main, branch, branchmeta.Handing, id); err != nil {
		return fmt.Errorf("marking %s handed back: %w", branch, err)
	}

	res, _, err := drivestore.AskBack(t.Layout.StorageRoot.Path(), n, drivectl.NamesOf(ctx, t, id))
	if err != nil || res != drivestore.TakenBack {
		// the batch moved the task on since the records were read
		if err == nil {
			_, err = fmt.Fprintf(w, "batch %d no longer has %s halted; nothing changed\n", n, shown)
		}

		return errors.Join(err, branchmeta.UnsetIfSet(ctx, main, branch, branchmeta.Handing))
	}

	fmt.Fprintf(w, "batch %d takes %s back, with the tasks halted on it\n", n, shown)

	return handBackBatch(ctx, w, t, branch, id, append([]string{"--resume", strconv.Itoa(n)}, ra.Flags...))
}

// handBackBatch marks the branch as handed back and gives the batch to the
// daemon without following it. Following would keep this turn running, so
// the drive would take the turn for the skill's own. A discussion's
// worktree is handed over as a start there would be.
func handBackBatch(ctx context.Context, w io.Writer, t *target.Target, branch, id string, argv []string) error {
	a, err := drivectl.ParseDriveArgs(argv)
	if err != nil {
		return err
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	if err := branchmeta.Set(ctx, main, branch, branchmeta.Handing, id); err != nil {
		return fmt.Errorf("marking %s handed back: %w", branch, err)
	}

	unmark := func(ctx context.Context) error { return branchmeta.UnsetIfSet(ctx, main, branch, branchmeta.Handing) }

	discussing, err := start.Discussing(ctx, t)
	if err != nil {
		return errors.Join(err, unmark(ctx))
	}

	if discussing != "" && a.Resume == 0 {
		_, err = handOver(ctx, w, t, argv, a)
	} else {
		err = drive.ThroughDaemon(ctx, w, t, argv, a, drive.HandOver)
	}

	if err != nil {
		return errors.Join(err, unmark(ctx))
	}

	return nil
}

// reflow records fl as the branch's flow, which the drive keeps and status
// shows. It drops the last skill an earlier batch saw done, because that
// counted on the earlier flow. It returns what puts both back.
func reflow(ctx context.Context, main, branch string, fl runplan.ShipFlow) (func(context.Context) error, error) {
	keys := []branchmeta.Key{branchmeta.Flow, branchmeta.Drive}
	kept := map[branchmeta.Key]string{}

	for _, k := range keys {
		v, err := branchmeta.Get(ctx, main, branch, k)
		if err != nil {
			return nil, err
		}

		kept[k] = v
	}

	undo := func(ctx context.Context) error {
		var errs []error

		for _, k := range keys {
			if kept[k] == "" {
				errs = append(errs, branchmeta.UnsetIfSet(ctx, main, branch, k))
			} else {
				errs = append(errs, branchmeta.Set(ctx, main, branch, k, kept[k]))
			}
		}

		return errors.Join(errs...)
	}

	err := branchmeta.UnsetIfSet(ctx, main, branch, branchmeta.Drive)
	if err == nil {
		if rec := fl.Recorded(); rec != "" {
			err = branchmeta.Set(ctx, main, branch, branchmeta.Flow, rec)
		} else {
			err = branchmeta.UnsetIfSet(ctx, main, branch, branchmeta.Flow)
		}
	}

	if err != nil {
		return nil, errors.Join(fmt.Errorf("recording the flow: %w", err), undo(ctx))
	}

	return undo, nil
}
