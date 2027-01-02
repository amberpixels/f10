package finish

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
)

// A WontDo is why a task closes without landing. Empty is a normal finish.
type WontDo string

const (
	WontDoPlain      WontDo = "wont-do"
	WontDoDuplicate  WontDo = "duplicate"
	WontDoSuperseded WontDo = "superseded"
)

// WontDoReasons is every reason, as the command takes them.
var WontDoReasons = []WontDo{WontDoPlain, WontDoDuplicate, WontDoSuperseded}

// ParseWontDo reads a reason word. An empty word stays a normal finish.
func ParseWontDo(s string) (WontDo, error) {
	r := WontDo(strings.ToLower(strings.TrimSpace(s)))
	if r == "" || slices.Contains(WontDoReasons, r) {
		return r, nil
	}

	return "", fmt.Errorf("--wont-do takes no reason %q: it is one of wont-do, duplicate or superseded", s)
}

// NeedsOther: a duplicate or superseded close names the task that replaces it.
func (r WontDo) NeedsOther() bool { return r == WontDoDuplicate || r == WontDoSuperseded }

func (r WontDo) moment() taskstatus.Moment {
	switch r {
	case WontDoDuplicate:
		return taskstatus.Duplicate
	case WontDoSuperseded:
		return taskstatus.Superseded
	case WontDoPlain:
	}

	return taskstatus.Dropped
}

// phrase is the reason in words, with the other task where it takes one.
func (r WontDo) phrase(other string) string {
	switch r {
	case WontDoDuplicate:
		return "duplicate of " + other
	case WontDoSuperseded:
		return "superseded by " + other
	case WontDoPlain:
	}

	return "won't do"
}

// otherName is the other task as the tracker links it: #n on the host's
// issues, else its id.
func (in FinishInput) otherName() string {
	if in.HostCloses && in.Other.Number != "" {
		return "#" + in.Other.Number
	}

	return in.Other.ID
}

// prComment and taskComment leave the machine, so they name only the reason.
func (in FinishInput) prComment() string {
	return "Closed without merging: " + in.Flags.WontDo.phrase(in.otherName()) + "."
}

func (in FinishInput) taskComment() string {
	return "Closed as " + in.Flags.WontDo.phrase(in.otherName()) + "."
}

// classifyWontDo settles an abandon. It refuses a merged PR and an earlier
// landing, because nothing was abandoned, and a spike, which closes on a plain
// finish. It also refuses what would carry the abandoned commits on: someone
// else's PR, and requests or local branches built on the task's branch.
func classifyWontDo(f finishFacts, in FinishInput, d *finishDecision, id string) error {
	plain := nextaction.Finish.For(f.ed, id)

	switch {
	case f.spike != "":
		return fmt.Errorf("--wont-do abandons a task's work, and %s is a spike: %s closes it without a merge",
			in.Task.ID, plain)
	case f.unpushed && f.baseErr != nil:
		return f.baseErr
	case f.unpushed && f.landedAt != "":
		return fmt.Errorf("%s landed before (%s), so it was not abandoned: finish it with %s",
			in.Task.ID, gitx.ShortSHA(f.landedAt), plain)
	case f.unpushed:
	case f.pull.Status == forge.Merged:
		return fmt.Errorf("%s merged, so nothing was abandoned: finish it with %s", f.pull.URL, plain)
	case f.pull.Status == forge.Open && f.ownerErr != nil:
		return fmt.Errorf("telling whose PR %s is: %w", f.pull.URL, f.ownerErr)
	case f.pull.Status == forge.Open && f.owner == forge.OwnerOther:
		return fmt.Errorf("%s was opened by %s, and --wont-do closes only your own PR: "+
			"run %s --local to clean up here and leave it to its author", f.pull.URL, f.pull.Author, plain)
	case f.stackErr != nil:
		return fmt.Errorf("listing the requests based on %s: %w", f.name, f.stackErr)
	case len(f.stacked) > 0:
		return fmt.Errorf("%s has requests built on it (%s), which still carry its commits: "+
			"retarget or close them first, then finish again", f.name, strings.Join(f.stacked, ", "))
	case f.dependErr != nil:
		return fmt.Errorf("reading which branches depend on %s: %w", f.name, f.dependErr)
	case len(f.dependents) > 0:
		return fmt.Errorf("%s has branches started on it (%s), which still carry its commits: "+
			"rebase them off it (git rebase --onto %s %s <branch>) or finish them first, then finish again",
			f.name, strings.Join(f.dependents, ", "), f.def, f.name)
	}

	d.kind = landingWontDo
	d.pushed = !f.unpushed
	d.empty = f.empty

	return nil
}

// decideNeverStarted settles a won't-do of a task with no branch here. Work
// that exists elsewhere is refused by name, so nothing is abandoned unseen.
// An archived plan reads as finished unless the tracker states the task open.
func decideNeverStarted(ctx context.Context, in FinishInput, gone goneError) (finishDecision, error) {
	if in.Storage.PlanArchived(in.Task.ID) && !in.openOnTracker(ctx, in.Task) {
		return finishDecision{}, gone
	}

	if err := refuseWorkElsewhere(ctx, in); err != nil {
		return finishDecision{}, err
	}

	if in.nothingToClose(ctx) {
		return finishDecision{}, fmt.Errorf("%s is closed on the tracker already, and has no branch or plan here: "+
			"nothing to close", in.Task.ID)
	}

	d := finishDecision{kind: landingWontDo, place: noBranch, empty: true}

	var choices []error
	if c := settleParent(ctx, in, &d); c != nil {
		choices = append(choices, c)
	}

	if in.peek != nil {
		return d, in.peek.take(ctx, in, d, choices)
	}

	return d, choicesError(edition.From(ctx), in.Task.ID, choices)
}

// nothingToClose: every member is closed and none has a live plan. Going on
// would only record a done task as one nobody will do.
func (in FinishInput) nothingToClose(ctx context.Context) bool {
	return !slices.ContainsFunc(in.Task.MemberRefs(), func(m ref.Ref) bool {
		return in.Storage.PlanLive(m.ID) || !in.closedOnTracker(ctx, m)
	})
}

// openOnTracker reports the tracker stating the task open. No answer is no.
func (in FinishInput) openOnTracker(ctx context.Context, task ref.Ref) bool {
	if in.Open == nil {
		return false
	}

	open, err := in.Open(ctx, task)

	return err == nil && open
}

// refuseWorkElsewhere is classifyWontDo's refusals for a task with no branch
// here. A plain finish has nothing to finish there, so none of them names it.
func refuseWorkElsewhere(ctx context.Context, in FinishInput) error {
	id := in.Task.ID

	if spike := TaskSpike(in.Main, in.Storage, id); spike != "" {
		return fmt.Errorf("--wont-do abandons a task's work, and %s is a spike with a report (%s): "+
			"close it on the tracker by hand", id, spike)
	}

	// a branch pushed from another machine is known only after a fetch
	if err := (&stack.FetchOnce{}).Fetch(ctx, in.Main); err != nil {
		return fmt.Errorf("telling whether origin has a branch of %s: %w", id, err)
	}

	if err := refuseBranchElsewhere(ctx, in); err != nil {
		return err
	}

	if err := refuseOpenRequest(ctx, in); err != nil {
		return err
	}

	def, err := stack.LocalDefault(ctx, in.Main)
	if err != nil {
		return err
	}

	// both copies, since either may be behind the other
	for _, base := range []string{"refs/heads/" + def, "refs/remotes/origin/" + def} {
		if sha := landedBefore(ctx, in, base, id); sha != "" {
			return fmt.Errorf("%s landed before (%s), so it was not abandoned: close it on the tracker by hand",
				id, gitx.ShortSHA(sha))
		}
	}

	_, err = doneSubtasks(ctx, in)

	return err
}

// refuseBranchElsewhere names a branch that holds a member's work: one only
// origin has, a bundle the member rides in, or another attempt than the one
// the suffix named.
func refuseBranchElsewhere(ctx context.Context, in FinishInput) error {
	x, err := stack.LoadBranchIndex(ctx, in.Main)
	if err != nil {
		return err
	}

	for _, m := range in.Task.Members() {
		branch, err := x.Any(ctx, m)
		if err != nil {
			return err
		}

		if branch == "" {
			if branch, err = x.OnOrigin(ctx, m); err != nil {
				return err
			}
		}

		switch {
		case branch == "":
		case strings.HasPrefix(branch, "origin/"):
			return fmt.Errorf("%s has work on %s, which has no branch here: bring it here with %s and finish again, "+
				"or delete it on origin (git remote prune origin drops a copy origin no longer has)",
				m, branch, nextaction.Start.For(edition.From(ctx), m))
		default:
			return fmt.Errorf("%s has no branch for this attempt, and %s is one of another: name that attempt",
				ref.JoinSuffix(m, in.Suffix), branch)
		}
	}

	return nil
}

// refuseOpenRequest names an open request that delivers a member, whoever
// opened it. Another person's may carry the task only in its closing line.
func refuseOpenRequest(ctx context.Context, in FinishInput) error {
	if in.Host.Local || in.Host.Name == "" {
		return nil
	}

	prs, err := in.Host.OpenRequests(ctx)
	if err != nil {
		return fmt.Errorf("telling whether an open request delivers %s: %w", in.Task.ID, err)
	}

	for _, p := range prs {
		delivers := bundle.Delivers(prefixOf(in), p)

		for _, m := range in.Task.MemberRefs() {
			named := slices.ContainsFunc(delivers, func(id string) bool { return strings.EqualFold(id, m.ID) })
			if named || (in.HostCloses && m.Number != "" && forge.Closes(p.Body, m.Number)) {
				return fmt.Errorf("%s is open and delivers %s: close it first, then finish again", p.URL, m.ID)
			}
		}
	}

	return nil
}

// landWontDo closes the open PR with the reason and deletes the branch on
// origin. Nothing depends on the branch, since classifyWontDo refused that.
// The tracker closes after (settleWontDo), as every outcome's does. With no
// branch that close is all there is, so it runs here, where a failure stops
// the finish before the plan is archived and the finish recorded.
func landWontDo(ctx context.Context, w io.Writer, in FinishInput, d finishDecision) (landing, error) {
	l := landing{ended: in.Task.ID + " closed as " + in.Flags.WontDo.phrase(in.Other.ID)}
	l.rows = []render.Fact{render.TaskFact(ctx, w, in.Main, in.Task.Label())}

	if d.place == noBranch {
		notes, err := settleWontDo(ctx, in)
		if err != nil {
			return l, fmt.Errorf("%w: nothing is archived or recorded, so rerun the same command to complete", err)
		}

		l.notes = notes

		return l, nil
	}

	if d.pull.Status == forge.Open {
		in.step("closing " + d.pull.URL)

		if err := in.Host.ClosePR(ctx, d.pull, in.prComment()); err != nil {
			return l, fmt.Errorf("closing %s: %w", d.pull.URL, err)
		}

		l.ended = d.pull.URL + " closed unmerged"
		l.notes = append(l.notes, d.pull.URL+" closed unmerged, with the reason in a comment")
	}

	if d.pull.URL != "" {
		l.rows = append(l.rows, render.Fact{Label: "pr", Value: d.pull.URL, URL: true})
	}

	if d.pushed {
		if err := in.Host.DeleteBranch(ctx, d.name); err != nil {
			l.notes = append(l.notes, fmt.Sprintf("deleting origin/%s failed: %v", d.name, err))
		}

		if err := gitx.DeleteRemoteRef(ctx, in.Main, d.name); err != nil {
			l.notes = append(l.notes, fmt.Sprintf("origin/%s's local copy stays: %v", d.name, err))
		}
	} else if !d.empty {
		tip := gitx.Out(ctx, in.Main, "rev-parse", "--short", "refs/heads/"+d.name)
		l.notes = append(l.notes, fmt.Sprintf("%s is discarded, nothing merged; git branch %s %s brings it back",
			d.name, d.name, tip))
	}

	return l, nil
}

// settleWontDo closes every member still open, riders included, because the
// whole change is abandoned. Each gets a comment with the reason, then the
// reason's status. A tracker with no word for it keeps the comment and a note.
// A close that failed is in the notes and in the error.
func settleWontDo(ctx context.Context, in FinishInput) ([]string, error) {
	var (
		notes  []string
		open   []ref.Ref
		failed []error
	)

	fail := func(id string, err error) {
		err = fmt.Errorf("closing %s failed: %w", id, err)
		notes, failed = append(notes, err.Error()), append(failed, err)
	}

	for _, m := range in.Task.MemberRefs() {
		switch {
		case m.Transient():
			if in.CloseTransient != nil {
				if err := in.CloseTransient(ctx, m); err != nil {
					fail(m.ID, err)
				}
			}
		case !in.closedOnTracker(ctx, m):
			open = append(open, m)
		}
	}

	for _, m := range open {
		if in.Comment == nil {
			break
		}

		if err := in.Comment(ctx, m, in.taskComment()); err != nil {
			notes = append(notes, "commenting on "+m.ID+" failed: "+err.Error())
		}
	}

	if len(open) == 0 {
		return notes, errors.Join(failed...)
	}

	if in.Move == nil {
		return append(notes, "the tracker takes no status from "+edition.From(ctx).CLI()+
			" here: close "+strings.Join(refIDs(open), ", ")+" there"), errors.Join(failed...)
	}

	moved, left, errs := taskstatus.MoveAll(ctx, open, in.Flags.WontDo.moment(), in.Move)
	for _, m := range left {
		if err := errs[m.ID]; err != nil {
			fail(m.ID, err)
		}
	}

	if len(moved) > 0 {
		notes = append(notes, "closed "+strings.Join(refIDs(moved), ", ")+" on the tracker as "+
			in.Flags.WontDo.phrase(in.Other.ID))
	}

	if len(left) > 0 {
		notes = append(notes, "the tracker has no status for "+string(in.Flags.WontDo.moment())+
			": close "+strings.Join(refIDs(left), ", ")+" there")
	}

	return notes, errors.Join(failed...)
}

// markArchivedPlan puts why the task was never built under the archived
// plan's title, so a reader of the archive does not take it for shipped work.
func markArchivedPlan(path string, in FinishInput, at time.Time) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	line := fmt.Sprintf("Closed: %s, not built (%s)\n", in.Flags.WontDo.phrase(in.Other.ID), at.Format(time.DateOnly))
	text := string(data)

	head, rest, ok := strings.Cut(text, "\n")
	if ok && strings.HasPrefix(head, "# ") {
		text = head + "\n\n" + line + rest
	} else {
		text = line + "\n" + text
	}

	return os.WriteFile(path, []byte(text), 0o600) //nolint:gosec // the archive path finish itself chose
}
