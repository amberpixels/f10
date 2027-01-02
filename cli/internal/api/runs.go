package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drive"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/mcp"
	"github.com/amberpixels/f10/cli/internal/printed"
	"github.com/amberpixels/f10/cli/internal/prpart"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// runService embeds no Unimplemented handler, so a method added to runs.proto
// fails the build until it has one.
type runService struct {
	sup Supervisor
}

// Drive, ListDrives and CancelDrive are deprecated, and v1 keeps their fields.
func (*runService) Drive(
	context.Context,
	*connect.Request[f10v1.DriveRequest],
) (*connect.Response[f10v1.DriveResponse], error) {
	return nil, deprecatedRPC(f10v1connect.RunServiceDriveProcedure)
}

func (*runService) ListDrives(
	context.Context,
	*connect.Request[f10v1.ListDrivesRequest],
) (*connect.Response[f10v1.ListDrivesResponse], error) {
	return nil, deprecatedRPC(f10v1connect.RunServiceListDrivesProcedure)
}

func (*runService) CancelDrive(
	context.Context,
	*connect.Request[f10v1.CancelDriveRequest],
) (*connect.Response[f10v1.CancelDriveResponse], error) {
	return nil, deprecatedRPC(f10v1connect.RunServiceCancelDriveProcedure)
}

func deprecatedRPC(procedure string) error {
	return connect.NewError(connect.CodeUnimplemented, errors.New(procedure+" is not implemented"))
}

func (s *runService) GetRunStatus(
	ctx context.Context,
	req *connect.Request[f10v1.GetRunStatusRequest],
) (*connect.Response[f10v1.GetRunStatusResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())
	o := output(c)

	rep, err := s.statusReport(ctx, m, c, &o.Stderr)
	if err != nil {
		return nil, o.Wrap(noRunError(err))
	}

	view, err := json.Marshal(rep)
	if err != nil {
		return nil, err
	}

	var runs []*f10v1.RunStatus

	// a parent's rows are its subtasks, and no run of the task asked about
	subtasks := subtasksOf(m, rep)
	if len(subtasks) > 0 {
		// where a merged request stands is an extra, so a board that cannot be read leaves it out
		if t, terr := callerTarget(ctx, s.sup, m.GetProject(), c, "status"); terr == nil {
			saved, _ := savedBoard(ctx, t)
			standSubtasks(subtasks, saved, ledger.Where(ctx, cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)).Project)
		}
	}

	// a sentence alone carries no run
	if rep.Kind != statusview.ReportLine && subtasks == nil {
		var buf bytes.Buffer
		if err := statusview.Render(statusview.StatusView{Out: &buf, Warn: io.Discard, JSON: true}, rep); err != nil {
			return nil, err
		}

		if runs, err = runStatuses(buf.Bytes()); err != nil {
			return nil, err
		}
	}

	return connect.NewResponse(&f10v1.GetRunStatusResponse{
		Runs: runs, View: view, Printed: printedOf(o), Subtasks: subtasks,
	}), nil
}

// noRunError gives a task with no run the not-found code, so a client tells
// that normal state from a failure. A no-run answer the tracker's failure
// stands behind stays a failure, whose cause the reader warned about.
func noRunError(err error) error {
	if unread, none := statusview.NoRun(err); !none || unread != nil {
		return err
	}

	return connect.NewError(connect.CodeNotFound, err)
}

// subtasksOf is the rows of a parent asked about by task, nil for any
// other report: what a session launched is rows too, and those are runs.
func subtasksOf(m *f10v1.GetRunStatusRequest, rep statusview.Report) []*f10v1.Subtask {
	if m.GetTask() == "" || rep.Kind != statusview.ReportRows {
		return nil
	}

	out := make([]*f10v1.Subtask, 0, len(rep.Rows))

	for _, r := range rep.Rows {
		out = append(out, &f10v1.Subtask{
			Id: r.ID, Title: r.Title, Url: r.URL, Stage: r.Stage, Step: r.Step, Pr: r.PR, PrState: r.PRState,
			Checks: r.Checks,
		})
	}

	return out
}

// standSubtasks adds what the saved board has of each subtask: where its
// merged request stands, and its bar. The status is the newer read of the
// two, so a subtask it calls done is done whatever the board says.
func standSubtasks(subtasks []*f10v1.Subtask, saved lookaround.Board, project string) {
	requests, rows := map[string]*lookaround.PRRef{}, map[string]lookaround.Row{}

	for _, r := range saved.Rows {
		rows[strings.ToUpper(r.Key)] = r

		if pr := r.Where.PR; pr != nil && pr.URL != "" {
			requests[pr.URL] = pr
		}
	}

	for _, s := range subtasks {
		if pr := requests[s.GetPr()]; pr != nil && s.GetPrState() == pr.State {
			s.PrHeldBy, s.PrLandedOn = pr.HeldBy, pr.LandedOn
		}

		if row, ok := rows[strings.ToUpper(s.GetId())]; ok {
			s.Progress = progressOf(row, project)
		}

		switch {
		case s.GetStage() == statusview.StageDone:
			s.Progress = landedProgress(s.GetProgress(), false)
		case s.GetProgress() == nil && s.GetStage() == statusview.StageNotStarted:
			s.Progress = &f10v1.Progress{Step: lookaround.StepIdea}
		}
	}
}

func (s *runService) Start(
	ctx context.Context,
	req *connect.Request[f10v1.StartRequest],
) (*connect.Response[f10v1.StartResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	mode, err := startMode(m.GetMode())
	if err != nil {
		return nil, err
	}

	// the exclusive pairs, then Herdr, then the task, in f10 start's order
	if err := start.RefuseFlags(
		start.Request{Mode: mode, Flow: m.GetFlow(), After: m.GetAfter(), Base: m.GetBase()},
	); err != nil {
		return nil, invalid(err.Error())
	}

	if err := requireAgents(c); err != nil {
		return nil, err
	}

	token, task := startToken(m)
	if strings.TrimSpace(token) == "" {
		return nil, invalid("start needs a task id")
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "start")
	if err != nil {
		return nil, err
	}

	ctx = inSession(ctx, s.sup, c, t)

	argv, flow, err := flowStart(ctx, t, m, token, task, mode)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	// a drive of tasks that are all closed would run nothing: a discussion
	// tells the user what shipped them instead
	var sw *start.Switch
	if flow {
		// before the line is parsed for good, so the batch holds tracker ids
		promoted, notes, err := start.PromoteArgs(ctx, t, argv)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}

		argv = promoted

		a, err := drivectl.ParseDriveArgs(argv)
		if err != nil {
			return nil, invalid(err.Error())
		}

		if sw = start.ClosedSwitch(ctx, t, a); sw == nil {
			if err := start.MergedStart(ctx, t, a); err != nil {
				return nil, err
			}

			return s.startDrive(ctx, t, c, argv, a, notes)
		}
	}

	sr := start.Request{
		Token: token,
		Mode:  mode,
		Flow:  m.GetFlow(),
		Pace:  m.GetPace(),
		After: m.GetAfter(),
		Base:  m.GetBase(),
		Task:  task,
		Agent: m.GetAgent(),
		Model: m.GetModel(),
		Note:  m.GetNote(),
		Also:  m.GetTasks(),
	}

	if sw != nil {
		sr = start.Request{
			Token: sw.Token, Mode: launch.ModeDiscuss, After: sw.After, Base: sw.Base, Agent: sw.Agent, Also: sw.Tasks,
		}
	}

	in, err := start.Prepare(ctx, t, sr)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	if sw != nil {
		in.Notes = append([]string{sw.Note}, in.Notes...)
	}

	o := output(c)
	in.Progress = &o.Stderr

	l, err := start.Launch(ctx, in)
	if err != nil {
		return nil, o.Wrap(err)
	}

	if err := start.WriteLaunched(ctx, &o.Stdout, in, l); err != nil {
		return nil, o.Wrap(err)
	}

	s.afterStart(ctx, &o.Stderr, t, c, in.Task.Label()+worktree.SuffixOf(in.Suffix))

	return connect.NewResponse(launchedReply(l, o)), nil
}

// launchedReply is the answer to a start that opened one task: what it
// opened, then the warnings and the task's own notes apart from the report.
func launchedReply(l start.Launched, o *printed.Output) *f10v1.StartResponse {
	return &f10v1.StartResponse{
		Task:        l.Task.Label(),
		Branch:      l.Branch,
		Worktree:    l.Path,
		WorkspaceId: l.Ws.ID,
		Agent:       l.Agent,
		Printed:     printedOf(o),
		Notes:       append(o.Notes(), printed.Lines(strings.Join(l.Notes, "\n"))...),
	}
}

// flowStart is the drive's command line when the start runs a task by its
// id through its flow. A discussion or a picked-up PR is prompted once
// instead, because its agent waits for a person.
func flowStart(
	ctx context.Context, t *target.Target, m *f10v1.StartRequest, token, task, mode string,
) ([]string, bool, error) {
	// a range and a cap are a drive's, refused as f10 start refuses them
	once := func() error {
		switch {
		case startRange(m):
			return errors.New("a range runs as a batch: --discuss and a PR pickup take the ids one by one")
		case m.GetParallel() > 0:
			return errors.New("parallel caps a batch: --discuss and a PR pickup open one agent")
		}

		return nil
	}

	if mode == launch.ModeDiscuss || task != "" {
		return nil, false, once()
	}

	pick, _, err := start.PickupFor(ctx, t, token)
	if err != nil {
		return nil, false, err
	}

	if pick != nil {
		return nil, false, once()
	}

	if strings.TrimSpace(m.GetNote()) != "" {
		return nil, false, errors.New("a note goes to an agent that waits: --discuss, or a picked-up PR")
	}

	// the other tasks run in the same drive, as f10 start A B runs them, or
	// as its range
	argv := append([]string{token}, m.GetTasks()...)
	if startRange(m) {
		if len(m.GetTasks()) != 1 {
			return nil, false, errors.New("a range takes its two ends: the token and one id")
		}

		argv = []string{token, "--", m.GetTasks()[0]}
	}

	parallel := ""
	if m.GetParallel() > 0 {
		parallel = strconv.Itoa(int(m.GetParallel()))
	}

	argv, err = drivectl.AppendFlags(argv,
		drivectl.FlagValue{Name: "--plan", Value: strconv.FormatBool(mode == launch.ModePlan)},
		drivectl.FlagValue{Name: "--flow", Value: m.GetFlow()},
		drivectl.FlagValue{Name: "--pace", Value: m.GetPace()},
		drivectl.FlagValue{Name: "--after", Value: m.GetAfter()},
		drivectl.FlagValue{Name: "--base", Value: m.GetBase()},
		drivectl.FlagValue{Name: "--agent", Value: m.GetAgent()},
		drivectl.FlagValue{Name: "--model", Value: m.GetModel()},
		drivectl.FlagValue{Name: "--parallel", Value: parallel},
	)
	if err != nil {
		return nil, false, err
	}

	if _, err := drivectl.ParseDriveArgs(argv); err != nil {
		return nil, false, err
	}

	return argv, true, nil
}

// startRange reports a start asked for as a range, under the field's old
// name too.
func startRange(m *f10v1.StartRequest) bool {
	return m.GetRange() || m.GetChain() //nolint:staticcheck // the old name, for clients built against it
}

// startToken is the start's argument and the task a picked-up PR is for:
// the token as f10 start takes it, else a PR or a task id.
func startToken(m *f10v1.StartRequest) (string, string) {
	if m.GetToken() != "" {
		return m.GetToken(), m.GetTask()
	}

	return cmp.Or(m.GetPr(), m.GetTask()), pickedTask(m)
}

// callerEnv is the environment a caller's watch or drive runs with: its
// own, allowlisted, else what a drive started without one runs with.
func callerEnv(sup Supervisor, c *f10v1.CallerContext, t *target.Target) []string {
	if len(c.GetEnv()) > 0 {
		return daemon.DriveEnv(c.GetEnv(), t.Effective.BatchEnv)
	}

	return driveEnvFor(sup, t)
}

// requireAgents refuses outside Herdr: the local caller's session, else the
// daemon's own. The caller's refusal keeps its words, which name the
// commands that need Herdr.
func requireAgents(c *f10v1.CallerContext) error {
	if c == nil {
		return agents.RequireAgents()
	}

	err := agents.RequireAgentsIn(c.GetEnv())
	if agents.IsOutside(err) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}

	return err
}

// pickedTask is the task a picked-up PR is for, which only a PR start names.
func pickedTask(m *f10v1.StartRequest) string {
	if m.GetPr() == "" {
		return ""
	}

	return m.GetTask()
}

func startMode(m f10v1.StartMode) (string, error) {
	switch m {
	case f10v1.StartMode_START_MODE_UNSPECIFIED, f10v1.StartMode_START_MODE_SHIP:
		return "", nil
	case f10v1.StartMode_START_MODE_PLAN:
		return launch.ModePlan, nil
	case f10v1.StartMode_START_MODE_DISCUSS:
		return launch.ModeDiscuss, nil
	}

	return "", invalid("unknown start mode " + m.String())
}

func (s *runService) StartBatch(
	ctx context.Context,
	req *connect.Request[f10v1.StartBatchRequest],
) (*connect.Response[f10v1.StartBatchResponse], error) {
	m := req.Msg

	if len(m.GetArgs()) == 0 {
		return nil, invalid(
			"a batch needs its command line: the tasks, as " + edition.From(ctx).CLI() + " start takes them",
		)
	}

	started, err := runBatch(ctx, s.sup, req, batchCall{
		Project: m.GetProject(), Dir: m.GetDir(), Argv: m.GetArgs(), Env: m.GetEnv(), Resume: int(m.GetResume()),
	})
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.StartBatchResponse{
		Batch:    int32(started.Drive), //nolint:gosec // a batch number
		Log:      started.Log,
		Attached: started.Attach,
		Queued:   started.Queued,
	}), nil
}

// A batchCall is one batch to run, as StartBatch takes it.
type batchCall struct {
	Project, Dir string
	Argv, Env    []string
	Resume       int
}

// runBatch hands a command line to the supervisor, which runs it as a
// batch or attaches to the one already running it.
func runBatch(
	ctx context.Context, sup Supervisor, req connect.AnyRequest, c batchCall,
) (daemon.Started, error) {
	dir := c.Dir
	if dir == "" {
		d, err := projectDir(ctx, sup, c.Project)
		if err != nil {
			return daemon.Started{}, err
		}

		dir = d
	}

	parsed, err := drivectl.ParseDriveArgs(c.Argv)
	if err != nil {
		return daemon.Started{}, invalid(err.Error())
	}

	// a batch given answers starts its own process, so the answers reach it
	// instead of a running one that would never read them
	resume := c.Resume
	if len(parsed.Answers) > 0 {
		resume = 0
	}

	t, terr := target.At(ctx, dir, false, "start")
	if terr != nil {
		return daemon.Started{}, invalid(terr.Error())
	}

	env := daemon.LocalEnv(req, c.Env)
	if len(env) == 0 {
		env = sessionless(driveEnvFor(sup, t))
	}

	return sup.RunDrive(daemon.DriveSpec{
		Argv:      c.Argv,
		Dir:       dir,
		Root:      t.Layout.StorageRoot.Path(),
		Env:       env,
		Resume:    resume,
		Edition:   edition.From(ctx).Name(),
		CutSkills: edition.From(ctx).CutSkills(),
	})
}

func (s *runService) Resume(
	ctx context.Context,
	req *connect.Request[f10v1.ResumeRequest],
) (*connect.Response[f10v1.ResumeResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "resume")
	if err != nil {
		return nil, err
	}

	rec, err := resumable(ctx, t, m.GetTask())
	if err != nil {
		return nil, err
	}

	flags := make([]drivectl.FlagValue, 0, len(m.GetAnswers())+2)
	for _, a := range m.GetAnswers() {
		flags = append(flags, drivectl.FlagValue{Name: "--answer", Value: a})
	}

	if m.GetEvery() != nil {
		flags = append(flags, drivectl.FlagValue{Name: "--every", Value: m.GetEvery().AsDuration().String()})
	}

	if m.GetParallel() > 0 {
		flags = append(flags, drivectl.FlagValue{Name: "--parallel", Value: strconv.Itoa(int(m.GetParallel()))})
	}

	argv, err := drivectl.AppendFlags([]string{"--resume", strconv.Itoa(rec.Number)}, flags...)
	if err != nil {
		return nil, invalid(err.Error())
	}

	a, err := drivectl.ParseDriveArgs(argv)
	if err != nil {
		return nil, invalid(err.Error())
	}

	o := output(c)
	root := t.Layout.StorageRoot.Path()

	drive.TakeBack(ctx, &o.Stdout, t, edition.From(ctx), strings.TrimSpace(m.GetTask()))

	started, err := s.sup.RunDrive(daemon.DriveSpec{
		Argv:      argv,
		Dir:       cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot),
		Root:      root,
		Env:       driveCallerEnv(s.sup, c, t),
		Resume:    drive.TuneAttach(&o.Stderr, root, argv, a),
		Edition:   edition.From(ctx).Name(),
		CutSkills: edition.From(ctx).CutSkills(),
	})
	if err != nil {
		return nil, err
	}

	how := "resumed"
	switch {
	case started.Queued:
		how = handingOver
	case started.Attach:
		how = "is still running, followed"
	}

	fmt.Fprintf(&o.Stdout, "batch %d %s: "+edition.From(ctx).CLI()+" daemon logs %s -f follows it\n",
		rec.Number, how, drive.CommandID(root, rec))

	return connect.NewResponse(&f10v1.ResumeResponse{
		Batch:    int32(rec.Number), //nolint:gosec // a batch number
		Log:      started.Log,
		Attached: started.Attach,
		Printed:  printedOf(o),
	}), nil
}

// handingOver is how a batch queued during a handover reads: the newer
// release's daemon starts it once the old one lets go.
const handingOver = "queued while the daemon hands over to a newer release, which starts it in a few seconds"

// resumable is drive.Resumable with its refusals as the API's codes.
func resumable(ctx context.Context, t *target.Target, task string) (*drivestore.Record, error) {
	rec, err := drive.Resumable(ctx, t, strings.TrimSpace(task))

	var (
		several drive.SeveralStoppedError
		none    drive.NotResumableError
	)

	switch {
	case err == nil:
		return rec, nil
	case errors.As(err, &several):
		leads := make([]string, 0, len(several.Stopped))
		for _, l := range several.Stopped {
			leads = append(leads, l.Name(t.Layout.StorageRoot.Path()))
		}

		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("%w (%s)", err, strings.Join(leads, ", ")))
	case errors.As(err, &none) && none.Ended != nil:
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}

	return nil, connect.NewError(connect.CodeNotFound, err)
}

// driveCallerEnv is callerEnv for a drive. A caller with no env of its own
// (f10 web, MCP) lends the drive no session, so its launch is
// recorded under no session rather than the last local caller's.
func driveCallerEnv(sup Supervisor, c *f10v1.CallerContext, t *target.Target) []string {
	if len(c.GetEnv()) > 0 {
		return callerEnv(sup, c, t)
	}

	return sessionless(driveEnvFor(sup, t))
}

// sessionless drops the variables state.Session reads.
func sessionless(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		return strings.HasPrefix(kv, "F10_SESSION_ID=") || strings.HasPrefix(kv, "CLAUDE_CODE_SESSION_ID=")
	})
}

// driveEnvFor is the environment a drive started without one runs with:
// the newest local session's, else the daemon's own, allowlisted.
func driveEnvFor(sup Supervisor, t *target.Target) []string {
	if env := sup.SessionEnv(); len(env) > 0 {
		return env
	}

	return daemon.DriveEnv(os.Environ(), t.Effective.BatchEnv)
}

func (s *runService) Finish(
	ctx context.Context,
	req *connect.Request[f10v1.FinishRequest],
) (*connect.Response[f10v1.FinishResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	if err := requireAgents(c); err != nil {
		return nil, err
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "finish")
	if err != nil {
		return nil, err
	}

	// a local caller's own branch is the task when it names none
	if m.GetTask() == "" && c == nil {
		return nil, invalid("finish needs a task id")
	}

	ctx = inSession(ctx, s.sup, c, t)

	// an old client's drop is a plain won't-do, which it became
	reason := m.GetWontDo()
	if reason == "" && m.GetDrop() { //nolint:staticcheck // read for old clients
		reason = string(finish.WontDoPlain)
	}

	wontDo, err := finish.ParseWontDo(reason)
	if err != nil {
		return nil, invalid(err.Error())
	}

	f := finish.Flags{
		Yes: m.GetYes(), IgnoreChecks: m.GetIgnoreChecks(), Keep: m.GetKeep(), Discard: m.GetDiscard(),
		IgnoreText: m.GetIgnoreText(), IgnoreSignOffs: m.GetIgnoreSignoffs(),
		WontDo:      wontDo,
		CloseParent: m.GetParent() == f10v1.ParentMode_PARENT_MODE_CLOSE,
		KeepParent:  m.GetParent() == f10v1.ParentMode_PARENT_MODE_KEEP,
	}

	// a branch never pushed merges locally whatever the mode, as f10 finish does
	switch m.GetMerge() {
	case f10v1.MergeMode_MERGE_MODE_FORCE:
		f.Merge = true
	case f10v1.MergeMode_MERGE_MODE_CLOSE:
		f.LeaveOpen = true
	case f10v1.MergeMode_MERGE_MODE_LOCAL: //nolint:staticcheck // refused, so old clients never fall into PR mode
		return nil, invalid("MERGE_MODE_LOCAL is retired: a branch never pushed merges locally under MERGE_MODE_PR, " +
			"and " + edition.From(ctx).CLI() + " finish --local is MERGE_MODE_CLOSE")
	default:
	}

	_, token := daemon.CallerOf(ctx)
	// trimmed once, so a blank value neither counts as a confirmation nor pins nothing
	confirm := strings.TrimSpace(m.GetConfirmHead())

	// the daemon runs in no workspace, so it closes only a caller's own, and
	// leaves that one to the caller
	r := finish.Request{
		Token: m.GetTask(), Close: m.GetClose(), Flags: f, WontDoOf: m.GetWontDoOf(),
		Cwd: cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot), Caller: finish.CallerRemote,
		ConfirmHead: confirm,
		NoLanding: landingRefusal(edition.From(ctx), landingCall{
			capped: t.Effective.FinishCapped(), declared: t.Effective.WebFinish,
			token: token, mcp: req.Header().Get(mcp.ViaHeader) != "",
			confirmed: confirmedCall(confirm, m.GetPreview()),
		}),
	}
	if c != nil {
		r.Cwd, r.Workspace = c.GetCwd(), c.GetWorkspaceId()
	}

	if m.GetPreview() {
		p, err := finish.PreviewOf(ctx, t, r)
		if err != nil {
			return nil, err
		}

		return connect.NewResponse(&f10v1.FinishResponse{
			Task: m.GetTask(), Pr: p.PR, Preview: finishPreviewOf(p),
		}), nil
	}

	var fin finish.Finished

	o := output(c)
	if err := finish.Run(ctx, &o.Stdout, &o.Stderr, t, r, &fin); err != nil {
		return nil, o.Wrap(err)
	}

	return connect.NewResponse(&f10v1.FinishResponse{
		Task:             cmp.Or(fin.Task, m.GetTask()),
		Pr:               fin.PR,
		Commit:           fin.Commit,
		RemovedWorktree:  fin.RemovedWorktree,
		RemovedBranch:    fin.RemovedBranch,
		ClosedWorkspace:  fin.ClosedWorkspace,
		Printed:          printedOf(o),
		CloseWorkspaceId: fin.CloseWorkspace,
		FocusWorkspaceId: fin.FocusWorkspace,
	}), nil
}

// A landingCall is what decides whether a finish may land work where the
// project's ceiling turns finish off.
type landingCall struct {
	capped    bool // ceiling: { finish: off }
	declared  bool // web_finish: on
	token     bool // the call came through a token listener, not the unix socket
	mcp       bool // a tool made it, on either transport
	confirmed bool // it names the head a person confirmed, or only previews
}

// confirmedCall reports a call that names the head a person confirmed. A
// preview is the look before the confirmation, so it asks for none.
func confirmedCall(confirmHead string, preview bool) bool { return confirmHead != "" || preview }

// landingRefusal is why a finish may not merge, nil when it may. Under a
// ceiling with finish off only a person merges. The unix socket is the
// person's own terminal and stays as it was. A token caller merges only
// where the project counts a click in f10 web as that person, the call
// is no tool's, and it names the head the person confirmed.
func landingRefusal(ed edition.Edition, c landingCall) error {
	if !c.capped || (!c.token && !c.mcp) {
		return nil
	}

	refuse := func(fix, why string) error {
		return connect.NewError(connect.CodeFailedPrecondition, ui.Refuse(ui.ExitDeclined, fix,
			"only a person merges in this project (ceiling: { finish: off }): %s", why))
	}

	switch {
	case !c.declared:
		return refuse("merge the PR on the forge, then finish the task again to clean up; "+
			"or declare `web_finish: on` in project.md to let a confirmed Finish in "+ed.CLI()+" web merge",
			"this finish would merge, and the project does not count a Finish in "+ed.CLI()+" web as that person")
	case c.mcp:
		return refuse("open the task's card in "+ed.CLI()+" web and finish it there",
			"`web_finish: on` covers a person's confirmed click in "+ed.CLI()+" web, never a tool's call")
	case !c.confirmed:
		return refuse("open the task's card in "+ed.CLI()+" web, look at what will merge and confirm it",
			"this finish names no head a person confirmed")
	}

	return nil
}

func finishPreviewOf(p finish.Preview) *f10v1.FinishPreview {
	out := &f10v1.FinishPreview{
		Does: p.Does, Pr: p.PR, PrNumber: int32(p.Number), //nolint:gosec // a request number
		Head: p.Head, Choices: p.Choices,
	}

	if p.Does == finish.DoesMerge {
		out.Checks = headChecksOf(p.Checks)
	}

	return out
}

// DeclarePart declares the task's open request a part of the task, or
// takes that back, through the core f10 pr part runs.
func (s *runService) DeclarePart(
	ctx context.Context,
	req *connect.Request[f10v1.DeclarePartRequest],
) (*connect.Response[f10v1.DeclarePartResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	task := strings.TrimSpace(m.GetTask())
	if task == "" {
		return nil, invalid("a part is declared on a task's request: name the task")
	}

	if m.GetUndo() && strings.TrimSpace(m.GetLeft()) != "" {
		return nil, invalid("undo takes the declaration and its line back: pass no line with it")
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "pr")
	if err != nil {
		return nil, err
	}

	p, err := reviews.DeclarePart(inSession(ctx, s.sup, c, t), t, task, !m.GetUndo(), m.GetLeft())

	switch {
	case errors.Is(err, reviews.ErrPartNotOpen), errors.Is(err, prpart.ErrNoPlace):
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	case err != nil:
		return nil, err
	}

	return connect.NewResponse(&f10v1.DeclarePartResponse{Url: p.URL, Declared: !m.GetUndo()}), nil
}

// Forward hands text to the agent working on a task, through the same core
// f10 forward runs, so its refusals (no worktree, no workspace, a dialog
// open in a stopped agent's pane) read the same.
func (s *runService) Forward(
	ctx context.Context,
	req *connect.Request[f10v1.ForwardRequest],
) (*connect.Response[f10v1.ForwardResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	text := strings.TrimSpace(m.GetText())
	if text == "" {
		return nil, invalid("forward needs the text to send")
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "forward")
	if err != nil {
		return nil, err
	}

	id, suffix := ref.SplitSuffix(strings.TrimSpace(m.GetTask()))
	if id == "" {
		return nil, invalid("forward needs a task id")
	}

	r, err := t.Reference(ctx, id)
	if err != nil && c != nil {
		return nil, err
	}

	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	ctx = inSession(ctx, s.sup, c, t)

	// a bundle's member goes to the bundle's agent, named for its lead
	in := start.ForwardInput{
		Main:     cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot),
		Driver:   t.Driver(),
		Task:     r.Head(),
		Suffix:   suffix,
		Text:     text,
		StateDir: state.Dir(ctx),
		Ttl:      state.TTL(),
		Now:      time.Now(),
	}

	// a task whose branch is the caller's own checkout is the caller's to run
	if c != nil {
		in.Here = t.Layout.CheckoutRoot
	}

	o := output(c)

	out, err := start.ForwardReport(ctx, &o.Stdout, in)
	if err != nil {
		if _, ok := errors.AsType[*connect.Error](err); ok || c != nil {
			return nil, err
		}

		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}

	return connect.NewResponse(&f10v1.ForwardResponse{
		Workspace: out.Workspace,
		Sent:      out.Sent,
		Note:      out.Note,
		Printed:   printedOf(o),
	}), nil
}

func (s *runService) ListBatches(
	ctx context.Context,
	req *connect.Request[f10v1.ListBatchesRequest],
) (*connect.Response[f10v1.ListBatchesResponse], error) {
	m := req.Msg

	res, err := listBatches(ctx, s.sup, req, m.GetProject(), m.GetAll(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(res), nil
}

func listBatches(
	ctx context.Context, sup Supervisor, req connect.AnyRequest, project string, all bool, caller *f10v1.CallerContext,
) (*f10v1.ListBatchesResponse, error) {
	ctx, c := withCaller(ctx, req, caller)

	t, err := callerTarget(ctx, sup, project, c, "status")
	if err != nil {
		return nil, err
	}

	root := t.Layout.StorageRoot.Path()

	recs, err := drivestore.List(root)
	if err != nil {
		return nil, err
	}

	o := output(c)
	if err := drive.DriveList(
		ctx,
		&o.Stdout,
		render.LinksFor(&o.Stdout, false),
		t.RefProject(ctx),
		root,
		all,
		drive.RowFinishedFor(ctx, t),
		drive.RunsAgainIn(ctx, cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)),
	); err != nil {
		return nil, o.Wrap(err)
	}

	// the same records the table shows
	if !all && len(recs) > drive.DrivesShown {
		recs = recs[:drive.DrivesShown]
	}

	out := &f10v1.ListBatchesResponse{Printed: printedOf(o)}
	for _, rec := range recs {
		out.Batches = append(out.Batches, batchOf(root, rec))
	}

	return out, nil
}

// batchOf is a batch record as the API lists it: a summary, so the answers
// and each task's standing stay in the record.
func batchOf(root string, rec *drivestore.Record) *f10v1.Batch {
	_, running := drivestore.Probe(root, drivestore.DriveKey(rec.Number))

	st := "stopped"

	switch {
	case rec.Cancelled != nil:
		st = "cancelled"
	case running:
		st = "running"
	case rec.Done():
		st = "done"
	}

	tasks := make([]string, 0, len(rec.Tasks))
	for _, task := range rec.Tasks {
		tasks = append(tasks, task.ID)
	}

	return &f10v1.Batch{
		// a batch started from a pane has the status line, followed or not
		Followed: running && (rec.Pane != "" || drive.BatchFollowed(root, rec.Number)),
		Number:   int32(rec.Number), //nolint:gosec // a batch number
		Args:     rec.Args,
		State:    st,
		Started:  timestamppb.New(rec.Created),
		Tasks:    tasks,
	}
}

func (s *runService) StopBatch(
	ctx context.Context,
	req *connect.Request[f10v1.StopBatchRequest],
) (*connect.Response[f10v1.StopBatchResponse], error) {
	m := req.Msg

	out, err := stopBatch(ctx, s.sup, req, m.GetProject(), m.GetTask(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.StopBatchResponse{Printed: out}), nil
}

func stopBatch(
	ctx context.Context, sup Supervisor, req connect.AnyRequest, project, task string, caller *f10v1.CallerContext,
) (*f10v1.Printed, error) {
	ctx, c := withCaller(ctx, req, caller)

	if strings.TrimSpace(task) == "" {
		return nil, invalid("stop needs a task id of the batch")
	}

	t, err := callerTarget(ctx, sup, project, c, "stop")
	if err != nil {
		return nil, err
	}

	root, now := t.Layout.StorageRoot.Path(), time.Now()

	o := output(c)

	// a start queued for the daemon's refresh has no batch to stop yet
	dropped := sup.Unqueue(root, func(argv []string) bool { return startsTask(argv, task) }) > 0
	if dropped {
		fmt.Fprintf(&o.Stdout, "dropped the queued start of %s: it will not start after the refresh\n", task)
	}

	n, err := batchToStop(ctx, t, task)

	// the queued start was the one to stop when no batch holds the task
	if dropped && connect.CodeOf(err) == connect.CodeNotFound {
		return printedOf(o), nil
	}

	if err != nil {
		return nil, err
	}

	if err := drive.DriveCancel(&o.Stdout, root, n, now); err != nil {
		return nil, o.Wrap(err)
	}

	// the batch's asks are in its own edition's inbox, whoever stops it
	inbox := asks.Dir(ctx)
	if rec, err := drivestore.Read(root, n); err == nil {
		inbox = asks.DirOf(edition.Of(rec.Edition))
	}

	drive.CloseDriveAsks(ctx, &o.Stdout, inbox, root, n, now)

	return printedOf(o), nil
}

// startDrive runs a flow start as the batch it is, as StartBatch does.
func (s *runService) startDrive(
	ctx context.Context, t *target.Target, c *f10v1.CallerContext, argv []string, a drivectl.DriveArgs,
	notes []string,
) (*connect.Response[f10v1.StartResponse], error) {
	o := output(c)

	for _, n := range notes {
		fmt.Fprintln(&o.Stderr, n)
	}
	root := t.Layout.StorageRoot.Path()

	started, err := s.sup.RunDrive(daemon.DriveSpec{
		Argv:      argv,
		Dir:       cmp.Or(c.GetCheckout(), c.GetCwd(), t.Dir),
		Root:      root,
		Env:       driveCallerEnv(s.sup, c, t),
		Resume:    drive.TuneAttach(&o.Stderr, root, argv, a),
		Edition:   edition.From(ctx).Name(),
		CutSkills: edition.From(ctx).CutSkills(),
	})
	if err != nil {
		return nil, err
	}

	how := "started"
	if started.Attach {
		how = "already running, followed"
	}

	if started.Queued {
		fmt.Fprintf(&o.Stdout, "the batch is %s: "+edition.From(ctx).CLI()+" start %s\n",
			handingOver, strings.Join(argv, " "))
	} else {
		fmt.Fprintf(&o.Stdout, "batch %d %s: "+edition.From(ctx).CLI()+" start %s\nlog: %s\n",
			started.Drive, how, strings.Join(argv, " "), started.Log)
	}

	return connect.NewResponse(&f10v1.StartResponse{
		Drive:    int32(started.Drive), //nolint:gosec,staticcheck // the old name, for clients built against it
		Batch:    int32(started.Drive), //nolint:gosec // a batch number
		Log:      started.Log,
		Attached: started.Attach,
		Printed:  printedOf(o),
		Notes:    o.Notes(),
	}), nil
}

// batchToStop is drive.StopBatch with its refusal as the API's code.
func batchToStop(ctx context.Context, t *target.Target, task string) (int, error) {
	n, err := drive.StopBatch(ctx, t, task)
	if none, ok := errors.AsType[drive.NoBatchError](err); ok {
		return 0, connect.NewError(connect.CodeNotFound, none)
	}

	return n, err
}

// statusReport reads what f10 status shows: every live run with all, the
// caller's own status bare, else a project's runs or one task's.
func (s *runService) statusReport(
	ctx context.Context, m *f10v1.GetRunStatusRequest, c *f10v1.CallerContext, warn io.Writer,
) (statusview.Report, error) {
	if m.GetTask() == "" && (m.GetAll() || (m.GetProject() == "" && c != nil)) {
		dir, scoped := cmp.Or(c.GetCheckout(), c.GetCwd()), c.GetCheckout() != ""
		if dir == "" {
			dir, _ = os.Getwd()
			scoped = true
		}

		return statusview.ReadBare(ctx, warn, dir, scoped, c.GetSession(), m.GetAll())
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "status")
	if err != nil {
		return statusview.Report{}, err
	}

	if m.GetTask() == "" {
		return statusview.ReadBare(ctx, warn, t.Dir, true, "", false)
	}

	rd, err := statusview.NewStatusReader(ctx, t, time.Now())
	if err != nil {
		return statusview.Report{}, err
	}

	return rd.ReadTask(ctx, warn, m.GetTask(), false)
}

// afterStart is start's upkeep once the task is open, each step a warning
// at most: the launch status lists for the caller's session, the watch, and
// the janitor sweep when one is due.
func (s *runService) afterStart(
	ctx context.Context,
	warn io.Writer,
	t *target.Target,
	c *f10v1.CallerContext,
	task string,
) {
	if sid := c.GetSession(); sid != "" {
		started := state.Launch{Kind: state.LaunchStart, Value: task}
		if err := state.AppendLaunch(state.Dir(ctx), sid, started); err != nil {
			ui.Warnf(warn, "recording the launch: %v", err)
		}
	}

	if t.Effective.Watch != "off" {
		if _, err := s.sup.WatchProject(
			t.Layout.StorageRoot.Path(),
			cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot),
			callerEnv(s.sup, c, t),
		); err != nil && c != nil {
			fmt.Fprintf(warn, "watch: warning: %v\n", err)
		}
	}

	finish.SweepIfDue(ctx, warn, t.Layout.StorageRoot.JanitorStamp(), time.Now(),
		func(ctx context.Context) ([]string, error) { return finish.Janitor(ctx, finish.JanitorFor(t)) })
}

// startsTask reports a start's command line whose tasks include task: one
// of its ids, a bundle's member, or an id with a suffix. A task a flag only
// mentions, as --after does, is not one the start runs.
func startsTask(argv []string, task string) bool {
	a, err := drivectl.ParseDriveArgs(argv)
	if err != nil {
		return false
	}

	tasks := make([]drivestore.Task, 0, len(a.Tasks))
	for _, id := range a.Tasks {
		tasks = append(tasks, drivestore.Task{ID: id})
	}

	return drivestore.HolderOf(tasks, strings.TrimSpace(task)) >= 0
}

//nolint:lostfield // when the checks began is read by a batch alone
func headChecksOf(hc forge.HeadChecks) *f10v1.HeadChecks {
	checks := func(in []forge.Check) []*f10v1.Check {
		out := make([]*f10v1.Check, 0, len(in))
		for _, c := range in {
			out = append(out, &f10v1.Check{Name: c.Name, Url: c.URL, Run: c.Run, Cancelled: c.Cancelled})
		}

		return out
	}

	return &f10v1.HeadChecks{
		State: hc.State, Sha: hc.SHA, Required: hc.Required, Failed: checks(hc.Failed), Running: checks(hc.Running),
	}
}
