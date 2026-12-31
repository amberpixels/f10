package finish

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// partBody is a request's body that declares it delivers part of its task.
func partBody(t *testing.T) string {
	t.Helper()

	body, err := trace.PutState("Part of #1", trace.State{Step: "pr", Task: "GH-1", Part: true, Left: "the rest"})
	if err != nil {
		t.Fatal(err)
	}

	return body
}

func quoted(s string) string {
	raw, _ := json.Marshal(s) // a string always marshals

	return string(raw)
}

func refsOf(id string) string { return strings.ReplaceAll(testkit.RefsLocal, "GH-1", id) }

// unattended runs GH-1's finish as c, with GH-5 its parent and GH-2 a closed
// sibling, and returns the report, the outcome and the parent rows.
func unattended(t *testing.T, c Caller, setup func(fx *finishFixture)) (*finishFixture, string, Finished, []string) {
	t.Helper()

	fx := merged(newFinishFixture(t))
	recorded := parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed", Number: 2, URL: "https://gh/issues/2"})
	fx.in.Caller = c

	if setup != nil {
		setup(fx)
	}

	var out Finished

	fx.in.Outcome = &out

	report, err := fx.run(t)
	if err != nil {
		t.Fatalf("caller %d: %v", c, err)
	}

	return fx, report, out, *recorded
}

// A closed parent is on record as a finish of its own and as closed, and the
// caller hears of it.
func TestFinishUnattendedRecordsTheClose(t *testing.T) {
	for c, by := range map[Caller]string{CallerBatch: "", CallerWatcher: "watch"} {
		fx, _, out, recorded := unattended(t, c, nil)

		if !slices.Equal(out.ParentsClosed, []string{"GH-5"}) || !slices.Equal(recorded, []string{"GH-5 closed"}) {
			t.Errorf("caller %d: closed %v, recorded %v", c, out.ParentsClosed, recorded)
		}

		last := fx.finished[len(fx.finished)-1]
		if p, _ := ledger.Decode[*ledger.TaskFinishedPayload](last); last.FinishedTask() != "GH-5" || p.GetBy() != by {
			t.Errorf("caller %d: last finish %s by %q", c, last.FinishedTask(), p.GetBy())
		}
	}
}

// Everything that says work is left keeps the parent open and is named. With
// every subtask closed the parent is also recorded, for the janitor.
func TestFinishUnattendedLeavesAParentWithWorkLeft(t *testing.T) {
	body := func(text string, err error) func(*finishFixture) {
		return func(fx *finishFixture) {
			fx.in.Body = func(context.Context, ref.Ref) (string, error) { return text, err }
		}
	}

	for name, c := range map[string]struct {
		setup func(*finishFixture)
		want  string
		row   bool
	}{
		"a subtask open": {func(fx *finishFixture) {
			parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "open"})
		}, "GH-5 stays open: 1 subtask is open", false},
		"a subtask's branch": {func(fx *finishFixture) {
			fx.f.Script(refsOf("GH-2"), testkit.Heads("GH-2"))
		}, "GH-2 still has branch GH-2", true},
		"its own branch": {func(fx *finishFixture) {
			fx.f.Script(refsOf("GH-5"), testkit.Heads("GH-5"))
		}, "it has a branch of its own, GH-5", true},
		"its own request": {func(fx *finishFixture) {
			fx.f.Script(testkit.GhOpenAll, `[{"number":70,"state":"OPEN","headRefName":"GH-5/x","url":"https://gh/pr/70"}]`)
		}, "it has an open request of its own", true},
		"a box":          {body("- [x] one\n- [ ] two\n* [ ] three\n", nil), "2 boxes in its text are not ticked", true},
		"text not read":  {body("", errors.New("host down")), "its text could not be read: host down", true},
		"no word for it": {func(fx *finishFixture) { fx.in.Move = nil }, "close GH-5 there", true},
		"the close fails": {func(fx *finishFixture) {
			fx.in.HostCloses = false
			fx.in.Move = func(_ context.Context, r ref.Ref, _ taskstatus.Moment) (bool, error) {
				if r.ID == "GH-5" {
					return false, errors.New("no access")
				}

				return true, nil
			}
		}, "GH-5 stays open: marking GH-5 finished on the tracker: no access", true},
	} {
		t.Run(name, func(t *testing.T) {
			fx, report, out, recorded := unattended(t, CallerBatch, c.setup)

			if !strings.Contains(report, c.want) || fx.f.Called("gh issue close 5") || len(out.ParentsClosed) != 0 {
				t.Errorf("want %q and no close, got:\n%s", c.want, report)
			}

			if row := slices.Equal(recorded, []string{"GH-5"}); name != "a subtask open" && row != c.row {
				t.Errorf("recorded %v, want a left-open row %v", recorded, c.row)
			}

			if (len(out.ParentsHeld) == 1) != c.row {
				t.Errorf("held = %v", out.ParentsHeld)
			}
		})
	}
}

// Only a box that says work is left holds a parent.
func TestOpenBoxes(t *testing.T) {
	kids := []stack.ChildRow{{ID: "GH-2", Number: 2, URL: "https://gh/issues/2"}}

	for body, want := range map[string]int{
		"":                              0,
		"- [x] done\n- [X] done":        0,
		"- [ ] left":                    1,
		"1. [ ] left\n> - [ ] quoted":   2,
		"  + [ ] nested":                1,
		"```\n- [ ] code\n```\n- [ ] a": 1,
		"~~~\n```\n- [ ] code\n~~~":     0,
		"- [ ] #2":                      0,
		"- [ ] gh-2":                    0,
		"- [ ] https://gh/issues/2":     0,
		"- [ ] [GH-2: A title](https://gh/issues/2)": 0,
		"- [ ] #2 and its docs":                      1,
		"- [ ] #3":                                   1,
		"a [ ] b":                                    0,
	} {
		if got := openBoxes(body, kids); got != want {
			t.Errorf("openBoxes(%q) = %d, want %d", body, got, want)
		}
	}
}

// Closing a parent may end the last open subtask of its own parent.
func TestFinishUnattendedClosesTheParentsParent(t *testing.T) {
	gh8 := ref.Ref{ID: "GH-8", Number: "8"}

	_, report, out, _ := unattended(t, CallerBatch, func(fx *finishFixture) {
		fx.f.Script("gh issue close 8", "")
		fx.f.Script(refsOf("GH-8"), "")

		kids := map[string][]stack.ChildRow{
			"GH-5": {{ID: "GH-1", State: "open"}},
			"GH-8": {{ID: "GH-5", State: "open"}},
		}
		parents := map[string]ref.Ref{"GH-1": gh5, "GH-5": gh8}
		fx.in.Parent = func(_ context.Context, r ref.Ref) (ref.Ref, error) { return parents[r.ID], nil }
		fx.in.Subtasks = func(_ context.Context, r ref.Ref) ([]stack.ChildRow, error) { return kids[r.ID], nil }
	})

	if !slices.Equal(out.ParentsClosed, []string{"GH-5", "GH-8"}) {
		t.Errorf("closed %v:\n%s", out.ParentsClosed, report)
	}
}

// A rider may be the last open subtask of a parent the lead does not have.
func TestFinishUnattendedSettlesARidersParent(t *testing.T) {
	_, report, out, _ := unattended(t, CallerBatch, func(fx *finishFixture) {
		fx.f.Script(testkit.GhView, `{"state":"MERGED","url":"https://gh/pr/9","number":9,"baseRefName":"main",`+
			`"body":"Closes #1\nCloses #2","mergeCommit":{"oid":"m3rge"}}`)
		fx.in.Task, fx.in.HostCloses = testkit.Bundle12, true
		fx.in.Parent = func(_ context.Context, r ref.Ref) (ref.Ref, error) {
			if r.ID == "GH-2" {
				return gh5, nil
			}

			return ref.Ref{}, nil
		}
		fx.in.Subtasks = func(context.Context, ref.Ref) ([]stack.ChildRow, error) {
			return []stack.ChildRow{{ID: "GH-2", State: "open"}}, nil
		}
		fx.f.Script("gh issue close 2", "")
	})

	if !slices.Equal(out.ParentsClosed, []string{"GH-5"}) {
		t.Errorf("closed %v:\n%s", out.ParentsClosed, report)
	}
}

// A request that delivers part of its task leaves the task open, so its parent
// stays open on a driver's tracker too, and the finish is recorded as a part.
func TestFinishPartLeavesTheParentAlone(t *testing.T) {
	fx, report, out, recorded := unattended(t, CallerBatch, func(fx *finishFixture) {
		fx.f.Script(testkit.GhView, `{"state":"MERGED","url":"https://gh/pr/9","number":9,"baseRefName":"main",`+
			`"body":`+quoted(partBody(t))+`,"mergeCommit":{"oid":"m3rge"}}`)
	})

	if len(out.ParentsClosed)+len(recorded) != 0 || strings.Contains(report, "GH-5") {
		t.Errorf("closed %v, recorded %v:\n%s", out.ParentsClosed, recorded, report)
	}

	if p, _ := ledger.Decode[*ledger.TaskFinishedPayload](fx.finished[0]); !p.GetPart() {
		t.Errorf("the finish is not marked a part: %v", p)
	}
}

// besides is two subtasks of GH-5 on a tracker that still says both are open,
// each with its branch in place, as right after two merges.
func besides(t *testing.T) (*testkit.Fakes, func(id string) FinishInput, *[]string, *[]ledger.Event) {
	t.Helper()

	f := testkit.NewFakes(t)
	for _, id := range []string{"GH-1", "GH-2"} {
		f.Script(refsOf(id), testkit.Heads(id))
	}

	f.Script(refsOf("GH-5"), "")

	var (
		mu       sync.Mutex
		rows     []ledger.Event
		recorded []string
	)

	seam.Swap(t, &recordFinished, func(_ context.Context, _ string, e ledger.Event) {
		mu.Lock()
		defer mu.Unlock()

		rows = append(rows, e)
	})
	seam.Swap(t, &finishRows, func(context.Context, string, time.Time) ([]ledger.Event, error) {
		mu.Lock()
		defer mu.Unlock()

		return slices.Clone(rows), nil
	})
	seam.Swap(t, &recordParentDelivered, func(_ context.Context, _ FinishInput, p *deliveredParent, outcome string) {
		mu.Lock()
		defer mu.Unlock()

		recorded = append(recorded, strings.TrimSpace(p.ref.ID+" "+outcome))
		e := ledger.MustEvent(
			ledger.ParentDelivered,
			&ledger.ParentDeliveredPayload{Parent: p.ref.ID, Outcome: outcome},
		)
		e.At = time.Now()
		rows = append(rows, e)
	})

	root, main := t.TempDir(), t.TempDir()

	return f, func(id string) FinishInput {
		_, n, _ := strings.Cut(id, "-")

		return FinishInput{
			Main: main, Root: root, Task: ref.Ref{ID: id, Number: n}, Caller: CallerBatch,
			Parent: func(_ context.Context, r ref.Ref) (ref.Ref, error) {
				if r.ID == "GH-5" {
					return ref.Ref{}, nil
				}

				return gh5, nil
			},
			Subtasks: func(context.Context, ref.Ref) ([]stack.ChildRow, error) {
				return []stack.ChildRow{{ID: "GH-1", State: "open"}, {ID: "GH-2", State: "open"}}, nil
			},
			// a driver, which never says closed: only the ledger tells the second
			Move: func(context.Context, ref.Ref, taskstatus.Moment) (bool, error) { return true, nil },
		}
	}, &recorded, &rows
}

// Two subtasks that finish at once close their parent once.
func TestTwoFinishesAtOnceCloseTheParentOnce(t *testing.T) {
	_, input, recorded, _ := besides(t)

	var wg sync.WaitGroup

	for _, id := range []string{"GH-1", "GH-2"} {
		wg.Go(func() {
			recordFinished(t.Context(), "", finishedEvent(id, "", "", false, time.Now()))
			climbParents(t.Context(), input(id), []ref.Ref{input(id).Task})
		})
	}

	wg.Wait()

	if !slices.Equal(*recorded, []string{"GH-5 closed"}) {
		t.Errorf("recorded %v, want one close", *recorded)
	}
}

// Another finish on record stands in for the tracker only when it is recent
// and ended the task: a part delivery and a task open again both hold.
func TestAFinishBesideThatDoesNotCount(t *testing.T) {
	for name, row := range map[string]ledger.Event{
		"a part":         finishedEvent("GH-2", "", "", true, time.Now()),
		"a while ago":    finishedEvent("GH-2", "", "", false, time.Now().Add(-2*hostLag)),
		"another task's": finishedEvent("GH-3", "", "", false, time.Now()),
	} {
		_, input, recorded, rows := besides(t)
		*rows = append(*rows, row)

		out := climbParents(t.Context(), input("GH-1"), []ref.Ref{input("GH-1").Task})
		if len(*recorded) != 0 || !strings.Contains(strings.Join(out.notes, "\n"), "1 subtask is open") {
			t.Errorf("%s: recorded %v, notes %v", name, *recorded, out.notes)
		}
	}

	// nor does a part delivery the same batch finished
	_, input, recorded, rows := besides(t)
	*rows = append(*rows, finishedEvent("GH-2", "", "", true, time.Now()))

	in := input("GH-1")
	in.Done = []string{"GH-2"}

	climbParents(t.Context(), in, []ref.Ref{in.Task})

	if len(*recorded) != 0 {
		t.Errorf("a part the batch delivered: recorded %v", *recorded)
	}
}

// A finish that cannot get the lock says so and leaves the parent alone.
func TestClimbGivesUpOnAHeldLock(t *testing.T) {
	_, input, recorded, _ := besides(t)
	seam.Swap(t, &parentsWait, 20*time.Millisecond)

	in := input("GH-1")

	release, err := lockParents(in)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	out := climbParents(t.Context(), in, []ref.Ref{in.Task})
	if !slices.Equal(*recorded, []string{"GH-5 unread"}) ||
		!strings.Contains(strings.Join(out.held, "\n"), "GH-5 stays open") {
		t.Errorf("recorded %v, notes %v", *recorded, out.notes)
	}
}

// With every subtask closed as won't do nothing was delivered, so a person is
// not asked. One delivered sibling brings the question back.
func TestFinishAsksNothingWhenNothingWasDelivered(t *testing.T) {
	for name, c := range map[string]struct {
		dropped, row, asks bool
	}{
		"the tracker says so": {dropped: true},
		"the ledger says so":  {row: true},
		"one was delivered":   {asks: true},
	} {
		fx := newFinishFixture(t)
		fx.f.Script(testkit.GhView, `{"state":"CLOSED","url":"https://gh/pr/9","number":9,"baseRefName":"main"}`)
		parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed", Dropped: c.dropped})
		fx.in.Flags.WontDo = WontDoPlain

		if c.row {
			fx.finished = append(fx.finished, finishedEvent("GH-2", "finish", WontDoPlain, false, time.Now()))
		}

		d := finishDecision{kind: landingWontDo, pull: forge.PR{}}
		err := settleParent(t.Context(), fx.in, &d)

		var pe ParentError
		if errors.As(err, &pe) != c.asks || (d.parentNote == "") != c.asks {
			t.Errorf("%s: err = %v, note %q", name, err, d.parentNote)
		}
	}
}

// left is a parent row a finish wrote at the time given.
func left(id, outcome string, at time.Time) ledger.Event {
	e := ledger.MustEvent(ledger.ParentDelivered, &ledger.ParentDeliveredPayload{Parent: id, Outcome: outcome})
	e.At = at

	return e
}

// The newest row of a parent holds, and a finish of the parent ends it.
func TestLeftParents(t *testing.T) {
	at := time.Now()
	rows := []ledger.Event{
		left("GH-1", ledger.ParentLeft, at),
		left("GH-2", ledger.ParentLeft, at), left("GH-2", ledger.ParentKept, at),
		left("GH-3", ledger.ParentLeft, at), finishedEvent("GH-3", "finish", "", false, at),
		left("GH-4", ledger.ParentClosed, at),
		left("GH-6", ledger.ParentLeft, at), left("GH-6", ledger.ParentSettled, at),
		left("GH-7", ledger.ParentClosed, at), left("GH-7", ledger.ParentLeft, at),
		left("GH-8", ledger.ParentUnread, at),
	}

	if got := leftParents(rows); !slices.Equal(got, []string{"GH-1", "GH-7", "GH-8"}) {
		t.Errorf("leftParents = %v", got)
	}
}

// The janitor closes what a finish left open, once nothing holds it.
func TestCloseLeft(t *testing.T) {
	resolve := func(_ context.Context, id string) (ref.Ref, error) {
		_, n, _ := strings.Cut(id, "-")

		return ref.Ref{ID: id, Number: n}, nil
	}

	for name, c := range map[string]struct {
		rows   []ledger.Event
		dry    bool
		closed bool
		branch bool
		want   []string
		line   string
	}{
		"left open":      {rows: []ledger.Event{left("GH-5", "", time.Now())}, want: []string{"GH-5 closed"}, line: "marked finished"},
		"kept":           {rows: []ledger.Event{left("GH-5", "", time.Now()), left("GH-5", "kept", time.Now())}},
		"no row":         {},
		"reopened since": {rows: []ledger.Event{left("GH-5", "closed", time.Now())}},
		"closed by hand": {rows: []ledger.Event{left("GH-5", "", time.Now())}, closed: true, want: []string{"GH-5 settled"}},
		"still held":     {rows: []ledger.Event{left("GH-5", "", time.Now())}, branch: true, line: "a branch of its own"},
		"dry":            {rows: []ledger.Event{left("GH-5", "", time.Now())}, dry: true, line: "would close GH-5"},
		"dry, closed":    {rows: []ledger.Event{left("GH-5", "", time.Now())}, dry: true, closed: true},
	} {
		f, input, recorded, rows := besides(t)
		*rows = append(*rows, c.rows...)

		if c.branch {
			f.Script(refsOf("GH-5"), testkit.Heads("GH-5"))
		}

		for _, id := range []string{"GH-1", "GH-2"} {
			f.Script(refsOf(id), "")
		}

		in := input("GH-1")
		in.Task, in.Caller = ref.Ref{}, CallerJanitor
		in.Closed = func(context.Context, ref.Ref) (bool, error) { return c.closed, nil }
		in.Subtasks = func(context.Context, ref.Ref) ([]stack.ChildRow, error) {
			return []stack.ChildRow{{ID: "GH-1", State: "closed"}, {ID: "GH-2", State: "closed"}}, nil
		}

		lines := strings.Join(closeLeft(t.Context(), in, resolve, c.dry), "\n")
		if !slices.Equal(*recorded, c.want) || !strings.Contains(lines, c.line) || (c.line == "" && lines != "") {
			t.Errorf("%s: recorded %v, want %v; lines %q, want %q", name, *recorded, c.want, lines, c.line)
		}
	}
}

// A batch counts a task it ended as done only when the task closed. A request
// left open, a task absorbed by another branch and a rider left open have no
// finish on record.
func TestABatchsTaskLeftOpenHoldsTheParent(t *testing.T) {
	for name, c := range map[string]struct {
		rows []ledger.Event
		want []string
	}{
		"left open": {},
		// long ago: the batch's own finish counts however old it is
		"finished": {[]ledger.Event{finishedEvent("GH-2", "", "", false, time.Now().Add(-2*hostLag))}, []string{"GH-5 closed"}},
	} {
		_, input, recorded, rows := besides(t)
		*rows = append(*rows, c.rows...)

		in := input("GH-1")
		in.Done = []string{"GH-2"}

		climbParents(t.Context(), in, []ref.Ref{in.Task})

		if !slices.Equal(*recorded, c.want) {
			t.Errorf("%s: recorded %v, want %v", name, *recorded, c.want)
		}
	}
}

// A parent whose subtasks could not be read is recorded, so the janitor tries
// again, and the report names it.
func TestAParentNotReadIsRecorded(t *testing.T) {
	_, input, recorded, _ := besides(t)

	in := input("GH-1")
	in.Subtasks = func(context.Context, ref.Ref) ([]stack.ChildRow, error) { return nil, errors.New("502") }

	out := climbParents(t.Context(), in, []ref.Ref{in.Task})
	if !slices.Equal(*recorded, []string{"GH-5 unread"}) || len(out.held) != 1 ||
		!strings.Contains(out.held[0], "502") {
		t.Errorf("recorded %v, held %v", *recorded, out.held)
	}
}

// A request may deliver part of its lead and close a rider, whose parent is
// settled all the same. One that landed nothing closes neither.
func TestClosedMembers(t *testing.T) {
	in := FinishInput{Task: testkit.Bundle12, Close: []string{"GH-2"}}

	for name, c := range map[string]struct {
		d    finishDecision
		lead bool
		want []string
	}{
		"both":               {finishDecision{kind: landingPull}, true, []string{"GH-1", "GH-2"}},
		"a part of the lead": {finishDecision{kind: landingPull}, false, []string{"GH-2"}},
		"left open":          {finishDecision{kind: landingLeftOpen}, false, []string{}},
		"absorbed":           {finishDecision{kind: landingPull, absorbed: "GH-9"}, false, []string{}},
	} {
		if got := refIDs(closedMembers(in, c.d, c.lead)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// A person who closes a parent is told of the parent above it, which nobody
// asked them about: it is recorded as ready to finish and stays open.
func TestAPersonsYesNamesTheParentAbove(t *testing.T) {
	fx := merged(newFinishFixture(t))
	recorded := parentOf(t, fx)
	fx.f.Script(refsOf("GH-8"), "")

	kids := map[string][]stack.ChildRow{
		"GH-5": {{ID: "GH-1", State: "open"}},
		"GH-8": {{ID: "GH-5", State: "open"}},
	}
	parents := map[string]ref.Ref{"GH-1": gh5, "GH-5": {ID: "GH-8", Number: "8"}}
	fx.in.Parent = func(_ context.Context, r ref.Ref) (ref.Ref, error) { return parents[r.ID], nil }
	fx.in.Subtasks = func(_ context.Context, r ref.Ref) ([]stack.ChildRow, error) { return kids[r.ID], nil }
	fx.in.Flags.CloseParent = true

	out, err := fx.run(t)
	if err != nil || !strings.Contains(out, "GH-8: every subtask is done") || fx.f.Called("gh issue close 8") {
		t.Errorf("err = %v, out:\n%s", err, out)
	}

	if !slices.Equal(*recorded, []string{"GH-8"}) {
		t.Errorf("recorded %v, want GH-8 left open", *recorded)
	}
}

// A janitor pass lists the open requests once, however many parents it checks.
func TestCloseLeftListsTheRequestsOnce(t *testing.T) {
	f, input, recorded, rows := besides(t)
	*rows = append(*rows, left("GH-5", ledger.ParentLeft, time.Now()), left("GH-6", ledger.ParentLeft, time.Now()))

	f.Script(refsOf("GH-6"), "")
	f.Script(testkit.GhOpenAll, "[]")

	in := input("GH-1")
	in.Task, in.Caller, in.Host = ref.Ref{}, CallerJanitor, hostops.NewHost("gh", in.Main)
	in.Parent = func(context.Context, ref.Ref) (ref.Ref, error) { return ref.Ref{}, nil }
	in.Subtasks = func(context.Context, ref.Ref) ([]stack.ChildRow, error) {
		return []stack.ChildRow{{ID: "GH-3", State: "closed"}}, nil
	}

	f.Script(refsOf("GH-3"), "")

	closeLeft(
		t.Context(),
		in,
		func(_ context.Context, id string) (ref.Ref, error) { return ref.Ref{ID: id}, nil },
		false,
	)

	listed := 0

	for _, call := range f.Calls {
		if strings.HasPrefix(call, "gh pr list") {
			listed++
		}
	}

	if listed != 1 || !slices.Equal(*recorded, []string{"GH-5 closed", "GH-6 closed"}) {
		t.Errorf("listed %d times, recorded %v", listed, *recorded)
	}
}
