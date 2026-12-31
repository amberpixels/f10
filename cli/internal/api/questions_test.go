package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/boardsnap"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

const question = "1. Keep the old name? [yes | no]"

// asking is a followed project whose board was saved while FT-1's run asked.
func asking(t *testing.T) (*followedProject, *state.Run) {
	t.Helper()
	t.Setenv("F10_INBOX_DIR", t.TempDir())
	t.Setenv("F10_STATE_DIR", t.TempDir())

	f := followedAt(t)
	path := boardsnap.Path(boardsnap.Key(t.Context(), f.project, f.main()))

	snap, ok := boardsnap.Load(path)
	if !ok {
		t.Fatal("no saved board")
	}

	at := time.Now().Add(-30 * time.Minute).Truncate(time.Second)
	run := &state.Run{
		Session: "s1",
		Root:    f.main(),
		Task:    "FT-1",
		Plan:    "done",
		Ship:    "blocked",
		Leaf:    "judge",
		Updated: at,
		Ask:     question,
		AskAt:   at,
	}

	snap.ReadAt[lookaround.SourceLocal] = snap.At
	snap.Facts.Local = &lookaround.Local{
		Runs:      []state.Run{*run},
		Worktrees: []lookaround.Worktree{{Path: f.main(), Branch: "main"}},
		Branches:  map[string]lookaround.Branch{},
		Asks:      map[string]lookaround.Asked{"FT-1": {Open: true, At: at, Text: question}},
	}

	if err := snap.Save(path); err != nil {
		t.Fatal(err)
	}

	return f, run
}

func (f *followedProject) main() string {
	if m := f.target.Layout.MainRoot; m != "" {
		return m
	}

	return f.target.Layout.CheckoutRoot
}

func (f *followedProject) save(t *testing.T, r *state.Run) {
	t.Helper()

	if err := r.Save(t.Context(), state.Dir(t.Context()), r.Updated); err != nil {
		t.Fatal(err)
	}
}

// raise puts the run's question in the inbox, held by batch drive.
func (f *followedProject) raise(t *testing.T, r *state.Run, drive int) asks.Ask {
	t.Helper()

	return testkit.Raised(t, asks.Dir(t.Context()), asks.Ask{
		Task: "FT-1", Root: f.target.Layout.StorageRoot.Path(), Main: f.main(), Worktree: r.Root,
		Text: r.Ask, AskedAt: r.AskAt, Session: r.Session, Drive: drive,
	})
}

// moves is FT-1's progress as the task's page, Now, the candidates and the
// state board give it. A task on Now is no candidate, so that one is read first.
func (f *followedProject) moves(t *testing.T) map[string]*f10v1.Progress {
	t.Helper()

	out := map[string]*f10v1.Progress{}
	arts := &artifactService{sup: f.sup, kinds: taskfiles.All()}

	card, err := arts.GetTaskCard(
		t.Context(),
		connect.NewRequest(&f10v1.GetTaskCardRequest{Project: f.dir, Task: "FT-1"}),
	)
	if err != nil {
		t.Fatal(err)
	}

	out["card"] = card.Msg.GetCard().GetProgress()

	b, err := (&boardService{sup: f.sup}).GetBoard(t.Context(), connect.NewRequest(&f10v1.GetBoardRequest{
		Project: f.dir, View: f10v1.BoardView_BOARD_VIEW_STATE, Freshness: f10v1.BoardFreshness_BOARD_FRESHNESS_SAVED,
	}))
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range b.Msg.GetBoard().GetRows() {
		if r.GetKey() == "FT-1" {
			out["board"] = r.GetProgress()
		}
	}

	src, err := f.days.sources(t.Context(), connect.NewRequest(&f10v1.GetNowRequest{}), f.dir, nil)
	if err != nil {
		t.Fatal(err)
	}

	row, ok := src.rows()["FT-1"]
	if !ok {
		t.Fatal("Now's rows have no FT-1")
	}

	// what Now and the candidates both draw a row with
	out["now and candidates"] = src.progress(row)

	return out
}

func (f *followedProject) wantMove(t *testing.T, mover, move string) {
	t.Helper()

	for page, p := range f.moves(t) {
		if p.GetMover() != mover || p.GetMove() != move {
			t.Errorf("%s: %s %q, want %s %q", page, p.GetMover(), p.GetMove(), mover, move)
		}
	}
}

// A question whose run ended, with nothing in the inbox, is asked nowhere.
func TestAnEndedRunsQuestionIsAskedNowhere(t *testing.T) {
	f, _ := asking(t)
	f.wantMove(t, lookaround.MoverPerson, "review it")
}

// The run keeps its question until its turn reports, after the answer.
func TestAnAnsweredQuestionIsTheAgentsMove(t *testing.T) {
	f, run := asking(t)
	f.save(t, run)

	a := f.raise(t, run, 0)
	f.wantMove(t, lookaround.MoverPerson, "answer the question")

	if _, err := asks.Claim(asks.Dir(t.Context()), a.Key(), asks.ByAPI, "1. yes", true, time.Now()); err != nil {
		t.Fatal(err)
	}

	f.wantMove(t, lookaround.MoverAgent, "takes your answer")
}

// A stopped batch takes no answer by itself, and its question outlives the run.
func TestAStoppedBatchsQuestion(t *testing.T) {
	f, run := asking(t)

	a := f.raise(t, run, 7)
	f.wantMove(t, lookaround.MoverPerson, "answer the question")
	f.save(t, run)

	if _, err := asks.Claim(asks.Dir(t.Context()), a.Key(), asks.ByAPI, "1. yes", false, time.Now()); err != nil {
		t.Fatal(err)
	}

	f.wantMove(t, lookaround.MoverPerson, "resume its batch: it stopped before it took your answer")
}

// An agent that went on without an answer leaves nothing in the inbox.
func TestAQuestionItsAgentLeftCloses(t *testing.T) {
	f, run := asking(t)
	f.raise(t, run, 0)

	run.Ask, run.AskAt, run.Ship, run.Leaf, run.Updated = "", time.Time{}, "running", "implement", time.Now()
	f.save(t, run)
	f.wantMove(t, lookaround.MoverAgent, "at implement")

	if open, _ := asks.Open(asks.Dir(t.Context())); len(open) != 0 {
		t.Errorf("the inbox still holds %d", len(open))
	}
}

// A verdict written after the full read is the next move at once.
func TestAVerdictAfterTheFullRead(t *testing.T) {
	f, _ := asking(t)

	dir := f.target.Layout.StorageRoot.Verdicts("FT-1")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	body := "task: FT-1\nsubject: plan FT-1\nverdict: rethink\nreason: x\nrun: standalone\n\n## Argument\n\nx\n"
	if err := os.WriteFile(filepath.Join(dir, "1.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	f.wantMove(t, lookaround.MoverPerson, "plan it again: judged rethink")
}

// A task's page has each of its answers, whatever became of the task.
func TestTheCardHasEveryAnsweredQuestion(t *testing.T) {
	f, run := asking(t)

	for i, by := range []string{asks.ByAPI, asks.ByCancelled} {
		run.AskAt = run.AskAt.Add(time.Duration(i) * time.Minute)
		a := f.raise(t, run, 7)

		if _, err := asks.Claim(
			asks.Dir(t.Context()),
			a.Key(),
			by,
			"1. no",
			false,
			run.AskAt.Add(time.Second),
		); err != nil {
			t.Fatal(err)
		}
	}

	// the board holds no row of a task finished long ago
	src := noSources(t)
	src.questions = func(id string) []asks.Ask {
		return asks.TaskHistory(asks.Dir(t.Context()), f.target.Layout.StorageRoot.Path(), id)
	}
	card := taskCard(f.target.Layout.StorageRoot, "FT-1", src)

	got := card.GetQuestions()
	if len(got) != 2 || got[1].GetQuestions()[0].GetAnswer() != "no" ||
		!got[0].GetAnsweredAt().AsTime().After(got[1].GetAnsweredAt().AsTime()) {
		t.Errorf("questions = %v", got)
	}
}

// A run reports nothing while its agent waits, so an old question stays.
func TestAQuestionOutlivesTheRunsTTL(t *testing.T) {
	f, run := asking(t)
	run.AskAt = run.AskAt.Add(-30 * time.Hour)
	run.Updated = run.AskAt
	f.save(t, run)
	f.raise(t, run, 0)
	f.wantMove(t, lookaround.MoverPerson, "answer the question")
}
