package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksize"
)

// monday is a working day at ten, local.
var monday = time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local)

// dayHost stands in for the host: what it answers and what it was asked.
type dayHost struct {
	states map[int]forge.PullState
	err    error
	asked  [][]int
}

func dayRow(id, title string, pr int) lookaround.Row {
	r := lookaround.Row{
		Key: id, Task: &lookaround.Task{ID: id, Title: title}, Stage: "in review",
		Next: lookaround.Next{Text: "waiting on review"},
	}
	if pr > 0 {
		r.Where.PR = &lookaround.PRRef{Number: pr, Title: title, State: "open", Checks: "green"}
	}

	return r
}

// daySrc is the sources of Now and the Days over the test ledger, for a project of the
// test's own, with rows as its saved board.
func daySrc(t *testing.T, now time.Time, rows ...lookaround.Row) (daySources, *dayHost) {
	t.Helper()

	host := &dayHost{states: map[int]forge.PullState{}}
	place := ledger.Place{Project: "example.com/" + t.Name()}

	return daySources{
		place: place,
		now:   now,
		zone:  "Europe/Berlin",
		// the saved board follows what the host was last read to say, as the
		// recorded changes laid over the file make it
		saved: func() (lookaround.Board, bool) {
			out := make([]lookaround.Row, len(rows))

			for i, r := range rows {
				out[i] = r

				if pr := r.Where.PR; pr != nil && len(host.asked) > 0 && host.states[pr.Number].Status != "" {
					now := *pr
					now.State = host.states[pr.Number].Status
					out[i].Where.PR = &now
				}
			}

			return lookaround.Board{Rows: out}, true
		},
		refs: func(ids []string) map[string]ledger.TaskRef {
			out := map[string]ledger.TaskRef{}

			for _, id := range ids {
				if id == "FT-50" {
					out[id] = ledger.TaskRef{ID: id, Title: "Finished long ago"}
				}
			}

			return out
		},
		states: func(numbers []int) (map[int]forge.PullState, error) {
			host.asked = append(host.asked, numbers)

			return host.states, host.err
		},
		events: func() ([]ledger.Event, error) {
			return ledger.ReadEvents(t.Context(), ledger.Path(t.Context()),
				ledger.Filter{Project: place.Project, Kinds: day.NowKinds})
		},
		record: func(events ...ledger.Event) { ledger.Record(t.Context(), events...) },
		changes: func() ([]ledger.Event, error) {
			return ledger.ReadEvents(t.Context(), ledger.Path(t.Context()),
				ledger.Filter{Project: place.Project, Kinds: follow.Kinds})
		},
	}, host
}

func putOff(src daySources, task, reason string) error {
	_, _, err := takeOff(src, &f10v1.PutOffRequest{Task: task, Reason: reason})

	return err
}

func proposal(tasks ...string) *f10v1.NowProposed {
	p := &f10v1.NowProposed{Groups: []*f10v1.DayGroup{{Name: "merge now", Reason: "green"}}}
	for _, id := range tasks {
		p.Tasks = append(p.Tasks, &f10v1.DayItem{Task: id, Group: "merge now"})
	}

	return p
}

func mustNow(t *testing.T, s *dayService, src daySources) *f10v1.Now {
	t.Helper()

	n, err := s.now(src)
	if err != nil {
		t.Fatal(err)
	}

	return n
}

func nowIDs(n *f10v1.Now) string {
	ids := make([]string, 0, len(n.GetTasks()))
	for _, task := range n.GetTasks() {
		ids = append(ids, task.GetTask().GetId())
	}

	return strings.Join(ids, " ")
}

func finishedIDs(n *f10v1.Now) string {
	ids := make([]string, 0, len(n.GetFinished()))
	for _, task := range n.GetFinished() {
		ids = append(ids, task.GetTask().GetId())
	}

	return strings.Join(ids, " ")
}

func heldIDs(n *f10v1.Now) string {
	ids := make([]string, 0, len(n.GetHeld()))
	for _, h := range n.GetHeld() {
		ids = append(ids, h.GetTask().GetId())
	}

	return strings.Join(ids, " ")
}

func landedRows(t *testing.T, src daySources) int {
	t.Helper()

	events, err := src.events()
	if err != nil {
		t.Fatal(err)
	}

	n := 0

	for _, e := range events {
		if e.Kind == ledger.NowLanded {
			n++
		}
	}

	return n
}

// Midnight, a week and a change of time zone take no task off and move
// none, and the week shows only in what is said of the tasks.
func TestNowHoldsTheSameTasksOverMidnightAWeekAndAnotherZone(t *testing.T) {
	src, _ := daySrc(t, monday, dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12), dayRow("FT-3", "Third", 13))
	s := &dayService{}

	if err := propose(src, proposal("FT-1", "FT-2", "FT-3")); err != nil {
		t.Fatal(err)
	}

	if err := putOff(src, "FT-3", "users are on"); err != nil {
		t.Fatal(err)
	}

	for _, later := range []time.Duration{0, 13*time.Hour + 59*time.Minute, 14*time.Hour + time.Minute, 8 * 24 * time.Hour} {
		for _, zone := range []string{"Europe/Berlin", "Pacific/Kiritimati", "Pacific/Pago_Pago"} {
			loc, err := time.LoadLocation(zone)
			if err != nil {
				t.Skip("no zone data on this machine")
			}

			then := at(src, monday.Add(later).In(loc))
			then.zone = zone

			n := mustNow(t, s, then)
			if nowIDs(n) != "FT-1 FT-2" || heldIDs(n) != "FT-3" || n.GetNext() != "FT-1" {
				t.Errorf("%s later in %s: %s, held %s", later, zone, nowIDs(n), heldIDs(n))
			}

			if got, want := n.GetTasks()[0].GetUntouched(), later >= untouchedAfter; got != want {
				t.Errorf("%s later in %s: untouched = %v", later, zone, got)
			}
		}
	}
}

// A proposal, a change and a put-off are read back, by this service and by
// one started after it, which holds nothing but the ledger.
func TestNowWritesAreReadBackAfterARestart(t *testing.T) {
	src, host := daySrc(
		t,
		monday,
		dayRow("FT-1", "First", 11),
		dayRow("FT-2", "Second", 12),
		dayRow("FT-3", "Third", 0),
	)
	host.states[11] = forge.PullState{Status: forge.Open, Additions: 40, Deletions: 2}

	if err := propose(src, proposal("FT-1", "FT-2", "FT-50")); err != nil {
		t.Fatal(err)
	}

	for _, e := range []*f10v1.NowEdited{
		{Task: "FT-2", Change: &f10v1.NowEdited_Note{Note: "touches billing"}},
		{Change: &f10v1.NowEdited_Order{Order: &f10v1.DayOrder{Tasks: []string{"FT-2", "FT-1"}}}},
		{Task: "FT-3", Change: &f10v1.NowEdited_Added{Added: &f10v1.DayItem{Group: "waiting"}}},
	} {
		if err := edit(src, e); err != nil {
			t.Fatal(err)
		}
	}

	if err := putOff(src, "ft-1", " users are on "); err != nil {
		t.Fatal(err)
	}

	for name, s := range map[string]*dayService{"the same": {}, "a restarted": {}} {
		n := mustNow(t, s, src)
		if nowIDs(n) != "FT-2 FT-50 FT-3" || n.GetNext() != "FT-2" || !n.GetHandOrder() {
			t.Errorf("%s service: Now = %s, next %q", name, nowIDs(n), n.GetNext())
		}

		two := n.GetTasks()[0]
		if two.GetTask().GetTitle() != "Second" || two.GetNote() != "touches billing" ||
			two.GetPr().GetNumber() != 12 || two.GetPr().GetChecks() != "green" ||
			two.GetStage() != "in review" || two.GetNext().GetText() == "" || !two.GetJoinedAt().AsTime().Equal(monday) {
			t.Errorf("%s service: FT-2 = %v", name, two)
		}

		// a title the board lacks comes from the ledger's refs
		if n.GetTasks()[1].GetTask().GetTitle() != "Finished long ago" {
			t.Errorf("%s service: FT-50 = %v", name, n.GetTasks()[1])
		}

		held := n.GetHeld()
		if len(held) != 1 || held[0].GetTask().GetTitle() != "First" || held[0].GetReason() != "users are on" ||
			!held[0].GetPutOff() || !held[0].GetAt().AsTime().Equal(monday) {
			t.Errorf("%s service: held = %v", name, held)
		}
	}

	// how ready it was is kept with it
	n, err := src.table(src.rows())
	if err != nil || n.putOff[0].Stage != "in review" || n.putOff[0].Next != "waiting on review" {
		t.Errorf("put off = %+v, %v", n.putOff, err)
	}
}

// A task put off leads the candidates with its reason, and no proposal
// brings it back. The person's add does.
func TestATaskPutOffLeadsTheCandidates(t *testing.T) {
	src, _ := daySrc(t, monday,
		factRow("FT-1", 11, lookaround.StepBuilt), factRow("FT-2", 12, lookaround.StepReady),
		factRow("FT-3", 13, lookaround.StepBuilt), factRow("FT-4", 14, lookaround.StepReady))
	s := &dayService{}

	if err := propose(src, proposal("FT-1", "FT-3")); err != nil {
		t.Fatal(err)
	}

	if err := putOff(src, "FT-1", "first"); err != nil {
		t.Fatal(err)
	}

	if err := putOff(at(src, monday.Add(time.Hour)), "FT-3", "second"); err != nil {
		t.Fatal(err)
	}

	n := mustNow(t, s, src)
	if candidateIDs(n) != "FT-3 FT-1 FT-2 FT-4" {
		t.Fatalf("candidates = %s", candidateIDs(n))
	}

	if c := n.GetCandidates()[1]; !c.GetPutOff() || c.GetReason() != "first" || c.GetWhy().GetRule() != "put off" ||
		!c.GetPutOffAt().AsTime().Equal(monday) {
		t.Errorf("FT-1 = %v", c)
	}

	if err := propose(src, proposal("FT-2", "FT-1")); err == nil ||
		!strings.Contains(
			err.Error(),
			"tasks[1]: the person put off FT-1",
		) || !strings.Contains(err.Error(), "now add FT-1") {
		t.Errorf("a proposal placing it: %v", err)
	}

	if err := edit(src, &f10v1.NowEdited{Task: "FT-1", Change: &f10v1.NowEdited_Added{}}); err != nil {
		t.Fatal(err)
	}

	if n := mustNow(t, s, src); nowIDs(n) != "FT-1" || heldIDs(n) != "FT-3" {
		t.Errorf("added back: %s, held %s", nowIDs(n), heldIDs(n))
	}
}

// Now says when a task has not moved for a week and when many are open.
// It takes neither off. Anything that happened to a task counts as a move.
func TestNowSaysWhatStandsStill(t *testing.T) {
	var (
		rows []lookaround.Row
		ids  []string
	)

	for i := range manyOpen + 1 {
		id := "FT-" + string(rune('A'+i))
		rows, ids = append(rows, factRow(id, 20+i, lookaround.StepBuilt)), append(ids, id)
	}

	later := monday.Add(untouchedAfter + time.Hour)
	rows[0].LastActivity = later.Add(-time.Hour)

	src, _ := daySrc(t, monday, rows...)
	src.moved = func([]string) map[string]time.Time { return map[string]time.Time{"FT-B": later.Add(-2 * time.Hour)} }

	if err := propose(src, proposal(ids...)); err != nil {
		t.Fatal(err)
	}

	n := mustNow(t, &dayService{}, at(src, later))
	if len(n.GetTasks()) != manyOpen+1 || !n.GetMany() {
		t.Fatalf("%d tasks, many %v", len(n.GetTasks()), n.GetMany())
	}

	for _, task := range n.GetTasks() {
		id := task.GetTask().GetId()
		if want := id != "FT-A" && id != "FT-B"; task.GetUntouched() != want {
			t.Errorf("%s: untouched = %v, moved at %v", id, task.GetUntouched(), task.GetMovedAt().AsTime())
		}
	}

	if err := edit(src, &f10v1.NowEdited{Task: "FT-C", Change: &f10v1.NowEdited_Removed{}}); err != nil {
		t.Fatal(err)
	}

	if mustNow(t, &dayService{}, src).GetMany() {
		t.Errorf("%d open tasks count as many", manyOpen)
	}
}

// The ledger's newest row about a task is its last move, a watcher's report
// apart, and another project's row says nothing.
func TestTheLedgerSaysWhenATaskLastMoved(t *testing.T) {
	project := "example.com/" + t.Name()
	row := func(project, task, kind string, hours int) ledger.Event {
		payload := map[string]any{
			ledger.PlanSaved: &ledger.PlanSavedPayload{}, ledger.WatchReported: &ledger.WatchReportedPayload{},
		}[kind]
		e := ledger.MustEvent(kind, payload)
		e.Project, e.Task, e.At = project, task, monday.Add(time.Duration(hours)*time.Hour)

		return e
	}

	ledger.Record(t.Context(),
		row(project, "FT-1", ledger.PlanSaved, 1), row(project, "FT-1", ledger.PlanSaved, 2),
		row(project, "FT-1", ledger.WatchReported, 3), row("another", "FT-1", ledger.PlanSaved, 4),
		row(project, "FT-2", ledger.WatchReported, 5),
	)

	got, err := ledger.LastMoved(t.Context(), ledger.Path(t.Context()), project, []string{"FT-1", "FT-2"})
	if err != nil || len(got) != 1 || !got["FT-1"].Equal(monday.Add(2*time.Hour)) {
		t.Errorf("moved = %v, %v", got, err)
	}
}

// The board can show a task open that a row ended: a later part of it, or
// one the tracker opened again. It stays on the table, and a put-off holds.
func TestATaskWithALaterPartStays(t *testing.T) {
	row := factRow("FT-1", 11, lookaround.StepReady)
	src, _ := daySrc(t, monday, row)
	s := &dayService{}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	if err := src.write(ledger.NowLanded, ledger.Observed, "FT-1", &f10v1.NowLanded{
		Task: "FT-1", Pr: 11, State: day.Merged, At: timestamppb.New(monday),
	}); err != nil {
		t.Fatal(err)
	}

	onBoard := func(change func(*lookaround.Row)) {
		now := row
		now.Progress = &lookaround.Progress{Step: lookaround.StepReady}
		change(&now)
		src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{now}}, true }
	}

	// the saved board is older than the merge, so it says nothing
	if n := mustNow(t, s, src); nowIDs(n) != "" || finishedIDs(n) != "FT-1" {
		t.Errorf("an older board: %s, finished %s", nowIDs(n), finishedIDs(n))
	}

	onBoard(func(r *lookaround.Row) {
		r.Where.PR = nil
		r.Progress = &lookaround.Progress{Step: lookaround.StepPlanned, Part: 2}
	})

	n := mustNow(t, s, src)
	if nowIDs(n) != "FT-1" || finishedIDs(n) != "" || n.GetTasks()[0].GetPr() != nil ||
		n.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Errorf("a part with no request yet: %v, finished %s", n.GetTasks(), finishedIDs(n))
	}

	onBoard(func(r *lookaround.Row) { r.Where.PR = &lookaround.PRRef{Number: 12, State: forge.Open} })

	if n := mustNow(t, s, src); nowIDs(n) != "FT-1" || n.GetTasks()[0].GetPr().GetNumber() != 12 {
		t.Errorf("a part with its own request: %v", n.GetTasks())
	}

	// both landings are read by date
	if err := putOff(src, "FT-1", "part 2 waits"); err != nil {
		t.Fatal(err)
	}

	if n := mustNow(t, s, src); nowIDs(n) != "" || heldIDs(n) != "FT-1" {
		t.Errorf("put off: %s, held %s", nowIDs(n), heldIDs(n))
	}

	onBoard(func(r *lookaround.Row) { r.Progress = &lookaround.Progress{Step: lookaround.StepDone} })
}

func TestATaskTheTrackerReopenedStays(t *testing.T) {
	row := dayRow("FT-1", "First", 11)
	src, _ := daySrc(t, monday, row)

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	if err := src.write(ledger.TaskStatusChanged, ledger.Observed, "FT-1", &f10v1.TaskStatusChanged{
		Task: "FT-1", Status: "closed",
	}); err != nil {
		t.Fatal(err)
	}

	for status, want := range map[string]string{"": "", "CLOSED": "", "OPEN": "FT-1"} {
		row.Task = &lookaround.Task{ID: "FT-1", Title: "First", Status: status}
		src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{row}}, true }

		if n := mustNow(t, &dayService{}, src); nowIDs(n) != want || finishedIDs(n) != "" {
			t.Errorf("a board that says %q: %s, finished %s", status, nowIDs(n), finishedIDs(n))
		}
	}
}

// A tracker closes a task before its merge is read. The request stays asked
// about, and the task then counts as finished.
func TestATaskClosedBeforeItsMergeWasReadIsFinished(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12))
	s := &dayService{}

	if err := propose(src, proposal("FT-1", "FT-2")); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"FT-1", "FT-2"} {
		if err := src.write(ledger.TaskStatusChanged, ledger.Observed, id, &f10v1.TaskStatusChanged{
			Task: id, Status: "closed",
		}); err != nil {
			t.Fatal(err)
		}
	}

	if n := mustNow(t, s, src); nowIDs(n) != "" || n.GetFinishedCount() != 0 {
		t.Errorf("closed: %s, %d finished", nowIDs(n), n.GetFinishedCount())
	}

	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Minute)}

	s.check(t.Context(), src)

	if n := mustNow(t, s, src); finishedIDs(n) != "FT-1" {
		t.Errorf("after the check: finished %s", finishedIDs(n))
	}

	host.asked = nil

	s.check(t.Context(), at(src, monday.AddDate(0, 0, endedCheckDays+1)))

	if len(host.asked) != 0 {
		t.Errorf("asked %v about a task that ended long ago", host.asked)
	}
}

// What was finished is read by when it landed, in the zone asked for, from
// Now's rows and the old Days' alike.
// What was finished says where a request went once the board let go of it:
// what held it when it landed, else the branch the project delivers from.
func TestFinishedSaysWhereItsRequestWent(t *testing.T) {
	src, _ := daySrc(t, monday)
	src.facts = func() (lookaround.Facts, bool) { return lookaround.Facts{Default: "main"}, true }

	for task, held := range map[string]string{"FT-7": "", "FT-8": "FT-1"} {
		pr, _ := strconv.Atoi(task[3:])

		if err := src.write(ledger.NowLanded, ledger.Observed, task, &f10v1.NowLanded{
			Task: task, Pr: prNumber(pr), State: day.Merged, At: timestamppb.New(monday), HeldBy: held,
		}); err != nil {
			t.Fatal(err)
		}
	}

	res, err := finished(src, "", "", "")
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, f := range res.GetTasks() {
		got[f.GetTask().GetId()] = f.GetPr().GetHeldBy() + "|" + f.GetPr().GetLandedOn()
	}

	if len(got) != 2 || got["FT-7"] != "|main" || got["FT-8"] != "FT-1|" {
		t.Errorf("requests went to %v", got)
	}

	// a request whose base is known to be another branch is not called delivered
	pr := &f10v1.PrRef{Number: 9, Base: "FT-1/lead"}
	src.standLanded(pr, "")

	if pr.GetLandedOn() != "" {
		t.Errorf("delivered to %q from another task's branch", pr.GetLandedOn())
	}
}

func TestFinishedIsReadByDate(t *testing.T) {
	src, _ := daySrc(t, monday, dayRow("FT-1", "First", 11))

	land := func(kind, task string, pr int32, at time.Time) {
		t.Helper()

		var payload proto.Message = &f10v1.NowLanded{Task: task, Pr: pr, State: day.Merged, At: timestamppb.New(at)}
		if kind == ledger.DayTaskLanded {
			payload = &f10v1.DayTaskLanded{
				Day:   "2026-12-27",
				Task:  task,
				Pr:    pr,
				State: day.Merged,
				At:    timestamppb.New(at),
			}
		}

		if err := src.write(kind, ledger.Observed, task, payload); err != nil {
			t.Fatal(err)
		}
	}

	land(ledger.DayTaskLanded, "FT-50", 5, time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC))
	// half past midnight in Berlin, and still the 28th in UTC
	land(ledger.NowLanded, "FT-1", 11, time.Date(2026, 12, 28, 23, 30, 0, 0, time.UTC))

	read := func(from, to, zone string) string {
		t.Helper()

		res, err := finished(src, from, to, zone)
		if err != nil {
			t.Fatal(err)
		}

		var out []string
		for _, f := range res.GetTasks() {
			out = append(out, f.GetTask().GetTitle()+" #"+strconv.Itoa(int(f.GetPr().GetNumber())))
		}

		return res.GetFrom() + ".." + res.GetTo() + " " + strings.Join(out, ", ")
	}

	for _, c := range [][4]string{
		{"2026-12-28", "", "UTC", "2026-12-28..2026-12-28 First #11"},
		{"2026-12-28", "", "Europe/Berlin", "2026-12-28..2026-12-28 "},
		{"2026-12-29", "", "Europe/Berlin", "2026-12-29..2026-12-29 First #11"},
		{"2026-12-27", "2026-12-29", "", "2026-12-27..2026-12-29 Finished long ago #5, First #11"},
	} {
		if got := read(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v: %q", c, got)
		}
	}

	for _, bad := range [][3]string{{"soon", "", ""}, {"2026-12-28", "2026-12-27", ""}, {"", "", "Mars/Olympus"}} {
		if _, err := finished(src, bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%v was read", bad)
		}
	}
}

// A request the host says merged turns its task finished, recorded once,
// and every request of Now is asked about in one read.
func TestNowCheckRecordsAMergeOnce(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12))
	s := &dayService{}

	if err := propose(src, proposal("FT-1", "FT-2")); err != nil {
		t.Fatal(err)
	}

	host.asked = nil
	merged := monday.Add(5 * time.Minute)
	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: merged, Title: "First", Additions: 9}
	host.states[12] = forge.PullState{Status: forge.Open, Additions: 70, Deletions: 30}

	s.check(t.Context(), src)

	// inside the interval the host is not asked again
	s.check(t.Context(), at(src, monday.Add(dayCheckEvery/2)))

	if len(host.asked) != 1 || len(host.asked[0]) != 2 {
		t.Fatalf("host asked %v, want one read of both requests", host.asked)
	}

	s.check(t.Context(), at(src, monday.Add(2*dayCheckEvery)))

	if len(host.asked) != 2 || len(host.asked[1]) != 1 || host.asked[1][0] != 12 {
		t.Errorf("host asked %v, want the second read to ask about the open request alone", host.asked)
	}

	if n := landedRows(t, src); n != 1 {
		t.Errorf("%d landed rows, want the merge recorded once", n)
	}

	d := mustNow(t, s, src)
	if nowIDs(d) != "FT-2" || finishedIDs(d) != "FT-1" {
		t.Fatalf("Now = %s, finished %s", nowIDs(d), finishedIDs(d))
	}

	one, two := d.GetFinished()[0], d.GetTasks()[0]

	if one.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED || !one.GetLandedAt().AsTime().Equal(merged) ||
		one.GetPr().GetState() != forge.Merged || d.GetNext() != "FT-2" || d.GetCheckedAt() == nil {
		t.Errorf("FT-1 = %v, next %q", one, d.GetNext())
	}

	// the size is the host's latest, not the proposal's
	if two.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED || two.GetAdditions() != 70 ||
		two.GetDeletions() != 30 {
		t.Errorf("FT-2 = %v", two)
	}
}

// A host that fails leaves Now as folded and says why.
func TestNowCheckSurvivesAFailedHost(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11))
	s := &dayService{}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	host.err = errors.New("HTTP 502")
	s.check(t.Context(), src)

	d := mustNow(t, s, src)
	if d.GetCheckError() != "HTTP 502" || nowIDs(d) != "FT-1" ||
		d.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Errorf("Now = %v", d)
	}

	host.err = nil
	s.check(t.Context(), at(src, monday.Add(2*dayCheckEvery)))

	if d := mustNow(t, s, src); d.GetCheckError() != "" {
		t.Errorf("check error after a good read = %q", d.GetCheckError())
	}
}

// A request closed unmerged keeps its task, is recorded once and stays asked
// about however long the task is on the table. Reopened and merged, it
// finishes the task. Reopened alone, the task is open again.
func TestNowCheckFollowsAClosedRequest(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11))
	s := &dayService{}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	host.states[11] = forge.PullState{Status: forge.Closed, ClosedAt: monday.Add(time.Hour)}

	s.check(t.Context(), src)

	later := at(src, monday.AddDate(0, 0, 30))
	s.check(t.Context(), later)

	n := mustNow(t, s, later)
	if landedRows(t, src) != 1 || nowIDs(n) != "FT-1" || n.GetNext() != "" ||
		n.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_CLOSED {
		t.Fatalf("closed: %d rows, %v", landedRows(t, src), n.GetTasks())
	}

	host.states[11] = forge.PullState{Status: forge.Open}

	if n := mustNow(t, s, later); n.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Errorf("reopened: %v", n.GetTasks())
	}

	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(30 * time.Hour)}
	s.check(t.Context(), at(src, later.now.Add(2*dayCheckEvery)))

	if n := mustNow(t, s, later); nowIDs(n) != "" || finishedIDs(n) != "FT-1" {
		t.Errorf("merged: %s, finished %s", nowIDs(n), finishedIDs(n))
	}
}

func TestNowRefusals(t *testing.T) {
	src, _ := daySrc(t, monday, dayRow("FT-1", "First", 11))

	refused := func(what string, err error, want string) {
		t.Helper()

		var ce *connect.Error
		if !errors.As(err, &ce) || ce.Code() != connect.CodeInvalidArgument || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want an invalid argument naming %q", what, err, want)
		}
	}

	refused("an unknown task", propose(src, proposal("FT-1", "FT-404")), "FT-404")
	refused("a task twice", propose(src, proposal("FT-1", "ft-1")), "tasks[1]")

	for what, c := range map[string]struct {
		change func(*f10v1.DayItem)
		want   string
	}{
		"a label too long":     {func(it *f10v1.DayItem) { it.Label = strings.Repeat("a", labelMax+1) }, "longer than"},
		"a label of two lines": {func(it *f10v1.DayItem) { it.Label = "two\nlines" }, "line break"},
		"a window":             {func(it *f10v1.DayItem) { it.Window = &f10v1.DayWindow{End: timestamppb.New(monday)} }, "tasks[0] FT-1"},
		"a must":               {func(it *f10v1.DayItem) { it.Must = true }, "must needs working days"},
	} {
		p := proposal("FT-1")
		c.change(p.GetTasks()[0])
		refused(what, propose(src, p), c.want)
	}

	same := proposal("FT-1", "FT-2")
	same.Tasks[0].Label, same.Tasks[1].Label = "Theme", " theme "
	refused("a label twice", propose(src, same), "tasks[0] FT-1")

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	refused("a note on a task outside Now",
		edit(src, &f10v1.NowEdited{Task: "FT-7", Change: &f10v1.NowEdited_Note{Note: "x"}}), "FT-7")
	refused("no change", edit(src, &f10v1.NowEdited{Task: "FT-1"}), "change")
	refused(
		"adding an unknown task",
		edit(src, &f10v1.NowEdited{Task: "FT-404", Change: &f10v1.NowEdited_Added{}}),
		"FT-404",
	)
	refused("adding one that must be done today", edit(src, &f10v1.NowEdited{
		Task: "FT-1", Change: &f10v1.NowEdited_Added{Added: &f10v1.DayItem{Must: true}},
	}), "must needs working days")
	refused("putting off a task outside Now", putOff(src, "FT-7", ""), "FT-7")

	if err := src.write(ledger.NowLanded, ledger.Observed, "FT-1", &ledger.NowLandedPayload{
		Task: "FT-1", Pr: 11, State: day.Merged,
	}); err != nil {
		t.Fatal(err)
	}

	refused("putting off a finished task", putOff(src, "FT-1", ""), "not in Now")
}

// A task proposed before it had a request takes the one the board found.
func TestNowTaskTakesItsRequestFromTheBoard(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 0))
	s := &dayService{}

	labelled := proposal("FT-1")
	labelled.Tasks[0].Label = " first thing "

	if err := propose(src, labelled); err != nil {
		t.Fatal(err)
	}

	if got := mustNow(t, s, src).GetTasks()[0].GetLabel(); got != "first thing" {
		t.Errorf("label = %q, want it trimmed and read back", got)
	}

	if d := mustNow(t, s, src); d.GetTasks()[0].GetPr() != nil {
		t.Errorf("a task with no request got %v", d.GetTasks()[0].GetPr())
	}

	src.saved = func() (lookaround.Board, bool) {
		return lookaround.Board{Rows: []lookaround.Row{dayRow("FT-1", "First", 31)}}, true
	}
	host.states[31] = forge.PullState{Status: forge.Merged, MergedAt: monday}

	s.check(t.Context(), src)

	d := mustNow(t, s, src)
	if one := d.GetFinished()[0]; one.GetPr().GetNumber() != 31 ||
		one.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED {
		t.Errorf("FT-1 = %v", one)
	}
}

// A task whose request had merged before it was put in Now, proposed or
// added by an edit, is finished by the first check.
func TestNowFinishesATaskMergedBeforeItWasAdded(t *testing.T) {
	merged := func(id string, pr int) lookaround.Row {
		r := dayRow(id, id, pr)
		r.Stage, r.Where.PR.State = "done", forge.Merged

		return r
	}

	src, host := daySrc(t, monday, merged("FT-1", 31), merged("FT-2", 32))
	host.states[31] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Minute)}
	host.states[32] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Minute)}
	s := &dayService{}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	added := &f10v1.NowEdited{Task: "FT-2", Change: &f10v1.NowEdited_Added{Added: &f10v1.DayItem{Group: "merge now"}}}
	if err := edit(src, added); err != nil {
		t.Fatal(err)
	}

	s.check(t.Context(), src)

	d := mustNow(t, s, src)
	if len(d.GetFinished()) != 2 {
		t.Fatalf("Now = %v", d)
	}

	for _, task := range d.GetFinished() {
		if task.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED || task.GetLandedAt() == nil {
			t.Errorf("%s = %v", task.GetTask().GetId(), task)
		}
	}
}

// A finished task is off the tracker's list, so its board row has a key and
// no task: Now still finds its request and finishes it.
func TestNowFinishesAMergedTaskTheTrackerNoLongerLists(t *testing.T) {
	merged := func(id string, pr int) lookaround.Row {
		r := dayRow(id, id, pr)
		r.Task, r.Stage, r.Where.PR.State = nil, "done", forge.Merged

		return r
	}

	src, host := daySrc(t, monday, merged("FT-1", 31), merged("FT-2", 32))
	host.states[31] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Minute)}
	host.states[32] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Minute)}
	s := &dayService{}

	// the ledger saw both tasks while they were open
	src.refs = func(ids []string) map[string]ledger.TaskRef {
		out := map[string]ledger.TaskRef{}
		for _, id := range ids {
			out[id] = ledger.TaskRef{ID: id, Title: "Seen " + id}
		}

		return out
	}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	added := &f10v1.NowEdited{Task: "FT-2", Change: &f10v1.NowEdited_Added{Added: &f10v1.DayItem{Group: "merge now"}}}
	if err := edit(src, added); err != nil {
		t.Fatal(err)
	}

	s.check(t.Context(), src)

	d := mustNow(t, s, src)
	if len(d.GetFinished()) != 2 {
		t.Fatalf("Now = %v", d)
	}

	for _, task := range d.GetFinished() {
		if task.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED || task.GetPr().GetNumber() == 0 ||
			task.GetTask().GetTitle() != "Seen "+task.GetTask().GetId() {
			t.Errorf("%s = %v", task.GetTask().GetId(), task)
		}
	}
}

// Now read while a check of the same project runs shares no memory with it.
func TestNowReadsWhileACheckRuns(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11))
	s := &dayService{}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	host.states[11] = forge.PullState{Status: forge.Open, Additions: 3}

	done := make(chan struct{})

	go func() {
		defer close(done)

		for i := range 20 {
			s.check(t.Context(), at(src, monday.Add(time.Duration(i)*2*dayCheckEvery)))
		}
	}()

	for range 20 {
		if _, err := s.now(src); err != nil {
			t.Error(err)
		}
	}

	<-done

	// the time shown is when the host answered, never a read still running
	if d := mustNow(t, s, src); d.GetCheckedAt() == nil || d.GetTasks()[0].GetAdditions() != 3 {
		t.Errorf("Now = %v", d)
	}
}

// A label is a proposal's alone: a task added by an edit carries none, so
// no label reaches Now unchecked.
func TestAnAddedTaskCarriesNoLabel(t *testing.T) {
	src, _ := daySrc(t, monday, dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12))
	s := &dayService{}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	added := &f10v1.DayItem{Task: "FT-2", Label: strings.Repeat("a", labelMax+1)}
	if err := edit(src, &f10v1.NowEdited{Task: "FT-2", Change: &f10v1.NowEdited_Added{Added: added}}); err != nil {
		t.Fatal(err)
	}

	d := mustNow(t, s, src)
	if len(d.GetTasks()) != 2 || d.GetTasks()[1].GetLabel() != "" {
		t.Errorf("tasks = %v, want FT-2 added with no label", d.GetTasks())
	}
}

// The service is called over the wire as a browser calls it, for a project
// named by its checkout's path. A proposal, a change and a put-off are read
// back. A read with a check asks the host through the project's own target.
func TestNowServiceOverTheWire(t *testing.T) {
	dir := t.TempDir()
	gitxtest.Init(t, dir, "main").Commit("2026-12-28T10:00:00", "a.txt", "a", "first")

	project := ledger.Where(t.Context(), dir).Project
	ledger.RememberRefs(t.Context(), project,
		ledger.TaskRef{ID: "FT-1", Title: "First"}, ledger.TaskRef{ID: "FT-2", Title: "Second"},
		ledger.TaskRef{ID: "FT-3", Title: "Third"})

	var asked [][]int

	seam.Swap(t, &dayStates, func(_ context.Context, _ *target.Target, numbers []int) (map[int]forge.PullState, error) {
		asked = append(asked, numbers)

		return map[int]forge.PullState{11: {Status: forge.Merged, MergedAt: time.Now(), Additions: 12}}, nil
	})

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewNowServiceClient(srv.Client(), srv.URL)

	p := proposal("FT-1", "FT-2", "FT-3")
	p.Tasks[0].Pr = 11

	if _, err := c.ProposeNow(
		t.Context(),
		connect.NewRequest(&f10v1.ProposeNowRequest{Project: dir, Proposal: p}),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := c.EditNow(t.Context(), connect.NewRequest(&f10v1.EditNowRequest{
		Project: dir, Edit: &f10v1.NowEdited{Task: "FT-3", Change: &f10v1.NowEdited_Note{Note: "after the backfill"}},
	})); err != nil {
		t.Fatal(err)
	}

	off, err := c.PutOff(t.Context(), connect.NewRequest(&f10v1.PutOffRequest{
		Project: dir, Task: "FT-2", Reason: "users are on",
	}))
	if err != nil || heldIDs(off.Msg.GetNow()) != "FT-2" {
		t.Fatalf("put off = %v, %v", off, err)
	}

	// a task put off is on no board here, and is still named by its title
	pool, err := f10v1connect.NewDayServiceClient(srv.Client(), srv.URL).GetCandidates(t.Context(),
		connect.NewRequest(&f10v1.GetCandidatesRequest{Project: dir}))
	if err != nil || len(pool.Msg.GetCandidates()) != 1 ||
		pool.Msg.GetCandidates()[0].GetTask().GetTitle() != "Second" {
		t.Errorf("candidates = %v, %v", pool, err)
	}

	res, err := c.GetNow(t.Context(), connect.NewRequest(&f10v1.GetNowRequest{Project: dir, Check: true}))
	if err != nil {
		t.Fatal(err)
	}

	n := res.Msg.GetNow()
	if nowIDs(n) != "FT-3" || finishedIDs(n) != "FT-1" || n.GetFinished()[0].GetTask().GetTitle() != "First" ||
		n.GetFinished()[0].GetAdditions() != 12 || n.GetCheckedAt() == nil || n.GetFinishedCount() != 1 ||
		n.GetTasks()[0].GetNote() != "after the backfill" {
		t.Errorf("Now = %v", n)
	}

	// the proposal's sizes, then the check's one read
	if len(asked) != 2 || len(asked[1]) != 1 || asked[1][0] != 11 {
		t.Errorf("host asked %v", asked)
	}

	done, err := c.GetFinished(t.Context(), connect.NewRequest(&f10v1.GetFinishedRequest{Project: dir}))
	if err != nil || len(done.Msg.GetTasks()) != 1 || done.Msg.GetTasks()[0].GetPr().GetNumber() != 11 {
		t.Errorf("finished today = %v, %v", done, err)
	}
}

// A task opened again after it ended is a candidate, and a proposal can
// place it, once the board was read since. Until then a proposal naming it is
// refused, and never drops it in silence.
func TestATaskOpenedAgainCanComeBack(t *testing.T) {
	for name, end := range map[string]func(*testing.T, daySources){
		"merged": func(t *testing.T, src daySources) {
			t.Helper()

			if err := src.write(ledger.NowLanded, ledger.Observed, "FT-1", &f10v1.NowLanded{
				Task: "FT-1", Pr: 11, State: day.Merged, At: timestamppb.New(monday),
			}); err != nil {
				t.Fatal(err)
			}
		},
		"finished": func(t *testing.T, src daySources) {
			t.Helper()

			if err := src.write(ledger.TaskFinished, ledger.Observed, "FT-1", &f10v1.TaskFinished{
				Args: []string{"FT-1"},
			}); err != nil {
				t.Fatal(err)
			}
		},
		"won't do": func(t *testing.T, src daySources) {
			t.Helper()

			if err := src.write(ledger.TaskFinished, ledger.Observed, "FT-1", &f10v1.TaskFinished{
				Args: []string{"FT-1"}, WontDo: "duplicate",
			}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			src, _ := daySrc(t, monday, factRow("FT-1", 11, lookaround.StepReady))
			src.pool = func() (board.SavedPool, bool) { return board.SavedPool{ReadAt: monday.Add(-time.Hour)}, true }

			if err := propose(src, proposal("FT-1")); err != nil {
				t.Fatal(err)
			}

			end(t, src)

			s := &dayService{}
			if n := mustNow(t, s, src); nowIDs(n) != "" || candidateIDs(n) != "" {
				t.Errorf("a board from before it ended: %s, candidates %s", nowIDs(n), candidateIDs(n))
			}

			if err := propose(
				src,
				proposal("FT-1"),
			); err == nil ||
				!strings.Contains(err.Error(), "tasks[0]: FT-1 is finished") {
				t.Errorf("a proposal naming it: %v", err)
			}

			// read since, with its issue open again and no request yet
			row := factRow("FT-1", 0, lookaround.StepPlanned)
			row.Task.Status = "OPEN"
			src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{row}}, true }
			src.pool = func() (board.SavedPool, bool) { return board.SavedPool{ReadAt: monday.Add(time.Hour)}, true }

			if n := mustNow(t, s, src); nowIDs(n) != "" || candidateIDs(n) != "FT-1" {
				t.Errorf("opened again: %s, candidates %s", nowIDs(n), candidateIDs(n))
			}

			if err := propose(src, proposal("FT-1")); err != nil {
				t.Fatal(err)
			}

			if n := mustNow(t, s, src); nowIDs(n) != "FT-1" || candidateIDs(n) != "" {
				t.Errorf("proposed again: %s, candidates %s", nowIDs(n), candidateIDs(n))
			}
		})
	}
}

// A request the board found later is asked about too: a later part's that
// merged before a check saw it open, and one that took a closed one's place.
func TestALaterRequestIsAskedAbout(t *testing.T) {
	for _, first := range []string{forge.Merged, forge.Closed} {
		t.Run(first, func(t *testing.T) {
			src, host := daySrc(t, monday, factRow("FT-1", 11, lookaround.StepReady))
			s := &dayService{}

			if err := propose(src, proposal("FT-1")); err != nil {
				t.Fatal(err)
			}

			host.states[11] = forge.PullState{
				Status:   first,
				MergedAt: monday.Add(time.Minute),
				ClosedAt: monday.Add(time.Minute),
			}
			s.check(t.Context(), src)

			// the board is read once the second one has merged
			row := factRow("FT-1", 12, lookaround.StepDone)
			row.Where.PR.State = forge.Merged
			src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: []lookaround.Row{row}}, true }
			host.states[12] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Hour)}
			s.check(t.Context(), at(src, monday.Add(2*time.Hour)))

			if n := mustNow(t, s, src); nowIDs(n) != "" || finishedIDs(n) != "FT-1" {
				t.Errorf("Now = %s, finished %s", nowIDs(n), finishedIDs(n))
			}

			res, err := finished(src, "2026-12-28", "", "")
			if err != nil || res.GetTasks()[len(res.GetTasks())-1].GetPr().GetNumber() != 12 {
				t.Errorf("finished = %v, %v", res, err)
			}
		})
	}
}

// A request that closed unmerged says nothing of a task off the table, so
// no check writes a row about it, however many there are.
func TestAClosedRequestOfATaskOffTheTableIsNotRecorded(t *testing.T) {
	src, host := daySrc(t, monday, dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12))
	s := &dayService{}

	if err := propose(src, proposal("FT-1", "FT-2")); err != nil {
		t.Fatal(err)
	}

	if err := putOff(src, "FT-1", ""); err != nil {
		t.Fatal(err)
	}

	if err := edit(src, &f10v1.NowEdited{Task: "FT-2", Change: &f10v1.NowEdited_Removed{}}); err != nil {
		t.Fatal(err)
	}

	for _, n := range []int{11, 12} {
		host.states[n] = forge.PullState{Status: forge.Closed, ClosedAt: monday}
	}

	for i := range 3 {
		s.check(t.Context(), at(src, monday.Add(time.Duration(i)*2*dayCheckEvery)))
	}

	if len(host.asked) < 3 || landedRows(t, src) != 0 {
		t.Errorf("asked %v, %d rows", host.asked, landedRows(t, src))
	}
}

// A task captured since the board was read has its size from the ledger, and
// a board's row keeps the one it settled on.
func TestNowGivesEachTaskItsSize(t *testing.T) {
	row := dayRow("FT-1", "First", 11)
	row.Size = "very large"

	src, _ := daySrc(t, monday, row)
	src.sizes = func() map[string]tasksize.Row {
		return map[string]tasksize.Row{"FT-1": {Size: "small"}, "FT-2": {Size: "large"}}
	}
	src.refs = func([]string) map[string]ledger.TaskRef {
		return map[string]ledger.TaskRef{"FT-2": {ID: "FT-2", Title: "Just captured"}, "FT-3": {ID: "FT-3"}}
	}

	if err := propose(src, proposal("FT-1", "FT-2", "FT-3")); err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, task := range mustNow(t, &dayService{}, src).GetTasks() {
		got[task.GetTask().GetId()] = task.GetSize()
	}

	if got["FT-1"] != "very large" || got["FT-2"] != "large" || got["FT-3"] != "" {
		t.Errorf("sizes = %v", got)
	}
}

// A row with no tracker task, such as one past the list's first page, is
// placed by the recorded size the page shows for it.
func TestNowPlacesATaskByTheSizeItShows(t *testing.T) {
	first, second := dayRow("FT-1", "First", 11), dayRow("FT-2", "Second", 12)
	first.Task, second.Task = nil, nil
	first.Progress = &lookaround.Progress{Step: lookaround.StepReady}
	second.Progress = first.Progress

	src, _ := daySrc(t, monday, first, second)
	src.sizes = func() map[string]tasksize.Row {
		return map[string]tasksize.Row{"FT-1": {Size: "very large"}, "FT-2": {Size: "small"}}
	}

	rows := src.rows()
	if got := src.factsOf(nil, rows, nil); got[day.Key("FT-1")].Size != "very large" ||
		got[day.Key("FT-2")].Size != "small" {
		t.Errorf("facts = %+v", got)
	}
}
