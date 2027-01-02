package finish

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/stack"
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

	if d.task.ID != "" {
		in.Task = d.task
	}

	// every refusal has passed, so the record may now name what the host knows
	if note := recordMembers(ctx, in, d); note != "" {
		d.syncNote = note
	}

	if d.absorbed != "" {
		d.shipsWith = joinBase(ctx, in.Main, prefixOf(in), d.absorbed, in.Task.Members())
	}

	// a won't-do closes the PR before cleanup, so past it cleanup runs on too
	errs := &cleanupErrs{ed: edition.From(ctx), landed: d.kind.landed() || d.kind == landingWontDo}

	l, err := land(ctx, w, in, d, errs)
	if err != nil {
		return err
	}

	// asked twice below, and it may read the tracker
	closes := sync.OnceValue(func() bool { return leadCloses(ctx, in, d) })

	recordFinish(ctx, in, d, closes)

	if d.textNote != "" {
		l.notes = append(l.notes, d.textNote)
	}

	if d.syncNote != "" {
		l.notes = append(l.notes, d.syncNote)
	}

	l.notes = append(l.notes, settleTracker(ctx, in, d)...)
	l.parents = parentOutcome(ctx, in, d, closes)
	l.notes = append(l.notes, l.parents.notes...)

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
	noBranch                     // a won't-do of a task nobody started: no branch, no checkout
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
	textNote   string   // a description behind the head that the merge took anyway
	close      []string // the riders the merge closes, once settleClose decided
	checked    string   // the head sha whose checks passed, which the merge is pinned to
	// own is where the task's own commits begin on a branch never pushed
	// (stack.OwnBase), "" for the whole branch
	own string
	// landedAt is the earlier landing of a branch with nothing to land, ""
	// when the task never landed
	landedAt string
	others   []string // the task's other local branches (planKept)
	// task is the task with every member the host knows, the zero Ref where
	// no sync ran. members are the absorbed members' own requests
	task     ref.Ref
	members  map[string]forge.PR
	added    []string // the members the branch's record still lacks
	syncNote string
	// absorbed is the branch that ships the task, "" for work that landed:
	// its own request merged into it, so this finish only cleans up.
	// shipsWith is that branch's lead, where the branch is here
	absorbed, shipsWith string
	// parent is the parent this finish delivers, nil for none. parentNote
	// says why that could not be told
	parent     *deliveredParent
	parentNote string
	// for a won't-do: the branch reached origin, and it adds nothing
	pushed, empty bool
}

// stays names what a failure before the removal keeps for the rerun.
func (d finishDecision) stays() string {
	switch d.place {
	case noWorktree:
		return "the branch stays"
	case noBranch:
		return "the task's batch records and questions stay"
	case inWorktree, inMainCheckout:
	}

	return "the worktree and branch stay"
}

// decideFinish returns every refusal before any choice, and every choice
// before the checks, which may wait on the host. A branch with no worktree
// goes to decideGone. No branch at all is finishBranchless's goneError, or
// decideNeverStarted for a won't-do.
func decideFinish(ctx context.Context, in FinishInput) (finishDecision, error) {
	f, err := gatherFacts(ctx, in)
	if gone := (goneError{}); errors.As(err, &gone) && gone.branch != "" {
		return decideGone(ctx, in, gone)
	} else if errors.As(err, &gone) && in.Flags.WontDo != "" {
		return decideNeverStarted(ctx, in, gone)
	}

	if err != nil {
		return finishDecision{}, err
	}

	// the riders question below asks about every member the host knows
	if f.task.ID != "" {
		in.Task = f.task
	}

	d, choices, err := classify(f, in)
	if err != nil {
		return d, err
	}

	if c := settleParent(ctx, in, &d); c != nil {
		choices = append(choices, c)
	}

	if in.peek != nil {
		return d, in.peek.take(ctx, in, d, choices)
	}

	if err := choicesError(edition.From(ctx), in.Task.ID, choices); err != nil {
		return d, err
	}

	if err := confirmTip(ctx, in, d); err != nil {
		return d, err
	}

	// last, since it may wait on the host: the sha it pins the merge to is
	// read as late as possible
	if d.kind == landingPull && d.pull.Status == forge.Open {
		d.checked, err = gateChecks(ctx, in, d.pull)
	}

	return d, err
}

// wouldLand reports a decision that merges an open PR or lands a branch
// never pushed, which is what a project where only a person merges refuses.
func (d finishDecision) wouldLand() bool {
	return d.kind == landingUnpushed || (d.kind == landingPull && d.pull.Status == forge.Open)
}

// refuseLiveBase stops a branch never pushed whose recorded base has not
// landed, as a stacked PR is stopped. Merging it here would land the base's
// commits under this task.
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

	if p.Base != "" && p.Base != def {
		if d.absorbed, err = absorbedInto(ctx, in.Host, in.Main, prefixOf(in), def, p); err != nil {
			return finishDecision{}, fmt.Errorf(
				"telling whether %s, which %s merged into, has landed: %w",
				p.Base,
				p.URL,
				err,
			)
		}
	}

	var choices []error
	if err := settleClose(in, &d, false); err != nil {
		choices = append(choices, err)
	}

	if c := settleParent(ctx, in, &d); c != nil {
		choices = append(choices, c)
	}

	if in.peek != nil {
		return d, in.peek.take(ctx, in, d, choices)
	}

	return d, choicesError(edition.From(ctx), in.Task.ID, choices)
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
		"ship them in a new PR (%s), or delete the branch yourself if they are not wanted",
		name, len(lost), p.URL, gitx.ShortSHA(lost[0].SHA), lost[0].Subject,
		nextaction.Start.For(edition.From(ctx), ref.JoinSuffix(in.Task.ID, in.Suffix)))
}

// settleClose decides which riders a bundle's merge closes: --close when
// given, else the PR body's keywords for a caller that follows the body.
// Without either it asks, naming the body's choice, so a person decides
// before the merge.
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

		// a task absorbed after the description was last written has no line
		// there: its own request says whether the work delivers it
		for _, m := range in.Task.MemberRefs()[1:] {
			own, absorbed := d.members[m.ID]
			named := forge.Closes(d.pull.Body, m.Number) || forge.CloseAgain(d.pull.Body, m.Number) != d.pull.Body

			if absorbed && !named && forge.Closes(own.Body, m.Number) {
				body = append(body, m.ID)
			}
		}
	}

	if in.Caller.followBody() {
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
	ed     edition.Edition // the caller's, which names the rerun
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

	return fmt.Errorf("%s: rerun %s to complete", msg, nextaction.Finish.For(a.ed, id))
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

// The parts of a finish its caller hears begin, apart from the text of a step.
const (
	PhaseMerge   = "merge"
	PhaseCleanup = "cleanup"
)

func (in FinishInput) phase(name string) {
	if in.Phase != nil {
		in.Phase(name)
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
