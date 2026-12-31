package api

import (
	"cmp"
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/boardsnap"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/target"
)

// followedProject is a checkout whose saved board holds one open request of
// FT-1. Its host answers from states, and its poller runs on now.
type followedProject struct {
	dir     string
	project string
	target  *target.Target
	sup     *fakeSup
	days    *dayService
	events  *eventService
	now     time.Time
	states  map[int]forge.PullState
	asked   [][]int
}

func followedAt(t *testing.T) *followedProject {
	t.Helper()

	return followedWith(t, "")
}

// followedWith is followedAt in a checkout with remote as its origin, which
// gives the project a tracker to read. "" is none.
func followedWith(t *testing.T, remote string) *followedProject {
	t.Helper()

	dir := t.TempDir()
	repo := gitxtest.Init(t, dir, "main")
	repo.Commit("2026-12-28T10:00:00", "a.txt", "a", "first")

	if remote != "" {
		repo.Git("remote", "add", "origin", remote)
	}

	tg, err := target.At(t.Context(), dir, true, "board")
	if err != nil {
		t.Fatal(err)
	}

	main := cmp.Or(tg.Layout.MainRoot, tg.Layout.CheckoutRoot)

	f := &followedProject{
		dir: dir, project: ledger.Where(t.Context(), main).Project, target: tg, sup: &fakeSup{},
		now:    time.Now(),
		states: map[int]forge.PullState{11: {Status: forge.Open, HeadSHA: "a1", Checks: forge.Green}},
	}
	// the loop never ticks: on a busy machine it would take a due read just
	// before a test's own call, which then skips it
	f.days = &dayService{sup: f.sup, poller: &follow.Poller{Now: func() time.Time { return f.now }, Tick: time.Hour}}
	f.events = &eventService{days: f.days, settings: &settingsWatch{sup: f.sup}}

	read := f.now.Add(-time.Hour)
	snap := boardsnap.Snapshot{
		Format: boardsnap.Format, At: read,
		ReadAt: map[string]time.Time{lookaround.SourceHost: read, lookaround.SourceTracker: read},
		Facts: lookaround.Facts{
			Project: lookaround.Project{ID: f.project, Checkout: main},
			Prefix:  "FT",
			Tasks:   []lookaround.Task{{ID: "FT-1", Title: "First", Status: "open"}},
			PRs: []lookaround.PR{lookaround.NewPR(forge.PR{
				Number: 11, Title: "FT-1: First", Status: forge.Open, Head: "FT-1/first", HeadSHA: "a1",
				Checks: forge.Green, CreatedAt: read, UpdatedAt: read,
			})},
			Sources: []lookaround.Source{
				{Name: lookaround.SourceHost, OK: true},
				{Name: lookaround.SourceTracker, OK: true},
				{Name: lookaround.SourceLocal, OK: true, Skipped: true},
			},
		},
	}

	if err := snap.Save(boardsnap.Path(boardsnap.Key(t.Context(), f.project, main))); err != nil {
		t.Fatal(err)
	}

	seam.Swap(t, &dayStates, func(_ context.Context, _ *target.Target, numbers []int) (map[int]forge.PullState, error) {
		f.asked = append(f.asked, numbers)

		return f.states, nil
	})

	return f
}

func (f *followedProject) follow(t *testing.T) *f10v1.FollowResponse {
	t.Helper()

	res, err := f.events.Follow(t.Context(), connect.NewRequest(&f10v1.FollowRequest{Project: f.dir}))
	if err != nil {
		t.Fatal(err)
	}

	return res.Msg
}

func (f *followedProject) row(t *testing.T) lookaround.Row {
	t.Helper()

	b, ok := board.Saved(t.Context(), f.target, f.now, nil)
	if !ok {
		t.Fatal("no saved board")
	}

	for _, r := range b.Rows {
		if r.Task != nil && r.Task.ID == "FT-1" {
			if b.GeneratedAt.Before(r.LastActivity) {
				t.Errorf("the board is as of %v, before its row's activity at %v", b.GeneratedAt, r.LastActivity)
			}

			return r
		}
	}

	t.Fatalf("FT-1 is not on the saved board: %+v", b.Rows)

	return lookaround.Row{}
}

func (f *followedProject) changes(t *testing.T) []*f10v1.Event {
	t.Helper()

	events, err := ledger.ReadEvents(t.Context(), ledger.Path(t.Context()),
		ledger.Filter{Project: f.project, Kind: ledger.RequestChanged})
	if err != nil {
		t.Fatal(err)
	}

	out := make([]*f10v1.Event, 0, len(events))

	for _, e := range events {
		ev, err := EventOf(e)
		if err != nil {
			t.Fatal(err)
		}

		out = append(out, ev)
	}

	return out
}

// A request no Day lists, merged on the host while a page follows its
// project, is recorded inside the minute. The saved board and the task card
// then read merged with no host call of their own, and the watcher is woken
// once.
func TestFollowShowsAMergeWithNoReload(t *testing.T) {
	f := followedAt(t)

	res := f.follow(t)
	if len(res.GetSources()) != 2 || res.GetSources()[0].GetName() != "host" ||
		res.GetSources()[0].GetAnsweredAt() == nil || res.GetHoldSeconds() == 0 {
		t.Fatalf("follow = %v", res)
	}

	if len(f.asked) != 1 || len(f.changes(t)) != 0 || f.row(t).Where.PR.State != forge.Open {
		t.Fatalf("the first read asked %v and recorded %d", f.asked, len(f.changes(t)))
	}

	merged := f.now.Add(5 * time.Second)
	f.states[11] = forge.PullState{Status: forge.Merged, MergedAt: merged, HeadSHA: "a1", Checks: forge.Green}

	// a page repeats its call well inside the hold
	start := f.now

	for len(f.changes(t)) == 0 && f.now.Sub(start) < time.Minute {
		f.now = f.now.Add(15 * time.Second)
		f.follow(t)
	}

	if took := f.now.Sub(start); took > 30*time.Second {
		t.Fatalf("the merge took %s to record", took)
	}

	rows := f.changes(t)
	if len(rows) != 1 || rows[0].GetTask() != "FT-1" || rows[0].GetRequestChanged().GetState() != forge.Merged ||
		len(rows[0].GetRequestChanged().GetChanged()) != 1 {
		t.Fatalf("recorded %v", rows)
	}

	asked := len(f.asked)

	if pr := f.row(t).Where.PR; pr.State != forge.Merged {
		t.Errorf("the saved board's request = %+v", pr)
	}

	card := taskCard(f.target.Layout.StorageRoot, "FT-1", cardSources{
		project: f.project,
		saved:   func() (lookaround.Board, bool) { return board.Saved(t.Context(), f.target, f.now, nil) },
		refs:    func([]string) map[string]ledger.TaskRef { return nil },
		tracker: func(string) *f10v1.Task { return nil },
	})
	if card.GetPr().GetNumber() != 11 || card.GetPr().GetState() != forge.Merged {
		t.Errorf("the card's request = %v", card.GetPr())
	}

	if len(f.asked) != asked {
		t.Errorf("reading the board and the card asked the host: %v", f.asked[asked:])
	}

	for range 4 {
		f.now = f.now.Add(15 * time.Second)
		f.follow(t)
	}

	if n := len(f.changes(t)); n != 1 {
		t.Errorf("the merge was recorded %d times", n)
	}

	if len(f.sup.nudges) != 1 || f.sup.nudges[0] != "request merged" {
		t.Errorf("nudges = %v", f.sup.nudges)
	}
}

// With no page open nothing asks the host or the tracker: reading Now
// and the saved board makes no call, and no loop runs.
func TestNoPageOpenAsksNothing(t *testing.T) {
	f := followedAt(t)

	if _, err := f.days.GetNow(t.Context(), connect.NewRequest(&f10v1.GetNowRequest{Project: f.dir})); err != nil {
		t.Fatal(err)
	}

	f.row(t)

	f.now = f.now.Add(time.Hour)
	f.days.poll().Pass(f.now)

	if len(f.asked) != 0 || f.days.poll().Running() || f.days.poll().Following() != 0 {
		t.Errorf("asked %v with no page open, loop running %v", f.asked, f.days.poll().Running())
	}
}

// Now's check goes through the same poller: it is spaced with a
// followed page's reads, and a page reading Now sees what a follow read.
func TestNowCheckSharesThePollersRead(t *testing.T) {
	f := followedAt(t)

	f.follow(t)

	res, err := f.days.GetNow(t.Context(), connect.NewRequest(&f10v1.GetNowRequest{Project: f.dir, Check: true}))
	if err != nil {
		t.Fatal(err)
	}

	if len(f.asked) != 1 || res.Msg.GetNow().GetCheckedAt() == nil {
		t.Errorf("asked %v, checked at %v", f.asked, res.Msg.GetNow().GetCheckedAt())
	}
}

// endedFollow follows the project through a call whose context the server
// cancels when it returns, with a ledger on disk as any used machine has.
func (f *followedProject) endedFollow(t *testing.T, caller *f10v1.CallerContext) {
	t.Helper()

	ctx, end := context.WithCancel(t.Context())
	defer end()

	req := connect.NewRequest(&f10v1.FollowRequest{Project: f.dir, Caller: caller})
	if _, err := f.events.Follow(ctx, req); err != nil {
		t.Fatal(err)
	}

	// a missing ledger reads as empty before it looks at its context
	ledger.Record(t.Context(), ledger.Event{Kind: ledger.RequestChanged, Project: "another"})
	f.changes(t)
}

func (f *followedProject) status() follow.Status {
	return f.days.poll().StatusOf(boardsnap.Key(context.Background(), f.project, f.target.Layout.CheckoutRoot))
}

// The server cancels a call's context when the call ends. The reads the
// poller makes after that still answer.
func TestFollowReadsAfterItsCallEnded(t *testing.T) {
	f := followedAt(t)
	f.endedFollow(t, nil)

	f.states[11] = forge.PullState{Status: forge.Merged, MergedAt: f.now, HeadSHA: "a1", Checks: forge.Green}

	for range 2 {
		f.now = f.now.Add(25 * time.Second)
		f.days.poll().Pass(f.now)
	}

	if st := f.status(); st.Host.Error != "" || st.Tracker.Error != "" {
		t.Fatalf("host %q, tracker %q", st.Host.Error, st.Tracker.Error)
	}

	if n := len(f.changes(t)); n != 1 {
		t.Errorf("the merge was recorded %d times", n)
	}
}

// A read made after the call ended still asks the host in the caller's
// environment, not the daemon's.
func TestFollowReadsInTheCallersEnvironmentAfterItsCallEnded(t *testing.T) {
	f := followedAt(t)

	var envs [][]string

	seam.Swap(t, &dayStates, func(ctx context.Context, _ *target.Target, _ []int) (map[int]forge.PullState, error) {
		envs = append(envs, shell.EnvOf(ctx))

		return f.states, nil
	})

	env := append(os.Environ(), "FOLLOWED_BY=a-page")
	f.endedFollow(t, &f10v1.CallerContext{Env: env})

	f.now = f.now.Add(25 * time.Second)
	f.days.poll().Pass(f.now)

	if len(envs) != 2 || !slices.Contains(envs[1], "FOLLOWED_BY=a-page") {
		t.Errorf("the host was asked %d times, the last without the caller's environment", len(envs))
	}
}

// A task whose request merged before it was put in Now is finished
// once the host is read, with the page's call long ended.
func TestFollowFinishesATaskMergedBeforeItJoined(t *testing.T) {
	f := followedAt(t)
	f.states[11] = forge.PullState{
		Status: forge.Merged, MergedAt: f.now.Add(-time.Hour), HeadSHA: "a1", Checks: forge.Green,
	}
	f.endedFollow(t, nil)

	_, err := f.days.EditNow(t.Context(), connect.NewRequest(&f10v1.EditNowRequest{
		Project: f.dir,
		Edit:    &f10v1.NowEdited{Task: "FT-1", Change: &f10v1.NowEdited_Added{Added: &f10v1.DayItem{}}},
	}))
	if err != nil {
		t.Fatal(err)
	}

	f.now = f.now.Add(25 * time.Second)
	f.days.poll().Pass(f.now)

	res, err := f.days.GetNow(t.Context(), connect.NewRequest(&f10v1.GetNowRequest{Project: f.dir}))
	if err != nil {
		t.Fatal(err)
	}

	tasks := res.Msg.GetNow().GetFinished()
	if len(tasks) != 1 || tasks[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED ||
		res.Msg.GetNow().GetCheckError() != "" {
		t.Errorf("Now = %v", res.Msg.GetNow())
	}
}

// The loop reads the tracker too, after the page's call ended. That read
// runs under a live context and in the caller's environment.
func TestFollowReadsTheTrackerAfterItsCallEnded(t *testing.T) {
	f := followedWith(t, "git@example.com:acme/app.git")

	var (
		live []bool
		envs [][]string
	)

	seam.Swap(t, &trackerChanged, func(ctx context.Context, _ *target.Target, _ time.Time) ([]hostops.Row, error) {
		live, envs = append(live, ctx.Err() == nil), append(envs, shell.EnvOf(ctx))

		return []hostops.Row{{ID: "FT-1", Title: "First", Status: "closed"}}, nil
	})

	caller := &f10v1.CallerContext{Env: append(os.Environ(), "FOLLOWED_BY=a-page")}
	f.endedFollow(t, caller)

	// the first tracker read only marks where to ask from, and the page
	// repeats its call inside the hold
	for range 4 {
		f.now = f.now.Add(25 * time.Second)
		f.days.poll().Pass(f.now)
		f.endedFollow(t, caller)
	}

	st := f.status()
	if st.Tracker.Error != "" || st.Tracker.Answered.IsZero() || st.Host.Error != "" {
		t.Fatalf("host %+v, tracker %+v", st.Host, st.Tracker)
	}

	if len(live) == 0 || slices.Contains(live, false) {
		t.Fatalf("the tracker's reads ran under live contexts: %v", live)
	}

	if !slices.Contains(envs[0], "FOLLOWED_BY=a-page") {
		t.Error("the tracker was asked without the caller's environment")
	}
}
