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

	run := liveRunOf(runs, r, checkout)
	p := r.Progress.WithRun(run)

	// a question asked on the reader's own row is theirs to answer
	if run != nil && run.Ask != "" && p.Mover == lookaround.MoverPerson && r.Own {
		p.Viewer = true
	}

	return progressMsg(p, project)
}

// progressMsg is a progress as the messages carry it, each part given its
// address in project.
func progressMsg(p lookaround.Progress, project string) *f10v1.Progress {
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

// bundleOf is a lead row's bundle as the messages carry it, nil for a row
// with none. ref names a member's task with the title the caller knows.
func bundleOf(r lookaround.Row, project string, ref func(lookaround.Member) *f10v1.TaskRef) *f10v1.Bundle {
	if r.Bundle == nil {
		return nil
	}

	out := &f10v1.Bundle{}

	for _, m := range r.Bundle.Members {
		member := &f10v1.BundleMember{Task: ref(m), Pr: prRefOf(m.PR)}

		if m.Progress != nil {
			member.Progress = progressMsg(*m.Progress, project)
		}

		member.SignOff = signOffOf(m.SignOff)

		out.Members = append(out.Members, member)
	}

	return out
}

// signOffOf is a sign-off as the messages carry it, nil for none.
func signOffOf(s *lookaround.SignOff) *f10v1.SignOff {
	if s == nil {
		return nil
	}

	out := &f10v1.SignOff{Who: s.Who, Given: s.Given, By: s.By, Viewer: s.Viewer}
	if !s.At.IsZero() {
		out.At = timestamppb.New(s.At)
	}

	return out
}
