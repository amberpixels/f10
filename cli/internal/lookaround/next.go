package lookaround

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/ref"
)

// The commands a row's next action names come from the one table every
// renderer, the board skill and a command's own next line share.
var (
	cmdFinish  = nextaction.Finish
	cmdStart   = nextaction.Start
	cmdStatus  = nextaction.Status
	cmdShip    = nextaction.Ship
	cmdReview  = nextaction.Review
	cmdResolve = nextaction.Resolve
	cmdPlan    = nextaction.Plan
	cmdCI      = nextaction.CI
)

func (r *row) next(ed edition.Edition) {
	id := ""
	if !requestKey(r.Key) {
		id = r.Key
	}

	command := func(c nextaction.Command) Next {
		if id == "" {
			return Next{}
		}

		return Next{Command: c.For(ed, id)}
	}

	text := func(s string) Next { return Next{Text: s} }

	// a command sent to it could be taken as the answer
	if r.waits() {
		r.Next = text(r.waitMove().line())

		return
	}

	// what goes on now is nobody's to start
	if r.under() && r.Stage != StageDone {
		r.Next = text(r.Doing.Text)

		return
	}

	// drive merges and removes it in its own process: nothing is owed
	if r.driveFinishes() {
		r.Next = text(r.batchFinish().line())

		return
	}

	// its bundle's merge lands it, so it has no finish of its own, and a
	// part somebody still has to accept waits for them
	if waits := r.absorbed != nil && !r.followUp || r.place == StageReady && (r.In != "" || r.bundleOwed); waits &&
		(r.Stage == StageReady || r.Stage == StageInReview) {
		var p Progress

		switch {
		case r.memberWait(&p):
			r.Next = text(p.Move)
		case r.signMove(&p):
			r.Next = text(p.Move)
		case r.In != "":
			r.Next = text("ships with " + r.In)
		default:
			r.Next = text("waiting on its bundle")
		}

		return
	}

	if r.answered() && r.Stage != StageDone && r.Stage != StageMergedUnfinished {
		r.Next = text(moveTakes)
		if r.Asked.Stopped {
			r.Next = text(moveResume.line())
		}

		return
	}

	// a run in progress has a note only where its halted batch does not finish
	// it (runwait.Settled), which is said at every stage it can be at
	if r.running() && r.Run.Note != "" {
		switch r.Stage {
		case StagePlanning, StagePlanned, StageImplementing, StagePROpen, StageInReview:
			r.Next = text(
				"at " + cmp.Or(
					r.Run.Leaf,
					r.Run.Furthest(),
				) + ": " + r.Run.Note + "; " + r.Run.Next + " takes it back in",
			)

			return
		}
	}

	switch r.Stage {
	case StageDone:
		r.Next = Next{}
	case StageReady:
		r.Next = command(cmdFinish)

		// a merge would squash the stale description into history. A head
		// this clone could not count keeps the finish, as finish itself
		// asks only about commits it counted
		if r.PR != nil && r.PR.Behind > 0 {
			r.Next = text("refresh the PR's description before merging: " + r.PR.Text)
		}
	case StageMergedUnfinished:
		r.Next = command(cmdFinish)
	case StageAsksWaiting:
		if r.StageFrom == FromLocal {
			r.Next = command(cmdStatus)
		} else {
			r.Next = text(r.reviewAsks())
		}
	case StageBlocked:
		switch {
		case len(r.BlockedBy) > 0:
			r.Next = text("waiting on " + strings.Join(r.BlockedBy, ", "))
		case r.stopped():
			r.Next = text(stoppedMove(r).line())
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

// batchFinish is the move of a finish a running drive holds, with its own
// word for it where it has one.
func (r *row) batchFinish() About {
	if a := r.Branch.Finish.Action; a != "" {
		return About{What: "batch", Why: a}
	}

	return About{What: "its batch finishes it"}
}

// doingMove is a step on record as a move.
func doingMove(d drivestore.Doing) About {
	a := About{What: cmp.Or(d.What, d.Text), Why: d.Why}
	if d.Step == drivestore.StepSettle {
		a.Hold = HoldConflict
	}

	return a
}

func stoppedMove(r *row) About {
	phase, ok := r.Run.StoppedPhase()
	if !ok {
		phase = "ship"
	}

	return About{What: phase + " " + r.Run.PhaseText(phase), Why: r.Run.Note}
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

// The move lines more than one rule writes.
const (
	moveAnswer = "answer the question"
	moveTakes  = "takes your answer"
	moveStart  = "start it"

	moveTerminal = "answer its agent in the terminal"
)

var (
	moveResume = About{What: "resume its batch", Why: "it stopped before it took your answer"}
	moveReview = About{What: "review it", Kind: KindReview}
	moveRead   = About{What: "read the review"}
)

// moverOf is whose move a step on record is.
var moverOf = map[string]string{
	drivestore.ByDrive: MoverDrive, drivestore.ByAgent: MoverAgent, drivestore.ByWait: MoverBlocked,
}

// move says whose move the row waits on and what it is, by the same cases
// next reads, so a command and its sentence never part. The text names no
// command: that stays in Next. behind counts new commits after the review.
func (r *row) move(p *Progress, behind int) {
	persons := func(a About) { p.Mover, p.Who = MoverPerson, r.Who.Person; p.say(a) }
	person := func(text string) { persons(About{What: text}) }
	agent := func(text string) { p.Mover = MoverAgent; p.say(About{What: text}) }
	blocked := func(text string) { p.Mover = MoverBlocked; p.say(About{What: text}) }

	// the agent runs on this machine, so the person at it is the reader
	if r.waits() {
		p.Mover, p.Who, p.Viewer = MoverPerson, r.viewer, true
		p.say(r.waitMove())
		p.AgentWait = r.wait

		return
	}

	if r.under() && r.Stage != StageDone {
		p.Mover = moverOf[r.Doing.By]
		p.say(doingMove(*r.Doing))
		p.Since, p.SlowAt, p.Look = r.Doing.Since, r.Doing.SlowAt, r.Doing.Look

		return
	}

	if r.driveFinishes() {
		p.Mover = MoverAgent
		p.say(r.batchFinish())

		return
	}

	switch r.Stage {
	case StageDone:
		return
	case StageMergedUnfinished:
		person("clean up the worktree")

		return
	case StageAsksWaiting:
		if r.asks() {
			persons(About{What: moveAnswer, Kind: KindAnswer})
		} else {
			person(r.reviewAsks())
		}

		return
	}

	if r.answered() {
		if r.Asked.Stopped {
			persons(moveResume)
		} else {
			agent(moveTakes)
		}

		return
	}

	if r.Stage == StageBlocked {
		switch {
		case len(r.BlockedBy) > 0:
			blocked("waiting on " + strings.Join(r.BlockedBy, ", "))
		case r.stopped():
			persons(stoppedMove(r))
		case r.Verdict == "rethink":
			persons(About{What: "plan it again", Why: "judged rethink"})
		default:
			blocked("judged " + r.Verdict)
		}

		return
	}

	if r.running() {
		agent(AgentMove(r.Run))

		return
	}

	// a task its bundle's merge lands owes no merge of its own
	// a bundle whose own request is ready waits for the member that is not
	if r.place == StageReady && r.memberWait(p) {
		return
	}

	if r.absorbed != nil && !r.followUp || p.Step == StepReady && (r.In != "" || r.bundleOwed && len(r.owed) == 0) {
		r.memberMove(p)

		return
	}

	switch p.Step {
	case StepIdea:
		switch {
		case p.Left != "":
			person(p.Left)
		case p.Part > 1:
			person("part " + strconv.Itoa(p.Part) + " is not started")
		default:
			person(moveStart)
		}
	case StepPlanned:
		if r.Worktree != nil {
			person("start the build")
		} else {
			person(moveStart)
		}
	case StepBuilt:
		switch {
		case behind > 0:
			persons(About{
				What: "review it again", Why: Plural(behind, "commit") + " after the review", Kind: KindReviewAgain,
			})
		case r.open() && !r.PR.Draft:
			r.reviewMove(p, moveReview)
		case r.Worktree != nil:
			person("go on with the build")
		default:
			person("in progress")
		}
	case StepReviewed:
		r.reviewedMove(p)
	case StepReady:
		switch {
		case r.PR != nil && r.PR.Behind > 0:
			person("refresh the description, then merge")
		case r.PR == nil:
			persons(About{What: "finish it", Why: "every subtask is done"})
		default:
			person("sanity check and merge")
		}
	}
}

// waitMove is the move of an agent that waits in its pane: what it waits
// for where that is known, and where the pane is.
func (r *row) waitMove() About {
	var at []string

	switch r.wait.Kind {
	case observe.WaitQuestion:
		at = append(at, "a question")
	case observe.WaitPermission:
		if r.wait.Tool != "" {
			at = append(at, "a permission for "+r.wait.Tool)
		} else {
			at = append(at, "a permission")
		}
	}

	if r.wait.Workspace != "" {
		at = append(at, "in workspace "+r.wait.Workspace)
	}

	return About{What: moveTerminal, Why: strings.Join(at, ", ")}
}

// reviewAsks is the move of review findings left for a person to decide,
// counted by the request's state block. The inbox holds none of them.
func (r *row) reviewAsks() string {
	if b, _ := r.block(); b.Asks > 1 {
		return "answer the review's " + Plural(b.Asks, "question")
	}

	return "answer the review's question"
}

// reviewMove is a request waiting on a review: the reader's own move where
// they are asked, someone else's where others are, else the row's person's.
func (r *row) reviewMove(p *Progress, own About) {
	switch {
	case r.viewerReviews():
		p.Mover, p.Who, p.Viewer = MoverPerson, r.viewer, true
		p.say(moveReview)
	case r.open() && len(r.PR.Reviewers) > 0:
		p.Mover = MoverBlocked
		p.say(About{What: "waiting on a review by " + strings.Join(r.PR.Reviewers, ", ")})
	default:
		p.Mover, p.Who = MoverPerson, r.Who.Person
		p.say(own)
	}
}

// reviewedMove is what a reviewed part still owes before it is ready.
func (r *row) reviewedMove(p *Progress) {
	settle := func(text, hold string) {
		p.Mover, p.Who = MoverPerson, r.Who.Person
		p.say(About{What: text, Hold: hold})
	}
	person := func(text string) { settle(text, "") }

	switch rv := r.Review; {
	case rv != nil && rv.RemoteOpen:
		settle("settle the remote review", HoldFindings)
	case rv != nil && rv.Open > 0:
		settle("settle "+Plural(rv.Open, "open finding"), HoldFindings)
	case rv != nil && rv.ChangesRequested > 0:
		settle("changes requested", HoldChangesRequested)
	case r.open() && r.round() == 0 && len(r.PR.Reviewers) > 0:
		r.reviewMove(p, moveRead)
	case !r.open():
		person("open the request")
	case r.PR.Draft:
		person("take it out of draft")
	case r.holdMove(p):
	case r.memberWait(p):
	case r.signMove(p):
	case r.round() == 0:
		r.reviewMove(p, moveRead)
	default:
		person("check why it cannot merge")
	}
}

// holdMoves is the move a request's own hold asks for, by its word.
var holdMoves = map[string]struct{ mover, text string }{
	HoldConflict:      {MoverPerson, "settle the conflicts with the base"},
	HoldBehind:        {MoverPerson, "bring the base in"},
	HoldChecksRed:     {MoverPerson, "fix the red checks"},
	HoldChecksRunning: {MoverBlocked, "waiting on the checks"},
	HoldMergeRules:    {MoverBlocked, "waiting on the host's merge rules"},
}

// holdMove writes the move of the first hold that has one, so the words a
// reader ranks by and the sentence a person reads never part.
func (r *row) holdMove(p *Progress) bool {
	for _, h := range p.Holds {
		m, ok := holdMoves[h]
		if !ok {
			continue
		}

		p.Mover = m.mover
		p.say(About{What: m.text, Hold: h})
		if m.mover == MoverPerson {
			p.Who = r.Who.Person
		}

		return true
	}

	return false
}
