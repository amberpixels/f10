package api

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/explainrun"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/target"
)

type explainService struct {
	sup    Supervisor
	runner *explainrun.Runner
}

func newExplainService(sup Supervisor) *explainService {
	return &explainService{sup: sup, runner: &explainrun.Runner{Background: sup.Background}}
}

func (s *explainService) StartExplain(
	ctx context.Context,
	req *connect.Request[f10v1.StartExplainRequest],
) (*connect.Response[f10v1.StartExplainResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "explain")
	if err != nil {
		return nil, err
	}

	subject, err := subjectOf(t, m)
	if err != nil {
		return nil, err
	}

	run, rec, err := s.runner.Start(ctx, t, explainrun.Request{
		Subject: subject, Asked: m.GetAsked(), Again: m.GetAgain(), Env: s.env(c, t),
	})
	if err != nil {
		return nil, explainError(err)
	}

	if rec != nil {
		return connect.NewResponse(&f10v1.StartExplainResponse{
			Current: recordsOf(ctx, repoOf(t), []records.Record{*rec})[0],
		}), nil
	}

	return connect.NewResponse(&f10v1.StartExplainResponse{Run: explainRunOf(run)}), nil
}

func (s *explainService) AskExplain(
	ctx context.Context,
	req *connect.Request[f10v1.AskExplainRequest],
) (*connect.Response[f10v1.AskExplainResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "explain")
	if err != nil {
		return nil, err
	}

	run, err := s.runner.Ask(ctx, t, explainrun.Question{
		Record: m.GetName(), Beat: int(m.GetBeat()), Text: m.GetQuestion(), Env: s.env(c, t),
		File: func(f explainrun.File) *explainrun.File {
			got, err := fileSubject(t, taskFile(f))
			if err != nil {
				return nil
			}

			return got.File
		},
	})
	if err != nil {
		return nil, explainError(err)
	}

	return connect.NewResponse(&f10v1.AskExplainResponse{Run: explainRunOf(run)}), nil
}

func (s *explainService) StopExplain(
	ctx context.Context,
	req *connect.Request[f10v1.StopExplainRequest],
) (*connect.Response[f10v1.StopExplainResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "explain")
	if err != nil {
		return nil, err
	}

	run, err := s.runner.Stop(ctx, t.Layout.StorageRoot, m.GetRun())
	if err != nil {
		return nil, explainError(err)
	}

	return connect.NewResponse(&f10v1.StopExplainResponse{Run: explainRunOf(run)}), nil
}

func (s *explainService) ListExplainRuns(
	ctx context.Context,
	req *connect.Request[f10v1.ListExplainRunsRequest],
) (*connect.Response[f10v1.ListExplainRunsResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "explain")
	if err != nil {
		return nil, err
	}

	var runs []explainrun.Run

	if m.GetRun() == "" {
		runs = explainrun.List(t.Layout.StorageRoot)
	} else {
		run, err := explainrun.Get(t.Layout.StorageRoot, m.GetRun())
		if err != nil {
			return nil, explainError(err)
		}

		runs = append(runs, run)
	}

	out := &f10v1.ListExplainRunsResponse{}
	for _, r := range runs {
		out.Runs = append(out.Runs, explainRunOf(r))
	}

	return connect.NewResponse(out), nil
}

// env is the environment the model runs in: the local caller's, else the
// newest session's, which knows where claude is and who is signed in. The
// stored one was filtered for the project that registered it, so it is
// filtered again for this one.
func (s *explainService) env(c *f10v1.CallerContext, t *target.Target) []string {
	env := c.GetEnv()
	if len(env) == 0 {
		env = s.sup.SessionEnv()
	}

	if len(env) == 0 {
		env = os.Environ()
	}

	return explainrun.Env(env, t.Effective.BatchEnv)
}

func subjectOf(t *target.Target, m *f10v1.StartExplainRequest) (explainrun.Subject, error) {
	switch s := m.GetSubject().(type) {
	case *f10v1.StartExplainRequest_Text:
		return explainrun.Subject{Text: s.Text}, nil
	case *f10v1.StartExplainRequest_Task:
		return explainrun.Subject{Task: s.Task}, nil
	case *f10v1.StartExplainRequest_Request:
		return explainrun.Subject{Request: int(s.Request)}, nil
	case *f10v1.StartExplainRequest_File:
		return fileSubject(t, s.File)
	case *f10v1.StartExplainRequest_Run:
		return sameSubject(t, m, s.Run)
	}

	return explainrun.Subject{}, invalid("the request names nothing to explain")
}

// sameSubject is what an ended run explained, and gives m the words it was
// asked in.
func sameSubject(t *target.Target, m *f10v1.StartExplainRequest, id string) (explainrun.Subject, error) {
	run, err := explainrun.Get(t.Layout.StorageRoot, id)
	if err != nil {
		return explainrun.Subject{}, explainError(err)
	}

	if m.GetAsked() == "" {
		m.Asked = run.Asked
	}

	kind, what, _ := strings.Cut(run.About, " ")

	switch kind {
	case "task":
		return explainrun.Subject{Task: what}, nil
	case "request":
		n, err := strconv.Atoi(what)

		return explainrun.Subject{Request: n}, err
	case "file":
		if f, ok := explainrun.FileOf(run.About); ok {
			return fileSubject(t, taskFile(f))
		}
	case "path", "text":
		return explainrun.Subject{Text: run.Subject}, nil
	}

	return explainrun.Subject{}, invalid("that run answered a question: ask it again under its explain")
}

// taskFile names a file by the words an explain's about keeps.
//
//nolint:lostfield // it names the file, whose title and content are read later
func taskFile(f explainrun.File) *f10v1.TaskFile {
	return &f10v1.TaskFile{
		Task: f.Task, Name: f.Name,
		Kind: f10v1.ArtifactKind(f10v1.ArtifactKind_value["ARTIFACT_KIND_"+strings.ToUpper(f.Kind)]),
	}
}

// fileSubject reads one of a task's files, found in its listing as
// GetArtifact finds it.
func fileSubject(t *target.Target, f *f10v1.TaskFile) (explainrun.Subject, error) {
	if !artifactTask.MatchString(f.GetTask()) {
		return explainrun.Subject{}, invalid("the file names no task")
	}

	file, err := pick(listArtifacts(t.Layout.StorageRoot, f.GetTask()), f.GetKind(), f.GetName())
	if err != nil {
		return explainrun.Subject{}, err
	}

	if !strings.HasPrefix(file.GetContentType(), "text/") {
		return explainrun.Subject{}, invalid("only a file of text can be explained")
	}

	content, err := os.ReadFile(file.path)
	if err != nil {
		return explainrun.Subject{}, connect.NewError(connect.CodeNotFound, err)
	}

	return explainrun.Subject{File: &explainrun.File{
		Task: f.GetTask(), Kind: kindWord(f.GetKind()), Name: f.GetName(), Title: file.GetTitle(), Content: content,
	}}, nil
}

// explainError gives a refusal the code a client tells it by.
func explainError(err error) error {
	var code connect.Code

	_, bad := errors.AsType[explainrun.InvalidError](err)
	_, busy := errors.AsType[explainrun.BusyError](err)

	switch {
	case bad, errors.Is(err, records.ErrNoBeat):
		code = connect.CodeInvalidArgument
	case busy:
		code = connect.CodeResourceExhausted
	case errors.Is(err, explainrun.ErrNoRun), errors.Is(err, records.ErrNotFound):
		code = connect.CodeNotFound
	case errors.Is(err, records.ErrNoBeats), errors.Is(err, explainrun.ErrElsewhere):
		code = connect.CodeFailedPrecondition
	default:
		// codeOf knows the rest, a daemon that is stopping among them
		return err
	}

	return connect.NewError(code, err)
}

var explainStates = map[string]f10v1.ExplainState{
	explainrun.Running:     f10v1.ExplainState_EXPLAIN_STATE_RUNNING,
	explainrun.Done:        f10v1.ExplainState_EXPLAIN_STATE_DONE,
	explainrun.Failed:      f10v1.ExplainState_EXPLAIN_STATE_FAILED,
	explainrun.Stopped:     f10v1.ExplainState_EXPLAIN_STATE_STOPPED,
	explainrun.Interrupted: f10v1.ExplainState_EXPLAIN_STATE_INTERRUPTED,
}

//nolint:lostfield // the slot and the matching key stay on this machine
func explainRunOf(r explainrun.Run) *f10v1.ExplainRun {
	stamp := func(at time.Time) *timestamppb.Timestamp {
		if at.IsZero() {
			return nil
		}

		return timestamppb.New(at)
	}

	out := &f10v1.ExplainRun{
		Id: r.ID, Subject: r.Subject, Asked: r.Asked, Task: r.Task, State: explainStates[r.State], Reason: r.Reason,
		Started: stamp(r.Started), Ended: stamp(r.Ended), Record: r.Record,
		Question: r.Question, Beat: int32(r.Beat), Whole: r.Whole, //nolint:gosec // a beat's place
	}

	// a question's own words stand in question
	if r.Question != "" {
		out.Asked = ""
	}

	return out
}
