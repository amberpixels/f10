package drive

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// readyToMerge brings the branch to where it merges cleanly, or says why not.
// A pushed branch is tried as origin's copy against origin's default branch,
// since the host merges that; one origin lacks against the local default,
// since finish merges it here.
func (in *DriveInput) readyToMerge(ctx context.Context, r *DriveRun) error {
	id, branch := r.Task.Ref.ID, r.O.Branch

	def, err := stack.LocalDefault(ctx, in.Main)
	if err != nil {
		return halt(id, "finish", err.Error())
	}

	if err := in.view().fetch.Fetch(ctx, in.Main); err != nil {
		return halt(id, "finish", err.Error())
	}

	pushed, err := gitx.Ref(ctx, r.O.Path, "origin/"+branch)
	if err != nil {
		return halt(id, "finish", err.Error())
	}

	base, head := "origin/"+def, pushed

	if pushed == "" {
		if base, err = finish.LandingBase(ctx, in.Main, def); err != nil {
			return halt(id, "finish", err.Error())
		}

		head = "refs/heads/" + branch
	}

	// every read before a push halts on a git that cannot answer: a wrong
	// "not an ancestor" would pick the lease and rewrite origin's branch
	clean, err := gitx.MergesCleanly(ctx, r.O.Path, base, head)
	if err != nil {
		return halt(id, "finish", err.Error())
	}

	if clean {
		return nil
	}

	caughtUp := false
	if pushed != "" {
		if caughtUp, err = gitx.IsAncestor(ctx, r.O.Path, base, "HEAD"); err != nil {
			return halt(id, "finish", err.Error())
		}
	}

	// after a catchup, origin's copy is the tree before it: HEAD is what the
	// catchup left and what the push would send, so HEAD is what is tried
	if !caughtUp && pushed != "" && r.LastCatchup != nil {
		if caughtUp, err = gitx.MergesCleanly(ctx, r.O.Path, base, "HEAD"); err != nil {
			return halt(id, "finish", err.Error())
		}
	}

	if caughtUp {
		return in.pushAfterCatchup(ctx, r, "finish", base)
	}

	if err := in.conflictAttempt(ctx, r, "finish", branchmeta.Landed); err != nil {
		return err
	}

	if err := branchmeta.Set(ctx, in.Main, branch, branchmeta.Landed, def); err != nil {
		return halt(id, "finish", fmt.Sprintf("marking %s landed on %s: %v", branch, def, err))
	}

	fmt.Fprintf(in.Out, "%s finish: %s conflicts with %s, catching up first\n", in.id(id), branch, base)
	in.finishStep(ctx, branch, branchmeta.FinishQueued, "catching up with "+base)

	return nil
}

// The answers drive's own finish question takes, for a PR someone else
// opened: merge it, or clean up locally and leave it open.
const (
	finishMerge     = "merge"
	finishLeaveOpen = "local"
)

// DriveFinish is what a drive's finish needs from its run; the rest comes
// from the project's settings.
type DriveFinish struct {
	Task     ref.Ref
	Suffix   string
	Branch   string // the run's branch, "" to look it up by task and suffix
	Pr       string // the answer to a foreign PR: FinishMerge, FinishLeaveOpen or ""
	Progress func(string)
	// Phase takes the part of the finish that begins, a finish.Phase name
	Phase    func(string)
	Handoff  func([]string)
	Deferred func(string)
	// Parent is the parent the batch was started from, "" to look it up
	Parent string
	// Done is the batch's tasks already finished
	Done []string
	// Outcome takes what the finish did, nil for none
	Outcome *finish.Finished
}

func DriveFinishInput(t *target.Target, main string, h hostops.Host, req DriveFinish) finish.FinishInput {
	in := finish.InputFor(t, main, h, req.Task)
	// main, as the watcher does: the drive's own place may be a worktree handed
	// over from a discussion, which would ask for --yes nobody here can give
	in.Cwd = main

	in.Suffix, in.Branch = req.Suffix, req.Branch
	in.Flags.Merge, in.Flags.LeaveOpen = req.Pr == finishMerge, req.Pr == finishLeaveOpen
	in.Progress, in.Handoff, in.Deferred = req.Progress, req.Handoff, req.Deferred
	in.Phase = req.Phase
	in.Outcome, in.Done = req.Outcome, req.Done

	// a batch started from the parent knows it, which covers GitLab, a driver
	// without the parent verb and a tracker that does not answer. Only its own
	// tasks have that parent: the parent itself has another, or none
	if tracker := in.Parent; req.Parent != "" {
		in.Parent = func(ctx context.Context, r ref.Ref) (ref.Ref, error) {
			p, err := tracker(ctx, r)
			if (err != nil || p.ID == "") && slices.Contains(req.Task.Members(), r.ID) {
				return t.Reference(ctx, req.Parent)
			}

			return p, err
		}
	}
	// a batch asks no second question, since a resume carries only the latest
	// answer. So the PR body says which riders close, an empty branch halts
	// the task, and the batch holds a pending head itself
	in.Caller = finish.CallerBatch

	return in
}

// finishOrHold runs finish, holds the task on a head whose checks are
// still running, the way a finish waits on its base, until ChecksBudget,
// and sends a red head to the agent to triage.
func (in *DriveInput) finishOrHold(ctx context.Context, r *DriveRun) error {
	// an answer to the agent's own question, a ci triage's, goes back to the
	// agent in that turn; finish takes only one to its merge-or-local question
	if a, ok := in.Answers.Keyed(r.Task.Ref.ID); ok && in.agentsAnswer(r, a) {
		run, _ := in.run(r.O.Path)
		if wanted(a, run) {
			fmt.Fprintf(in.Out, "%s finish: the answer is to the agent's question, sending it\n", in.id(r.Task.Ref.ID))

			return in.send(ctx, r, "ci")
		}

		// its question is settled: sending it would type the step again
		in.dropUsed(r, a)

		// it answered an older ask, and the run waits on a newer one
		if run != nil && (drivectl.StoppedRun(run) || in.asking(r, run)) {
			return in.send(ctx, r, "ci")
		}
	}

	// held until every sign-off it named is given, with no budget: no host
	// poll ends this wait, so the ledger is read again on each tick
	if r.signWait != nil {
		if len(in.signOffsOwed(ctx, r.signWait.tasks)) > 0 {
			in.enter(r, atWaiting)

			return nil
		}

		r.signWait = nil
	}

	// a wait for CI is read again here on each tick, and still waits meanwhile
	if !r.at(drivestore.StepCI) {
		in.begin(ctx, r, drivestore.Work{Step: drivestore.StepReady})
	}

	res, refused := in.runFinish(ctx, r)
	if refused == nil {
		return endWith(res)
	}

	if so := refused.sign; so != nil {
		hold := &signHold{note: so.Note()}
		for _, o := range so.Owed {
			hold.tasks = append(hold.tasks, o.Task)
		}

		in.begin(ctx, r, drivestore.Work{Step: drivestore.StepSignOff, On: signOffWords(so.Owed)})

		r.signWait = hold

		fmt.Fprintf(in.Out, "%s finish: %s\n", in.id(r.Task.Ref.ID), hold.note)
		in.finishStep(ctx, r.O.Branch, branchmeta.FinishQueued, hold.note)
		in.enter(r, atWaiting)

		return nil
	}

	ce := *refused.err
	if !ce.Pending() {
		return in.triage(ctx, r, ce, refused.answer)
	}

	if r.checks == nil || r.checks.sha != ce.Checks.SHA {
		r.checks = &checksHold{sha: ce.Checks.SHA, since: in.Now()}
		fmt.Fprintf(in.Out, "%s finish: waiting on checks (%s)\n", in.id(r.Task.Ref.ID), forge.Names(ce.Checks.Running))
	}

	r.checks.answer = refused.answer

	if ce.Waited = in.Now().Sub(r.checks.since); ce.Waited >= finish.ChecksBudget {
		r.checks = nil

		return halt(r.Task.Ref.ID, "finish", ce.Error())
	}

	in.begin(ctx, r, ciWork(ce.Checks, ce.URL))
	in.finishStep(ctx, r.O.Branch, branchmeta.FinishQueued, "waiting on checks")
	in.enter(r, atWaiting)
	in.saveTask(r, func(t *drivestore.Task) { t.Checks = ce.Checks.SHA })

	return nil
}

// signOffsOwed reads the sign-offs still owed among tasks, from the ledger
// unless a test answers.
func (in *DriveInput) signOffsOwed(ctx context.Context, tasks []string) []finish.OwedSignOff {
	if in.SignOffsOwed != nil {
		return in.SignOffsOwed(ctx, tasks)
	}

	return finish.SignOffsOwed(ctx, in.Main, tasks)
}

// heldFinish is a finish refused on a head whose checks are running or
// red, with the foreign-PR answer it ran on.
type heldFinish struct {
	err    *finish.ChecksError
	answer string
	// sign is a finish refused because somebody still has to accept a task
	sign *finish.SignOffError
}

// runFinish runs finish in process; its refusals halt the task, except a PR
// someone else opened, which asks, and a pending or red head, returned for
// a hold or a triage.
func (in *DriveInput) runFinish(ctx context.Context, r *DriveRun) (driveResult, *heldFinish) {
	task, id := r.Task, r.Task.Ref.ID

	pr, err := in.finishAnswer(r)
	if err != nil {
		return halted(id, "finish", err.Error()), nil
	}

	if pr == "" && r.checks != nil {
		pr = r.checks.answer
	}

	fmt.Fprintf(in.Out, "%s finish: running\n", in.id(id))

	in.RanFinish = true

	var (
		hand   []string
		pulled string
		out    finish.Finished
	)

	buf := &render.LinkBuffer{Links: render.LinkTerminal(in.Out)}

	in.finishStep(ctx, r.O.Branch, branchmeta.FinishRunning, "starting")

	err = in.Finish(ctx, buf, DriveFinish{
		Task:   task.Ref,
		Suffix: task.Suffix,
		Branch: r.O.Branch,
		Pr:     pr,
		Progress: func(action string) {
			in.finishStep(ctx, r.O.Branch, branchmeta.FinishRunning, action)
		},
		Phase:    func(phase string) { in.finishPhase(ctx, r, phase) },
		Handoff:  func(lines []string) { hand = lines },
		Deferred: func(note string) { pulled, in.PullLine = note, note },
		Parent:   task.Parent,
		Done:     in.finishedIDs(),
		Outcome:  &out,
	})

	sc := bufio.NewScanner(buf)
	for sc.Scan() {
		fmt.Fprintf(in.Out, "  %s\n", sc.Text())
	}

	if fp := (finish.ForeignPullError{}); errors.As(err, &fp) {
		ask := fmt.Sprintf("1. %s was opened by %s: [%s | %s]", fp.URL, fp.Author, finishLeaveOpen, finishMerge)

		return driveResult{
			Row:   "asked at finish",
			Code:  ui.ExitAsk,
			Lines: []string{id + " asks at finish: " + ask},
			ask:   ask,
		}, nil
	}

	if so := (finish.SignOffError{}); errors.As(err, &so) {
		return driveResult{}, &heldFinish{sign: &so, answer: pr}
	}

	if ce := (finish.ChecksError{}); errors.As(err, &ce) && (ce.Pending() || ce.Checks.State == forge.Red) {
		return driveResult{}, &heldFinish{err: &ce, answer: pr}
	}

	if err != nil {
		r.checks = nil

		return halted(id, "finish", err.Error()), nil
	}

	r.checks = nil
	in.finishWork(ctx, r, workOK)

	var lines []string
	if pulled != "" {
		// finished all the same: the merge is on origin, and the drive retries the pull
		lines = append(lines, id+" finished; "+pulled)
	}

	for _, p := range out.ParentsClosed {
		lines = append(lines, p+" closed: its last subtask is done")
	}

	lines = append(lines, out.ParentsHeld...)

	return driveResult{Row: drivectl.RowFinished, Lines: append(lines, handoffBlock(id, hand)...)}, nil
}

// finishPhase records the part of a finish that begins. The one before it is
// through, and CI too: nothing merges before its checks let it.
func (in *DriveInput) finishPhase(ctx context.Context, r *DriveRun, phase string) {
	step := drivestore.StepMerge
	if phase == finish.PhaseCleanup {
		step = drivestore.StepCleanup
	}

	if r.at(step) {
		return
	}

	in.finishWork(ctx, r, workOK)
	in.begin(ctx, r, drivestore.Work{Step: step})
}

// finishedIDs is the batch's tasks finished so far, before this drive or by it.
func (in *DriveInput) finishedIDs() []string {
	var out []string

	for _, r := range in.Runs {
		if r.Task.finished || (r.End != nil && r.End.Row == drivectl.RowFinished) {
			out = append(out, r.Task.Ref.Members()...)
		}
	}

	return out
}

// retryPull retries a pull a finish deferred, once a tick, in a drive that
// ran a finish, since pulling is an act; a line already printed is not
// printed again, so a diverged main is said once.
func (in *DriveInput) retryPull(ctx context.Context) {
	if !in.RanFinish {
		return
	}

	line, _ := finish.RetryPendingPull(ctx, in.Root, in.Main)
	if line == "" || line == in.PullLine {
		return
	}

	in.PullLine = line
	fmt.Fprintln(in.Out, line)
}

// finishStep records finish's progress on the branch for status; a failed
// write is a line, never a halt, since the record is only a view.
func (in *DriveInput) finishStep(ctx context.Context, branch, st, action string) {
	if branch == "" {
		return
	}

	rec := branchmeta.DriveFinish{State: st, Action: action}
	if err := branchmeta.Set(ctx, in.Main, branch, branchmeta.Finish, rec.Format()); err != nil {
		fmt.Fprintf(in.Out, "  recording finish's progress on %s: %v\n", branch, err)
	}
}

// parkFinish sets the record back to queued with no action when the drive
// stops short of finish: status reads the record as "drive finishes this
// branch", so it stays, and never claims a finish running with no drive.
func (in *DriveInput) parkFinish(ctx context.Context, r *DriveRun) {
	if !r.opened() || !r.Finishes {
		return
	}

	_ = branchmeta.Set(ctx, in.Main, r.O.Branch, branchmeta.Finish,
		branchmeta.DriveFinish{State: branchmeta.FinishQueued}.Format()) // a view only
}
