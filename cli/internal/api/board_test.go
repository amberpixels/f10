package api

import (
	"reflect"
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

// fill sets every field of v, recursing into structs, pointers and one
// element of each slice, so the board's JSON carries every key it has.
func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			v.Set(reflect.ValueOf(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)))

			return
		}

		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i))
			}
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	case reflect.String:
		v.SetString("x")
	case reflect.Int, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Bool:
		v.SetBool(true)
	default:
		panic("fill: no value for " + v.Type().String())
	}
}

// Every key a fully set board writes has a field in the message, so a
// field added to the board alone fails here instead of vanishing on the wire.
func TestBoardOfMatchesTheMessage(t *testing.T) {
	t.Parallel()

	var b lookaround.Board

	fill(reflect.ValueOf(&b).Elem())

	for _, view := range []string{lookaround.ViewState, lookaround.ViewFeed} {
		b.View = view
		if _, err := boardWith(b, protojson.UnmarshalOptions{}); err != nil {
			t.Fatalf("%s board: %v", view, err)
		}
	}
}
