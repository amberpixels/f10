package finish

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/regression"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// neverPushed proves a branch has no request, no copy on origin and no
// upstream before finish merges it here: an upstream origin lacks may be a
// request merged there that the host no longer lists (glab lists open only).
func neverPushed(ctx context.Context, in FinishInput, branch string, pullErr error) (bool, error) {
	if pullErr == nil {
		return false, nil
	}

	if !errors.Is(pullErr, forge.ErrNotFound) {
		return false, pullErr
	}

	if in.Flags.LeaveOpen {
		return false, fmt.Errorf("--local leaves a PR open, and %s has none: finish it without --local", branch)
	}

	pushed, err := gitx.RemoteBranchExists(ctx, in.Main, branch)
	if err != nil {
		return false, err
	}

	switch why, err := gitx.PushedSign(ctx, in.Main, branch, pushed); {
	case err != nil:
		return false, err
	case why == gitx.SignOrigin:
		return false, fmt.Errorf("%w: origin has %s with no PR: open one, or delete origin's copy to merge it here",
			pullErr, branch)
	case why == gitx.SignUpstream:
		return false, fmt.Errorf("%w: %s tracks a branch origin no longer has; if its request merged on the host, "+
			"finish it by hand", pullErr, branch)
	}

	return true, nil
}

// LandingBase is the local default branch, or origin's copy when the local
// one is only behind it, so origin's commits are never folded into the merge.
func LandingBase(ctx context.Context, dir, def string) (string, error) {
	local, err := gitx.Ref(ctx, dir, "refs/heads/"+def)
	if err != nil {
		return "", err
	}

	if local == "" {
		return "", fmt.Errorf("cannot read %s here", def)
	}

	sha, _, err := stack.DefaultTip(ctx, dir, def, stack.DivergeFail)

	return sha, err
}

// landUnpushed builds the merge in memory on LandingBase so no checkout is
// touched, then moves the default branch. Only own..branch lands (own ""
// lands the whole branch). A conflict, or a rebase that is not a
// fast-forward, is left to a catchup. The last note says whether the commit
// closes the task or the tracker must.
func landUnpushed(ctx context.Context, in FinishInput, branch, def, own string) (string, []string, error) {
	defRef, head := "refs/heads/"+def, "refs/heads/"+branch
	// old is the compare-and-swap value the ref moves from: an unread one
	// would move it unchecked
	old, err := gitx.Ref(ctx, in.Main, defRef)
	if err != nil {
		return "", nil, err
	}

	base, err := LandingBase(ctx, in.Main, def)
	if err != nil {
		return "", nil, err
	}

	tip, err := gitx.Ref(ctx, in.Main, head)
	if err != nil {
		return "", nil, err
	}

	if tip == "" {
		return "", nil, fmt.Errorf("cannot read %s here", branch)
	}

	tree, err := gitx.MergeTreeFrom(ctx, in.Main, own, base, head)
	if err != nil {
		return "", nil, fmt.Errorf(
			"%s conflicts with %s: run "+nextaction.Catchup.For(
				edition.From(ctx),
				"",
			)+" in its worktree, then finish again",
			branch,
			def,
		)
	}

	notes := []string{fmt.Sprintf("%s was never pushed: merged into %s here, nothing pushed", branch, def)}

	// decideFinish takes every branch that adds nothing as nothing to land,
	// so an empty merge here means base moved since: never report its tip as ours
	if tree == gitx.Out(ctx, in.Main, "rev-parse", base+"^{tree}") {
		return "", nil, fmt.Errorf("%s adds nothing to %s now: finish %s again", branch, def,
			ref.JoinSuffix(in.Task.ID, in.Suffix))
	}

	method, note, err := in.Host.MergeMethod(ctx, in.Method)
	if err != nil {
		return "", nil, err
	}

	// only a squash lands part of a branch: a fast-forward or a merge commit
	// would carry the other task's commits before own into the history
	if own != "" && method != "--squash" {
		onBase, err := gitx.IsAncestor(ctx, in.Main, own, base)
		if err != nil {
			return "", nil, err
		}

		if !onBase {
			return "", nil, fmt.Errorf("%s starts on another task's commits (up to %s), which a %s would land too: "+
				"run "+nextaction.Catchup.For(edition.From(ctx), "")+" in its worktree, then finish again", branch, gitx.ShortSHA(own), strings.TrimPrefix(method, "--"))
		}
	}

	notes = textx.AppendNote(notes, note)

	var sha string

	closing := closingLines(in)

	switch method {
	case "--rebase":
		ff, err := gitx.IsAncestor(ctx, in.Main, base, head)
		if err != nil {
			return "", nil, err
		}

		if !ff {
			return "", nil, fmt.Errorf("%s is behind %s, and a rebase lands only a fast-forward here: "+
				"run "+nextaction.Catchup.For(edition.From(ctx), "")+" in its worktree, then finish again", branch, def)
		}

		sha, closing = tip, ""
	case "--squash":
		message := squashMessage(ctx, in, cmp.Or(own, base), head)
		sha, err = gitx.CommitTree(ctx, in.Main, tree, []string{base}, message...)
	default: // --merge, or glab's plain merge
		sha, err = gitx.CommitTree(ctx, in.Main, tree, []string{base, tip},
			paragraphs("Merge branch '"+branch+"'", cmp.Or(mergeBody(in, closing, method), closing))...)
	}

	if err != nil {
		return "", nil, fmt.Errorf("merging %s into %s: %w", branch, def, err)
	}

	if gitx.CurrentBranch(ctx, in.Main) == def {
		_, err = gitx.Exec(ctx, in.Main, "merge", "--ff-only", sha)
	} else {
		err = gitx.UpdateRef(ctx, in.Main, defRef, sha, old)
	}

	if err != nil {
		return "", nil, fmt.Errorf("moving %s to the merge %s: %w", def, sha, err)
	}

	// with no closing line settleTracker closes it or names it to close. A
	// rebase on the host writes none, and closing the issue before the
	// default branch reaches origin is not finish's to do
	if closing == "" {
		if in.HostCloses {
			notes = append(notes, unclosedNote(in))
		}

		return sha, notes, nil
	}

	return sha, append(notes, closesOnPush(in, def)), nil
}

// landedBefore is the newest earlier landing of this task in base
// (regression.TaskLandings), "" for none: a commit naming it by subject,
// Task: trailer or closing line, or the merge's own subject.
func landedBefore(ctx context.Context, in FinishInput, base, branch string) string {
	lines := []string{"Merge branch '" + branch + "'"}
	if closing := closingLines(in); closing != "" {
		lines = append(lines, strings.Split(closing, "\n")...)
	}

	prefix := in.Task.ID[:max(strings.LastIndexByte(in.Task.ID, '-'), 0)]

	found := regression.TaskLandings(ctx, in.Main, base, regression.LandingQuery{
		Prefix: prefix, IDs: map[string]bool{strings.ToUpper(in.Task.ID): true}, Lines: lines,
	})
	if len(found) == 0 {
		return ""
	}

	return found[0].SHA
}

func closesOnPush(in FinishInput, def string) string {
	return strings.Join(closedIDs(in), ", ") + " closes when " + def + " reaches origin"
}

// alreadyLanded reports every change of own..head already in base (own ""
// is head's whole range): the case finish lands nothing for. A conflict is
// not landed.
func alreadyLanded(ctx context.Context, dir, own, base, head string) bool {
	tree, err := gitx.MergeTreeFrom(ctx, dir, own, base, head)

	return err == nil && tree == gitx.Out(ctx, dir, "rev-parse", base+"^{tree}")
}

// squashMessage shapes the commit as a PR squash would: the task and title
// as subject, the branch's subjects as body, and the trailers with traces on.
func squashMessage(ctx context.Context, in FinishInput, base, head string) []string {
	subjects := strings.Split(gitx.Out(ctx, in.Main, "log", "--reverse", "--format=%s", base+".."+head), "\n")
	subject := subjects[0]

	if in.Title != nil {
		if title, err := in.Title(ctx); err == nil && title != "" {
			subject = in.Task.Label() + ": " + title

			// a transient's id stays out of a subject, which people read
			if in.Task.Transient() {
				subject = title
			}
		}
	}

	var list string
	if len(subjects) > 1 {
		list = "- " + strings.Join(subjects, "\n- ")
	}

	description := strings.Join(paragraphs(list, closingLines(in)), "\n\n")

	return paragraphs(subject, cmp.Or(mergeBody(in, description, "--squash"), description))
}

func paragraphs(parts ...string) []string {
	var out []string

	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}

	return out
}

// unclosedNote: no request closes a locally merged task, so the tracker must.
func unclosedNote(in FinishInput) string {
	return "no PR closes " + strings.Join(closedIDs(in), ", ") + ": close it on the tracker"
}

func closedIDs(in FinishInput) []string {
	return append([]string{in.Task.ID}, in.Close...)
}

// closingLines closes the lead and the riders --close names once the commit
// reaches origin's default branch; written whatever traces says, since it is
// the task's own reference. Other trackers, a driver's included, are not
// closed by a commit, as on the PR path.
func closingLines(in FinishInput) string {
	if !in.HostCloses {
		return ""
	}

	var lines []string

	for _, m := range in.Task.MemberRefs() {
		// a transient task has no issue for a commit to close
		if (m.ID == in.Task.ID || slices.Contains(in.Close, m.ID)) && !m.Transient() {
			lines = append(lines, forge.ClosingLine(m.Number))
		}
	}

	return strings.Join(lines, "\n")
}
