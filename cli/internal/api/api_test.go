package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/oklog/ulid/v2"

	agentsv1 "github.com/amberpixels/f10/cli/gen/agents/v1"
	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

// fakeSup is a daemon that records the drives it is asked to run.
type fakeSup struct {
	drives []daemon.DriveSpec
	queued [][]string // the command lines of the starts waiting for a refresh
	nudges []string   // the events the watcher was woken for
	// stopping is why no work that outlives its call is taken
	stopping error
	stateDir string
	// watches are the projects it watches, watched the ones handed to it
	watches    []daemon.Watch
	watched    []string
	reconciled int
}

func (*fakeSup) Working() func() { return func() {} }

func (f *fakeSup) Background() (context.Context, func(), error) {
	return context.Background(), func() {}, f.stopping
}

func (f *fakeSup) Nudge(_, _, event string, _ bool) { f.nudges = append(f.nudges, event) }

func (f *fakeSup) Status() daemon.Status { return daemon.Status{Watches: f.watches} }

func (f *fakeSup) WatchProject(_, dir string, env []string) (string, error) {
	f.watched = append(f.watched, dir+" "+strings.Join(env, " "))

	return "", nil
}

func (f *fakeSup) RunDrive(spec daemon.DriveSpec) (daemon.Started, error) {
	f.drives = append(f.drives, spec)

	return daemon.Started{Log: "/logs/1.log"}, nil
}

func (f *fakeSup) Unqueue(_ string, names func([]string) bool) int {
	before := len(f.queued)
	f.queued = slices.DeleteFunc(f.queued, names)

	return before - len(f.queued)
}

func (*fakeSup) ResumeDrive(string, string, []string, int) (daemon.Started, error) {
	return daemon.Started{}, nil
}

func (f *fakeSup) ReconcileRemote() { f.reconciled++ }

func (*fakeSup) SessionEnv() []string { return []string{"HERDR_ENV=1"} }

func (*fakeSup) Remember([]string) {}

func (f *fakeSup) StateDir() string { return f.stateDir }

// A drive from the CLI passes its typed arguments and its own environment,
// which the handler hands the supervisor unchanged.
func TestDriveRunsTheTypedArguments(t *testing.T) {
	t.Parallel()

	sup := &fakeSup{}
	srv := httptest.NewServer(Handler(sup))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)

	res, err := c.StartBatch(t.Context(), connect.NewRequest(&f10v1.StartBatchRequest{
		Args: []string{"FT-1", "--pace", "fast"},
		Dir:  t.TempDir(),
		Env:  []string{"A=1"},
	}))
	if err != nil {
		t.Fatal(err)
	}

	if res.Msg.GetLog() != "/logs/1.log" || len(sup.drives) != 1 ||
		!slices.Equal(sup.drives[0].Argv, []string{"FT-1", "--pace", "fast"}) {
		t.Errorf("drive = %v, ran %+v", res.Msg, sup.drives)
	}

	// over httptest the peer has a network address, so the passed
	// environment is not honored and the session's runs the drive
	if !slices.Equal(sup.drives[0].Env, []string{"HERDR_ENV=1"}) {
		t.Errorf("env = %v, want the session's for a non-socket peer", sup.drives[0].Env)
	}

	_, err = c.StartBatch(
		t.Context(),
		connect.NewRequest(&f10v1.StartBatchRequest{Args: []string{"--parallel", "x"}, Dir: "/"}),
	)
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a bad flag = %v, want InvalidArgument", err)
	}
}

func TestRunStatusesReadEveryShape(t *testing.T) {
	t.Parallel()

	runs := `[{"session":"s1","task":"FT-1","capture":"prior","plan":"done","ship":"blocked","leaf":"judge",
		"updated":"2026-11-15T10:00:00Z","agent":"fast","gates":[{"step":"judge","state":"blocked",
		"outcome":{"verdict":"stop","changes":0}}],"shipment":{"task":"FT-1","pr":"https://x/1",
		"checks":{"state":"Red","sha":"abc","required":true,"failed":[{"name":"lint"}]},
		"verdicts":[{"subject":"plan","path":"/v/1.md"}]}}]`

	got, err := runStatuses([]byte(runs))
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 1 {
		t.Fatalf("runs = %v", got)
	}

	r := got[0]
	if r.GetRun().GetShip() != f10v1.PhaseStatus_PHASE_STATUS_BLOCKED || r.GetAgent() != "fast" ||
		r.GetGates()[0].GetOutcome().GetVerdict() != "stop" ||
		r.GetShipment().GetChecks().GetFailed()[0].GetName() != "lint" ||
		r.GetShipment().GetVerdicts()[0].GetName() != "plan" {
		t.Errorf("status = %v", r)
	}

	fallback := `{"task":"FT-2","root":"/r","others":[{"session":"s2","task":"FT-9","capture":"done","plan":"running",
		"ship":"","updated":"2026-11-15T10:00:00Z"}],"plan":"/p/FT-2.md"}`

	got, err = runStatuses([]byte(fallback))
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 2 || got[0].GetShipment().GetPlan() != "/p/FT-2.md" || got[1].GetRun().GetTask() != "FT-9" ||
		got[1].GetRun().GetPlan() != f10v1.PhaseStatus_PHASE_STATUS_RUNNING {
		t.Errorf("fallback = %v", got)
	}

	rows := `[{"id":"FT-3","title":"Rows","depth":0,"stage":"pr","pr":"https://x/3"}]`
	if got, err = runStatuses([]byte(rows)); err != nil || got[0].GetShipment().GetTask() != "FT-3" {
		t.Errorf("rows = %v, %v", got, err)
	}
}

// A task with no run is not found, which a client reads as a normal state.
// One whose subtasks the tracker did not give stays a failure.
func TestNoRunErrorCodes(t *testing.T) {
	t.Parallel()

	none := fmt.Errorf("FT-1 has no branch here: %w", statusview.ErrNoRunToRead)

	if err := noRunError(none); connect.CodeOf(err) != connect.CodeNotFound ||
		!strings.Contains(err.Error(), "FT-1 has no branch here: no run to read") {
		t.Errorf("a clean no-run = %v, want NotFound with its sentence", err)
	}

	unread := noRunError(statusview.SubtasksUnreadError{Err: none, Cause: errors.New("HTTP 502")})
	if connect.CodeOf(unread) == connect.CodeNotFound ||
		unread.Error() != "FT-1 has no branch here: no run to read" {
		t.Errorf("an unread parent = %v, want a failure in the words status prints", unread)
	}

	other := errors.New("no such project")
	if err := noRunError(other); !errors.Is(err, other) || connect.CodeOf(err) == connect.CodeNotFound {
		t.Errorf("another error = %v, want it as it came", err)
	}
}

// A parent asked about by task gives its subtasks in order. A finished
// task's one row, and what a session launched, stay runs.
func TestSubtasksOfAParentOnly(t *testing.T) {
	t.Parallel()

	rows := []statusview.TaskRow{
		{ID: "FT-2", Title: "First", URL: "https://x/2", Stage: "shipped", PR: "https://x/pull/7", PRState: "merged"},
		{ID: "FT-3", Title: "Second", Stage: "building", Step: "implement"},
	}
	parent := statusview.Report{Kind: statusview.ReportRows, Rows: rows, Parent: "FT-1"}
	byTask := &f10v1.GetRunStatusRequest{Task: "FT-1"}

	got := subtasksOf(byTask, parent)
	if len(got) != 2 || got[0].GetId() != "FT-2" || got[0].GetTitle() != "First" || got[0].GetUrl() != "https://x/2" ||
		got[0].GetStage() != "shipped" || got[0].GetPr() != "https://x/pull/7" || got[0].GetPrState() != "merged" ||
		got[1].GetId() != "FT-3" || got[1].GetStep() != "implement" {
		t.Errorf("subtasks = %v", got)
	}

	if got := subtasksOf(&f10v1.GetRunStatusRequest{}, parent); got != nil {
		t.Errorf("a session's launches = %v, want no subtasks", got)
	}

	finished := statusview.Report{Kind: statusview.ReportFinished}
	if got := subtasksOf(byTask, finished); got != nil {
		t.Errorf("a finished task = %v, want no subtasks", got)
	}
}

// The board says where a subtask's merged request stands, and says nothing of
// one whose state moved since it was saved.
func TestSubtasksSayWhereTheirRequestStands(t *testing.T) {
	t.Parallel()

	row := func(url, state, held, landed string) lookaround.Row {
		return lookaround.Row{Where: lookaround.Where{PR: &lookaround.PRRef{
			URL: url, State: state, HeldBy: held, LandedOn: landed,
		}}}
	}
	saved := lookaround.Board{Rows: []lookaround.Row{
		row(
			"https://x/pull/7",
			"merged",
			"FT-9",
			"",
		),
		row("https://x/pull/8", "merged", "", "main"),
		row("https://x/pull/9", "open", "", ""),
	}}
	subs := []*f10v1.Subtask{
		{Pr: "https://x/pull/7", PrState: "merged"},
		{Pr: "https://x/pull/8", PrState: "merged"},
		{Pr: "https://x/pull/9", PrState: "merged"},
		{},
	}

	standSubtasks(subs, saved, "github.com/o/r")

	if subs[0].GetPrHeldBy() != "FT-9" || subs[1].GetPrLandedOn() != "main" ||
		subs[2].GetPrHeldBy()+subs[2].GetPrLandedOn()+subs[3].GetPrHeldBy() != "" {
		t.Errorf("subtasks = %v", subs)
	}
}

// A subtask has the bar of its row on the saved board. The status is the
// newer read, so one it calls done is done, and one not started needs no row.
func TestSubtasksHaveTheirBar(t *testing.T) {
	t.Parallel()

	bar := func(step, mover string) *lookaround.Progress { return &lookaround.Progress{Step: step, Mover: mover} }
	saved := lookaround.Board{Rows: []lookaround.Row{
		{Key: "FT-1", Progress: bar(lookaround.StepBuilt, lookaround.MoverAgent)},
		{Key: "FT-2", Progress: bar(lookaround.StepReady, lookaround.MoverPerson)},
	}}
	subs := []*f10v1.Subtask{
		{Id: "ft-1", Stage: "implementing"},
		{Id: "FT-2", Stage: "done"},
		{Id: "FT-3", Stage: "done"},
		{Id: "FT-4", Stage: "not started"},
		{Id: "FT-5", Stage: "planning"},
	}

	standSubtasks(subs, saved, "github.com/o/r")

	var got []string
	for _, s := range subs {
		got = append(got, s.GetProgress().GetStep()+" "+s.GetProgress().GetMover())
	}

	if want := []string{"built agent", "done ", "done ", "idea ", " "}; !slices.Equal(got, want) {
		t.Errorf("bars = %q, want %q", got, want)
	}
}

// Nothing is offered to send where no agent is, or where it waits in its
// pane. A host that was not read leaves the offer as it was.
func TestSettleNeedsAnAgentThatListens(t *testing.T) {
	t.Parallel()

	yes, no := true, false
	settle := func(here *bool, wait *f10v1.AgentWait) string {
		row := lookaround.Row{Key: "FT-1", Where: lookaround.Where{Worktree: "/c/r.FT-1"}, AgentHere: here}

		return settleOf(
			edition.Default,
			row,
			&f10v1.Progress{Holds: []string{lookaround.HoldChecksRed}, AgentWait: wait},
		)
	}

	if settle(&yes, nil) == "" || settle(nil, nil) == "" {
		t.Error("an agent that is there, or a host not read, is offered nothing")
	}

	if settle(&no, nil)+settle(&yes, &f10v1.AgentWait{}) != "" {
		t.Error("a command is offered with nobody to take it")
	}
}

func TestBoardOfNamesTheView(t *testing.T) {
	t.Parallel()

	b, err := boardOf(lookaround.Board{View: lookaround.ViewFeed, Project: lookaround.Project{Name: "r"}})
	if err != nil {
		t.Fatal(err)
	}

	if b.GetView() != f10v1.BoardView_BOARD_VIEW_CHANGES || b.GetProject().GetName() != "r" {
		t.Errorf("board = %v", b)
	}
}

// The stream sends the rows inserted after the cursor, then rows as they
// land; a kind with no message arrives without a payload.
func TestWatchEventsResumesAfterTheCursor(t *testing.T) {
	seam.Swap(t, &EventPoll, 20*time.Millisecond)

	// minted now, inserted last: a spooled row whose id predates the others
	late := ulid.Make().String()

	// Record fills ids on its own copies, so the test names them
	first := ledger.MustEvent(ledger.WaitStarted, &ledger.WaitStartedPayload{})
	first.ID, first.Task, first.Session = ulid.Make().String(), "FT-1", "s1"
	second := ledger.MustEvent(ledger.AskAnswered, &ledger.AskAnsweredPayload{
		Id: "k", Answer: "yes", AnsweredBy: agentsv1.AnswerSource_ANSWER_SOURCE_PANE,
	})
	second.ID, second.Task = ulid.Make().String(), "FT-1"
	ledger.Record(t.Context(), first, second)

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewEventServiceClient(srv.Client(), srv.URL)

	watch := func(after string) *connect.ServerStreamForClient[f10v1.WatchEventsResponse] {
		stream, err := c.WatchEvents(
			t.Context(),
			connect.NewRequest(&f10v1.WatchEventsRequest{After: after, Task: "FT-1"}),
		)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = stream.Close() })

		return stream
	}

	all := watch("")
	if !all.Receive() || all.Msg().GetEvent().GetId() != first.ID || all.Msg().GetEvent().GetSession() != "s1" {
		t.Fatalf("first event = %v, %v", all.Msg(), all.Err())
	}

	stream := watch(all.Msg().GetCursor())
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}

	ev := stream.Msg().GetEvent()
	if ev.GetId() != second.ID || ev.GetAskAnswered().GetAnsweredBy() != agentsv1.AnswerSource_ANSWER_SOURCE_PANE {
		t.Fatalf("event after the cursor = %v, want the second row", ev)
	}

	third := ledger.MustEvent(ledger.WaitEnded, &ledger.WaitEndedPayload{})
	third.ID, third.Task = late, "FT-1"
	ledger.Record(t.Context(), third)

	if !stream.Receive() || stream.Msg().GetEvent().GetId() != late {
		t.Fatalf("a row with an older id, inserted during the stream, did not arrive: %v", stream.Err())
	}

	if ev, err := EventOf(ledger.Event{ID: "x", Kind: "made_up"}); err != nil || ev.GetPayload() != nil {
		t.Errorf("an unknown kind = %v, %v; want no payload", ev, err)
	}
}

// A drive given answers starts its own process even when the request names
// the record to resume, so the answers reach a process that reads them.
func TestDriveWithAnswersNeverAttaches(t *testing.T) {
	t.Parallel()

	sup := &fakeSup{}
	srv := httptest.NewServer(Handler(sup))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)

	if _, err := c.StartBatch(t.Context(), connect.NewRequest(&f10v1.StartBatchRequest{
		Args:   []string{"--resume", "4", "--answer", "FT-1=yes"},
		Dir:    t.TempDir(),
		Resume: 4,
	})); err != nil {
		t.Fatal(err)
	}

	if len(sup.drives) != 1 || sup.drives[0].Resume != 0 {
		t.Errorf("ran %+v, want no resume number so the daemon starts a process", sup.drives)
	}
}

// watchSup watches two checkouts that share a directory name.
type watchSup struct{ fakeSup }

func (*watchSup) Status() daemon.Status {
	return daemon.Status{Watches: []daemon.Watch{{Dir: "/a/widgets"}, {Dir: "/b/widgets"}}}
}

func TestProjectDirRefusesAnAmbiguousName(t *testing.T) {
	seam.Swap(t, &target.ProjectOf, func(_ context.Context, dir string) string {
		return "github.com/" + filepath.Base(filepath.Dir(dir)) + "/widgets"
	})

	if dir, err := projectDir(t.Context(), &watchSup{}, "github.com/b/widgets"); err != nil || dir != "/b/widgets" {
		t.Errorf("an exact id = %q, %v; want /b/widgets", dir, err)
	}

	if _, err := projectDir(t.Context(), &watchSup{}, "widgets"); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a name two watched checkouts share = %v, want InvalidArgument", err)
	}

	// a full id no watch holds is never another project's checkout of the same name
	if dir, err := projectDir(
		t.Context(),
		&watchSup{},
		"github.com/c/widgets",
	); connect.CodeOf(
		err,
	) != connect.CodeNotFound {
		t.Errorf("an unwatched full id = %q, %v; want NotFound", dir, err)
	}
}

// An ask row written before payloads were messages stores an unanswered
// ask's answered_by as ""; it still streams with its payload.
func TestEventOfReadsALegacyAskRow(t *testing.T) {
	var e ledger.Event
	if err := json.Unmarshal([]byte(`{"id":"01","kind":"ask_raised","payload":{"v":1,"ask":{`+
		`"id":"f10:FT-1","agent":"a","workspace_id":"","text":"1. a?","questions":null,`+
		`"asked_at":"2026-11-14T10:30:15+02:00","answer":"","answered_by":"","labels":{"task":"FT-1"}}}}`), &e); err != nil {
		t.Fatal(err)
	}

	ev, err := EventOf(e)
	if err != nil {
		t.Fatal(err)
	}

	ask := ev.GetAskRaised().GetAsk()
	if ask.GetId() != "f10:FT-1" || ask.GetAnsweredBy() != agentsv1.AnswerSource_ANSWER_SOURCE_UNSPECIFIED ||
		!ask.GetAskedAt().AsTime().Equal(time.Date(2026, 11, 14, 8, 30, 15, 0, time.UTC)) {
		t.Errorf("ask %v", ask)
	}
}

// A tail stream skips the backlog: its first response only places the
// tail, and then it sends only what lands after it opened.
func TestWatchEventsFromTheTail(t *testing.T) {
	seam.Swap(t, &EventPoll, 20*time.Millisecond)

	old := ledger.MustEvent(ledger.WaitStarted, &ledger.WaitStartedPayload{})
	old.ID, old.Task = ulid.Make().String(), "FT-2"
	ledger.Record(t.Context(), old)

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	stream, err := f10v1connect.NewEventServiceClient(srv.Client(), srv.URL).WatchEvents(
		t.Context(), connect.NewRequest(&f10v1.WatchEventsRequest{Task: "FT-2", Tail: true}))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = stream.Close() })

	if !stream.Receive() || stream.Msg().GetEvent() != nil || stream.Msg().GetCursor() == "" {
		t.Fatalf("first response from the tail = %v, %v; want a start marker", stream.Msg(), stream.Err())
	}

	// recorded once the marker placed the tail, so it always lands after it
	next := ledger.MustEvent(ledger.WaitEnded, &ledger.WaitEndedPayload{})
	next.ID, next.Task = ulid.Make().String(), "FT-2"
	ledger.Record(t.Context(), next)

	if !stream.Receive() || stream.Msg().GetEvent().GetId() != next.ID {
		t.Fatalf("first event from the tail = %v, %v; want only the new row", stream.Msg(), stream.Err())
	}
}

// projSup runs a drive in a worktree of a watched project.
type projSup struct{ fakeSup }

func (*projSup) Status() daemon.Status {
	return daemon.Status{
		Watches: []daemon.Watch{{Dir: "/code/widgets"}},
		Runs:    []daemon.Run{{Dir: "/code/widgets.FT-1"}, {Dir: "/code/gadgets"}},
	}
}

func TestListProjectsOncePerID(t *testing.T) {
	seam.Swap(t, &target.ProjectOf, func(_ context.Context, dir string) string {
		return "github.com/acme/" + strings.Split(filepath.Base(dir), ".")[0]
	})

	srv := httptest.NewServer(Handler(&projSup{}))
	t.Cleanup(srv.Close)

	res, err := f10v1connect.NewProjectServiceClient(srv.Client(), srv.URL).
		ListProjects(t.Context(), connect.NewRequest(&f10v1.ListProjectsRequest{}))
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, p := range res.Msg.GetProjects() {
		got = append(got, p.GetId()+"="+strconv.FormatBool(p.GetWatched()))
	}

	if strings.Join(got, " ") != "github.com/acme/gadgets=false github.com/acme/widgets=true" {
		t.Errorf("projects = %v", got)
	}

	// every listed id resolves, a drive-only project included
	for _, p := range res.Msg.GetProjects() {
		if _, err := projectDir(t.Context(), &projSup{}, p.GetId()); err != nil {
			t.Errorf("listed %s does not resolve: %v", p.GetId(), err)
		}
	}
}

func TestForwardNeedsText(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	_, err := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL).
		Forward(t.Context(), connect.NewRequest(&f10v1.ForwardRequest{Project: "/x", Task: "FT-1", Text: "  "}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("empty text = %v, want InvalidArgument", err)
	}
}

// A start of a task by its id runs as a drive with the start's flags. A
// discussion and a PR named by --task stay one-shot.
func TestFlowStartArgv(t *testing.T) {
	m := &f10v1.StartRequest{Flow: "local", Pace: "fast", Agent: "opus", After: "GH-7"}

	argv, flow, err := flowStart(t.Context(), nil, m, "GH-1", "", "")
	if err != nil || !flow {
		t.Fatalf("flow = %v, %v", flow, err)
	}

	if got := strings.Join(argv, " "); got != "GH-1 --flow local --pace fast --after GH-7 --agent opus" {
		t.Errorf("argv = %q", got)
	}

	planned, _, _ := flowStart(t.Context(), nil, &f10v1.StartRequest{}, "GH-1", "", launch.ModePlan)
	if argv := strings.Join(planned, " "); argv != "GH-1 --plan" {
		t.Errorf("plan argv = %q", argv)
	}

	for _, c := range []struct{ task, mode string }{{"", launch.ModeDiscuss}, {"GH-3", ""}} {
		_, flow, err := flowStart(t.Context(), nil, &f10v1.StartRequest{}, "GH-1", c.task, c.mode)
		if flow || err != nil {
			t.Errorf("task %q mode %q: flow = %v, %v; want one-shot", c.task, c.mode, flow, err)
		}
	}

	if _, _, err := flowStart(t.Context(), nil, &f10v1.StartRequest{Note: "hi"}, "GH-1", "", ""); err == nil {
		t.Error("a note on a flow start was taken")
	}
}

// A Start with range runs a range, and with parallel caps the drive, in the
// argv the CLI would type for the same start.
func TestFlowStartRangeAndParallel(t *testing.T) {
	argv, flow, err := flowStart(t.Context(), nil,
		&f10v1.StartRequest{Tasks: []string{"GH-4"}, Range: true, Parallel: 3, Pace: "fast"}, "GH-1", "", "")
	if err != nil || !flow {
		t.Fatalf("flow = %v, %v", flow, err)
	}

	if got := strings.Join(argv, " "); got != "GH-1 -- GH-4 --pace fast --parallel 3" {
		t.Errorf("argv = %q", got)
	}

	// the field's old name is read the same way, for clients built against it
	old, _, err := flowStart(t.Context(), nil,
		&f10v1.StartRequest{Tasks: []string{"GH-4"}, Chain: true}, "GH-1", "", "") //nolint:staticcheck // the old name
	if err != nil || strings.Join(old, " ") != "GH-1 -- GH-4" {
		t.Errorf("chain argv = %q, %v", old, err)
	}

	if _, _, err := flowStart(t.Context(), nil,
		&f10v1.StartRequest{Tasks: []string{"GH-2", "GH-3"}, Range: true}, "GH-1", "", ""); err == nil {
		t.Error("a range of three ids was taken")
	}

	// an order typed in the token and the tasks reaches the flow start whole
	ordered, flow, err := flowStart(t.Context(), nil,
		&f10v1.StartRequest{Tasks: []string{"GH-3@GH-1"}}, "GH-1,GH-2", "", "")
	if err != nil || !flow || strings.Join(ordered, " ") != "GH-1,GH-2 GH-3@GH-1" {
		t.Errorf("an order: argv = %q, flow = %v, %v", ordered, flow, err)
	}

	// a discussion takes neither, as f10 start --discuss refuses them
	for _, m := range []*f10v1.StartRequest{
		{Tasks: []string{"GH-4"}, Range: true},
		{Parallel: 2},
	} {
		if _, flow, err := flowStart(t.Context(), nil, m, "GH-1", "", launch.ModeDiscuss); flow || err == nil {
			t.Errorf("discussion %v: flow = %v, err = %v; want refused", m, flow, err)
		}
	}
}

// handingSup is a daemon handing its batches over: it queues every start.
type handingSup struct{ fakeSup }

func (f *handingSup) RunDrive(spec daemon.DriveSpec) (daemon.Started, error) {
	f.drives = append(f.drives, spec)

	return daemon.Started{Queued: true}, nil
}

// StartBatch carries queued back to the client, which then waits for the
// newer daemon instead of reading a log that does not exist yet.
func TestStartBatchCarriesQueued(t *testing.T) {
	t.Parallel()

	sup := &handingSup{}
	srv := httptest.NewServer(Handler(sup))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)

	res, err := c.StartBatch(t.Context(), connect.NewRequest(&f10v1.StartBatchRequest{
		Args: []string{"FT-1"}, Dir: t.TempDir(),
	}))
	if err != nil || !res.Msg.GetQueued() || len(sup.drives) != 1 {
		t.Fatalf("a start during a handover = %v, %v; ran %+v", res, err, sup.drives)
	}
}

// The notes of a task opened alone come from what opened it, never from the
// report a terminal shows.
func TestAStartsNotesStandApartFromItsReport(t *testing.T) {
	t.Parallel()

	var l start.Launched

	l.Branch, l.Notes = "FT-1/load", []string{"FT-1 is closed: opened a discussion instead", "two\nlines"}

	o := output(nil)
	fmt.Fprintln(&o.Stdout, "branch:     FT-1/load")
	fmt.Fprintln(&o.Stderr, "f10: no kind")

	got := launchedReply(l, o)
	want := []string{"f10: no kind", "FT-1 is closed: opened a discussion instead", "two", "lines"}

	if !slices.Equal(got.GetNotes(), want) {
		t.Errorf("notes = %q, want %q", got.GetNotes(), want)
	}

	if quiet := launchedReply(start.Launched{}, output(nil)); len(quiet.GetNotes()) != 0 {
		t.Errorf("notes = %q with nothing to say", quiet.GetNotes())
	}
}

// A batch start says beside its answer what was noted before it ran.
func TestABatchStartCarriesItsNotes(t *testing.T) {
	root := t.TempDir()
	tg := &target.Target{
		Dir:       root,
		Layout:    &layout.Layout{StorageRoot: storage.InRepo(root)},
		Effective: &facts.Effective{},
	}

	res, err := (&runService{sup: &fakeSup{}}).startDrive(
		t.Context(),
		tg,
		nil,
		[]string{"GH-1"},
		drivectl.DriveArgs{Tasks: []string{"GH-1"}},
		[]string{"f10: GH-1 was FT-T1"},
	)
	if err != nil {
		t.Fatal(err)
	}

	if got := res.Msg.GetNotes(); !slices.Equal(got, []string{"f10: GH-1 was FT-T1"}) {
		t.Errorf("notes = %q", got)
	}
}
