package api

import (
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

func boardTask() *lookaround.Task {
	return &lookaround.Task{
		ID:       "FT-1",
		Title:    "Do a thing",
		URL:      "https://example.com/1",
		Status:   "open",
		Priority: "high",
		Assignee: "someone",
		After:    "FT-0",
		Created:  time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
	}
}

func checkRef(t *testing.T, where string, got *f10v1.BoardTask) {
	t.Helper()

	ref := got.GetRef()
	if ref.GetId() != "FT-1" || ref.GetTitle() != "Do a thing" || ref.GetUrl() != "https://example.com/1" {
		t.Fatalf("%s: task ref lost: %+v", where, ref)
	}

	if got.GetStatus() != "open" || got.GetPriority() != "high" || got.GetAssignee() != "someone" ||
		got.GetAfter() != "FT-0" || !got.GetCreated().AsTime().Equal(boardTask().Created) {
		t.Fatalf("%s: task fields lost: %+v", where, got)
	}
}

// A state row and a feed row keep their task's id, title and url, which
// the board writes flat and the message holds under ref.
func TestBoardOfKeepsTaskRef(t *testing.T) {
	t.Parallel()

	state, err := boardOf(lookaround.Board{
		View: lookaround.ViewState,
		Rows: []lookaround.Row{{Key: "FT-1", Task: boardTask()}, {Key: "#7"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	checkRef(t, "state row", state.GetRows()[0].GetTask())

	if state.GetRows()[1].GetTask() != nil {
		t.Fatalf("a row with no task got one: %+v", state.GetRows()[1].GetTask())
	}

	feed, err := boardOf(lookaround.Board{
		View: lookaround.ViewFeed,
		Feed: &lookaround.Feed{Rows: []lookaround.FeedRow{{Key: "FT-1", Task: boardTask()}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	checkRef(t, "feed row", feed.GetFeed().GetRows()[0].GetTask())
}

// Every key of a fully set board has a field in the message, so a field
// added to one side alone fails here instead of vanishing on the wire.
func TestBoardOfMatchesTheMessage(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	pr := &lookaround.PRRef{
		Number: 7, Title: "t", URL: "u", State: "open", Draft: true,
		Head: "h", Base: "b", Mergeable: "clean", Checks: "green",
	}
	who := lookaround.Who{
		Agent: "a", AgentStatus: "idle", Model: "m", Author: "x",
		Assignees: []string{"x"}, Reviewers: []string{"y"}, Committers: []string{"z"}, Person: "x",
	}
	strict := protojson.UnmarshalOptions{}

	for _, b := range []lookaround.Board{
		{
			Version: 1, GeneratedAt: at, View: lookaround.ViewState,
			Project: lookaround.Project{ID: "i", Name: "n", Host: "gh", Checkout: "c", Remote: true, LocalOnly: true},
			Window:  lookaround.Window{Since: at, End: at, Chosen: "today", Fallback: true},
			Sources: []lookaround.Source{{Name: "host", OK: true, Skipped: true, Error: "e", Notes: []string{"n"}, TookMS: 3}},
			Rows: []lookaround.Row{{
				Key: "FT-1", Task: boardTask(), Stage: "review", StageFrom: "pr", Who: who,
				Where:     lookaround.Where{PR: pr, Branch: "b", Worktree: "w", Workspace: "s", BranchLeft: true},
				Review:    &lookaround.ReviewFacts{Step: "s", Round: 1, Open: 1, Asks: 1, Approvals: 1, ChangesRequested: 1, RemoteOpen: true},
				BlockedBy: []string{"FT-0"}, LastActivity: at,
				Next: lookaround.Next{Command: "f10 start FT-1", Text: "start it"},
			}},
		},
		{
			View: lookaround.ViewFeed,
			Feed: &lookaround.Feed{
				Rows: []lookaround.FeedRow{{
					Group: "started", Key: "FT-1", Task: boardTask(), PR: pr, From: "f", Who: who,
					Owes: "x", Abandoned: true, Summary: "s", At: at,
					Related: []lookaround.RelatedPR{{Number: 6, URL: "u", State: "merged", Relation: "follow-up"}},
				}},
				Quiet: lookaround.Quiet{Count: 1, Oldest: at},
			},
		},
	} {
		if _, err := boardWith(b, strict); err != nil {
			t.Fatalf("%s board: %v", b.View, err)
		}
	}
}
