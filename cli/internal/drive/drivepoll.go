package drive

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// stalled is an agent idle for grace with its turn's end unreported, once
// the Stop hook had time; drive and the watcher read a stall the same way.
// Background work launched at bg keeps it working: Herdr shows an agent idle
// while it waits on one.
func stalled(
	status agentctl.Status,
	run *state.Run,
	skill string,
	since time.Time,
	idle, grace time.Duration,
	bg, now time.Time,
) bool {
	atRest := status == agentctl.StatusIdle || status == agentctl.StatusDone

	return atRest && unreported(run, skill, since) && idle >= grace && !backgroundPending(bg, now)
}

// backgroundPending is background work launched at bg still counting as
// running: up to VerifyLimit, the longest a catchup's verify may take, so a
// job whose notification never comes still ends in a stall.
func backgroundPending(bg, now time.Time) bool {
	return !bg.IsZero() && now.Sub(bg) < stack.VerifyLimit
}

// backgroundAt is when the run's session last launched background work its
// hooks still count as pending, the zero time for none.
func backgroundAt(dir string, run *state.Run) time.Time {
	if run == nil {
		return time.Time{}
	}

	b, _ := state.PendingBackground(dir, run.Session)

	return b.At
}

func idleWhile(run *state.Run, skill string) string {
	if phaseless(skill) {
		return "and its " + skill + " has not reported"
	}

	return "while its run says " + skill + " " + run.PhaseText(skill)
}

// poll reads one task's turn. Herdr's `done` lasts from the previous turn,
// so only working or a run report proves a turn began; idle proves no end
// either, since a turn parked on a background task reads idle too.
func (in *DriveInput) poll(
	ctx context.Context,
	r *DriveRun,
) error {
	id, skill := r.Task.Ref.ID, r.Skill

	switch r.Phase {
	case atWaiting, atParked, atQueued:
		return in.next(ctx, r)
	case atVerifying:
		job := r.Job
		if !job.Finished() {
			return nil
		}

		r.Job = nil
		in.finishWork(ctx, r, job.how())
		in.enter(r, atRunning)

		return in.verified(ctx, r, job)
	case atRetrying:
		in.enter(r, atRunning)
		r.retry = true

		return in.send(ctx, r, r.Skill)
	case atPending, AtHeld, atRunning:
	}

	ws := worktree.WorkspaceByID(in.view().Wss, r.O.Ws.ID)
	if ws == nil {
		return in.workspaceGone(r)
	}

	// a prompt the input box held back goes again once the agent rests: a
	// turn now is the user's own message, not the skill
	if r.held != "" && r.Phase == atRunning {
		if ws.Status == agentctl.StatusWorking && !in.resting(ctx, r) {
			return nil
		}

		return in.send(ctx, r, r.Skill)
	}

	run, _ := in.run(r.O.Path)
	run = r.current(run)

	now := in.Now()
	since := r.SentAt.Truncate(time.Second) // the state file keeps whole seconds
	recent := run != nil && !run.Updated.Before(since)

	switch ws.Status {
	case agentctl.StatusWorking:
		// a finished turn's leftover shell shows as working too
		if over, err := in.lingers(ctx, r, ws, run, since); err != nil || !over {
			return err
		}

		if staleAttach(r, run, since) {
			return in.next(ctx, r)
		}
	case agentctl.StatusIdle, agentctl.StatusDone:
		in.unstick(r)
	default:
		// Herdr shows no agent yet: the start window bounds this wait too
		if !r.begun && now.Sub(r.SentAt) > startWindow {
			return halt(id, skill, fmt.Sprintf("workspace %s shows no agent %s after the prompt: "+
				"check its pane, then run %s", workspaceName(ws), startWindow, nextaction.Resume.For(edition.Process(), id)))
		}

		return nil
	}

	// a prompt mark proves a turn the looks missed: one that began and ended
	// between two of them
	if !r.begun && !recent {
		if p, ok := state.LastPrompt(in.StateDir, r.O.Path); ok && !p.At.Before(since) {
			if now.Sub(p.At) < promptSettle {
				return nil
			}

			r.begun = true
		}
	}

	if !r.begun && !recent {
		return in.untaken(ctx, r, ws, run)
	}

	r.begun = true

	// catchup has no phase, so only its done signal names the turn as one
	if r.attached && skill != "catchup" && run != nil && run.Done == "catchup" && run.DoneAt.After(since) {
		fmt.Fprintf(in.Out, "%s %s: the turn was a catchup\n", in.id(id), skill)

		r.Skill, skill = "catchup", "catchup"
	}

	// before the stops below: an ask clears neither a guard's stop nor a
	// wait, so a catchup that asks under one would read as held
	if askedSince(run, skill, since) {
		return endWith(in.verdict(r.Task, skill, run))
	}

	if recent && drivectl.StoppedRun(run) {
		switch {
		case skill == "ship" && run.Wait != "":
			return in.park(ctx, r, run)
		case skill == "catchup" && heldStop(run, r.Guarded):
			// a catchup writes no phase, so the stop it found is still there and
			// git says how it ended
		case skill == "ship" && guardStop(run) && resumeAt(skill, run, nil) != "" && in.marked(ctx, r):
			// the stop the guard leaves names the catchup ship resumes from; a
			// mark on a ship that failed elsewhere is the watcher's, not the guard's
			if err := in.guardAgain(ctx, r); err != nil {
				return err
			}

			in.keepGuard(r, &drivestore.Guard{Entry: run.Leaf, At: run.At})

			fmt.Fprintf(in.Out, "%s ship: the catchup guard conflicted, catching up\n", in.id(id))

			return in.next(ctx, r)
		case run.Ask != "" || blockedRun(run):
			// blocked is a decision, a judge's stop or a stale task's verdict:
			// sending the skill again would roll it again
			return endWith(in.verdict(r.Task, skill, run))
		default:
			// the run may be a turn the drive did not send, as a ship typed by
			// hand while it followed plan: the branch says how far it got
			return in.settle(ctx, r, run, in.verdict(r.Task, skill, run), true)
		}
	}

	if unreported(run, skill, since) {
		// the grace counts from when background work stops showing, not from
		// the turn's end
		bg := backgroundAt(in.StateDir, run)
		if r.idleSince.IsZero() || backgroundPending(bg, now) {
			r.idleSince = now
		}

		// A turn that ends without its report is read from the branch. When the
		// branch does not get past it, the skill goes again only if the turn
		// surely ended, because typing it into a dialog would answer the dialog.
		if stalled(ws.Status, run, skill, since, now.Sub(r.idleSince), stallGrace, bg, now) {
			r.idleSince = time.Time{}

			agent := agentctl.AgentName(id, r.Task.Suffix, r.O.Path)
			halt := halted(id, skill, fmt.Sprintf("agent %s in workspace %s is idle %s: "+
				"it stopped without reporting, answer it in that pane", agent, workspaceName(ws), idleWhile(run, skill)))

			if skill == "catchup" {
				return in.catchupStalled(ctx, r, run, halt)
			}

			ended := in.turnEnded(ctx, r, run)
			if ended == "" {
				return in.settle(ctx, r, run, halt, false)
			}

			return in.resend(ctx, r, run, halted(id, skill, fmt.Sprintf("agent %s in workspace %s %s %s",
				agent, workspaceName(ws), ended, idleWhile(run, skill))), ended)
		}

		return nil
	}

	fmt.Fprintf(in.Out, "%s %s: done\n", in.id(id), skill)

	if skill == "catchup" {
		return in.catchupSettled(ctx, r, true)
	}

	// a triage runs before finish and moves nothing on: finish reads the
	// checks again
	if skill == "ci" {
		return in.next(ctx, r)
	}

	if err := in.advance(ctx, r, skill); err != nil {
		return err
	}

	return in.next(ctx, r)
}

// untaken waits for the agent to take the prompt just sent, up to the start
// window. A prompt never taken may sit under a startup dialog, so it is not
// typed again.
func (in *DriveInput) untaken(ctx context.Context, r *DriveRun, ws *agentctl.Workspace, run *state.Run) error {
	in.retryEnter(ctx, r)

	if in.Now().Sub(r.SentAt) <= startWindow {
		return nil
	}

	return in.settle(ctx, r, run, halted(r.Task.Ref.ID, r.Skill, fmt.Sprintf(
		"the agent in workspace %s did not take the prompt within %s", workspaceName(ws), startWindow)), false)
}

// guardAgain halts a ship whose guard conflicted the same way three times
// after the drive's catchups, or nil to catch up again; a mark git cannot
// read is left to next, which halts.
func (in *DriveInput) guardAgain(ctx context.Context, r *DriveRun) error {
	key, err := in.mark(ctx, r)
	if err != nil || key == "" {
		return nil //nolint:nilerr // next reads the mark again and halts on it
	}

	return in.conflictAttempt(ctx, r, "ship", key)
}

// marked counts a mark git cannot read as marked: the catchup it sends
// cannot settle, and names the read when it halts.
func (in *DriveInput) marked(ctx context.Context, r *DriveRun) bool {
	key, err := in.mark(ctx, r)

	return key != "" || err != nil
}

func (in *DriveInput) mark(ctx context.Context, r *DriveRun) (branchmeta.Key, error) {
	return stack.MarkOn(ctx, in.Main, r.O.Branch)
}

// verdict reads a stopped run: an ask goes to the user, anything else is the
// halt it gives, at once on a rerun, or once its attempts run out in a poll.
func (*DriveInput) verdict(task DriveTask, skill string, run *state.Run) driveResult {
	id := task.Ref.ID

	if run.Ask != "" {
		return driveResult{
			Row:   "asked at " + skill,
			Code:  ui.ExitAsk,
			Lines: []string{fmt.Sprintf("%s asks at %s: %s", id, skill, run.Ask)},
			ask:   run.Ask,
			askAt: run.AskAt,
		}
	}

	reason := run.Note
	if p, ok := run.StoppedPhase(); reason == "" && ok {
		reason = "the run says " + p + " " + run.PhaseText(p)
	}

	res := halted(id, skill, reason)
	res.fromRun = true

	if run.Next != "" {
		res.Lines = append(res.Lines, "next: "+run.Next)
	}

	return res
}

// turnEnded says how the run's turn ended, or "" when it may not have.
// It needs both a turn end the hooks recorded and Claude's input box on
// screen, because a stale wait or an unhooked dialog would take the skill.
func (in *DriveInput) turnEnded(ctx context.Context, r *DriveRun, run *state.Run) string {
	if run == nil {
		return ""
	}

	w, ok := state.OpenWait(in.StateDir, run.Session)
	if !ok || !w.TurnEnded() {
		return ""
	}

	if !in.inputReady(ctx, r) {
		return ""
	}

	if w.Reason == observe.WaitFailed {
		return "ended its turn on an API error (" + cmp.Or(w.Tool, "unknown") + ")"
	}

	return "ended its turn without a report"
}

// resend counts a turn that ended without its report as a failed attempt.
// The skill goes again from where the branch stands, and the third attempt
// with nothing changed halts.
func (in *DriveInput) resend(ctx context.Context, r *DriveRun, run *state.Run, halt driveResult, ended string) error {
	if err := in.settle(ctx, r, run, halt, true); err != nil || r.Phase != atRetrying {
		return err
	}

	r.resent = fmt.Sprintf("resent: it %s, %d of %d", ended, len(r.attempts), in.attemptLimit())
	in.saveTask(r, func(t *drivestore.Task) { t.Resent = r.resent })

	return nil
}

// retriedTurnEnded is turnEnded on the run as it stands now.
func (in *DriveInput) retriedTurnEnded(ctx context.Context, r *DriveRun) string {
	run, _ := in.run(r.O.Path) // a run the state dir cannot give halts as before

	return in.turnEnded(ctx, r, r.current(run))
}
