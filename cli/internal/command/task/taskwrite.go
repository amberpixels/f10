package task

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksize"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// The task's write verbs go to the driver, else to the host's issues; a
// tracker that is neither answers exit 3, which a ship run reads as "report
// the shipment locally only".

func readProps(cmd *cli.Command) (hostops.Props, error) {
	var p hostops.Props

	p.Status = strings.TrimSpace(cmd.String("status"))

	if raw := cmd.String("priority"); raw != "" {
		rank, ok := trackerdriver.PriorityRank(raw)
		if !ok {
			return hostops.Props{}, fmt.Errorf(
				"priority %q is not one of %s",
				raw,
				strings.Join(trackerdriver.Priorities, ", "),
			)
		}

		p.Priority = trackerdriver.Priorities[rank]
	}

	// --label still takes several joined by commas, as it did before the
	// commands stopped splitting their flags for --set
	for _, joined := range cmd.StringSlice("label") {
		for l := range strings.SplitSeq(joined, ",") {
			if l = strings.TrimSpace(l); l != "" {
				p.Labels = append(p.Labels, l)
			}
		}
	}

	if cmd.IsSet("assignee") {
		p.Assignee = strings.TrimSpace(cmd.String("assignee"))
	}

	p.Milestone = strings.TrimSpace(cmd.String("milestone"))

	if cmd.IsSet("set") {
		for _, kv := range cmd.StringSlice("set") {
			key, _, ok := strings.Cut(kv, "=")
			if !ok || strings.TrimSpace(key) == "" {
				return hostops.Props{}, fmt.Errorf("--set %q is not key=value", kv)
			}

			p.Set = append(p.Set, kv)
		}
	}

	return p, nil
}

// sizeFlags are create's and update's alike.
func sizeFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{
			Name: "size",
			Usage: "how big the task is, never how long it takes: one of " + strings.Join(trackerdriver.Sizes, ", ") +
				"; a tracker that cannot hold it leaves it on this machine",
		},
		&cli.StringFlag{
			Name: "size-by",
			Usage: "the skill that judged the size, one of " + strings.Join(tasksize.Skills, ", ") +
				", which changes no size a person set; without it the size is a person's",
		},
		&cli.StringFlag{Name: "size-why", Usage: "the reason for the size, in a clause"},
	}
}

func readSize(cmd *cli.Command) (taskwrite.Sizing, error) {
	return taskwrite.NewSizing(cmd.String("size"), cmd.String("size-by"), cmd.String("size-why"))
}

func runTaskComment(ctx context.Context, cmd *cli.Command) error {
	t, r, err := writeTarget(ctx, cmd, trackerdriver.VerbComment)
	if err != nil {
		return err
	}

	in, err := io.ReadAll(cmd.Reader)
	if err != nil {
		return fmt.Errorf("reading the comment from stdin: %w", err)
	}

	body := strings.TrimSpace(string(in))
	if body == "" {
		return errors.New("task comment reads the comment as markdown on stdin, and it was empty")
	}

	if !cmd.Bool("closed") {
		if err := RefuseClosed(ctx, t, r, cmd.ErrWriter); err != nil {
			return err
		}
	}

	// a comment on a tracker task is public, and one on a transient stays here
	if !r.Transient() {
		if err := taskwrite.RefuseTransient(t, "the comment", body); err != nil {
			return err
		}
	}

	body = taskwrite.LinkMentions(ctx, t, body, cmd.ErrWriter)

	url, err := tasksource.TasksFor(t).Comment(ctx, cmd.ErrWriter, r, body)
	if err != nil {
		return err
	}

	if url != "" {
		_, err = fmt.Fprintln(cmd.Writer, url)
	}

	return err
}

// runTaskRewrite writes only text a preview showed, so the approval holds in
// the binary and not only in the skill that asked for it.
func runTaskRewrite(ctx context.Context, cmd *cli.Command) error {
	preview, token := cmd.Bool("preview"), strings.TrimSpace(cmd.String("approved"))
	if preview == (token != "") {
		return ui.Refuse(ui.ExitUsage, "run it with --preview first, then with --approved and the token that prints",
			"task rewrite takes one of --preview and --approved; nothing was written")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return err
	}

	in, err := io.ReadAll(cmd.Reader)
	if err != nil {
		return fmt.Errorf("reading the new text from stdin: %w", err)
	}

	// the tracker is asked first, so one that takes no rewrite says so by
	// exit 3 and never by a complaint about the text
	rw, err := taskwrite.PrepareRewrite(ctx, t, r, string(in), cmd.ErrWriter)
	if err != nil {
		return err
	}

	if closedTask(ctx, t, r, cmd.ErrWriter) {
		return fmt.Errorf("%s is closed, and a closed task keeps its text; nothing was written", r.ID)
	}

	if preview {
		for _, lost := range rw.Dropped() {
			ui.Warnf(cmd.ErrWriter, "the new text drops: %s", lost)
		}

		ui.Warnf(cmd.ErrWriter, "nothing written; once approved, run `%s task rewrite %s --approved %s` "+
			"with the same stdin", edition.CLI(), r.ID, rw.Token())

		_, err = fmt.Fprint(cmd.Writer, rw.Body)

		return err
	}

	if err := rw.Write(ctx, token); err != nil {
		return err
	}

	ui.Warnf(cmd.ErrWriter, "wrote the new text, the original kept in its callout")

	return nil
}

// runTaskUpdate takes absolute values, so a rerun after a failure is safe.
// The parent link is a write of its own, after the properties, so a tracker
// without parent links declines only the link. The size comes last, and is
// written even where the tracker refused the rest, since the ledger holds it.
func runTaskUpdate(ctx context.Context, cmd *cli.Command) error {
	p, err := readProps(cmd)
	if err != nil {
		return err
	}

	size, err := readSize(cmd)
	if err != nil {
		return err
	}

	relink, reorder, kind := cmd.IsSet("parent"), cmd.IsSet("after"), strings.TrimSpace(cmd.String("kind"))
	sizeOnly := p.Empty() && !relink && !reorder && kind == ""

	if sizeOnly && size.Size == "" {
		return errors.New(
			"task update needs a property to set: --status, --priority, --label, --kind, --assignee, --milestone, " +
				"--parent, --after, --size or --set",
		)
	}

	t, r, err := taskTarget(ctx, cmd)
	if err != nil {
		return err
	}

	if rs, ok := taskwrite.RefusedUpFront(t); ok || sizeOnly {
		if err := taskwrite.SetSize(ctx, cmd.ErrWriter, t, r, size); err != nil || sizeOnly {
			return err
		}

		return rs.RefuseWrite(trackerdriver.VerbUpdate, tasksource.UnwrittenNothing)
	}

	if _, err := taskwrite.ApplyKind(t.Effective, &p, kind, false); err != nil {
		return err
	}

	parent := ""
	if relink {
		if parent, err = parentNumber(ctx, t, r, cmd.String("parent")); err != nil {
			return err
		}
	}

	var base ref.Ref
	if reorder {
		if base, err = afterRef(ctx, t, r, cmd.String("after")); err != nil {
			return err
		}
	}

	err = taskChange{props: p, relink: relink, parent: parent, reorder: reorder, base: base}.
		write(ctx, cmd.ErrWriter, t, r)

	// a tracker that refused another property says nothing of the size
	if serr := taskwrite.SetSize(ctx, cmd.ErrWriter, t, r, size); err == nil {
		return serr
	}

	return err
}

// A taskChange is what task update writes besides the size, all of it
// resolved before the first write.
type taskChange struct {
	props           hostops.Props
	relink, reorder bool
	parent          string
	base            ref.Ref
}

func (c taskChange) write(ctx context.Context, warn io.Writer, t *target.Target, r ref.Ref) error {
	// a kind alone goes too: a local task file keeps it as a key, and a
	// GitHub issue may file it as its type
	if !c.props.Empty() || c.props.Kind != "" {
		if err := tasksource.TasksFor(t).Update(ctx, warn, r, c.props); err != nil {
			return err
		}
	}

	if c.relink {
		// the parent goes alone, so a source declining it has dropped nothing else
		unwritten := tasksource.UnwrittenNothing
		if !c.props.Empty() {
			unwritten = "the other properties were written, the parent link was not"
		}

		if err := tasksource.TasksFor(t).Relink(ctx, warn, r, c.parent, unwritten); err != nil {
			return err
		}
	}

	if !c.reorder {
		return nil
	}

	err := tasksource.TasksFor(t).SetAfter(ctx, warn, r, c.base)
	if err != nil && (!c.props.Empty() || c.relink) {
		return fmt.Errorf("%w\nthe other properties were written, the After: line was not", err)
	}

	return err
}

// afterRef resolves --after before anything is written; none, or empty,
// drops the line.
func afterRef(ctx context.Context, t *target.Target, r ref.Ref, raw string) (ref.Ref, error) {
	if raw = strings.TrimSpace(raw); raw == "" || strings.EqualFold(raw, "none") {
		return ref.Ref{}, nil
	}

	base, err := t.Reference(ctx, raw)
	if err != nil {
		return ref.Ref{}, fmt.Errorf("--after %s: %w", raw, err)
	}

	if base.Number == r.Number {
		return ref.Ref{}, fmt.Errorf("--after %s: a task cannot wait for itself; nothing was written", raw)
	}

	return base, nil
}

// parentNumber resolves --parent before anything is written; empty means
// "take the task out from under its parent".
func parentNumber(ctx context.Context, t *target.Target, r ref.Ref, raw string) (string, error) {
	if raw = strings.TrimSpace(raw); raw == "" {
		return "", nil
	}

	pr, err := t.Reference(ctx, raw)
	if err != nil {
		return "", fmt.Errorf("--parent %s: %w", raw, err)
	}

	if pr.Number == r.Number {
		return "", fmt.Errorf("--parent %s: a task cannot be its own parent; nothing was written", raw)
	}

	return pr.Number, nil
}

// writeTarget settles the task for a write verb, and refuses before stdin
// is read when nothing could take the write.
func writeTarget(ctx context.Context, cmd *cli.Command, verb string) (*target.Target, ref.Ref, error) {
	t, r, err := taskTarget(ctx, cmd)
	if err != nil {
		return nil, ref.Ref{}, err
	}

	if rs, ok := taskwrite.RefusedUpFront(t); ok {
		return nil, ref.Ref{}, rs.RefuseWrite(verb, tasksource.UnwrittenNothing)
	}

	return t, r, nil
}

// taskTarget is the checkout and the task the command names in it.
func taskTarget(ctx context.Context, cmd *cli.Command) (*target.Target, ref.Ref, error) {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return nil, ref.Ref{}, err
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return nil, ref.Ref{}, err
	}

	return t, r, nil
}

// runTaskRetitle leaves a title already written through tracker.title alone,
// so a second run changes nothing.
func runTaskRetitle(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	if t.Effective.TitleTemplate == "" {
		ui.Warnf(cmd.ErrWriter,
			"no tracker.title applies here (it is none, or undeclared on a driver tracker); nothing to retitle")

		return nil
	}

	if !t.HostIssues() {
		return ui.Refuse(ui.ExitDeclined, "set the title through the tracker's own adapter",
			"retitle writes the host's issue titles, and a %s tracker is not the host's; nothing was written",
			t.Effective.TrackerKind)
	}

	all := cmd.Bool("all")
	if all && cmd.Args().Present() {
		return ui.Refuse(ui.ExitUsage, "pass a task id, or --all alone", "retitle takes a task id or --all, not both")
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return err
	}

	number := ""
	if !all {
		r, err := t.Reference(ctx, cmd.Args().First())
		if err != nil {
			return err
		}

		number = r.Number
	}

	changes, err := h.TitleChanges(ctx, number)
	if err != nil {
		return err
	}

	dry := cmd.Bool("dry-run")

	for i, c := range changes {
		if !dry {
			if err := h.SetTitle(ctx, c.Number, c.To); err != nil {
				return fmt.Errorf("retitling %s: %w (%d retitled before it)", c.ID, err, i)
			}
		}

		fmt.Fprintf(cmd.Writer, "%s  %s  ->  %s\n", c.ID, c.From, c.To)
	}

	verb := "retitled"
	if dry {
		verb = "would retitle"
	}

	ui.Warnf(cmd.ErrWriter, "%s %d issue(s)", verb, len(changes))

	return nil
}

// RefuseClosed stops a comment on a closed task, which is usually meant for
// open work. The tracker's state wins, since a reopen never clears a finish;
// the ledger decides only where the tracker gives no state or no answer.
func RefuseClosed(ctx context.Context, t *target.Target, r ref.Ref, warn io.Writer) error {
	if closedTask(ctx, t, r, warn) {
		return fmt.Errorf("%s is closed; pass --closed to comment on it anyway", r.ID)
	}

	return nil
}

func closedTask(ctx context.Context, t *target.Target, r ref.Ref, warn io.Writer) bool {
	info, err := tasksource.TasksFor(t).Info(ctx, r)

	closed := info.Closed
	if err != nil || !info.Stated {
		closed = statusview.FinishedIn(ctx, t, []ref.Ref{r})[r.ID]
	}

	if err != nil && !closed {
		ui.Warnf(warn, "task state not read, writing anyway: %v", err)
	}

	return closed
}
