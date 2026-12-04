package finish

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// Finish runs in the order the refusals need: every refusal before anything
// changes, the report before anything local goes, and the workspace close
// last, since on the self-close path the close ends this process.
func Finish(ctx context.Context, w io.Writer, in FinishInput) error {
	// read before the merge archives the series, which raises the count
	if in.Change == "" {
		in.Change = archive.ChangeOf(in.Storage.Reviews(in.Task.ID))
	}

	d, err := decideFinish(ctx, in)
	if gone := (goneError{}); errors.As(err, &gone) {
		return finishBranchless(ctx, w, in, gone)
	}

	if err != nil {
		return err
	}

	if d.close != nil {
		in.Close = d.close
	}

	errs := &cleanupErrs{landed: d.kind.landed()}

	l, err := land(ctx, w, in, d, errs)
	if err != nil {
		return err
	}

	err = cleanup(ctx, w, in, d, l, errs)

	// the branch goes after the report is written, so what went is known only now
	if in.Outcome != nil {
		in.Outcome.RemovedBranch = errs.removed || errs.deleted
		in.Outcome.RemovedWorktree = in.Outcome.RemovedWorktree && errs.removed
	}

	return err
}

// A checkoutPlace is where the task's branch is checked out, which decides
// what cleanup removes.
type checkoutPlace int

const (
	inWorktree     checkoutPlace = iota
	inMainCheckout               // main switches to the default branch, no worktree or workspace goes
	noWorktree                   // a finish that stopped halfway left only the branch
)

// finishDecision is everything decideFinish settled, once nothing can refuse.
type finishDecision struct {
	kind  landingKind
	place checkoutPlace
	name  string // the task's branch
	path  string // its checkout, "" with no worktree
	def   string // the local default branch
	pull  forge.PR
	spike string   // the spike report, "" for none
	dirty []string // a spike's uncommitted experiment
	// the task's workspace and main's; self is this process running in the task's
	ws, mainWS *agentctl.Workspace
	self       bool
	loreNote   string   // a failing lore check under lore_gate: warn
	close      []string // the riders the merge closes, once settleClose decided
	checked    string   // the head sha whose checks passed, which the merge is pinned to
	// own is where the task's own commits begin on a branch never pushed
	// (stack.OwnBase), "" for the whole branch
	own string
	// landedAt is the earlier landing of a branch with nothing to land, ""
	// when the task never landed
	landedAt string
}

// stays names what a failure before the removal keeps for the rerun.
func (d finishDecision) stays() string {
	if d.place == noWorktree {
		return "the branch stays"
	}

	return "the worktree and branch stay"
}

// decideFinish runs every refusal, so nothing has changed when one fires.
// A branch with no worktree and a merged PR completes a finish that stopped
// halfway; no branch at all returns the goneError for finishBranchless.
func decideFinish(ctx context.Context, in FinishInput) (finishDecision, error) {
	name, path, onMain, err := finishTarget(ctx, in)
	if gone := (goneError{}); errors.As(err, &gone) && gone.branch != "" {
		return decideGone(ctx, in, gone)
	}

	if err != nil {
		return finishDecision{}, err
	}

	d := finishDecision{name: name, path: path, place: inWorktree}
	if onMain {
		d.place = inMainCheckout
	}

	// a spike's worktree holds its experiment uncommitted, which the close
	// discards; main's tree may hold anything, so it stays refused
	d.spike = TaskSpike(path, in.Storage, in.Task.ID)

	switch {
	case in.Flags.Keep && d.spike == "":
		return d, fmt.Errorf("--keep keeps a spike's experiment, and %s has no spike report", in.Task.ID)
	case d.spike == "" || onMain:
		if err := refuseDirty(ctx, path); err != nil {
			return d, err
		}
	}

	wss, err := agents.Agents(in.Main).Workspaces(ctx)
	if err != nil {
		return d, err
	}

	if !onMain {
		d.ws, d.mainWS = worktree.WorkspaceAt(wss, path), worktree.WorkspaceAt(wss, in.Main)
		d.self = gitx.Inside(in.Cwd, path) || (d.ws != nil && in.Workspace != "" && in.Workspace == d.ws.ID)
	}

	if d.def, err = stack.LocalDefault(ctx, in.Main); err != nil {
		return d, err
	}

	d.pull, err = in.Host.BranchPR(ctx, name)

	unpushed, err := neverPushed(ctx, in, name, err)
	if err != nil {
		return d, err
	}

	if in.Flags.MergedOnly && (unpushed || d.pull.Status != forge.Merged) {
		return d, errNotMerged
	}

	if unpushed && d.spike == "" {
		if err := refuseLiveBase(ctx, in, d.name, d.def); err != nil {
			return d, err
		}
	}

	nothing, err := landsNothing(ctx, in, &d, unpushed)
	if err != nil {
		return d, err
	}

	// the question guards the merge. With the PR already merged, or nothing
	// to land, a finish typed in its own workspace has nothing left to
	// confirm. With no workspace to close, a shell inside the worktree still
	// loses it, so ask
	merged := (!unpushed && d.pull.Status == forge.Merged) || nothing
	if d.self && !in.Flags.Yes && merged && d.ws == nil {
		return d, fmt.Errorf("f10 finish %s would remove the worktree and branch this shell is in (%s): "+
			"run it from the main checkout, or pass --yes to remove them after the report", in.Task.ID, d.path)
	}

	if d.self && !in.Flags.Yes && !merged {
		return d, fmt.Errorf("f10 finish %s would close its own workspace (%s): "+
			"run it from the main checkout, or pass --yes to close this workspace after the report",
			in.Task.ID, cmp.Or(worktree.WorkspaceLabel(d.ws), name))
	}

	// a spike with a PR finishes the normal way, and its tree must be clean
	closeSpike := d.spike != "" && unpushed

	if d.spike != "" && !onMain {
		if !closeSpike {
			if err := refuseDirty(ctx, path); err != nil {
				return d, err
			}
		}

		if d.dirty, err = gitx.Status(ctx, path); err != nil {
			return d, err
		}
	}

	if in.Flags.Keep && !closeSpike {
		return d, fmt.Errorf("--keep keeps a spike's experiment, and %s has a PR: finish it the normal way", in.Task.ID)
	}

	var leave bool

	if !unpushed {
		if leave, err = in.leaveOpen(ctx, d.pull); err != nil {
			return d, err
		}
	}

	switch {
	case closeSpike:
		d.kind = landingSpike

		return d, nil
	case nothing:
		// nothing merges, so no lore gate, rider or check applies
		d.kind = landingNothing

		return d, nil
	case leave:
		d.kind = landingLeftOpen

		return d, refuseUnpushed(ctx, in.Main, name)
	case unpushed:
		d.kind = landingUnpushed
	default:
		d.kind = landingPull

		if err := refuseWorkPastMerge(ctx, in, d.def, name, d.pull); err != nil {
			return d, err
		}
	}

	// before anything leaves the machine: a block refuses with nothing changed
	if d.loreNote, err = checkLore(in, unpushed || d.pull.Status == forge.Open); err != nil {
		return d, err
	}

	if err := settleClose(in, &d, unpushed); err != nil {
		return d, err
	}

	// last, since it may wait on the host: every local refusal comes back first,
	// and the sha it pins the merge to is read as late as possible
	if d.kind == landingPull && d.pull.Status == forge.Open {
		d.checked, err = gateChecks(ctx, in, d.pull)
	}

	return d, err
}

// landsNothing reports a branch never pushed whose own commits add nothing
// to the default branch, and sets d.own and, when the task landed before,
// d.landedAt. Either way nothing merges: a task closed without code, or an
// empty attempt at one that already landed. The drive refuses the first
// (RefuseEmpty), since there it means the agent produced nothing. A spike's
// experiment is uncommitted, so a spike is never this case.
func landsNothing(ctx context.Context, in FinishInput, d *finishDecision, unpushed bool) (bool, error) {
	if !unpushed || d.spike != "" {
		return false, nil
	}

	// a default branch diverged from origin's is the landing's refusal to make
	base, err := LandingBase(ctx, in.Main, d.def)
	if err != nil {
		return false, nil //nolint:nilerr // the landing reports a base it cannot read
	}

	if d.own, err = stack.OwnBase(ctx, in.Main, d.name, base, in.Task.Members()); err != nil {
		return false, err
	}

	if !alreadyLanded(ctx, in.Main, d.own, base, "refs/heads/"+d.name) {
		return false, nil
	}

	if d.landedAt = landedBefore(ctx, in, base, d.name); d.landedAt != "" {
		return true, nil
	}

	if in.RefuseEmpty {
		return false, fmt.Errorf("%s adds nothing to %s: nothing of %s to land; "+
			"if the task closed without code, run f10 finish %s by hand to close it",
			d.name, d.def, in.Task.ID, ref.JoinSuffix(in.Task.ID, in.Suffix))
	}

	return true, nil
}

// refuseLiveBase stops a branch never pushed whose recorded base has not
// landed, as a PR stacked on another task's branch is stopped: merging it
// here would land the base's commits under this task.
func refuseLiveBase(ctx context.Context, in FinishInput, name, def string) error {
	after, sha, err := stack.RecordedLiveBase(ctx, in.Main, name, stack.LandedHeadVia(in.Host.Host))
	if err != nil || after == "" || sha == "" || after == def {
		return err
	}

	return fmt.Errorf("%s is built on %s, which has not landed: finish the task that branch belongs to first, "+
		"then finish %s", name, after, ref.JoinSuffix(in.Task.ID, in.Suffix))
}

// decideGone takes over a branch with no worktree only when its PR merged;
// anything else keeps the refusal, which guards branches start never made.
func decideGone(ctx context.Context, in FinishInput, gone goneError) (finishDecision, error) {
	p, err := in.Host.BranchPR(ctx, gone.branch)

	switch {
	case err != nil && !errors.Is(err, forge.ErrNotFound):
		// a host that did not answer is not a branch start never made
		return finishDecision{}, fmt.Errorf("reading the PR of %s, which has no worktree here: %w", gone.branch, err)
	case err != nil || p.Status != forge.Merged:
		return finishDecision{}, gone.err
	}

	def, err := stack.LocalDefault(ctx, in.Main)
	if err != nil {
		return finishDecision{}, err
	}

	if err := refuseWorkPastMerge(ctx, in, def, gone.branch, p); err != nil {
		return finishDecision{}, err
	}

	d := finishDecision{kind: landingGone, place: noWorktree, name: gone.branch, def: def, pull: p}

	err = settleClose(in, &d, false)

	return d, err
}

// refuseWorkPastMerge keeps a branch whose PR already merged from being
// deleted while it holds commits made after that merge's head. Deleting it
// would lose a follow-up made on a reused branch.
func refuseWorkPastMerge(ctx context.Context, in FinishInput, def, name string, p forge.PR) error {
	if p.Status != forge.Merged || p.HeadSHA == "" {
		return nil
	}

	tip := stack.RefSHA(ctx, in.Main, "refs/heads/"+name)
	if tip == "" {
		return nil
	}

	lost, err := stack.WorkPast(ctx, in.Main, def, tip, p.HeadSHA)
	if err != nil {
		return fmt.Errorf("reading what %s holds past %s: %w", name, p.URL, err)
	}

	if len(lost) == 0 {
		return nil
	}

	return fmt.Errorf("%s holds %d commit(s) past %s, which merged (first: %s %s), and finish would delete them: "+
		"ship them in a new PR (f10 start %s), or delete the branch yourself if they are not wanted",
		name, len(lost), p.URL, gitx.ShortSHA(lost[0].SHA), lost[0].Subject, ref.JoinSuffix(in.Task.ID, in.Suffix))
}

// settleClose decides which riders a bundle's merge closes: --close when
// given, else the PR body's keywords under FollowBody. Without either it
// refuses, naming the body's choice, so a person decides before the merge.
func settleClose(in FinishInput, d *finishDecision, unpushed bool) error {
	if len(in.Task.Riders()) == 0 || in.Close != nil {
		return nil
	}

	// a branch never pushed has no body, and on a tracker that is not the
	// host the body names no rider, so either way the riders stay open
	read := !unpushed && in.HostCloses

	body := []string{}
	if read {
		body = bodyCloses(d.pull.Body, in.Task.MemberRefs()[1:])
	}

	if in.FollowBody {
		d.close = body

		return nil
	}

	return RidersError{task: in.Task, body: body, read: read}
}

// cleanupErrs collects the failures after a merge: the merge has landed, so
// each step runs on. A rerun completes what failed only while the branch
// exists, so a failure before its removal keeps it. Before a landing (a
// spike's close, a PR left open) check returns the error and the run stops.
type cleanupErrs struct {
	landed bool
	failed []string // "<step>: <error>"
	// keep, when set, says what stays and why
	keep string
	// removed: the branch is gone, so a rerun reads the task as finished
	removed bool
	// deleted: a finish with no worktree left deleted the branch, which the
	// outcome reports without changing what a failure tells the user
	deleted bool
}

// check returns err before a landing, and collects it after, under step
// unless the error names its step itself (step "").
func (a *cleanupErrs) check(step string, err error) error {
	if err == nil || !a.landed {
		return err
	}

	if step != "" {
		err = fmt.Errorf("%s failed: %w", step, err)
	}

	a.failed = append(a.failed, err.Error())

	return nil
}

func (a *cleanupErrs) done(id, ended string) error {
	if len(a.failed) == 0 {
		return nil
	}

	msg := ended + ", but " + strings.Join(a.failed, "; ")
	if a.keep != "" {
		msg += "; " + a.keep
	}

	if a.removed {
		return fmt.Errorf("%s: the task is finished, so settle what failed by hand", msg)
	}

	return fmt.Errorf("%s: rerun f10 finish %s to complete", msg, id)
}

// appendClosed adds the riders the merge closed; a tracker that is not the
// host closes nothing on merge.
func appendClosed(rows []render.Fact, in FinishInput, unpushed bool) []render.Fact {
	if len(in.Close) == 0 || !in.HostCloses || unpushed {
		return rows
	}

	return append(rows, render.Fact{Label: "closed", Value: strings.Join(in.Close, ", ")})
}

func (in FinishInput) step(action string) {
	if in.Progress != nil {
		in.Progress(action)
	}
}

func (in FinishInput) sweepNow(ctx context.Context) {
	if in.Sweep != nil {
		in.Sweep(ctx)
	}
}

// switchMain ends a finish on the main checkout; each error names what
// already happened to the PR (ended) and what is left to do by hand.
func switchMain(ctx context.Context, main, def, branch, kept string) error {
	if err := gitx.Switch(ctx, main, def); err != nil {
		return fmt.Errorf("switching the main checkout to %s failed: %w", def, err)
	}

	if kept != "" {
		if err := keepBranch(ctx, main, branch, kept); err != nil {
			return fmt.Errorf("main is on %s, and %w", def, err)
		}

		return nil
	}

	if err := gitx.DeleteBranch(ctx, main, branch); err != nil {
		return fmt.Errorf("main is on %s, and deleting %s failed (git branch -D %s): %w",
			def, branch, branch, err)
	}

	return nil
}

// leaveOpen reports whether finish leaves the PR as it is. A merged PR always
// takes the full path; someone else's open one, with neither flag, is a
// refusal that changes nothing; a closed one is left only with --local.
func (in FinishInput) leaveOpen(ctx context.Context, p forge.PR) (bool, error) {
	switch {
	case p.Status == forge.Merged:
		return false, nil
	case in.Flags.LeaveOpen:
		return true, nil
	case in.Flags.Merge || p.Status != forge.Open:
		return false, nil
	}

	// only a request proven someone else's is refused
	owner, err := in.Host.Owner(ctx, p)
	if err != nil {
		return false, fmt.Errorf("telling whose PR %s is: %w", p.URL, err)
	}

	if owner == forge.OwnerOther {
		return false, ForeignPullError{URL: p.URL, Author: p.Author}
	}

	return false, nil
}

// refuseUnpushed stops a cleanup that leaves the PR open while the branch
// has commits origin's copy lacks: deleting the branch would lose them.
func refuseUnpushed(ctx context.Context, main, branch string) error {
	pushed, err := gitx.IsAncestor(ctx, main, "refs/heads/"+branch, "refs/remotes/origin/"+branch)
	if err != nil {
		return fmt.Errorf("could not tell whether origin/%s has every commit of %s: %w", branch, branch, err)
	}

	if pushed {
		return nil
	}

	return fmt.Errorf("%s has commits origin/%s does not: push or drop them first, "+
		"since leaving the PR open deletes the local branch", branch, branch)
}

// finishTarget is the task's branch and the checkout holding it, main's or a
// worktree's. A branch checked out nowhere is a refusal: finish cleans up
// only what start made.
func finishTarget(ctx context.Context, in FinishInput) (string, string, bool, error) {
	name, path, err := in.Branch, "", error(nil)
	if name == "" {
		name, path, err = stack.TaskCheckout(ctx, in.Main, in.Driver, in.Task, in.Suffix)
	} else if wts, werr := gitx.Worktrees(ctx, in.Main); werr != nil {
		err = werr
	} else {
		path = stack.WorktreeOf(wts, name)
	}

	switch {
	case err != nil:
		return "", "", false, err
	case name == "":
		return "", "", false, goneError{fmt.Errorf("%s has no branch here: nothing to finish", in.Task.ID), ""}
	case path == "":
		return "", "", false, goneError{
			fmt.Errorf("branch %s has no worktree here: finish removes only what start created", name),
			name,
		}
	}

	return name, path, gitx.SamePath(path, in.Main), nil
}

// refuseDirty has no --force: the work is the user's to commit or drop.
func refuseDirty(ctx context.Context, path string) error {
	lines, err := gitx.Status(ctx, path)
	if err != nil {
		return err
	}

	if len(lines) == 0 {
		return nil
	}

	var b strings.Builder

	fmt.Fprintf(&b, "worktree %s has uncommitted changes, commit or discard them first:", path)

	for _, l := range lines {
		b.WriteString("\n  " + l)
	}

	return errors.New(b.String())
}
