package api

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/k1/reflectish"
	"google.golang.org/protobuf/encoding/protojson"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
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

// Every key a fully set board writes has a field in the message, so a
// field added to the board alone fails here instead of vanishing on the wire.
// Fill leaves interface, chan and func fields nil, so such a field is not
// covered: the board holds none.
func TestBoardOfMatchesTheMessage(t *testing.T) {
	t.Parallel()

	var b lookaround.Board

	reflectish.Fill(reflect.ValueOf(&b).Elem())

	for _, view := range []string{lookaround.ViewState, lookaround.ViewFeed} {
		b.View = view
		if _, err := boardWith(b, protojson.UnmarshalOptions{}); err != nil {
			t.Fatalf("%s board: %v", view, err)
		}
	}
}

// A failed source showing what it read earlier keeps its mark and the time
// of that data on the wire, and a saved board the time it was read.
func TestBoardOfKeepsAStaleSource(t *testing.T) {
	t.Parallel()

	readAt := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

	got, err := boardOf(lookaround.Board{
		View:        lookaround.ViewState,
		GeneratedAt: readAt.Add(time.Hour),
		Sources: []lookaround.Source{
			{Name: lookaround.SourceHost, Error: "HTTP 502", Stale: true, ReadAt: &readAt},
			{Name: lookaround.SourceTracker, OK: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	host, tracker := got.GetSources()[0], got.GetSources()[1]
	if !host.GetStale() || !host.GetReadAt().AsTime().Equal(readAt) || host.GetError() != "HTTP 502" {
		t.Errorf("the stale source lost a field: %+v", host)
	}

	if tracker.GetStale() || tracker.GetReadAt() != nil {
		t.Errorf("a fresh source reads as stale: %+v", tracker)
	}

	if !got.GetGeneratedAt().AsTime().Equal(readAt.Add(time.Hour)) {
		t.Errorf("generated_at = %v", got.GetGeneratedAt().AsTime())
	}
}

// The user's own rows are marked by index after the JSON round trip, so
// the mark must land on the row it was worked out for, for a caller on the
// socket and one on the tailnet alike: neither is part of the rule.
func TestBoardMessageMarksTheUsersRows(t *testing.T) {
	t.Parallel()

	b := lookaround.Board{
		View:   lookaround.ViewState,
		Viewer: "ana-l",
		Rows: []lookaround.Row{
			{Key: "FT-1", Task: boardTask(), Who: lookaround.Who{Person: "benk"}},
			{Key: "#7", Who: lookaround.Who{Person: "Ana-L"}},
			{Key: "FT-3", Who: lookaround.Who{}},
		},
	}

	pb, err := boardMessage(t.Context(), b)
	if err != nil {
		t.Fatal(err)
	}

	for i, want := range []bool{false, true, false} {
		if got := pb.GetRows()[i].GetMine(); got != want {
			t.Errorf("row %s mine = %v, want %v", pb.GetRows()[i].GetKey(), got, want)
		}
	}

	// with no login and no checkout to read an email from, nothing is marked
	b.Viewer = ""

	if pb, err = boardMessage(t.Context(), b); err != nil {
		t.Fatal(err)
	}

	for _, r := range pb.GetRows() {
		if r.GetMine() {
			t.Errorf("row %s is marked with no identity known", r.GetKey())
		}
	}
}

// A finished row has no task of its own, so it takes its name from the
// ledger, and a row keyed by its request stays as it is.
func TestNamedFillsARowWithNoTask(t *testing.T) {
	t.Parallel()

	pb := &f10v1.Board{Rows: []*f10v1.Row{
		{Key: "FT-1", Task: &f10v1.BoardTask{Ref: &f10v1.TaskRef{Id: "FT-1", Title: "Open"}}},
		{Key: "FT-2", Stage: "done"},
		{Key: "#7", Stage: "done"},
		{Key: "FT-3", Stage: "done"},
	}}

	var asked []string

	named(pb, func(ids []string) map[string]ledger.TaskRef {
		asked = ids

		return map[string]ledger.TaskRef{"ft-2": {ID: "FT-2", Title: "Second", URL: "https://example.com/2"}}
	})

	if got := strings.Join(asked, " "); got != "FT-2 FT-3" {
		t.Errorf("asked for %q, want the two task rows with no task", got)
	}

	rows := pb.GetRows()
	if got := rows[0].GetTask().GetRef().GetTitle(); got != "Open" {
		t.Errorf("a row with a task changed: %q", got)
	}

	if ref := rows[1].GetTask().GetRef(); ref.GetId() != "FT-2" || ref.GetTitle() != "Second" || ref.GetUrl() == "" {
		t.Errorf("FT-2 = %v, want the ledger's title and address", ref)
	}

	if rows[2].GetTask() != nil {
		t.Errorf("a request's row got a task: %v", rows[2].GetTask())
	}

	if ref := rows[3].GetTask().GetRef(); ref.GetId() != "FT-3" || ref.GetTitle() != "" {
		t.Errorf("FT-3 = %v, want the id alone", ref)
	}
}

// A finished task is off the tracker's list, so its change is named from the
// ledger, while a change keyed by its branch is no task.
func TestNamedCoversTheChanges(t *testing.T) {
	t.Parallel()

	pr := &f10v1.PrRef{Number: 9}
	pb := &f10v1.Board{Feed: &f10v1.Feed{Rows: []*f10v1.FeedRow{
		{Key: "FT-2", Pr: pr}, {Key: "FT-3", Pr: pr}, {Key: "#7", Pr: pr}, {Key: "fix-typo"}, {Key: "FT-4"},
	}}}

	named(pb, func([]string) map[string]ledger.TaskRef {
		return map[string]ledger.TaskRef{"FT-2": {ID: "FT-2", Title: "Second"}, "FT-4": {ID: "FT-4", Title: "Fourth"}}
	})

	var got []string
	for _, r := range pb.GetFeed().GetRows() {
		got = append(got, r.GetTask().GetRef().GetId()+"/"+r.GetTask().GetRef().GetTitle())
	}

	if want := "FT-2/Second FT-3/ / / FT-4/Fourth"; strings.Join(got, " ") != want {
		t.Errorf("tasks = %q, want %q", strings.Join(got, " "), want)
	}
}
