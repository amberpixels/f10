package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/state"
)

// send runs one element in the task's agent; the poll reads how it ends.
func (in *DriveInput) send(ctx context.Context, r *DriveRun, skill string) error {
	id := r.Task.Ref.ID

	ws, run, err := in.look(ctx, r)
	if err != nil {
		return err
	}

	run = r.current(run)
	in.finishWork(ctx, r, workLeft)
	r.turn = turn{Skill: skill, SentAt: in.Now(), retry: r.retry}

	// a skill after the catchup may push the branch itself
	if c := r.LastCatchup; c != nil && skill != "catchup" {
		c.Spent = true
	}

	// A hold from an earlier drive is stale, so this send holds again if it
	// must. A resend label shows through the turn it sends, even when held.
	resent := ""
	if r.retry {
		resent = r.resent
	}

	in.saveTask(r, func(t *drivestore.Task) {
		t.Skill, t.Outcome, t.Resent, t.Stuck = skill, nil, resent, ""
		t.Hold("", "")
	})
	r.stuck = ""

	if in.Rec != nil {
		asks.ClearTaskNotice(in.InboxDir, in.Root, in.Rec.Number, r.row())
	}
	in.keepCatchup(r)

	answeredAt, answered := in.Answers.Heard(id)
	asking := in.asking(r, run)

	if skill == "catchup" && in.Catchup.AgentVerifies != "" && !r.toldCatchup {
		r.toldCatchup = true
		fmt.Fprintf(in.Out, "%s catchup: %s, so the agent verifies\n", in.id(id), in.Catchup.AgentVerifies)
	}

	switch {
	case ws.Status == agentctl.StatusWorking && !in.resting(ctx, r):
		r.begun, r.attached, r.attachedAt = true, true, in.Now()

		// the turn began at its prompt: a catchup may have reported before now
		if p, ok := state.LastPrompt(in.StateDir, r.O.Path); ok && !p.At.After(r.SentAt) {
			r.SentAt = p.At.Truncate(time.Second)
		}

		fmt.Fprintf(in.Out, "%s %s: attached to the turn in progress\n", in.id(id), skill)
	case answered:
		// the agent heard the answer where it was given: its turn began
		// then, and the prompt mark the hook wrote just before the claim
		// may fall in the second before
		r.SentAt = answeredAt.Add(-time.Second).Truncate(time.Second)

		fmt.Fprintf(in.Out, "%s %s: answered outside this batch, following the turn\n", in.id(id), skill)
	case skill == "catchup" && !asking && !awaitsDecision(run, r.Guarded):
		// git integrates and verify runs here; the agent gets only what they
		// could not settle, a resend included
		return in.catchupHere(ctx, r, ws, run)
	case r.retry:
		// an attempt failed: the action goes again, whatever the run says
		return in.prompt(ctx, r, ws, skill, "")
	case r.handedBack:
		// the user handed the task back to go on: a stop its pane left is
		// what a halt would wait for, so the skill goes out where it stands
		return in.handBack(ctx, r, ws, run, skill)
	case run != nil && (drivectl.StoppedRun(run) || asking):
		// an inbox answer to an ask the run no longer holds is never typed
		// into the question it holds now
		held, keyed := in.Answers.Keyed(id)
		if keyed && held.Skill != "finish" && !wanted(held, run) {
			in.dropUsed(r, held)

			keyed = false
		}

		// checked before the answer leaves the book, so a held one stays there
		if in.Answers.Holds(id) {
			if err := launch.CheckDraft(ctx, r.O.Path, id, r.Task.Suffix); errors.Is(err, launch.ErrDraftPending) {
				in.hold(r, skill, err)

				return nil
			}
		}

		reply := in.takeAnswer(id)
		if reply == "" {
			// a catchup clears a mark and writes no phase, so git, not the
			// run, says whether the stop still holds
			at := resumeAt(skill, run, r.Guarded)
			parked := skill == "ship" && run.Wait != "" && run.Ask == "" && state.Stopped(run.Ship)

			if (at != "" || parked) && stack.BranchUnsettled(ctx, in.Main, r.O.Path, r.O.Branch) == "" {
				shown := resumeShown(run, at)

				// a parked run that lost its entry still goes on, from what its
				// branch proves
				if at == "" {
					at, _ = in.standingAt(ctx, r, run)
					shown = cmp.Or(at, "ship finds its place")
				}

				why := "stopped for a catchup, the branch is settled"
				switch {
				case originWait(run):
					why = "its base is on origin now"
				case run.Wait != "":
					why = "its base has code now"
				}

				fmt.Fprintf(in.Out, "%s %s: %s: %s\n", in.id(id), skill, why, shown)

				return in.prompt(ctx, r, ws, skill, at)
			}

			return endWith(in.verdict(r.Task, skill, run))
		}

		// closed before the prompt, so the pane hook does not read the
		// drive's own answer as one typed there
		in.claimSent(ctx, r, reply)

		if err := in.deliver(ctx, r, reply); errors.Is(err, launch.ErrDraftPending) {
			// a draft typed since the check: the answer goes back for the next poll
			if !keyed {
				held = answer{Task: id, Text: reply, From: fromFlag}
			}

			in.Answers.Give(held)
			in.hold(r, skill, err)

			return nil
		} else if err != nil {
			return err
		}

		in.unhold(r)
		in.took(id, skill, reply)

		if keyed {
			in.delivered(id, held)
		}

		fmt.Fprintf(in.Out, "%s %s: answer sent\n", in.id(id), skill)
	case run != nil && phaseDone(run, skill) && (skill != "ship" || in.readState(ctx, r, run).Has(skill)):
		// the agent got there before a drive that stopped could see it; a
		// ship needs the branch to say so too, since the run is the agent's
		fmt.Fprintf(in.Out, "%s %s: already done\n", in.id(id), skill)

		if err := in.advance(ctx, r, skill); err != nil {
			return err
		}

		return in.next(ctx, r)
	default:
		return in.prompt(ctx, r, ws, skill, "")
	}

	return nil
}

// handBack sends a handed-back task its first skill. Ship resumes where its
// branch stands on the flow it now runs, or moves on when already shipped.
// The pane's own turn just ended, so a run it left reading running is no
// dialog, and the stall refusal is skipped.
func (in *DriveInput) handBack(
	ctx context.Context, r *DriveRun, ws *agentctl.Workspace, run *state.Run, skill string,
) error {
	r.handedBack, r.noStall = false, true

	// a prompt the input box held goes out again next poll, still handed back
	defer func() { r.handedBack = r.held != "" }()

	if skill != "ship" {
		return in.prompt(ctx, r, ws, skill, "")
	}

	// ship picks an area's flow itself, so the drive has no entries to place it on
	if r.Flow.ByArea {
		fmt.Fprintf(in.Out, "%s %s: handed back: the area picks the flow, so ship starts from the top\n",
			in.id(r.Task.Ref.ID), skill)
	}

	at, shipped := in.standingAt(ctx, r, run)
	if shipped {
		r.noStall = false
		fmt.Fprintf(in.Out, "%s %s: already done\n", in.id(r.Task.Ref.ID), skill)

		if err := in.advance(ctx, r, skill); err != nil {
			return err
		}

		return in.next(ctx, r)
	}

	if at != "" {
		fmt.Fprintf(in.Out, "%s %s: handed back: %s\n", in.id(r.Task.Ref.ID), skill, at)
	}

	return in.prompt(ctx, r, ws, skill, at)
}

// standingAt is standingEntry for r's branch as git reads it now.
func (in *DriveInput) standingAt(ctx context.Context, r *DriveRun, run *state.Run) (string, bool) {
	s := in.readState(ctx, r, run)
	if def, err := stack.LocalDefault(ctx, in.Main); err == nil {
		s.shipCode = stack.ShipCode(ctx, in.Main, r.O.Branch, def)
	}

	return standingEntry(s, r.Flow.Entries().Ship())
}

// prompt sends the skill to an agent at rest, steering beside the task,
// unless the agent idles on a run still running.
func (in *DriveInput) prompt(
	ctx context.Context,
	r *DriveRun,
	ws *agentctl.Workspace,
	skill, steering string,
) error {
	id := r.Task.Ref.ID

	// the batch's plugin has no such skill, and sending again cannot add it
	if ed := in.edition(); ed.CutsSkill(skill) {
		return halt(id, skill, fmt.Sprintf(
			"the %s edition cuts the %s skill; give the project a flow that does not need it, "+
				"or start the task from an edition that keeps it", ed.Name(), skill))
	}

	retry, noStall := r.retry, r.noStall
	r.retry, r.noStall = false, false

	// An idle agent on a run still running may wait on a dialog, and text
	// typed there could answer it. A retry passes only if its turn still
	// reads as ended, checked again because a poll has passed since.
	if err := start.RefuseStalled(
		in.stallCheck(r),
		ws,
		agentctl.AgentName(id, r.Task.Suffix, r.O.Path),
		r.O.Path,
	); err != nil && !noStall && (!retry || in.retriedTurnEnded(ctx, r) == "") {
		return halt(id, skill, err.Error())
	}

	p := steered(
		in.withJoin(r, skill, skillPrompt(in.edition(), skill, r.Task.Ref.Label(), r.O.Dep, r.Flow, r.Finishes)),
		steering,
	)
	if err := in.deliver(ctx, r, p); errors.Is(err, launch.ErrDraftPending) {
		r.retry = retry
		in.hold(r, skill, err)

		return nil
	} else if err != nil {
		return err
	}

	r.resent = ""
	in.unhold(r)

	// the prompt resumes ship past the guard's stop, so the record is spent
	if skill == "ship" && r.Guarded != nil {
		in.keepGuard(r, nil)
	}

	fmt.Fprintf(in.Out, "%s %s: sent\n", in.id(id), skill)

	return nil
}

// hold keeps a prompt the agent's input box held back for the next poll,
// telling it once per reason. A hold is never a failed attempt.
func (in *DriveInput) hold(r *DriveRun, skill string, err error) {
	note := launch.DraftNote(err)
	if note != r.held {
		fmt.Fprintf(in.Out, "%s %s: %s\n", in.id(r.Task.Ref.ID), skill, note)
	}

	r.held = note
	what, why := launch.DraftWait(err)
	in.saveTask(r, func(t *drivestore.Task) { t.Hold(what, why) })
}

// unhold records a held prompt gone out.
func (in *DriveInput) unhold(r *DriveRun) {
	if r.held == "" {
		return
	}

	r.held = ""
	in.saveTask(r, func(t *drivestore.Task) { t.Hold("", "") })
}

// deliver sends text to the task's agent, the first text starting it, and
// keeps the text when it was typed, for the poll's Enter check.
func (in *DriveInput) deliver(ctx context.Context, r *DriveRun, text string) error {
	name, typed, err := r.O.Deliver(ctx, r.Task.Ref.ID, r.Task.Suffix, text)
	if err != nil {
		return err
	}

	if typed {
		r.Typed, r.typedTo = text, name
	}

	return nil
}

// retryEnter checks, once and EnterRetry after a typed send, that the text
// left the agent's input box, pressing Enter again if it did not. A failed
// check is printed, and the start window still decides.
func (in *DriveInput) retryEnter(ctx context.Context, r *DriveRun) {
	if r.Typed == "" || r.enterRetried || in.Now().Sub(r.SentAt) < launch.EnterRetry {
		return
	}

	r.enterRetried = true

	if note := launch.RetryEnter(ctx, agents.Agents(r.O.Path), r.typedTo, r.Typed); note != "" {
		fmt.Fprintf(in.Out, "%s %s: %s\n", in.id(r.Task.Ref.ID), r.Skill, note)
	}
}

// withJoin adds a join's bases and their plans to a plan-only join's plan
// prompt. Without --plan its bases merged before it branched, so their
// code is in the default branch and the prompt needs nothing more.
func (in *DriveInput) withJoin(r *DriveRun, skill, prompt string) string {
	if skill != "plan" || !in.Args.PlanOnly || len(r.Task.Join) == 0 {
		return prompt
	}

	deps := make([]launch.Dependency, 0, len(r.Task.Join))
	for _, id := range r.Task.Join {
		deps = append(deps, launch.Dependency{Task: id, Plan: in.Storage.Plan(id), Planned: in.Storage.PlanLive(id)})
	}

	clause := launch.JoinClause(r.Task.Ref.Label(), deps)
	if base, ok := strings.CutSuffix(prompt, " "+launch.DrivenMarker); ok {
		return base + " && " + clause + " " + launch.DrivenMarker
	}

	return prompt + " && " + clause
}

// steered puts steering after the skill's subject, before any chained
// clause and the driven marker, so the skill reads it as its own.
func steered(prompt, steering string) string {
	if steering == "" {
		return prompt
	}

	if i := strings.Index(prompt, " && "); i >= 0 {
		return prompt[:i] + " " + steering + prompt[i:]
	}

	if base, ok := strings.CutSuffix(prompt, " "+launch.DrivenMarker); ok {
		return base + " " + steering + " " + launch.DrivenMarker
	}

	return prompt + " " + steering
}
