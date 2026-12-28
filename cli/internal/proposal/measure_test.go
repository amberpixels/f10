package proposal

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/regression"
)

func days(n int) time.Time { return now.Add(-time.Duration(n) * 24 * time.Hour) }

func finished(task string, daysAgo int) ledger.Event {
	e := ledger.MustEvent(ledger.TaskFinished, &ledger.TaskFinishedPayload{Args: []string{task}})
	e.At, e.Task = days(daysAgo), task

	return e
}

// changed is a change accepted 100 days ago.
func changed(key, kind string, areas ...string) ledger.Event {
	e := ledger.MustEvent(ledger.ProcessChanged, &ledger.ProcessChangedPayload{
		Key: key, Proposal: kind, Class: Class(kind), Areas: areas, ProjectWide: ProjectWide(kind),
		Bugs: []string{"FT-1"}, File: "review.md", Instruction: "ask it",
	})
	e.At = days(100)

	return e
}

// from is a regression of origin, found daysAgo.
func from(e ledger.Event, origin string) ledger.Event {
	p, _ := ledger.Decode[*ledger.RegressionFoundPayload](e)
	p.OriginTask = origin
	out := ledger.MustEvent(ledger.RegressionFound, p)
	out.At, out.Session, out.Task = e.At, e.Session, e.Task

	return out
}

func measure(t *testing.T, tasks []Task, events ...ledger.Event) Measure {
	t.Helper()

	ms := Measured(MeasureInput{Events: events, Tasks: tasks, Now: now})
	if len(ms) != 1 {
		t.Fatalf("measures = %+v, want one", ms)
	}

	return ms[0]
}

func counts(m Measure) string {
	return fmt.Sprintf("before %d/%d any %d, after %d/%d any %d young %d",
		m.Before.Regressions, m.Before.Tasks, m.Before.Any,
		m.After.Regressions, m.After.Tasks, m.After.Any, m.After.Young)
}

// noReview is an unreviewed fault in file, found 115 days ago.
func noReview(bug, file string) ledger.Event {
	return found(bug, 115, &ledger.RegressionFoundPayload{
		Class: regression.Unreviewed, UnreviewedReason: regression.NoReviewStep, Lines: []string{file + ":1"},
	})
}

var logicFlow = changed("review-question:logic-flow", ReviewQuestion, "a")

func TestARegressionCountsInItsOriginsPeriod(t *testing.T) {
	for name, tc := range map[string]struct {
		events []ledger.Event
		want   string
	}{
		"found after the change, shipped before it": {
			[]ledger.Event{finished("FT-10", 120), from(missed("FT-50", "logic-flow", 95), "FT-10")},
			"before 1/1 any 1, after 0/0 any 0 young 0",
		},
		"shipped and found after the change": {
			[]ledger.Event{finished("FT-10", 60), from(missed("FT-50", "logic-flow", 50), "FT-10")},
			"before 0/0 any 0, after 1/1 any 1 young 0",
		},
		"found more than MinAge after its origin finished": {
			[]ledger.Event{finished("FT-10", 120), from(missed("FT-50", "logic-flow", 80), "FT-10")},
			"before 0/1 any 0, after 0/0 any 0 young 0",
		},
		"a task too young to have regressed": {
			[]ledger.Event{finished("FT-10", 10), from(missed("FT-50", "logic-flow", 5), "FT-10")},
			"before 0/0 any 0, after 0/0 any 0 young 1",
		},
		"a task finished before the lookback": {
			[]ledger.Event{finished("FT-10", 195), from(missed("FT-50", "logic-flow", 190), "FT-10")},
			"before 0/0 any 0, after 0/0 any 0 young 0",
		},
		"an origin with no finish": {
			[]ledger.Event{from(missed("FT-50", "logic-flow", 95), "FT-10")},
			"before 0/0 any 0, after 0/0 any 0 young 0",
		},
		"a won't-do is not a finish": {
			[]ledger.Event{func() ledger.Event {
				e := ledger.MustEvent(ledger.TaskFinished, &ledger.TaskFinishedPayload{WontDo: "duplicate"})
				e.At, e.Task = days(120), "FT-10"

				return e
			}()},
			"before 0/0 any 0, after 0/0 any 0 young 0",
		},
		"attributed twice counts once, by when it was first found": {
			[]ledger.Event{
				finished("FT-10", 120),
				from(missed("FT-50", "logic-flow", 115), "FT-10"), from(missed("FT-50", "logic-flow", 40), "FT-10"),
			},
			"before 1/1 any 1, after 0/0 any 0 young 0",
		},
		"another trigger is of any class only": {
			[]ledger.Event{finished("FT-10", 120), from(missed("FT-50", "boundary", 115), "FT-10")},
			"before 0/1 any 1, after 0/0 any 0 young 0",
		},
		"an unclear row counts in neither": {
			[]ledger.Event{finished("FT-10", 120), from(found("FT-50", 115, &ledger.RegressionFoundPayload{
				Class: regression.Missed, FaultTrigger: "logic-flow", Confidence: regression.Unclear,
				Lines: []string{"a/x.go:1-3"},
			}), "FT-10")},
			"before 0/1 any 0, after 0/0 any 0 young 0",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := counts(measure(t, nil, append([]ledger.Event{logicFlow}, tc.events...)...)); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// A per-area change counts the tasks that touched its area and the faults
// in it. Its own rule cannot match after the edit, so a fault a review then
// misses shows only in the any-class count.
func TestAPerAreaChangeCountsItsArea(t *testing.T) {
	tasks := []Task{
		{ID: "FT-10", Area: "a", Touched: []string{"a", "b"}},
		{ID: "FT-11", Area: "b", Touched: []string{"b"}},
		{ID: "FT-12", Area: "a", Touched: []string{"a"}},
	}

	m := measure(t, tasks,
		changed("flow-review:a", FlowReview, "a"),
		finished("FT-10", 120), finished("FT-11", 120), finished("FT-12", 60), finished("FT-13", 60),
		// FT-13 has no commit git knows, so neither it nor its regression counts
		from(noReview("FT-53", "a/x.go"), "FT-13"),
		from(noReview("FT-50", "a/x.go"), "FT-10"),
		from(noReview("FT-51", "b/x.go"), "FT-11"),
		from(missed("FT-52", "logic-flow", 50), "FT-12"),
	)

	if got, want := counts(m), "before 1/1 any 1, after 0/1 any 1 young 0"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestLighterFlowCountsItsPrimaryAreaTasks(t *testing.T) {
	tasks := []Task{
		{ID: "FT-10", Area: "a", Touched: []string{"a", "b"}},
		{ID: "FT-11", Area: "b", Touched: []string{"a", "b"}},
	}

	m := measure(t, tasks,
		changed("lighter-flow:a", LighterFlow, "a"),
		finished("FT-10", 60), finished("FT-11", 60),
		from(missed("FT-50", "logic-flow", 50), "FT-10"), from(missed("FT-51", "logic-flow", 50), "FT-11"),
	)

	if got, want := counts(m), "before 0/0 any 0, after 1/1 any 1 young 0"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestTheRateNeedsEnoughAgedTasks(t *testing.T) {
	events := []ledger.Event{logicFlow, finished("FT-9", 120)}
	for i := range TaskThreshold - 1 {
		events = append(events, finished(fmt.Sprintf("FT-%d", 10+i), 60))
	}

	events = append(events, finished("FT-40", 5), from(missed("FT-50", "logic-flow", 50), "FT-10"))

	m := measure(t, nil, events...)
	if !m.Early || !strings.Contains(m.Lines()[1], "after: too early, 9 of 10 tasks counted, 1 younger than 30 days") {
		t.Errorf("nine aged tasks: early = %v, line %q", m.Early, m.Lines()[1])
	}

	m = measure(t, nil, append(events, finished("FT-30", 60))...)

	want := "  before 0 in 1 tasks (0.0 per 100), 0 of any class (0.0)  after 1 in 10 tasks (10.0 per 100), 1 of any class (10.0)"
	if m.Early || m.Lines()[1] != want {
		t.Errorf("ten aged tasks: early = %v\ngot  %q\nwant %q", m.Early, m.Lines()[1], want)
	}
}

func TestAPeriodWithNoTaskHasNoRate(t *testing.T) {
	m := measure(t, nil, logicFlow)

	if m.Before.PerHundred != nil || m.After.PerHundredAny != nil ||
		!strings.Contains(m.Lines()[1], "before no task counted") {
		t.Errorf("rates = %v %v, line %q", m.Before.PerHundred, m.After.PerHundredAny, m.Lines()[1])
	}

	if got := Measured(MeasureInput{Now: now}); got == nil || len(got) != 0 {
		t.Errorf("no change = %v, want an empty list", got)
	}
}
