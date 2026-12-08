package lookaround

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ref"
)

// The commands a row's next action names, each a CLI or a skill command
// under the edition. One table, so every renderer and the board skill print
// the same words.
var (
	cmdFinish  = cliCommand("finish %s")
	cmdStart   = cliCommand("start %s")
	cmdStatus  = skillCommand("status %s")
	cmdShip    = skillCommand("ship %s")
	cmdReview  = skillCommand("review %s")
	cmdResolve = skillCommand("resolve %s")
	cmdPlan    = skillCommand("plan %s")
	cmdCI      = skillCommand("resolve %s ci")
)

// A nextCommand is a format with one %s for the task id, under an edition.
type nextCommand func(edition.Edition) string

func cliCommand(format string) nextCommand {
	return func(e edition.Edition) string { return e.CLI() + " " + format }
}

func skillCommand(format string) nextCommand {
	return func(e edition.Edition) string { return "/" + e.Prefix() + format }
}

func (r *row) next(ed edition.Edition) {
	id := ""
	if !requestKey(r.Key) {
		id = r.Key
	}

	command := func(c nextCommand) Next {
		if id == "" {
			return Next{}
		}

		return Next{Command: fmt.Sprintf(c(ed), id)}
	}

	text := func(s string) Next { return Next{Text: s} }

	// drive merges and removes it in its own process: nothing is owed
	if r.driveFinishes() {
		r.Next = text("its batch finishes it")
		if a := r.Branch.Finish.Action; a != "" {
			r.Next = text("batch: " + a)
		}

		return
	}

	switch r.Stage {
	case StageDone:
		r.Next = Next{}
	case StageMergedUnfinished, StageReady:
		r.Next = command(cmdFinish)
	case StageAsksWaiting:
		if r.StageFrom == FromLocal {
			r.Next = command(cmdStatus)
		} else {
			r.Next = text("waiting on an answer")
		}
	case StageBlocked:
		switch {
		case len(r.BlockedBy) > 0:
			r.Next = text("waiting on " + strings.Join(r.BlockedBy, ", "))
		case r.stopped():
			r.Next = text(stoppedText(r))
		case r.Verdict == "rethink":
			r.Next = command(cmdPlan)
		default:
			r.Next = text("judged " + r.Verdict)
		}
	case StageInReview:
		switch {
		case r.Review != nil && r.Review.RemoteOpen:
			r.Next = command(cmdCI)
		case r.Review != nil && r.Review.Open > 0:
			r.Next = command(cmdResolve)
		case r.Review != nil && r.Review.ChangesRequested > 0:
			r.Next = text("changes requested")
		case r.running():
			r.Next = text("at " + r.Run.Leaf)
		default:
			r.Next = text("waiting on review")
		}
	case StagePROpen:
		r.Next = command(cmdReview)
	case StageImplementing:
		switch {
		case r.running():
			r.Next = text("at " + cmp.Or(r.Run.Leaf, "implement"))
		case r.Worktree != nil:
			r.Next = command(cmdShip)
		default:
			r.Next = text("in progress")
		}
	case StagePlanning:
		r.Next = command(cmdStatus)
	case StagePlanned:
		switch {
		case r.running():
			r.Next = command(cmdStatus)
		case r.Worktree != nil:
			r.Next = command(cmdShip)
		default:
			r.Next = command(cmdStart)
		}
	case StageNext:
		r.Next = command(cmdStart)
	}

	// a row with no task id gets the sentence a command would have been
	if r.Next == (Next{}) && r.Stage != StageDone {
		r.Next = text(map[string]string{
			StageMergedUnfinished: "merged, branch left behind",
			StageReady:            "ready to merge",
			StagePROpen:           "open, no review yet",
			StagePlanning:         "planning",
			StagePlanned:          "planned",
			StageNext:             "not started",
		}[r.Stage])
	}
}

// driveFinishes reports a row whose finish a running drive holds, read
// as `f10 status` reads it: ship done, with a PR open or merged.
func (r *row) driveFinishes() bool {
	if r.Branch == nil || r.Branch.Finish == nil || r.Run == nil || r.Run.Ship != "done" {
		return false
	}

	switch r.Stage {
	case StageReady, StagePROpen, StageMergedUnfinished:
		return true
	}

	return false
}

func stoppedText(r *row) string {
	phase, ok := r.Run.StoppedPhase()
	if !ok {
		phase = "ship"
	}

	out := phase + " " + r.Run.PhaseText(phase)

	if r.Run.Note != "" {
		out += ": " + r.Run.Note
	}

	return out
}

// AgentFor is the name start gave the task's agent in the worktree: the
// id and the suffix its branch carries, hashed with the path.
func AgentFor(id, branch, path string) string {
	head, _, _ := strings.Cut(branch, "/")
	suffix := ""

	if _, s := ref.SplitSuffix(head); s != "" && !strings.Contains(head, ref.Separator) {
		suffix = s
	}

	return agentctl.AgentName(id, suffix, path)
}
