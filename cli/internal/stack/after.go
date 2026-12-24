package stack

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/callout"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
)

// LinkAfter puts link in place of the value on body's first After: line.
func LinkAfter(body, link string) string {
	lines := strings.Split(body, "\n")
	for i, line := range callout.Outside(body) {
		if hostops.AfterID(line) != "" {
			lines[i] = "After: " + link

			break
		}
	}

	return strings.Join(lines, "\n")
}

// A Tracker answers the questions start and drive ask of the task source.
// Funcs rather than a target, so the flows run under test without one.
type Tracker struct {
	Resolve func(ctx context.Context, token string) (ref.Ref, error)
	Info    func(ctx context.Context, task ref.Ref) (tasksource.TaskInfo, error)
	// Children is the task's open subtasks; nil, like ErrNoParentLink, is a
	// tracker with no parent link
	Children func(ctx context.Context, task ref.Ref) ([]ChildRow, error)
	// AllChildren is children with the closed ones kept, for status
	AllChildren func(ctx context.Context, task ref.Ref) ([]ChildRow, error)
	// Parent is the task's parent, the zero Ref for none. ErrNoParentLink,
	// like a nil func, is a tracker with no parent link
	Parent  func(ctx context.Context, task ref.Ref) (ref.Ref, error)
	Storage storage.Root // where a finished task's plan is archived
	// Landed reads a branch's merged request, so a merged head is no live
	// branch. Nil, without a host CLI, reads every branch as live
	Landed LandedHead
	// Merged is the task's newest merged request, the evidence that finishes
	// a base the tracker states nothing about. Nil, without a host CLI, is none
	Merged MergedRequest
	titles tasktitle.Template // tracker.title, whose prefix comes off each child's title
}

// TrackerFor binds the lookups to this target: the driver's `read` for the
// body where the project has one, the host's issue otherwise.
func TrackerFor(t *target.Target) Tracker {
	main := t.Layout.MainRoot
	if main == "" {
		main = t.Layout.CheckoutRoot
	}

	tr := Tracker{
		Resolve: t.Reference,
		Info: func(ctx context.Context, task ref.Ref) (tasksource.TaskInfo, error) {
			return tasksource.TasksFor(t).Info(ctx, task)
		},
		Storage: t.Layout.StorageRoot,
		titles:  t.Effective.TitleTemplate,
	}

	if h, err := hostops.HostOf(t); err == nil {
		tr.Landed = LandedHeadVia(h.Host)
		tr.Merged = MergedRequestVia(h.Host, t.Effective.IDPrefix)
	}

	children := func(keepClosed bool) func(context.Context, ref.Ref) ([]ChildRow, error) {
		return func(ctx context.Context, task ref.Ref) ([]ChildRow, error) {
			raw, err := RawChildrenFor(ctx, t, task)
			if err != nil {
				return nil, err
			}

			rows, err := ShapeChildren(ctx, tr, main, raw, keepClosed)
			RememberRefsFor(ctx, t, ChildRefs(rows)...)

			return rows, err
		}
	}

	tr.Children, tr.AllChildren = children(false), children(true)
	tr.Parent = func(ctx context.Context, task ref.Ref) (ref.Ref, error) {
		id, err := tasksource.TasksFor(t).Parent(ctx, task)
		if err != nil || id == "" {
			return ref.Ref{}, err
		}

		return t.Reference(ctx, id)
	}

	return tr
}

// A Verdict is whether a task is done with, and what decided it.
type Verdict struct {
	Finished bool
	// Why names what held an unfinished task back, for a refusal to print
	Why string
	// Leftover is a finished task's plan still live, which nothing archived
	// because the task closed outside finish. Task is that task
	Leftover, Task string
	// End is the merged request that finished it, so its findings series
	// closes as the janitor closes it. It is zero when none was read
	End archive.SeriesEnd

	held held // what held an unfinished task back, for the fix a refusal suggests
}

// held is the typed twin of Verdict.Why.
type held int

const (
	heldNot     held = iota // finished
	heldBranch              // it has a branch
	heldOpen                // the tracker states it open
	heldPlan                // a live plan on a tracker that states nothing
	heldReplan              // a live plan written after its request merged
	heldNothing             // nothing shows it finished
)

// FinishedTask is the one "is this task done with" (Finish).
func FinishedTask(info tasksource.TaskInfo, root storage.Root, id string, hasBranch bool) bool {
	return Finish(info, root, id, hasBranch).Finished
}

// Finish decides it. A branch is pending work. A tracker's stated state comes
// next, because a task may ship in several PRs and a plan left live by a
// close outside finish is no work (FT-833). Where the tracker states nothing,
// a live plan is a re-plan, and the archive decides.
func Finish(info tasksource.TaskInfo, root storage.Root, id string, hasBranch bool) Verdict {
	switch {
	case hasBranch:
		return Verdict{Why: "it has a branch", held: heldBranch}
	case info.Stated && info.Closed:
		v := Verdict{Finished: true}
		if root.PlanLive(id) {
			v.Leftover = root.Plan(id)
		}

		return v
	case info.Stated:
		return Verdict{Why: "the tracker has it open", held: heldOpen}
	case root.PlanLive(id):
		return Verdict{Why: fmt.Sprintf("its plan %s is live", root.Plan(id)), held: heldPlan}
	case info.Closed || root.PlanArchived(id):
		return Verdict{Finished: true}
	}

	return Verdict{
		Why:  "nothing shows it finished: no branch, no closed state, no merged request, no archived plan",
		held: heldNothing,
	}
}

// HasTaskBranch reports a branch of the task, linked, local or on origin,
// merged or not. HasLiveTaskBranch leaves a merged head out.
func HasTaskBranch(ctx context.Context, dir, id string) (bool, error) {
	return HasLiveTaskBranch(ctx, dir, id, nil)
}

// BodyAfter is the base the body's After: line gives start when no flag
// names one. A base with a branch is the dependency, a finished one is in
// the default branch already; anything else is refused before anything is made.
// The verdict is a finished base's, whose Leftover the caller archives.
func BodyAfter(
	ctx context.Context,
	tr Tracker,
	main string,
	task ref.Ref,
	body string,
) (string, string, Verdict, error) {
	line, err := BundleAfter(ctx, tr, task, body)
	if err != nil || line == "" {
		return "", "", Verdict{}, err
	}

	base, err := tr.Resolve(ctx, line)
	if err != nil {
		return "", "", Verdict{}, fmt.Errorf("%s's body says After: %s: %w", task.ID, line, err)
	}

	// a base that rides in a bundle is waited for as the bundle, by its lead
	base = base.Head()

	// a base whose branch merged with nothing past it is not waited on: a
	// new branch on its stale head would land the base's squashed commits again
	branched, err := HasLiveTaskBranch(ctx, main, base.ID, tr.Landed)
	if err != nil {
		return "", "", Verdict{}, err
	}

	if branched {
		return base.ID, fmt.Sprintf("after %s, from the task body's After: line", base.ID), Verdict{}, nil
	}

	v, err := FinishedBase(ctx, tr, base)
	if err != nil {
		return "", "", Verdict{}, fmt.Errorf("%s's body says After: %s: %w", task.ID, base.ID, err)
	}

	if v.Finished {
		return "", FinishedBaseNote("After:", base.ID), v, nil
	}

	return "", "", Verdict{}, fmt.Errorf("%s's body says After: %s, which has no branch and is not finished: %s; %s",
		task.ID, base.ID, v.Why, UnfinishedFix(v, base.ID, "--base"))
}

// FinishedBase is whether a base with no live branch landed. An After: line,
// a typed --after and drive's outside bases all ask it, so they cannot drift.
// Over Finish it reads the base's merged request, the only evidence a
// tracker that states nothing (a driver) leaves.
func FinishedBase(ctx context.Context, tr Tracker, base ref.Ref) (Verdict, error) {
	return FinishedBaseOf(ctx, tr, base, false)
}

// FinishedBaseOf is FinishedBase for a base whose branch the caller read.
func FinishedBaseOf(ctx context.Context, tr Tracker, base ref.Ref, hasBranch bool) (Verdict, error) {
	info, err := tr.Info(ctx, base)
	if err != nil {
		return Verdict{}, err
	}

	v := Finish(info, tr.Storage, base.ID, hasBranch)
	v.Task = base.ID

	if tr.Merged == nil || (v.held != heldPlan && v.Leftover == "") {
		return v, nil
	}

	end, merged, err := tr.Merged(ctx, base.ID)
	plan := tr.Storage.Plan(base.ID)

	switch {
	case v.Finished && err == nil && merged: // a stated close: the request closes the findings series
		if writtenAfter(plan, end.At) { // a re-plan of a closed task is no leftover
			v.Leftover = ""
		} else {
			v.End = end
		}

		return v, nil
	case v.Finished: // no request read: the findings are archived with no series end
		return v, nil
	case err != nil:
		v.Why += fmt.Sprintf(", and its merged requests could not be read (%v)", err)

		return v, nil
	case !merged:
		v.Why += ", and no merged request names it"

		return v, nil
	}

	if writtenAfter(plan, end.At) {
		v.Why = fmt.Sprintf("its plan %s was written after its request #%d merged, so it was re-planned", plan, end.PR)
		v.held = heldReplan

		return v, nil
	}

	return Verdict{Finished: true, Leftover: plan, Task: base.ID, End: end}, nil
}

// SeriesEnd is the end to close a leftover's findings series with: the
// merged request, nil when none was read.
func (v Verdict) SeriesEnd() *archive.SeriesEnd {
	if v.End == (archive.SeriesEnd{}) {
		return nil
	}

	return &v.End
}

// writtenAfter is the janitor's own rule (finish.planKept): a plan written
// after the work ended is a re-plan, one written before is left over.
func writtenAfter(path string, t time.Time) bool {
	fi, err := os.Stat(path)

	return err == nil && !t.IsZero() && fi.ModTime().After(t)
}

// UnfinishedFix is what a refusal of an unfinished base suggests, by what
// held it back. flag is how the caller takes another base. Neither finish
// nor the janitor archives the plan of a task with no branch, so a leftover
// one is named for the user to archive.
func UnfinishedFix(v Verdict, id, flag string) string {
	switch v.held {
	case heldPlan:
		return fmt.Sprintf(
			"if %s's work merged, its plan is a leftover: archive it, or pass %s; otherwise start %s first",
			id,
			flag,
			id,
		)
	case heldOpen:
		return fmt.Sprintf("close %s once its work merged, or pass %s", id, flag)
	case heldNot, heldBranch, heldReplan, heldNothing:
	}

	return fmt.Sprintf("start %s first, or pass %s", id, flag)
}

// FinishedBaseNote is the line a finished base prints, flag being how it was
// named (After: or --after).
func FinishedBaseNote(flag, id string) string {
	return fmt.Sprintf("%s %s is finished, so the branch is based on the default branch", flag, id)
}

// BundleAfter is the After: line a task answers to: its body's, or for a
// bundle the one base its members name outside the bundle. A line naming
// another member orders work inside the branch; two bases cannot both be it.
func BundleAfter(ctx context.Context, tr Tracker, task ref.Ref, body string) (string, error) {
	if len(task.Riders()) == 0 {
		return hostops.AfterIn(body), nil
	}

	var line, base, from string

	for i, m := range task.MemberRefs() {
		text := body
		if i > 0 {
			info, err := tr.Info(ctx, m)
			if err != nil {
				return "", fmt.Errorf("reading %s for its After: line: %w", m.ID, err)
			}

			text = info.Body
		}

		l := hostops.AfterIn(text)
		if l == "" {
			continue
		}

		r, err := tr.Resolve(ctx, l)
		if err != nil {
			return "", fmt.Errorf("%s's body says After: %s: %w", m.ID, l, err)
		}

		id := r.Head().ID
		if slices.Contains(task.Members(), r.ID) || slices.Contains(task.Members(), id) {
			continue
		}

		switch {
		case base == "":
			line, base, from = l, id, m.ID
		case base != id:
			return "", fmt.Errorf("bundle %s has two bases: %s is After: %s and %s is After: %s; "+
				"a branch has one", task.Label(), from, base, m.ID, id)
		}
	}

	return line, nil
}
