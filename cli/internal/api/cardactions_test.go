package api

import (
	"slices"
	"testing"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/nextaction"
)

// A card offers what its stage's next move is, and nothing a stage does not
// call for. Where only a person merges, an open PR is a link, while a merged
// one is still finished here, because that finish only cleans up.
func TestCardActions(t *testing.T) {
	t.Parallel()

	const (
		answer  = f10v1.CardActionKind_CARD_ACTION_KIND_ANSWER
		resume  = f10v1.CardActionKind_CARD_ACTION_KIND_RESUME
		finish  = f10v1.CardActionKind_CARD_ACTION_KIND_FINISH
		openPR  = f10v1.CardActionKind_CARD_ACTION_KIND_OPEN_PR
		start   = f10v1.CardActionKind_CARD_ACTION_KIND_START
		settle  = f10v1.CardActionKind_CARD_ACTION_KIND_SETTLE
		id      = "FT-9"
		merging = true
	)

	ed := edition.Default
	command := func(c nextaction.Command) lookaround.Next { return lookaround.Next{Command: c.For(ed, id)} }
	pr := lookaround.Where{PR: &lookaround.PRRef{Number: 34}}

	for _, c := range []struct {
		name        string
		row         lookaround.Row
		clickMerges bool
		stopped     bool
		want        []f10v1.CardActionKind
	}{
		{
			"ready",
			lookaround.Row{Stage: lookaround.StageReady, Where: pr, Next: command(nextaction.Finish)},
			merging, false,
			[]f10v1.CardActionKind{finish},
		},
		{
			"ready, only a person merges",
			lookaround.Row{Stage: lookaround.StageReady, Where: pr, Next: command(nextaction.Finish)},
			!merging, false,
			[]f10v1.CardActionKind{openPR},
		},
		{"ready, its description behind the head", lookaround.Row{
			Stage: lookaround.StageReady, Where: pr, Next: lookaround.Next{Text: "refresh the PR's description"},
		}, merging, false, nil},
		{
			"merged, unfinished",
			lookaround.Row{Stage: lookaround.StageMergedUnfinished, Where: pr, Next: command(nextaction.Finish)},
			merging, false,
			[]f10v1.CardActionKind{finish},
		},
		{"merged, unfinished, only a person merges", lookaround.Row{
			Stage: lookaround.StageMergedUnfinished, Where: pr, Next: command(nextaction.Finish),
		}, !merging, false, []f10v1.CardActionKind{finish}},
		{
			"not started",
			lookaround.Row{Stage: lookaround.StageNext, Next: command(nextaction.Start)},
			merging, false,
			[]f10v1.CardActionKind{start},
		},
		{
			"planned, with a worktree",
			lookaround.Row{Stage: lookaround.StagePlanned, Next: command(nextaction.Ship)},
			merging, false, nil,
		},
		{
			"in review, findings open",
			lookaround.Row{Stage: lookaround.StageInReview, Next: command(nextaction.Resolve)},
			merging, false,
			[]f10v1.CardActionKind{settle},
		},
		{
			"in review, waiting",
			lookaround.Row{Stage: lookaround.StageInReview, Next: lookaround.Next{Text: "waiting on review"}},
			merging, false, nil,
		},
		{
			"an ask waits, its batch stopped",
			lookaround.Row{
				Stage: lookaround.StageAsksWaiting, StageFrom: lookaround.FromLocal, Next: command(nextaction.Status),
			},
			merging, true,
			[]f10v1.CardActionKind{answer, resume},
		},
		{
			"a review's findings ask",
			lookaround.Row{Stage: lookaround.StageAsksWaiting, StageFrom: lookaround.FromTrace},
			merging, false, nil,
		},
		{
			"a stopped batch",
			lookaround.Row{Stage: lookaround.StageImplementing, Next: lookaround.Next{Text: "in progress"}},
			merging, true,
			[]f10v1.CardActionKind{resume},
		},
		{"done", lookaround.Row{Stage: lookaround.StageDone}, merging, false, nil},
	} {
		c.row.Key, c.row.Task = id, &lookaround.Task{ID: id}

		got := cardActions(c.row, cardSources{
			ed: ed, clickMerges: c.clickMerges, stopped: func(string) bool { return c.stopped },
		})

		var kinds []f10v1.CardActionKind
		for _, a := range got {
			kinds = append(kinds, a.GetKind())

			if (a.GetKind() == settle) != (a.GetCommand() != "") {
				t.Errorf("%s: %v carries command %q", c.name, a.GetKind(), a.GetCommand())
			}
		}

		if !slices.Equal(kinds, c.want) {
			t.Errorf("%s: actions = %v, want %v", c.name, kinds, c.want)
		}
	}

	// a request that names no task offers nothing
	if got := cardActions(lookaround.Row{Key: "#34", Stage: lookaround.StageReady}, cardSources{ed: ed}); got != nil {
		t.Errorf("a row with no task offers %v", got)
	}
}
