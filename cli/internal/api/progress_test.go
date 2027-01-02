package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// derived is the board look-around derives from one of its own fixtures.
func derived(t *testing.T, fixture string) lookaround.Board {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("..", "lookaround", "testdata", "derive", fixture+".facts.json"))
	if err != nil {
		t.Fatal(err)
	}

	var f lookaround.Facts
	if err := json.Unmarshal(raw, &f); err != nil { //nolint:musttag // a fixture's keys are the field names
		t.Fatal(err)
	}

	now := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)

	return lookaround.Derive(f, now, now.Add(-7*24*time.Hour))
}

// The board, the Day and the task card read one row's progress through one
// conversion, so a task shows the same step, mover and parts on each.
func TestProgressIsTheSameOnEverySurface(t *testing.T) {
	for _, fixture := range []string{
		"progress-skipped-steps", "progress-review-round-2", "progress-commits-after-review",
		"part-declared-block", "part-follow-up",
	} {
		t.Run(fixture, func(t *testing.T) {
			b := derived(t, fixture)

			pb, err := boardMessage(t.Context(), b)
			if err != nil {
				t.Fatal(err)
			}

			var onBoard *f10v1.Progress

			for _, r := range pb.GetRows() {
				if r.GetKey() == "FT-1" {
					onBoard = r.GetProgress()
				}
			}

			if onBoard.GetStep() == "" {
				t.Fatalf("the board's row has no progress: %v", pb.GetRows())
			}

			src, _ := daySrc(t, monday, b.Rows...)
			// a finished task with a follow-up is off the tracker, and the ledger names it
			src.refs = func([]string) map[string]ledger.TaskRef { return map[string]ledger.TaskRef{"FT-1": {ID: "FT-1"}} }

			if err := propose(src, proposal("FT-1")); err != nil {
				t.Fatal(err)
			}

			onNow := mustNow(t, &dayService{}, src).GetTasks()[0].GetProgress()

			cards := noSources(t)
			cards.project = b.Project.ID
			cards.saved = func() (lookaround.Board, bool) { return b, true }
			onCard := taskCard(storage.Root(t.TempDir()), "FT-1", cards).GetProgress()

			if !proto.Equal(onBoard, onNow) || !proto.Equal(onBoard, onCard) {
				t.Errorf("progress differs:\nboard %v\nnow   %v\ncard  %v", onBoard, onNow, onCard)
			}
		})
	}
}

// A follow-up request on a task recorded as merged plans the task again on
// that request, as part 2. A declared part one leaves the task on the table,
// which says what it still owes.
func TestNowReopensATaskItsFollowUpContinues(t *testing.T) {
	row := dayRow("FT-1", "First", 11)
	src, host := daySrc(t, monday, row)
	s := &dayService{}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(5 * time.Minute), Title: "First"}
	s.check(t.Context(), src)

	landed := mustNow(t, s, src).GetFinished()[0]
	if landed.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED ||
		landed.GetProgress().GetStep() != lookaround.StepDone {
		t.Fatalf("after the merge: %v", landed)
	}

	// part one declared: the board holds the row open at the next part
	held := dayRow("FT-1", "First", 11)
	held.Where.PR.State = forge.Merged
	held.Progress = &lookaround.Progress{
		Step: lookaround.StepIdea, Mover: lookaround.MoverPerson, Move: "the CLI half", Left: "the CLI half",
		Part: 2, Parts: []lookaround.Part{{Number: 11}},
	}
	src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{held}}, true }

	declared := mustNow(t, s, src).GetTasks()[0]
	if declared.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED ||
		declared.GetProgress().GetLeft() != "the CLI half" || declared.GetProgress().GetPart() != 2 {
		t.Errorf("a declared part one: %v", declared)
	}

	// part two is being built with no request yet: Now says so too
	building := held
	building.Progress = &lookaround.Progress{
		Step: lookaround.StepBuilt, Mover: lookaround.MoverAgent, Move: "at implement",
		Part: 2, Parts: []lookaround.Part{{Number: 11}},
	}
	src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{building}}, true }

	if p := mustNow(t, s, src).GetTasks()[0].GetProgress(); p.GetStep() != lookaround.StepBuilt ||
		p.GetPart() != 2 {
		t.Errorf("a later part in flight with no request: %v", p)
	}

	// a follow-up opens: the task is planned again, on the new request
	follow := dayRow("FT-1", "First", 14)
	follow.Progress = &lookaround.Progress{
		Step: lookaround.StepBuilt, Mover: lookaround.MoverPerson, Move: "review it",
		Part: 2, Parts: []lookaround.Part{{Number: 11}},
	}
	src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{follow}}, true }

	again := mustNow(t, s, src).GetTasks()[0]
	if again.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED || again.GetPr().GetNumber() != 14 ||
		again.GetProgress().GetStep() != lookaround.StepBuilt || again.GetProgress().GetPart() != 2 ||
		again.GetLandedAt() != nil {
		t.Errorf("after the follow-up opened: %v", again)
	}
}

// Every fact of a move reaches the message. The pages read these alone, and
// their tests cannot notice one that is not sent.
func TestAMovesFactsAreAllSent(t *testing.T) {
	t.Parallel()

	a := lookaround.About{
		What:      "review it",
		Why:       "2 commits",
		Kind:      lookaround.KindReview,
		Hold:      lookaround.HoldConflict,
		ShipsWith: "FT-2",
	}
	want := &f10v1.MoveAbout{What: "review it", Why: "2 commits", Kind: "review", Hold: "conflict", ShipsWith: "FT-2"}

	if got := progressMsg(lookaround.Progress{About: &a}, "").GetAbout(); !proto.Equal(got, want) {
		t.Errorf("about = %v, want %v", got, want)
	}

	if got := progressMsg(lookaround.Progress{}, "").GetAbout(); got != nil {
		t.Errorf("about = %v with no move", got)
	}
}
