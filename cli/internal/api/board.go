package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/scope"
)

type boardService struct{ sup Supervisor }

func (s *boardService) GetBoard(
	ctx context.Context,
	req *connect.Request[f10v1.GetBoardRequest],
) (*connect.Response[f10v1.GetBoardResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())
	stateView := m.GetView() == f10v1.BoardView_BOARD_VIEW_STATE
	now := time.Now()

	span, err := boardSpan(m, c, stateView, now)
	if err != nil {
		return nil, err
	}

	cfg, cfgPath, err := scope.ReadBoardConfig()
	if err != nil {
		return nil, err
	}

	// one pipeline whatever the scope: a checkout alone is a scope of one
	var entries []scope.ScopeEntry

	if len(m.GetCheckouts())+len(m.GetGroups()) > 0 || m.GetAll() {
		items, err := scope.ScopeItemsOf(
			m.GetCheckouts(),
			m.GetGroups(),
			m.GetAll(),
			scope.BoardConfigFile,
			cfg.Repos,
			cfgPath,
		)
		if err != nil {
			return nil, err
		}

		if entries = scope.BindScope(ctx, items, "board"); len(entries) == 0 {
			return nil, errors.New("the scope names no project: the groups and roots given matched none")
		}
	} else {
		t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "board")
		if err != nil {
			return nil, err
		}

		entries = []scope.ScopeEntry{{Dir: t.Dir, Target: t}}
	}

	o := output(c)
	saved := m.GetFreshness() == f10v1.BoardFreshness_BOARD_FRESHNESS_SAVED
	boards, fromFile := board.Collect(
		ctx, entries, &o.Stderr, now, span, stateView, m.GetRemote(), saved, board.People(cfg.People),
	)

	pb, err := boardMessage(ctx, boards[0])
	if err != nil {
		return nil, err
	}

	view, err := json.Marshal(boards)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.GetBoardResponse{
		Board: pb, View: view, Printed: printedOf(o), Saved: fromFile[0],
	}), nil
}

// boardSpan is the window a board reads: one named as f10 board names it,
// read against the user's workdays, else since, else today or the last
// working day.
func boardSpan(m *f10v1.GetBoardRequest, c *f10v1.CallerContext, stateView bool, now time.Time) (board.Span, error) {
	if since := m.GetSince(); since != nil && m.GetWindow() == "" && c == nil {
		span := board.Span{
			Named: &lookaround.Window{Since: since.AsTime(), Chosen: "since " + since.AsTime().Format(time.DateTime)},
		}
		if stateView {
			span.Named = &lookaround.Window{Since: since.AsTime()}
		}

		return span, nil
	}

	span, err := board.ResolveSpan(m.GetWindow(), stateView, now, scope.ReadWorkdays)
	if err != nil && c == nil {
		return span, invalid(err.Error())
	}

	return span, err
}

// boardMessage is the board's message with the user's own rows marked, by
// index, as boardWith fills the tasks: the round trip keeps the rows in order.
//
//nolint:lostfield // boardOf carries every field; this adds the one mark the board's JSON lacks
func boardMessage(ctx context.Context, b lookaround.Board) (*f10v1.Board, error) {
	pb, err := boardOf(b)
	if err != nil {
		return nil, err
	}

	mine, known := board.Owned(ctx, b)
	pb.ReaderKnown = known

	for i, own := range mine {
		pb.Rows[i].Mine = own
	}

	if b.Feed != nil {
		changes, _ := board.OwnChanges(ctx, b)
		for i, own := range changes {
			pb.Feed.Rows[i].Mine = own
		}
	}

	// the one conversion the Day and the card make too, live run included
	runs := liveRuns(ctx)
	for i, r := range b.Rows {
		pb.Rows[i].Progress = progressOf(r, runs, b.Project.ID, b.Project.Checkout)
	}

	named(pb, func(ids []string) map[string]ledger.TaskRef { return ledger.LookupRefs(ctx, b.Project.ID, ids) })

	return pb, nil
}

// named gives each row keyed by a task and holding none a task ref: the id,
// with the title and address lookup knows. The tracker lists open tasks
// only, so a finished row has no task of its own, in either view. A change
// with no request may be keyed by its branch, so it is a task only where
// lookup knows it.
func named(pb *f10v1.Board, lookup func(ids []string) map[string]ledger.TaskRef) {
	var ids []string

	bare := func(task *f10v1.BoardTask, key string) bool { return task == nil && taskKey(key) }

	for _, r := range pb.GetRows() {
		if bare(r.GetTask(), r.GetKey()) {
			ids = append(ids, r.GetKey())
		}
	}

	for _, r := range pb.GetFeed().GetRows() {
		if bare(r.GetTask(), r.GetKey()) {
			ids = append(ids, r.GetKey())
		}
	}

	if len(ids) == 0 {
		return
	}

	refs := map[string]ledger.TaskRef{}
	for id, ref := range lookup(ids) {
		refs[strings.ToUpper(id)] = ref
	}

	taskOf := func(key string) (*f10v1.BoardTask, bool) {
		ref, ok := refs[strings.ToUpper(key)]

		return &f10v1.BoardTask{
			Ref: &f10v1.TaskRef{Id: key, Title: ref.Title, Url: ref.URL, ApiUrl: ref.APIURL},
		}, ok
	}

	for _, r := range pb.GetRows() {
		if bare(r.GetTask(), r.GetKey()) {
			r.Task, _ = taskOf(r.GetKey())
		}
	}

	for _, r := range pb.GetFeed().GetRows() {
		if !bare(r.GetTask(), r.GetKey()) {
			continue
		}

		if task, ok := taskOf(r.GetKey()); ok || r.GetPr() != nil {
			r.Task = task
		}
	}
}

// taskKey reports a row keyed by a task id, not by its request (#12, !12).
func taskKey(key string) bool {
	return key != "" && !strings.HasPrefix(key, "#") && !strings.HasPrefix(key, "!")
}

// boardOf is the board as f10 board --json prints it, which the Board
// message follows key for key, read into the message. It drops the keys
// the message lacks, so a board that gains a field never fails a call.
// board_test reads it strictly, so such a key fails there instead.
func boardOf(b lookaround.Board) (*f10v1.Board, error) {
	return boardWith(b, protojson.UnmarshalOptions{DiscardUnknown: true})
}

// boardWith reads the board's JSON into the message, all but its tasks.
// A task is flat in the JSON and nested under ref in the message, so
// boardTaskOf maps it by type. The view word becomes its enum. The version
// is dropped, because the API versions itself.
//
//nolint:lostfield // every other field goes through the board's JSON, which the message follows key for key
func boardWith(b lookaround.Board, opts protojson.UnmarshalOptions) (*f10v1.Board, error) {
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}

	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}

	switch b.View {
	case lookaround.ViewState:
		obj["view"] = f10v1.BoardView_BOARD_VIEW_STATE.String()
	case lookaround.ViewFeed:
		obj["view"] = f10v1.BoardView_BOARD_VIEW_CHANGES.String()
	default:
		delete(obj, "view")
	}

	delete(obj, "version")
	dropTasks(obj["rows"])

	if feed, ok := obj["feed"].(map[string]any); ok {
		dropTasks(feed["rows"])
	}

	if raw, err = json.Marshal(obj); err != nil {
		return nil, err
	}

	var out f10v1.Board
	if err := opts.Unmarshal(raw, &out); err != nil {
		return nil, err
	}

	for i, r := range b.Rows {
		out.Rows[i].Task = boardTaskOf(r.Task)

		members := out.GetRows()[i].GetBundle().GetMembers()
		if r.Bundle == nil || len(members) != len(r.Bundle.Members) {
			continue
		}

		for j, m := range r.Bundle.Members {
			members[j].Task = memberRef(m)
		}
	}

	if b.Feed != nil {
		for i, r := range b.Feed.Rows {
			out.Feed.Rows[i].Task = boardTaskOf(r.Task)
		}
	}

	return &out, nil
}

// dropTasks takes the task out of each row of a JSON row list.
// A bundle's member loses its task and its key too, because the message
// names a member by its task's ref.
func dropTasks(rows any) {
	list, _ := rows.([]any)
	for _, r := range list {
		row, ok := r.(map[string]any)
		if !ok {
			continue
		}

		delete(row, "task")

		bundle, _ := row["bundle"].(map[string]any)
		members, _ := bundle["members"].([]any)

		for _, m := range members {
			if member, ok := m.(map[string]any); ok {
				delete(member, "task")
				delete(member, "key")
			}
		}
	}
}

// memberRef is a bundle member's task as the message names it: its id, with
// the title and addresses the board holds.
func memberRef(m lookaround.Member) *f10v1.TaskRef {
	if m.Task == nil {
		return &f10v1.TaskRef{Id: m.Key}
	}

	return boardTaskOf(m.Task).GetRef()
}

// boardTaskOf is a board row's task as the message holds it, nil for a
// row with none.
func boardTaskOf(t *lookaround.Task) *f10v1.BoardTask {
	if t == nil {
		return nil
	}

	out := &f10v1.BoardTask{
		Ref:      &f10v1.TaskRef{Id: t.ID, Title: t.Title, Url: t.URL, ApiUrl: t.APIURL},
		Status:   t.Status,
		Priority: t.Priority,
		Assignee: t.Assignee,
		After:    t.After,
	}
	if !t.Created.IsZero() {
		out.Created = timestamppb.New(t.Created)
	}

	return out
}
