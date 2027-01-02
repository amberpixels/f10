package lookaround

import (
	"slices"

	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/state"
)

// The words of a task's road: what is true now of the step a task is in. The
// step keys say which one it is, and these whether it goes on or is over.
const (
	WordIdea     = "Idea"
	WordStarted  = "Started" // a worktree, and nothing planned or built in it yet
	WordPlanning = "Planning"
	WordPlanned  = "Planned"
	WordBuilding = "Building"
	WordBuilt    = "Built"
	WordReview   = "In review"
	WordReviewed = "Reviewed"
	WordReady    = "Ready"
	WordDone     = "Done"
)

// wordsOver is each step's word once it is over.
var wordsOver = map[string]string{
	StepIdea: WordIdea, StepPlanned: WordPlanned, StepBuilt: WordBuilt,
	StepReviewed: WordReviewed, StepReady: WordReady, StepDone: WordDone,
}

// WordOver is step's word with nothing known of what goes on.
func WordOver(step string) string { return wordsOver[step] }

// RunWord is the road's word for what a run is at or stopped on, "" for a
// run at no step of a plan or a ship.
func RunWord(run *state.Run) string {
	if run == nil {
		return ""
	}

	shipping := run.Ship == "running" || state.Stopped(run.Ship)

	switch {
	case !shipping && (run.Plan == "running" || state.Stopped(run.Plan)):
		return WordPlanning
	case !shipping:
		return ""
	}

	entries, at := run.Entries(), run.At-1
	if at < 0 || at >= len(entries) {
		at = slices.IndexFunc(entries, func(e flow.Entry) bool { return e.String() == run.Leaf })
	}

	step := flow.Parse(run.Leaf).Step
	if at >= 0 {
		step = entries[at].Step
	}

	switch step {
	case "implement":
		return WordBuilding
	case "review", "resolve", "cleanup":
		return WordReview
	case "judge":
		if at >= 0 && entries.JudgeKind(at) == "plan" && slices.ContainsFunc(entries, isStep("implement")) {
			return WordPlanned
		}

		return WordReview
	}

	before := entries[:max(at, 0)]

	switch {
	case slices.ContainsFunc(before, isStep("review")):
		return WordReviewed
	case slices.ContainsFunc(before, isStep("implement")):
		return WordBuilt
	}

	return WordBuilding
}

func isStep(name string) func(flow.Entry) bool {
	return func(e flow.Entry) bool { return e.Step == name }
}

// word is what is true now of step, which the row is in.
func (r *row) word(step string) string {
	var run string
	if r.running() || r.stopped() {
		run = RunWord(r.Run)
	}

	switch step {
	case StepPlanned:
		switch {
		case r.place == StagePlanning || run == WordPlanning:
			return WordPlanning
		case r.Worktree != nil && !r.Plan && run == "" && !r.planned():
			return WordStarted
		}
	case StepBuilt:
		switch {
		case run == WordBuilding:
			return WordBuilding
		case run != "" && run != WordPlanning && run != WordPlanned:
			return WordBuilt // a run past implement, wherever it stopped
		case r.place == StageImplementing && !r.shipped():
			return WordBuilding
		}
	case StepReviewed:
		if run == WordReview || r.reviewOwed() {
			return WordReview
		}
	}

	return wordsOver[step]
}

// planned is a run that says its plan is written, where no file is found.
func (r *row) planned() bool { return r.live() && (r.Run.Plan == "done" || r.Run.Plan == "prior") }

// shipped is a ship that ended, such as one whose flow opens no request.
func (r *row) shipped() bool { return r.live() && r.Run.Ship == "done" }

// reviewOwed is a review that still waits for something: its findings'
// verdicts, changes somebody asked for, or the review itself.
func (r *row) reviewOwed() bool {
	if rv := r.Review; rv != nil && (rv.RemoteOpen || rv.Open > 0 || rv.Asks > 0 || rv.ChangesRequested > 0) {
		return true
	}

	return r.open() && r.round() == 0 && len(r.PR.Reviewers) > 0
}
