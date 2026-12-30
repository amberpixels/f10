package api

import (
	"cmp"
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/skillrun"
	"github.com/amberpixels/f10/cli/internal/start"
)

func (s *runService) StartSkill(
	ctx context.Context,
	req *connect.Request[f10v1.StartSkillRequest],
) (*connect.Response[f10v1.StartSkillResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	// before the host and the project, so a refused skill learns nothing else
	sk, err := skillrun.Find(edition.From(ctx), m.GetSkill())
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}

	args, err := sk.Args(m.GetArgs())
	if err != nil {
		return nil, invalid(err.Error())
	}

	if err := requireAgents(c); err != nil {
		return nil, err
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "skill")
	if err != nil {
		return nil, err
	}

	ctx = inSession(ctx, s.sup, c, t)
	o := output(c)

	r, notes, err := start.StartSkill(ctx, t, start.SkillRequest{
		Skill: sk.Name, Args: args, By: startedBy(c), Progress: &o.Stderr,
	})
	if err != nil {
		return nil, skillError(err)
	}

	return connect.NewResponse(&f10v1.StartSkillResponse{
		Run: skillRunOf(skillrun.Status{Run: r, State: skillrun.Working}), Notes: notes,
	}), nil
}

func (s *runService) ListSkillRuns(
	ctx context.Context,
	req *connect.Request[f10v1.ListSkillRunsRequest],
) (*connect.Response[f10v1.ListSkillRunsResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "skill")
	if err != nil {
		return nil, err
	}

	ctx = inSession(ctx, s.sup, c, t)

	host := start.HostNow(ctx)

	runs, err := start.SkillRuns(ctx, t, host)
	if err != nil {
		return nil, err
	}

	out := &f10v1.ListSkillRunsResponse{Skills: skillrun.Listed(edition.From(ctx))}
	for _, r := range runs {
		out.Runs = append(out.Runs, skillRunOf(r))
	}

	if host.Err != nil {
		out.Blocked = host.Err.Error()
	}

	return connect.NewResponse(out), nil
}

func (s *runService) CloseSkill(
	ctx context.Context,
	req *connect.Request[f10v1.CloseSkillRequest],
) (*connect.Response[f10v1.CloseSkillResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	if err := requireAgents(c); err != nil {
		return nil, err
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "skill")
	if err != nil {
		return nil, err
	}

	kept, err := start.CloseSkill(inSession(ctx, s.sup, c, t), t, m.GetSkill())
	if err != nil {
		return nil, skillError(err)
	}

	return connect.NewResponse(&f10v1.CloseSkillResponse{Kept: kept}), nil
}

// startedBy is who made the call, in the words a service's start has.
func startedBy(c *f10v1.CallerContext) string {
	switch {
	case c == nil:
		return byDashboard
	case c.GetSession() != "":
		return byAgent
	}

	return byPerson
}

// skillError gives a start's or a close's refusal its code. A window that
// names nothing is the caller's to correct, as is any refusal before the
// worktree is made.
func skillError(err error) error {
	if _, busy := errors.AsType[start.SkillBusyError](err); busy {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}

	switch {
	case errors.Is(err, start.ErrNoSkillRun):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, start.ErrNoHost):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, start.ErrSkillArgs):
		return connect.NewError(connect.CodeInvalidArgument, err)
	}

	return err
}

var skillStates = map[skillrun.State]f10v1.SkillRunState{
	skillrun.Starting: f10v1.SkillRunState_SKILL_RUN_STATE_STARTING,
	skillrun.Working:  f10v1.SkillRunState_SKILL_RUN_STATE_WORKING,
	skillrun.Asking:   f10v1.SkillRunState_SKILL_RUN_STATE_ASKING,
	skillrun.Reported: f10v1.SkillRunState_SKILL_RUN_STATE_REPORTED,
	skillrun.Stopped:  f10v1.SkillRunState_SKILL_RUN_STATE_STOPPED,
	skillrun.Unknown:  f10v1.SkillRunState_SKILL_RUN_STATE_UNKNOWN,
}

// skillRunOf leaves out the run's id and commit, the record's own bookkeeping.
func skillRunOf(st skillrun.Status) *f10v1.SkillRun {
	return &f10v1.SkillRun{
		Skill: st.Skill, Args: st.Args, State: skillStates[st.State], Step: st.Step, Why: st.Why,
		Ask: st.Ask, Report: st.Report, Started: timestamppb.New(st.Started), StartedBy: cmp.Or(st.By, byDashboard),
		Branch: st.Branch, Worktree: st.Worktree, WorkspaceId: st.Workspace, Agent: st.Agent,
	}
}
