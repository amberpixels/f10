package lookaround

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/state"
)

// stepOfPlace is the step a place stands in before the review facts move it.
var stepOfPlace = map[string]string{
	StageNext:             StepIdea,
	StagePlanning:         StepPlanned,
	StagePlanned:          StepPlanned,
	StageImplementing:     StepBuilt,
	StagePROpen:           StepBuilt,
	StageInReview:         StepReviewed,
	StageReady:            StepReady,
	StageMergedUnfinished: StepDone,
	StageDone:             StepDone,
}

// progress reads the row's step, mover and parts. The step comes from the
// place the row's own work reached, never from an ask or a block over it.
func (r *row) progress() *Progress {
	p := &Progress{Step: cmp.Or(stepOfPlace[r.place], StepIdea)}

	round := r.round()
	behind := 0

	switch r.place {
	case StagePROpen, StageImplementing, StageInReview:
		if round > 0 || r.place == StageInReview || r.atReview() {
			p.Step = StepReviewed
		}
	}

	// new work after the round returns the task to Built, unless a review
	// step is running over it now
	// a clean round over an older head is no longer a ready one either
	if (p.Step == StepReviewed || p.Step == StepReady) && r.open() && !r.atReview() && r.Findings != nil {
		switch {
		case !r.Findings.Compared:
			p.Guessed = r.Findings.Reviewed != "" && p.Step == StepReviewed
		case r.Findings.Behind > 0:
			p.Step, behind = StepBuilt, r.Findings.Behind
		}
	}

	// an absorbed task was built and reviewed on its own request. A sign-off
	// owed keeps any ready part at Reviewed: a lead's bar is its least
	// advanced member's
	if r.absorbed != nil && !r.followUp && p.Step != StepDone {
		p.Step = StepReady
	}

	if p.Step == StepReady && (len(r.owed) > 0 || len(r.waitsOn) > 0) {
		p.Step = StepReviewed
	}

	// a member whose own request is still open is the least advanced one
	for _, m := range r.waitsOn {
		if at := slices.Index(
			Steps,
			cmp.Or(stepOfPlace[m.place], StepBuilt),
		); p.Step != StepDone &&
			at < slices.Index(Steps, p.Step) {
			p.Step = Steps[at]
		}
	}

	if p.Step == StepReviewed && round > 1 {
		p.Round = round
	}

	p.Declared = r.open() && r.declared()

	r.setParts(p)
	p.Holds = r.holds(p.Step)
	r.move(p, behind)

	// the reader's own row is their move too, where the people map or the
	// host login names them as its person
	if p.Mover == MoverPerson && p.Who != "" && (p.Who == r.viewer || forge.SameLogin(p.Who, r.viewerLogin)) {
		p.Viewer = true
	}

	return p
}

// round is the current part's review round: the state block's on an open
// request, else the findings file's where it is later.
func (r *row) round() int {
	round := 0

	if b, ok := r.block(); ok && r.open() {
		round = b.Round
	}

	if r.Findings != nil {
		round = max(round, r.Findings.Round)
	}

	return round
}

// atReview is a run standing at a step the Reviewed step holds: a review,
// its fixes, the judge of the change, the cleanup.
func (r *row) atReview() bool {
	if !r.running() || r.Run.Ship != "running" {
		return false
	}

	switch flow.Parse(r.Run.Leaf).Step {
	case "review", "resolve", "cleanup":
		return true
	case "judge":
		return !planJudge(r.Run)
	}

	return false
}

// setParts lists the task's merged requests before the current part. A
// part still to start or in flight has every merged request before it, and
// a landed one has all but itself.
func (r *row) setParts(p *Progress) {
	var merged []Part

	for _, pr := range r.PRs {
		// a request merged into a bundle's branch is the part that bundle's request lands
		if pr.Status == forge.Merged && !pr.Nested {
			merged = append(merged, Part{Number: pr.Number, URL: pr.URL, MergedAt: pr.MergedAt})
		}
	}

	for _, s := range r.Series {
		if !slices.ContainsFunc(merged, func(m Part) bool { return m.Number == s.PR }) {
			merged = append(merged, Part{Number: s.PR, MergedAt: s.At})
		}
	}

	if len(merged) == 0 {
		return
	}

	slices.SortStableFunc(merged, func(a, c Part) int {
		return cmp.Or(a.MergedAt.Compare(c.MergedAt), cmp.Compare(a.Number, c.Number))
	})

	newest := merged[len(merged)-1]
	if p.Step == StepDone {
		merged = merged[:len(merged)-1]
	} else {
		p.Left = r.leftBy(newest.Number)
	}

	if len(merged) > 0 {
		p.Part, p.Parts = len(merged)+1, merged
	}
}

// leftBy is the line the merged request number left, where it declared a
// part: from its state block inside the window, else from its series end.
func (r *row) leftBy(number int) string {
	for _, pr := range r.PRs {
		if pr.Number == number && pr.Block != nil && pr.Block.Part {
			return pr.Block.Left
		}
	}

	for _, s := range r.Series {
		if s.PR == number && s.Part {
			return s.Left
		}
	}

	return ""
}

// AgentMove is what a running run is at, such as "at review:local (5 of 9)".
func AgentMove(run *state.Run) string {
	leaf := cmp.Or(run.Leaf, "work")
	if run.Leaf == "" && run.Plan == "running" {
		leaf = "plan"
	}

	out := "at " + leaf
	if run.At > 0 && len(run.Pipeline) > 0 {
		out += " (" + strconv.Itoa(run.At) + " of " + strconv.Itoa(len(run.Pipeline)) + ")"
	}

	return out
}

// WithRun lays a live run over a progress read from a saved board, whose
// run facts are as old as its last full read. A question the run asks is
// the person's move, and a running one is the agent's.
func (p Progress) WithRun(run *state.Run) Progress {
	if run == nil || p.Step == StepDone {
		return p
	}

	switch {
	case run.Ask != "":
		p.Mover, p.Move, p.Viewer = MoverPerson, moveAnswer, false
	case run.Ship == "running" || run.Plan == "running" || run.Capture == "running":
		p.Mover, p.Who, p.Viewer, p.Move = MoverAgent, "", false, AgentMove(run)
	}

	return p
}

// viewerName is the board's reader as the people map names them, else
// their host login.
func viewerName(f Facts) string {
	if f.Viewer == "" {
		return ""
	}

	return cmp.Or(personOf(f.People, "", f.Viewer, nil), f.Viewer)
}

// viewerReviews reports the request waiting on the reader's own review.
func (r *row) viewerReviews() bool {
	login := r.viewerLogin

	return login != "" && r.open() && slices.ContainsFunc(r.PR.Reviewers, func(x string) bool {
		return forge.SameLogin(x, login)
	})
}

// holds is what keeps the row's current part from merging, read from its
// facts alone, so a row an agent runs on and one not yet reviewed get
// theirs too. The order is the one a move names them in.
func (r *row) holds(step string) []string {
	if step == StepDone {
		return nil
	}

	var out []string

	add := func(on bool, hold string) {
		if on {
			out = append(out, hold)
		}
	}

	add(len(r.BlockedBy) > 0, HoldBase)
	add(r.Stage == StageBlocked && len(r.BlockedBy) == 0 && !r.stopped() && r.Verdict != "rethink", HoldVerdict)

	if rv := r.Review; rv != nil {
		add(rv.RemoteOpen || rv.Open > 0, HoldFindings)
		add(rv.ChangesRequested > 0, HoldChangesRequested)
	}

	if !r.open() {
		add(len(r.waitsOn) > 0, HoldMember)
		add(len(r.owed) > 0, HoldSignOff)

		return out
	}

	// a local round stands in for the requested review, as the move reads it
	asked := !r.PR.Draft && len(r.PR.Reviewers) > 0 && !r.viewerReviews()
	review := asked && (step == StepBuilt || step == StepReviewed && r.round() == 0)
	add(review, HoldReview)

	add(r.PR.Mergeable == forge.Conflicts, HoldConflict)
	add(r.PR.Mergeable == forge.Behind, HoldBehind)
	add(r.PR.Checks == forge.Red, HoldChecksRed)
	add(r.PR.Checks == forge.Pending, HoldChecksRunning)
	add(len(r.waitsOn) > 0, HoldMember)
	add(len(r.owed) > 0, HoldSignOff)
	// the host's rules are the reason only where nothing above explains the block
	explained := review || r.PR.Checks == forge.Red || r.PR.Checks == forge.Pending
	add(r.PR.Mergeable == forge.Blocked && !explained, HoldMergeRules)
	add(r.PR.Behind > 0, HoldDescription)

	return out
}
