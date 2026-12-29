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
	"github.com/amberpixels/f10/cli/internal/state"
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

			if _, err := propose(src, proposal("FT-1")); err != nil {
				t.Fatal(err)
			}

			onDay := mustDay(t, &dayService{}, src, "2026-12-28").GetTasks()[0].GetProgress()

			cards := noSources(t)
			cards.project = b.Project.ID
			cards.saved = func() (lookaround.Board, bool) { return b, true }
			onCard := taskCard(storage.Root(t.TempDir()), "FT-1", cards).GetProgress()

			if !proto.Equal(onBoard, onDay) || !proto.Equal(onBoard, onCard) {
				t.Errorf("progress differs:\nboard %v\nday   %v\ncard  %v", onBoard, onDay, onCard)
			}
		})
	}
}

// A saved board's run facts are old, so a live run is laid over the row:
// a running agent takes the move, and a question hands it to the person.
func TestProgressTakesTheLiveRun(t *testing.T) {
	t.Parallel()

	wt := t.TempDir()
	row := lookaround.Row{
		Key:   "FT-1",
		Where: lookaround.Where{Worktree: wt},
		Progress: &lookaround.Progress{
			Step: lookaround.StepBuilt, Mover: lookaround.MoverPerson, Who: "ann", Move: "review it",
			Part: 2, Parts: []lookaround.Part{{Number: 10}},
		},
	}

	running := &state.Run{
		Root: wt, Task: "FT-1", Ship: "running", Leaf: "review:local", At: 5,
		Pipeline: []string{"plan", "judge", "implement", "pr", "review:local", "judge", "cleanup", "pr", "finish"},
	}
	elsewhere := &state.Run{Root: t.TempDir(), Task: "FT-1", Ship: "running", Leaf: "implement"}

	p := progressOf(row, []*state.Run{elsewhere, running}, "github.com/acme/widgets", "")
	if p.GetMover() != lookaround.MoverAgent || p.GetMove() != "at review:local (5 of 9)" || p.GetWho() != "" {
		t.Errorf("a running agent: %v", p)
	}

	if p.GetParts()[0].GetUrl() != "https://github.com/acme/widgets/pull/10" {
		t.Errorf("a part with no address got %q", p.GetParts()[0].GetUrl())
	}

	asking := *running
	asking.Ship, asking.Ask = "blocked", "1. Merge now? [yes | no]"

	p = progressOf(row, []*state.Run{&asking}, "", "")
	if p.GetMover() != lookaround.MoverPerson || p.GetMove() != "answer the question" || p.GetWho() != "ann" {
		t.Errorf("a run that asks: %v", p)
	}

	if p := progressOf(row, []*state.Run{elsewhere}, "", ""); p.GetMove() != "review it" {
		t.Errorf("another checkout's run moved the row: %v", p)
	}

	if progressOf(lookaround.Row{Key: "FT-2"}, nil, "", "") != nil {
		t.Error("a row with no progress got one")
	}
}

// A follow-up request on a task the Day recorded as merged plans the task
// again on that request, as part 2. A declared part one stays finished for
// the Day and says what the task still owes.
func TestDayReopensATaskItsFollowUpContinues(t *testing.T) {
	row := dayRow("FT-1", "First", 11)
	src, host := daySrc(t, monday, row)
	s := &dayService{}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(5 * time.Minute), Title: "First"}
	s.check(t.Context(), src)

	landed := mustDay(t, s, src, "2026-12-28").GetTasks()[0]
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

	declared := mustDay(t, s, src, "2026-12-28").GetTasks()[0]
	if declared.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED ||
		declared.GetProgress().GetLeft() != "the CLI half" || declared.GetProgress().GetPart() != 2 {
		t.Errorf("a declared part one: %v", declared)
	}

	// part two is being built with no request yet: the Day says so too
	building := held
	building.Progress = &lookaround.Progress{
		Step: lookaround.StepBuilt, Mover: lookaround.MoverAgent, Move: "at implement",
		Part: 2, Parts: []lookaround.Part{{Number: 11}},
	}
	src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{building}}, true }

	if p := mustDay(t, s, src, "2026-12-28").GetTasks()[0].GetProgress(); p.GetStep() != lookaround.StepBuilt ||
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

	again := mustDay(t, s, src, "2026-12-28").GetTasks()[0]
	if again.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED || again.GetPr().GetNumber() != 14 ||
		again.GetProgress().GetStep() != lookaround.StepBuilt || again.GetProgress().GetPart() != 2 ||
		again.GetLandedAt() != nil {
		t.Errorf("after the follow-up opened: %v", again)
	}
}
