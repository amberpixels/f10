package drive

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/start"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// checksDrive is a drive whose finish answers from heads in turn: a sha
// with checks still running, else a merge. now moves the drive's clock.
func checksDrive(heads ...string) (*DriveInput, *time.Time) {
	now := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	in := &DriveInput{
		Now: func() time.Time { return now },
		Finish: func(context.Context, io.Writer, DriveFinish) error {
			sha := heads[0]
			if len(heads) > 1 {
				heads = heads[1:]
			}

			if sha == "" {
				return nil
			}

			return finish.ChecksError{
				URL:    "https://gh/pr/9",
				Checks: forge.HeadChecks{State: forge.Pending, SHA: sha, Running: []forge.Check{{Name: "test"}}},
			}
		},
		Answers: NewAnswerBook(),
	}
	in.Out = io.Discard

	return in, &now
}

// A pending head holds the task waiting, as a base would, and the next
// poll's green head finishes it.
func TestDriveHoldsAPendingHead(t *testing.T) {
	in, _ := checksDrive("h3ad", "")
	run := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Phase: atRunning}

	if err := in.finishOrHold(t.Context(), run); err != nil || run.Phase != atWaiting || run.checks == nil {
		t.Fatalf("finishOrHold = %v, phase %v, hold %+v; want held waiting", err, run.Phase, run.checks)
	}

	res, ok := endOf(in.finishOrHold(t.Context(), run))
	if !ok || res.Code != 0 || run.checks != nil {
		t.Errorf("after green = %+v, hold %+v; want finished, the hold dropped", res, run.checks)
	}
}

// Past the budget the hold halts with the checks still running; a push in
// the meantime starts a new budget.
func TestDriveHaltsAPendingHeadPastTheBudget(t *testing.T) {
	in, now := checksDrive("h3ad")
	run := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Phase: atRunning}

	if err := in.finishOrHold(t.Context(), run); err != nil {
		t.Fatal(err)
	}

	*now = now.Add(finish.ChecksBudget)

	res, ok := endOf(in.finishOrHold(t.Context(), run))
	if !ok || res.Code != ui.ExitHalted || !strings.Contains(res.Reason, "checks still running (test) after 20m0s") {
		t.Errorf("past the budget = %+v, want a halt saying the checks were still running", res)
	}

	in, now = checksDrive("h3ad", "n3w")
	run = &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Phase: atRunning}
	_ = in.finishOrHold(t.Context(), run)
	*now = now.Add(finish.ChecksBudget)

	if err := in.finishOrHold(t.Context(), run); err != nil || run.checks.sha != "n3w" {
		t.Errorf("a new head = %v, hold %+v; want a fresh hold on n3w", err, run.checks)
	}
}

// A red head goes to the agent as /f10:ci; a triage that leaves the same
// red head with nothing new tried halts, naming the job, while one that
// recorded a rerun is triaged again.
func TestDriveTriagesARedHead(t *testing.T) {
	f := testkit.NewFakes(t)
	in, _ := checksDrive()
	in.Main, in.StateDir, in.TTL = "/code/repo", t.TempDir(), state.DefaultTTL
	in.Finish = func(context.Context, io.Writer, DriveFinish) error {
		return finish.ChecksError{URL: "https://gh/pr/9", Checks: forge.HeadChecks{
			State: forge.Red, SHA: "h3ad", Failed: []forge.Check{{Name: "lint", URL: "https://ci/lint"}},
		}}
	}
	in.Tick = &tickView{
		Wss: []agentctl.Workspace{{ID: "ws:GH-1", Path: "/code/repo.GH-1", Status: agentctl.StatusIdle}},
	}

	r := &DriveRun{
		Task: DriveTask{Ref: testkit.Gh1}, O: start.OpenedTask{Path: "/code/repo.GH-1", Branch: "GH-1"}, Finishes: true,
	}
	r.O.Ws.ID = "ws:GH-1"

	prompt := "herdr agent prompt " + testkit.AgentOf("GH-1") + " /f10:ci GH-1 --driven"
	f.Script(prompt, "{}")

	// the answer to someone else's PR is taken once, so the triage keeps it
	in.Answers.Give(answer{Task: "GH-1", Text: "1. merge"})

	if err := in.finishOrHold(t.Context(), r); err != nil || r.Skill != "ci" || countCalls(f.Calls, prompt) != 1 {
		t.Fatalf("red = %v, skill %q, calls:\n%s\nwant /f10:ci sent", err, r.Skill, strings.Join(f.Calls, "\n"))
	}

	if r.checks == nil || r.checks.answer != finishMerge {
		t.Errorf("hold after the triage = %+v, want it to keep the merge answer", r.checks)
	}

	// the step reran the failed jobs: something moved, so it is sent again
	f.Meta.Seed("GH-1", branchmeta.CI, "h3ad:rerun")

	if err := in.finishOrHold(t.Context(), r); err != nil || countCalls(f.Calls, prompt) != 2 {
		t.Fatalf("red after a rerun = %v; want a second triage", err)
	}

	res, ok := endOf(in.finishOrHold(t.Context(), r))
	if !ok || res.Code != ui.ExitHalted || !strings.Contains(res.Reason, "lint  https://ci/lint") ||
		!strings.Contains(res.Reason, "nothing new tried") {
		t.Errorf("red with nothing new = %+v, want a halt naming lint", res)
	}
}

func TestTaskStandingWaitingOnChecks(t *testing.T) {
	waiting := drivestore.Task{Phase: drivestore.PhaseWaiting, Checks: "h3ad"}
	if got := taskStanding(waiting, true, nil, nil); got != "waiting on checks" {
		t.Errorf("standing = %q, want waiting on checks", got)
	}

	waiting.Checks = ""
	if got := taskStanding(waiting, true, nil, nil); got != "waiting to finish after its base" {
		t.Errorf("standing = %q, want the base wait", got)
	}

	if got := taskStanding(drivestore.Task{Skill: "ci"}, true, nil, nil); got != "triaging checks" {
		t.Errorf("standing = %q, want triaging checks", got)
	}
}

// A drive that does not finish holds a shipped PR while its checks run, and
// ends the task once they pass or the budget runs out.
func TestDriveWithoutFinishHoldsOnChecks(t *testing.T) {
	in, now := checksDrive()
	states := []forge.HeadChecks{
		{State: forge.Pending, SHA: "h3ad", Running: []forge.Check{{Name: "test"}}},
		{State: forge.Green, SHA: "h3ad"},
	}
	in.Checks = func(context.Context, string) (forge.HeadChecks, string, error) {
		hc := states[0]
		if len(states) > 1 {
			states = states[1:]
		}

		return hc, "https://gh/pr/9", nil
	}

	r := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Phase: atRunning}

	if err := in.endAfterChecks(t.Context(), r, []string{"ship"}); err != nil || r.Phase != atWaiting {
		t.Fatalf("pending = %v, phase %v; want held", err, r.Phase)
	}

	if res, ok := endOf(in.endAfterChecks(t.Context(), r, []string{"ship"})); !ok || res.Row != "done: ship" {
		t.Errorf("green = %+v, want done", res)
	}

	states = []forge.HeadChecks{{State: forge.Pending, SHA: "h3ad"}}
	r = &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Phase: atRunning}
	_ = in.endAfterChecks(t.Context(), r, []string{"ship"})
	*now = now.Add(finish.ChecksBudget)

	if res, ok := endOf(
		in.endAfterChecks(t.Context(), r, []string{"ship"}),
	); !ok ||
		!strings.Contains(res.Row, "checks still running") {
		t.Errorf("past the budget = %+v, want done with the checks still running", res)
	}

	// a drive that finishes leaves the checks to finish's gate
	r = &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Finishes: true}
	if res, ok := endOf(in.endAfterChecks(t.Context(), r, []string{"ship", "finish"})); !ok || res.Code != 0 {
		t.Errorf("finishing drive = %+v, want done", res)
	}
}

// The answer to someone else's PR is taken once: a finish held on checks
// runs again on that answer, and is never asked twice.
func TestDriveHoldKeepsTheFinishAnswer(t *testing.T) {
	in, _ := checksDrive()

	var got []string

	pending := true
	in.Finish = func(_ context.Context, _ io.Writer, req DriveFinish) error {
		got = append(got, req.Pr)

		switch {
		case req.Pr == "":
			return finish.ForeignPullError{URL: "https://gh/pr/9", Author: "alice"}
		case pending:
			pending = false

			return finish.ChecksError{
				URL:    "https://gh/pr/9",
				Checks: forge.HeadChecks{State: forge.Pending, SHA: "h3ad"},
			}
		}

		return nil
	}

	run := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Phase: atRunning}
	in.Answers.Give(answer{Task: "GH-1", Text: "1. merge"})

	if err := in.finishOrHold(t.Context(), run); err != nil || run.checks == nil {
		t.Fatalf("first finish = %v, hold %+v; want held on checks", err, run.checks)
	}

	res, ok := endOf(in.finishOrHold(t.Context(), run))
	if !ok || res.Code != 0 || strings.Join(got, ",") != "merge,merge" {
		t.Errorf("retry = %+v, finish passed %q; want finished on merge both times", res, got)
	}
}

// A head CI has not registered yet reads as no checks: the drive waits a
// short grace for it, then ends the task as a repo with no CI.
func TestDriveWithoutFinishWaitsForChecksToAppear(t *testing.T) {
	in, now := checksDrive()
	in.Checks = func(context.Context, string) (forge.HeadChecks, string, error) {
		return forge.HeadChecks{SHA: "h3ad"}, "https://gh/pr/9", nil
	}

	r := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}, Phase: atRunning}

	if err := in.endAfterChecks(t.Context(), r, []string{"ship"}); err != nil || r.Phase != atWaiting {
		t.Fatalf("no checks yet = %v, phase %v; want held", err, r.Phase)
	}

	*now = now.Add(checksAppearGrace)

	if res, ok := endOf(in.endAfterChecks(t.Context(), r, []string{"ship"})); !ok || res.Row != "done: ship" {
		t.Errorf("no checks past the grace = %+v, want done", res)
	}
}

// FT-537: an answer keyed to a task whose agent asked at ci goes to the
// agent, not to finish's merge-or-local question, and nothing halts.
func TestDriveSendsTheAgentItsAnswerAtFinish(t *testing.T) {
	f := testkit.NewFakes(t)
	in, _ := checksDrive()
	in.Main, in.StateDir, in.TTL = "/code/repo", t.TempDir(), state.DefaultTTL
	in.Finish = func(context.Context, io.Writer, DriveFinish) error {
		t.Error("finish ran over the agent's question")

		return nil
	}
	in.Tick = &tickView{
		Wss: []agentctl.Workspace{{ID: "ws:GH-1", Path: "/code/repo.GH-1", Status: agentctl.StatusIdle}},
	}

	run := state.Fresh("s-GH-1")
	run.Task, run.Root, run.Skill, run.Plan, run.Ship, run.Leaf = "GH-1", "/code/repo.GH-1", "ship", "done", "blocked", "ci"
	run.Ask = "1. CI is red on a test main fails too: [leave it red | fix it in this PR | rerun once more]"

	in.Tick.live = []*state.Run{run}

	r := &DriveRun{
		Task: DriveTask{Ref: testkit.Gh1}, O: start.OpenedTask{Path: "/code/repo.GH-1", Branch: "GH-1"}, Finishes: true,
	}
	r.O.Ws.ID = "ws:GH-1"

	sent := "herdr agent prompt " + testkit.AgentOf("GH-1") + " 1. fix it in this PR"
	f.Script(sent, "{}")

	in.Answers.Give(answer{Task: "GH-1", Text: "1. fix it in this PR", From: fromInbox, Skill: "ci"})

	if err := in.finishOrHold(t.Context(), r); err != nil || r.Skill != "ci" || !f.Called(sent) {
		t.Fatalf("finishOrHold = %v, skill %q, calls:\n%s\nwant the answer sent to the agent",
			err, r.Skill, strings.Join(f.Calls, "\n"))
	}

	if _, held := in.Answers.Keyed("GH-1"); held {
		t.Error("the answer is still held after it was sent")
	}
}

// An inbox answer keyed to another step's ask is never read as finish's,
// even with no ask open on the run: "merge" meant for ship stays held.
func TestFinishTakesNoAnswerKeyedToAnotherStep(t *testing.T) {
	in := &DriveInput{Answers: NewAnswerBook()}
	r := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}}

	in.Answers.Give(answer{Task: "GH-1", Text: "merge", From: fromInbox, Skill: "ship"})

	if choice, err := in.finishAnswer(r); err != nil || choice != "" {
		t.Errorf("finishAnswer = %q, %v; want no choice", choice, err)
	}

	if _, held := in.Answers.Keyed("GH-1"); !held {
		t.Error("the answer meant for ship was taken")
	}

	in.Answers.Give(answer{Task: "GH-1", Text: "merge", From: fromInbox, Skill: "finish"})

	if choice, err := in.finishAnswer(r); err != nil || choice != finishMerge {
		t.Errorf("finish's own answer = %q, %v; want %q", choice, err, finishMerge)
	}
}

// FT-927: an inbox answer to a ci triage's ask, whose record names no step,
// is not finish's once the agent has acted on it and the run holds no ask.
func TestFinishIgnoresAnInboxAnswerToAnAgentsSettledAsk(t *testing.T) {
	in := &DriveInput{Answers: NewAnswerBook()}
	r := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}}

	in.Answers.Give(answer{Task: "GH-1", Text: "1. fix it in this PR - the fix rides in this PR", From: fromInbox})

	if choice, err := in.finishAnswer(r); err != nil || choice != "" {
		t.Errorf("finishAnswer = %q, %v; want no choice and no refusal", choice, err)
	}
}

// FT-927: an --answer keyed to a task that asks nothing can only be meant
// for finish, so one that is neither merge nor local still halts there.
func TestFinishRefusesAKeyedFlagThatIsNoChoice(t *testing.T) {
	in := &DriveInput{Answers: NewAnswerBook()}
	r := &DriveRun{Task: DriveTask{Ref: testkit.Gh1}}

	in.Answers.Give(answer{Task: "GH-1", Text: "nonsense", From: fromFlag})

	if _, err := in.finishAnswer(r); err == nil || !strings.Contains(err.Error(), "the answer to finish is") {
		t.Errorf("finishAnswer = %v, want the refusal", err)
	}
}

// FT-927: a batch started again takes an inbox answer to a triage's ask the
// agent already acted on. Finish drops it and runs with no answer.
func TestDriveFinishesPastAUsedInboxAnswer(t *testing.T) {
	f := testkit.NewFakes(t)
	in, now := checksDrive("")
	in.Main, in.StateDir, in.TTL = "/code/repo", t.TempDir(), state.DefaultTTL
	in.Root, in.InboxDir = t.TempDir(), t.TempDir()

	ran, pr := 0, "unset"
	in.Finish = func(_ context.Context, _ io.Writer, req DriveFinish) error {
		ran++
		pr = req.Pr

		return nil
	}
	in.Tick = &tickView{
		Wss: []agentctl.Workspace{{ID: "ws:GH-1", Path: "/code/repo.GH-1", Status: agentctl.StatusIdle}},
	}

	// the triage reported, which cleared its ask
	run := state.Fresh("s-GH-1")
	run.Task, run.Root, run.Skill, run.Plan, run.Ship = "GH-1", "/code/repo.GH-1", "ci", "done", "done"
	run.Done, run.DoneAt, run.Updated = "ci", *now, *now
	in.Tick.live = []*state.Run{run}

	// the pane hook's ask for a turn that owns no phase names no step
	asked, _, _ := asks.Raise(in.InboxDir, asks.Ask{
		Task: "GH-1", Root: in.Root, Worktree: "/code/repo.GH-1",
		Text: "1. CI is red on main too: [leave it red | fix it in this PR]", AskedAt: now.Add(-time.Hour),
	}, now.Add(-time.Hour))
	if _, err := asks.Claim(in.InboxDir, asked.Key(), asks.BySkill, "1. fix it in this PR", false, *now); err != nil {
		t.Fatal(err)
	}

	r := &DriveRun{
		Task: DriveTask{Ref: testkit.Gh1}, O: start.OpenedTask{Path: "/code/repo.GH-1", Branch: "GH-1"}, Finishes: true,
	}
	r.O.Ws.ID = "ws:GH-1"

	in.takeInbox([]DriveTask{r.Task})

	if _, held := in.Answers.Keyed("GH-1"); !held {
		t.Fatal("the inbox answer was not taken into the book")
	}

	res, ended := endOf(in.finishOrHold(t.Context(), r))
	if !ended || res.Code == ui.ExitHalted || ran != 1 || pr != "" {
		t.Fatalf("finishOrHold = %+v, ended %v, finish ran %d with %q; want one finish with no answer",
			res, ended, ran, pr)
	}

	if in.Answers.Holds("GH-1") || countCalls(f.Calls, "herdr agent prompt") != 0 {
		t.Errorf("the book holds the answer: %v, calls:\n%s\nwant it dropped and nothing typed",
			in.Answers.Holds("GH-1"), strings.Join(f.Calls, "\n"))
	}

	if got, _, _ := asks.Get(in.InboxDir, asked.Key()); got == nil || got.TakenAt.IsZero() {
		t.Error("the inbox answer was not marked taken")
	}
}

// FT-927: an inbox answer goes to the agent only while its run waits on the
// ask it answered. One for an older ask never reaches the newer question.
func TestDriveSendsAnInboxAnswerOnlyToItsOwnAsk(t *testing.T) {
	const question = "1. CI is red on main too: [leave it red | fix it in this PR]"

	sent := "herdr agent prompt " + testkit.AgentOf("GH-1") + " 1. fix it in this PR"

	cases := map[string]struct {
		askedAgo time.Duration // how long before the run's ask the answer's ask was
		ask      string
		stopped  bool // the newer ask stopped ship at ci, as a triage inside a ship run does
		typed    bool
	}{
		"the same ask":                   {ask: question, typed: true},
		"the same question, asked again": {askedAgo: time.Hour, ask: question, typed: true},
		"an older ask":                   {askedAgo: time.Hour, ask: "1. Rerun the job? [rerun | leave it]"},
		"an older ask, ship stopped on the newer one": {
			askedAgo: time.Hour, ask: "1. Rerun the job? [rerun | leave it]", stopped: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := testkit.NewFakes(t)
			in, now := checksDrive()
			in.Main, in.StateDir, in.TTL = "/code/repo", t.TempDir(), state.DefaultTTL
			in.Finish = func(context.Context, io.Writer, DriveFinish) error {
				t.Error("finish ran over the agent's question")

				return nil
			}
			in.Tick = &tickView{
				Wss: []agentctl.Workspace{{ID: "ws:GH-1", Path: "/code/repo.GH-1", Status: agentctl.StatusIdle}},
			}

			run := state.Fresh("s-GH-1")
			run.Task, run.Root, run.Skill, run.Plan, run.Ship = "GH-1", "/code/repo.GH-1", "ci", "done", "done"
			run.Ask, run.AskAt, run.Updated = question, *now, *now

			if tc.stopped {
				run.Skill, run.Ship, run.Leaf = "ship", "blocked", "ci"
			}

			in.Tick.live = []*state.Run{run}

			r := &DriveRun{
				Task: DriveTask{Ref: testkit.Gh1}, O: start.OpenedTask{Path: "/code/repo.GH-1", Branch: "GH-1"},
				Finishes: true,
			}
			r.O.Ws.ID = "ws:GH-1"

			f.Script(sent, "{}")

			in.Answers.Give(answer{
				Task: "GH-1", Text: "1. fix it in this PR", From: fromInbox,
				AskedAt: now.Add(-tc.askedAgo), Ask: tc.ask,
			})

			err := in.finishOrHold(t.Context(), r)

			if f.Called(sent) != tc.typed || in.Answers.Holds("GH-1") {
				t.Fatalf("typed %v, want %v; held %v; calls:\n%s",
					f.Called(sent), tc.typed, in.Answers.Holds("GH-1"), strings.Join(f.Calls, "\n"))
			}

			if tc.typed {
				if err != nil || r.Skill != "ci" {
					t.Errorf("finishOrHold = %v, skill %q; want the ci turn followed", err, r.Skill)
				}

				return
			}

			if res, ended := endOf(err); !ended || res.Code != ui.ExitAsk || res.Row != "asked at ci" {
				t.Errorf("an answer to an older ask = %+v, want the task asking its newer question", res)
			}
		})
	}
}

// A prompt a draft holds back shows why on the task's row while it waits.
func TestTaskStandingShowsAHeldPrompt(t *testing.T) {
	held := drivestore.Task{Skill: "ship", Phase: drivestore.PhaseRunning, Held: "waiting: a draft is in the input box"}
	if got := taskStanding(held, true, nil, nil); got != "ship waiting: a draft is in the input box" {
		t.Errorf("standing = %q", got)
	}
}

// A step sent again after a turn that ended without its report says so on
// the task's row through the turn it sent.
func TestTaskStandingShowsAResend(t *testing.T) {
	resent := drivestore.Task{
		Skill: "ship", Phase: drivestore.PhaseRunning, Resent: "resent: it ended its turn without a report, 1 of 3",
	}
	if got := taskStanding(resent, true, nil, nil); got != "ship resent: it ended its turn without a report, 1 of 3" {
		t.Errorf("standing = %q", got)
	}
}

// FT-932: a triage that ends on a question stops no phase, since ship is
// done. The drive waits on the ask with no resend, sends the answer as
// text, and goes on once the step reports.
func TestDriveWaitsOnATriageThatAsks(t *testing.T) {
	f := testkit.NewFakes(t)
	in, now := checksDrive()
	in.Main, in.StateDir, in.TTL = "/code/repo", t.TempDir(), state.DefaultTTL
	in.Root, in.InboxDir = t.TempDir(), t.TempDir()
	in.Finish = func(context.Context, io.Writer, DriveFinish) error {
		return finish.ChecksError{URL: "https://gh/pr/9", Checks: forge.HeadChecks{
			State: forge.Red, SHA: "h3ad", Failed: []forge.Check{{Name: "lint", URL: "https://ci/lint"}},
		}}
	}
	in.Tick = &tickView{
		Wss: []agentctl.Workspace{{ID: "ws:GH-1", Path: "/code/repo.GH-1", Status: agentctl.StatusIdle}},
	}

	r := &DriveRun{
		Task: DriveTask{Ref: testkit.Gh1}, O: start.OpenedTask{Path: "/code/repo.GH-1", Branch: "GH-1"}, Finishes: true,
	}
	r.O.Ws.ID = "ws:GH-1"

	prompt := "herdr agent prompt " + testkit.AgentOf("GH-1") + " /f10:ci GH-1 --driven"
	f.Script(prompt, "{}")

	if err := in.finishOrHold(t.Context(), r); err != nil || r.Skill != "ci" {
		t.Fatalf("red = %v, skill %q; want /f10:ci sent", err, r.Skill)
	}

	*now = now.Add(30 * time.Second)

	run := state.Fresh("s-GH-1")
	run.Task, run.Root, run.Skill, run.Plan, run.Ship = "GH-1", "/code/repo.GH-1", "ci", "done", "done"
	run.Ask, run.AskAt, run.Updated = "1. CI is red on main too: [leave it red | fix it in this PR]", *now, *now
	in.Tick.live = []*state.Run{run}

	*now = now.Add(2 * stallGrace)

	res, ok := endOf(in.poll(t.Context(), r))
	if !ok || res.Code != ui.ExitAsk || res.Row != "asked at ci" {
		t.Fatalf("a triage that asked = %+v, want asked at ci", res)
	}

	if len(r.attempts) != 0 || r.resent != "" || countCalls(f.Calls, prompt) != 1 {
		t.Errorf("attempts %v, resent %q, calls:\n%s\nwant no failed attempt and no resend",
			r.attempts, r.resent, strings.Join(f.Calls, "\n"))
	}

	// a batch that resumes with no answer for the task types nothing
	res, ok = endOf(in.finishOrHold(t.Context(), r))
	if !ok || res.Code != ui.ExitAsk || res.Row != "asked at ci" || countCalls(f.Calls, prompt) != 1 {
		t.Fatalf("resumed with no answer = %+v, calls:\n%s\nwant asked at ci again, nothing sent",
			res, strings.Join(f.Calls, "\n"))
	}

	sent := "herdr agent prompt " + testkit.AgentOf("GH-1") + " 1. leave it red"
	f.Script(sent, "{}")

	in.Answers.Give(answer{Task: "GH-1", Text: "1. leave it red", From: fromInbox, Skill: "ci"})

	if err := in.finishOrHold(t.Context(), r); err != nil || r.Skill != "ci" || !f.Called(sent) ||
		countCalls(f.Calls, prompt) != 1 {
		t.Fatalf(
			"answered = %v, skill %q, calls:\n%s\nwant the answer sent as text",
			err,
			r.Skill,
			strings.Join(f.Calls, "\n"),
		)
	}

	// the answered turn runs on with the old ask still on the run
	*now = now.Add(10 * time.Second)
	run.Updated = *now

	if err := in.poll(t.Context(), r); err != nil {
		t.Fatalf("the answered turn, not yet reported = %v, want the drive to wait", err)
	}

	*now = now.Add(10 * time.Second)
	run.Ask, run.Done, run.DoneAt, run.Updated = "", "ci", *now, *now

	// the done signal is the turn's report, as for a triage that never asked
	if unreported(run, "ci", r.SentAt.Truncate(time.Second)) || len(r.attempts) != 0 {
		t.Errorf("after done ci the turn reads unreported, attempts %v", r.attempts)
	}
}

// FT-932: whichever way the answer to a triage's question comes in, the
// drive sends it or follows the turn that heard it, and never the step again.
func TestTriageTakesTheAnswerToItsOpenAsk(t *testing.T) {
	prompt := "herdr agent prompt " + testkit.AgentOf("GH-1") + " /f10:ci GH-1 --driven"
	sent := "herdr agent prompt " + testkit.AgentOf("GH-1") + " 1. leave it red"
	red := finish.ChecksError{URL: "https://gh/pr/9", Checks: forge.HeadChecks{
		State: forge.Red, SHA: "h3ad", Failed: []forge.Check{{Name: "lint", URL: "https://ci/lint"}},
	}}

	cases := map[string]struct {
		give     answer
		finishes bool
		typed    bool
	}{
		"a bare answer": {give: answer{Text: "1. leave it red"}, finishes: true, typed: true},
		"a keyed answer, no finish": {
			give:  answer{Task: "GH-1", Text: "1. leave it red", Skill: "ci"},
			typed: true,
		},
		"an answer the agent heard in its pane": {
			give:     answer{Task: "GH-1", Text: "1. leave it red", From: heardInbox},
			finishes: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := testkit.NewFakes(t)
			in, now := checksDrive()
			in.Main, in.StateDir, in.TTL = "/code/repo", t.TempDir(), state.DefaultTTL
			in.Tick = &tickView{
				Wss: []agentctl.Workspace{{ID: "ws:GH-1", Path: "/code/repo.GH-1", Status: agentctl.StatusIdle}},
			}

			run := state.Fresh("s-GH-1")
			run.Task, run.Root, run.Skill, run.Plan, run.Ship = "GH-1", "/code/repo.GH-1", "ci", "done", "done"
			run.Ask, run.AskAt, run.Updated = "1. CI is red on main too: [leave it red | fix it in this PR]", *now, *now
			in.Tick.live = []*state.Run{run}

			r := &DriveRun{
				Task: DriveTask{Ref: testkit.Gh1}, O: start.OpenedTask{Path: "/code/repo.GH-1", Branch: "GH-1"},
				Finishes: tc.finishes,
			}
			r.O.Ws.ID = "ws:GH-1"

			f.Script(sent, "{}")

			tc.give.At = *now
			in.Answers.Give(tc.give)

			if err := in.triage(t.Context(), r, red, ""); err != nil || r.Skill != "ci" {
				t.Fatalf("triage = %v, skill %q; want the ci turn followed", err, r.Skill)
			}

			if f.Called(sent) != tc.typed || countCalls(f.Calls, prompt) != 0 || in.Answers.Holds("GH-1") {
				t.Errorf("calls:\n%s\nwant the answer typed: %v, the step never, and the book empty",
					strings.Join(f.Calls, "\n"), tc.typed)
			}
		})
	}
}
