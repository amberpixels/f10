package lookaround

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/state"
)

func TestRunWord(t *testing.T) {
	t.Parallel()

	pipeline := []string{"judge", "implement", "pr", "review:local", "judge", "cleanup", "pr"}

	for at, want := range []string{
		WordPlanned, WordBuilding, WordBuilt, WordReview, WordReview, WordReview, WordReviewed,
	} {
		for _, status := range []string{"running", "blocked"} {
			r := &state.Run{Ship: status, Pipeline: pipeline, At: at + 1, Leaf: pipeline[at]}
			if got := RunWord(r); got != want {
				t.Errorf("ship %s at %s (%d): %q, want %q", status, r.Leaf, r.At, got, want)
			}
		}
	}

	for name, c := range map[string]struct {
		run  *state.Run
		want string
	}{
		"no run":                 {nil, ""},
		"planning":               {&state.Run{Plan: "running", Ship: state.Upcoming}, WordPlanning},
		"a ship that ended":      {&state.Run{Plan: "done", Ship: "done"}, ""},
		"a judge with no flow":   {&state.Run{Ship: "running", Leaf: "judge"}, WordReview},
		"a catchup at the build": {&state.Run{Ship: "failed", Pipeline: pipeline, At: 2, Leaf: "catchup"}, WordBuilding},
	} {
		if got := RunWord(c.run); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Each line is one rule of docs/board.md's table of words.
func TestWordSaysWhatIsTrueNow(t *testing.T) {
	t.Parallel()

	at := func(status, leaf string) *state.Run {
		return &state.Run{
			Plan: "done", Ship: status, Leaf: leaf, Updated: time.Now(),
			Pipeline: []string{"implement", "pr", "review"},
		}
	}
	pr := func(reviewers ...string) *PR { return &PR{Status: forge.Open, Reviewers: reviewers} }

	for name, c := range map[string]struct {
		row  row
		step string
		want string
	}{
		"a worktree with nothing in it": {row{Worktree: &Worktree{}, place: StagePlanned}, StepPlanned, WordStarted},
		"a saved plan":                  {row{Worktree: &Worktree{}, Plan: true, place: StagePlanned}, StepPlanned, WordPlanned},
		"the plan phase":                {row{Worktree: &Worktree{}, place: StagePlanning}, StepPlanned, WordPlanning},
		"implement runs":                {row{Run: at("running", "implement"), place: StageImplementing}, StepBuilt, WordBuilding},
		"a build that stopped":          {row{Run: at("failed", "implement"), place: StageImplementing}, StepBuilt, WordBuilding},
		"commits and no run":            {row{Worktree: &Worktree{Ahead: 2}, place: StageImplementing}, StepBuilt, WordBuilding},
		"ship opens the request":        {row{Run: at("running", "pr"), place: StageImplementing}, StepBuilt, WordBuilt},
		"a ship that opens none":        {row{Run: at("done", ""), place: StageImplementing}, StepBuilt, WordBuilt},
		"a stop at the review":          {row{Run: at("blocked", "review"), place: StageImplementing}, StepBuilt, WordBuilt},
		"an open request":               {row{PR: pr(), place: StagePROpen}, StepBuilt, WordBuilt},
		"a review runs":                 {row{Run: at("running", "review"), place: StageInReview}, StepReviewed, WordReview},
		"open findings":                 {row{PR: pr(), Review: &ReviewFacts{Open: 2}, place: StageInReview}, StepReviewed, WordReview},
		"changes asked for":             {row{PR: pr(), Review: &ReviewFacts{ChangesRequested: 1}}, StepReviewed, WordReview},
		"a review nobody gave yet":      {row{PR: pr("ann")}, StepReviewed, WordReview},
		"a settled round":               {row{PR: pr("ann"), Findings: &Findings{Round: 1}}, StepReviewed, WordReviewed},
		"ready":                         {row{PR: pr()}, StepReady, WordReady},
	} {
		if got := c.row.word(c.step); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A build that runs again over a reviewed task is a build, in the key and
// in the word.
func TestABuildUnderWayIsNotReviewed(t *testing.T) {
	t.Parallel()

	r := row{
		PR: &PR{Status: forge.Open}, Findings: &Findings{Round: 1, Compared: true}, place: StageInReview,
		Run: &state.Run{Ship: "running", Leaf: "implement", At: 1, Pipeline: []string{"implement", "review"}},
	}

	if p := r.progress(); p.Step != StepBuilt || p.Word != WordBuilding {
		t.Errorf("progress = %s, %s", p.Step, p.Word)
	}
}
