package api

import (
	"context"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/state"
)

// liveRuns is the machine's live runs, read from their state files. A
// saved board's run facts are as old as its last full read, so every
// reader of a row's progress lays these over it.
func liveRuns(ctx context.Context) []*state.Run {
	runs, _ := state.List(state.Dir(ctx), time.Now(), state.TTL())

	return runs
}

// liveRunOf is the newest live run on the row's task: the one in its worktree,
// else one in the main checkout that names the task.
func liveRunOf(runs []*state.Run, r lookaround.Row, checkout string) *state.Run {
	var out *state.Run

	for _, run := range runs {
		if run.Root == "" {
			continue
		}

		root := gitx.Resolved(run.Root)

		var own bool

		switch {
		case r.Where.Worktree != "":
			own = root == gitx.Resolved(r.Where.Worktree)
		case checkout != "":
			own = root == gitx.Resolved(checkout) && strings.EqualFold(run.Task, r.Key)
		}

		if own && (out == nil || run.Updated.After(out.Updated)) {
			out = run
		}
	}

	return out
}

// progressOf is a row's progress as every page reads it: the board's own,
// with the task's live run over it and each part given its address. The
// board, the Day and the task card all convert here, so they agree.
//
//nolint:lostfield // the row's other fields are the callers' to convert
func progressOf(r lookaround.Row, runs []*state.Run, project, checkout string) *f10v1.Progress {
	if r.Progress == nil {
		return nil
	}

	p := r.Progress.WithRun(liveRunOf(runs, r, checkout))

	out := &f10v1.Progress{
		Step: p.Step, Guessed: p.Guessed, Round: int32(p.Round), //nolint:gosec // a review round
		Mover: p.Mover, Who: p.Who, Viewer: p.Viewer, Move: p.Move,
		Part: int32(p.Part), Left: p.Left, Declared: p.Declared, //nolint:gosec // a count of requests
		Holds: p.Holds,
	}

	for _, part := range p.Parts {
		m := &f10v1.Part{Number: prNumber(part.Number), Url: part.URL}
		if m.GetUrl() == "" {
			m.Url = requestURL(project, part.Number)
		}

		if !part.MergedAt.IsZero() {
			m.MergedAt = timestamppb.New(part.MergedAt)
		}

		out.Parts = append(out.Parts, m)
	}

	return out
}
