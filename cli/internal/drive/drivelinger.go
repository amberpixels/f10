package drive

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/state"
)

const (
	// lingerLimit is how long after its run's report an agent may still show
	// as working before the drive says the task is stuck
	lingerLimit = 5 * time.Minute
	// leftShown caps the command a line quotes for a leftover shell
	leftShown = 80
)

// A restMark names the turn's end the drive took as its agent at rest, while
// Herdr showed it as working. It holds until a prompt closes that wait.
type restMark struct {
	session string
	at      time.Time
}

// turnOver reports that a working agent's turn has surely ended, so what
// keeps it working is background work the run no longer waits for. The screen
// is read last, since only it costs a call to the agent host.
func (in *DriveInput) turnOver(ctx context.Context, r *DriveRun, run *state.Run, since time.Time) (state.Wait, bool) {
	if !reported(r, run, since) {
		return state.Wait{}, false
	}

	w, ok := in.endedWait(run.Session)
	if !ok || w.At.Before(since) || in.Now().Sub(w.At) < promptSettle ||
		awaitsLeft(w.Left, backgroundAt(in.StateDir, run), in.Now()) || !in.inputReady(ctx, r) {
		return state.Wait{}, false
	}

	r.rested = &restMark{session: run.Session, at: w.At}

	return w, true
}

// reported reports a run that told how the turn since ended. A drive that
// attached may mean another skill than the turn's own, so there a stop
// recorded in that turn counts whatever the skill.
func reported(r *DriveRun, run *state.Run, since time.Time) bool {
	if run == nil || run.Updated.Before(since) {
		return false
	}

	return !unreported(run, r.Skill, since) ||
		r.attached && drivectl.StoppedRun(run) && !run.StoppedAt.Before(since)
}

// endedWait is the session's open wait when it proves that no turn runs.
// The Stop hook is async, so it can open a turn's wait after the next prompt
// was handled: the turn that ended must be the last one prompted.
func (in *DriveInput) endedWait(session string) (state.Wait, bool) {
	w, ok := state.OpenWait(in.StateDir, session)
	if !ok || !w.TurnEnded() || w.At.IsZero() {
		return w, false
	}

	p, ok := state.SessionPrompt(in.StateDir, session)
	if !ok {
		return w, false
	}

	// a prompt taken mid-turn may carry another id than the turn's own
	same := p.ID != "" && p.ID == w.PromptID

	return w, same || w.At.Sub(p.At) >= promptSettle
}

// awaitsLeft reports work left running that may still edit the tree or bring
// the agent a result. A shell or a monitor the run reported past is a
// leftover. With no list, the launch the hooks marked decides.
func awaitsLeft(left []state.LeftTask, bg, now time.Time) bool {
	if left == nil {
		return backgroundPending(bg, now)
	}

	for _, l := range left {
		if l.Type != "shell" && l.Type != "monitor" {
			return true
		}
	}

	return false
}

// restOpen reports that no turn began since the one turnOver took as ended.
func (in *DriveInput) restOpen(r *DriveRun) bool {
	if r.rested == nil {
		return false
	}

	w, ok := in.endedWait(r.rested.session)

	return ok && w.At.Equal(r.rested.at)
}

// resting is restOpen read again right before a prompt is typed, the screen
// included: a dialog may have been drawn since.
func (in *DriveInput) resting(ctx context.Context, r *DriveRun) bool {
	return in.restOpen(r) && in.inputReady(ctx, r)
}

func (*DriveInput) inputReady(ctx context.Context, r *DriveRun) bool {
	ready, err := launch.InputReady(ctx, r.O.Path, r.Task.Ref.ID, r.Task.Suffix)

	return err == nil && ready
}

// staleAttach reports an attached turn that ended before this drive came, or
// was another skill's: a restarted drive's own next step decides again.
func (in *DriveInput) staleAttach(ctx context.Context, r *DriveRun, run *state.Run, since time.Time) bool {
	return r.attached && (unreported(run, r.Skill, since) || guardStop(run) && !in.marked(ctx, r))
}

// noteStuck says once, in the log and on the task's record, that the agent
// still shows as working long after its run reported.
func (in *DriveInput) noteStuck(r *DriveRun, run *state.Run) {
	if in.Now().Sub(run.Updated) < lingerLimit {
		return
	}

	what := r.Skill + " reported"
	if p, ok := run.StoppedPhase(); ok {
		what = p + " " + run.PhaseText(p)
	}

	note := fmt.Sprintf("its agent still shows as working, though its run says %s since %s",
		what, run.Updated.Format("15:04"))

	if w, ok := state.OpenWait(in.StateDir, run.Session); ok && len(w.Left) > 0 {
		note += ", left running: " + leftText(w.Left)
	}

	if r.stuck != note {
		r.stuck = note
		in.saveTask(r, func(t *drivestore.Task) { t.Stuck = note })
		fmt.Fprintf(in.Out, "%s %s: stuck: %s\n", in.id(r.Task.Ref.ID), r.Skill, note)
	}
}

func (in *DriveInput) unstick(r *DriveRun) {
	if r.stuck == "" {
		return
	}

	r.stuck = ""
	in.saveTask(r, func(t *drivestore.Task) { t.Stuck = "" })
}

// stuckBehind is noteStuck for a task that waits for its pane's own turn to
// end, whose run stopped in that turn.
func (in *DriveInput) stuckBehind(r *DriveRun) {
	run, _ := in.run(r.O.Path)
	if run = r.current(run); run != nil && drivectl.StoppedRun(run) {
		in.noteStuck(r, run)
	}
}

// overText is the log's words for a turn that ended under a working agent.
func overText(w state.Wait) string {
	if len(w.Left) == 0 {
		return "its turn ended, though its agent still shows as working"
	}

	return "its turn ended, left running: " + leftText(w.Left)
}

func leftText(left []state.LeftTask) string {
	names := make([]string, len(left))

	for i, l := range left {
		names[i] = l.Type

		what := []rune(strings.Join(strings.Fields(cmp.Or(l.Command, l.Description)), " "))
		if len(what) > leftShown {
			what = append(what[:leftShown], []rune("...")...)
		}

		if len(what) > 0 {
			names[i] += " `" + string(what) + "`"
		}
	}

	return strings.Join(names, ", ")
}

// lingers handles a working agent: true once its turn is surely over, so the
// poll reads the run as for an agent at rest.
func (in *DriveInput) lingers(
	ctx context.Context, r *DriveRun, ws *agentctl.Workspace, run *state.Run, since time.Time,
) (bool, error) {
	// the prompt sent into that rest is not taken yet: working proves nothing
	if !r.begun && in.restOpen(r) {
		return false, in.untaken(ctx, r, ws, run)
	}

	w, over := in.turnOver(ctx, r, run, since)
	if over {
		in.unstick(r)
		fmt.Fprintf(in.Out, "%s %s: %s\n", in.id(r.Task.Ref.ID), r.Skill, overText(w))

		return true, nil
	}

	r.begun, r.idleSince = true, time.Time{}

	if reported(r, run, since) {
		in.noteStuck(r, run)
	} else {
		in.unstick(r)
	}

	return false, nil
}
