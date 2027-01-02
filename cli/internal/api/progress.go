package api

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// progressOf is a row's progress as every page reads it: the board's own, each
// part given its address. The board, Now and the task card all convert here,
// so they agree. The saved board lays the machine's live facts over itself.
func progressOf(r lookaround.Row, project string) *f10v1.Progress {
	if r.Progress == nil {
		return nil
	}

	return progressMsg(*r.Progress, project)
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

	if !p.Since.IsZero() {
		out.Since = timestamppb.New(p.Since)
	}

	if !p.SlowAt.IsZero() {
		out.SlowAt = timestamppb.New(p.SlowAt)
		out.Look = p.Look
	}

	if w := p.AgentWait; w != nil {
		out.AgentWait = &f10v1.AgentWait{Kind: w.Kind, Tool: w.Tool, Workspace: w.Workspace}
	}

	if a := p.About; a != nil {
		out.About = &f10v1.MoveAbout{What: a.What, Why: a.Why, Kind: a.Kind, Hold: a.Hold, ShipsWith: a.ShipsWith}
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
