package proposal

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/history"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/regression"
)

var (
	now   = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	since = now.Add(-Lookback)
)

func found(bug string, daysAgo int, p *ledger.RegressionFoundPayload) ledger.Event {
	if p.GetConfidence() == "" {
		p.Confidence = "confirmed"
	}

	if p.GetOriginTask() == "" {
		p.OriginTask = "FT-0"
	}

	e := ledger.MustEvent(ledger.RegressionFound, p)
	e.At, e.Session, e.Task = now.Add(-time.Duration(daysAgo)*24*time.Hour), "s-"+bug, bug

	return e
}

func missed(bug, trigger string, daysAgo int) ledger.Event {
	return found(bug, daysAgo, &ledger.RegressionFoundPayload{
		Class: regression.Missed, FaultTrigger: trigger, Lines: []string{"a/x.go:1-3"},
		ReviewerQuestion: "what if " + bug + "?",
	})
}

func keys(cs []Candidate) string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Key
	}

	return strings.Join(out, " ")
}

func build(events ...ledger.Event) []Candidate {
	return Build(Input{Events: events, Since: since, Now: now})
}

func TestThreeMissesOnOneTriggerMakeOneCandidate(t *testing.T) {
	cs := build(missed("FT-1", "logic-flow", 5), missed("FT-2", "logic-flow", 15), missed("FT-3", "logic-flow", 25))

	if len(cs) != 1 || cs[0].Key != "review-question:logic-flow" || len(cs[0].Rows) != 3 {
		t.Fatalf("candidates = %+v, want one review-question over three rows", cs)
	}

	for _, bug := range []string{"FT-1", "FT-2", "FT-3"} {
		if !strings.Contains(cs[0].Line, bug) {
			t.Errorf("line %q does not name %s", cs[0].Line, bug)
		}
	}

	if cs[0].Rows[0].Question != "what if FT-1?" || !slices.Equal(cs[0].Areas, []string{"a"}) {
		t.Errorf("row or areas wrong: %+v", cs[0])
	}
}

func TestUnderTheThresholdMakesNone(t *testing.T) {
	unclear := missed("FT-3", "logic-flow", 5)
	unclear.Payload = ledger.MustEvent(ledger.RegressionFound, &ledger.RegressionFoundPayload{
		Class: regression.Missed, FaultTrigger: "logic-flow", Confidence: regression.Unclear, OriginTask: "FT-0",
	}).Payload

	noTrigger := found("FT-3", 5, &ledger.RegressionFoundPayload{Class: regression.Missed})

	cases := map[string][]ledger.Event{
		"two rows": {missed("FT-1", "logic-flow", 5), missed("FT-2", "logic-flow", 6)},
		"different triggers": {
			missed("FT-1", "logic-flow", 5), missed("FT-2", "side-effect", 6), missed("FT-3", "concurrency", 7),
		},
		"an unclear row": {missed("FT-1", "logic-flow", 5), missed("FT-2", "logic-flow", 6), unclear},
		"a row with no trigger": {
			missed("FT-1", "logic-flow", 5), missed("FT-2", "logic-flow", 6), noTrigger,
		},
		"a row before the lookback": {
			missed("FT-1", "logic-flow", 5), missed("FT-2", "logic-flow", 6), missed("FT-3", "logic-flow", 91),
		},
		"a bug attributed twice": {
			missed("FT-1", "logic-flow", 5), missed("FT-2", "logic-flow", 6), missed("FT-2", "logic-flow", 4),
		},
	}

	for name, events := range cases {
		if cs := build(events...); len(cs) != 0 {
			t.Errorf("%s: candidates = %s, want none", name, keys(cs))
		}
	}

	if got := Lines(nil); len(got) != 1 || got[0] != None {
		t.Errorf("Lines(nil) = %v", got)
	}
}

func unreviewed(bug, reason, file, note string) ledger.Event {
	return found(bug, 5, &ledger.RegressionFoundPayload{
		Class: regression.Unreviewed, UnreviewedReason: reason, Lines: []string{file + ":1"}, Note: note,
	})
}

func TestUnreviewedRowsGroupByReason(t *testing.T) {
	cs := build(
		unreviewed("FT-1", regression.NoReviewStep, "a/x.go", ""),
		unreviewed("FT-2", regression.NoReviewStep, "a/y.go", ""),
		unreviewed("FT-3", regression.NoReviewStep, "a/z.go", ""),
		unreviewed("FT-4", regression.NoReviewStep, "b/z.go", ""),
		unreviewed("FT-5", regression.ChangedAfterReview, "a/x.go", ""),
		unreviewed("FT-6", regression.ChangedAfterReview, "b/x.go", regression.StatedNote),
		unreviewed("FT-7", regression.ChangedAfterReview, "c/x.go", ""),
		unreviewed("FT-8", regression.NoFlow, "a/x.go", ""),
		unreviewed("FT-9", regression.ReviewNotRun, "a/x.go", ""),
		unreviewed("FT-10", "", "a/x.go", ""),
	)

	if keys(cs) != "flow-review:a review-again" {
		t.Fatalf("candidates = %s", keys(cs))
	}

	again := cs[1]
	if !slices.Equal(again.Areas, []string{"a", "b", "c"}) || !again.Rows[1].Stated || again.Rows[0].Stated {
		t.Errorf("review-again = %+v", again)
	}
}

func TestOutOfReachPicksTheKindByTriggerGroup(t *testing.T) {
	var events []ledger.Event

	for i, trigger := range []string{"side-effect", "rare-situation", "lateral-compatibility"} {
		events = append(events, found(fmt.Sprintf("FT-%d", i+1), 5, &ledger.RegressionFoundPayload{
			Class: regression.OutOfReach, FaultTrigger: trigger, Lines: []string{"a/x.go:1"},
		}))
	}

	for i, trigger := range []string{"test-variation", "test-sequencing", "test-interaction", "simple-path"} {
		events = append(events, found(fmt.Sprintf("FT-%d", i+11), 5, &ledger.RegressionFoundPayload{
			Class: regression.OutOfReach, FaultTrigger: trigger, Lines: []string{"a/x.go:1"},
		}))
	}

	if cs := build(events...); keys(cs) != "judge-guardrail:a plan-test:a:function-test" {
		t.Fatalf("candidates = %s", keys(cs))
	}
}

// lighterInput is n tasks in a/, each aged, reviewed once and fixing nothing.
func lighterInput(n int) Input {
	in := Input{Since: since, Now: now}

	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("FT-%d", i)
		in.Tasks = append(in.Tasks, Task{ID: id, Area: "a", At: now.Add(-40 * 24 * time.Hour)})

		e := ledger.MustEvent(ledger.ReviewRoundOpened, &ledger.ReviewRoundOpenedPayload{Round: "1"})
		e.At, e.Session, e.Task = now.Add(-40*24*time.Hour), "s-"+id, id
		in.Events = append(in.Events, e)
	}

	return in
}

func fix(task, finding string) ledger.Event {
	e := ledger.MustEvent(ledger.FindingVerdict,
		&ledger.FindingVerdictPayload{Round: "1", Finding: finding, Category: "tests and docs", Verdict: "fix"})
	e.At, e.Session, e.Task = now.Add(-39*24*time.Hour), "s-"+task, task

	return e
}

func TestLighterFlow(t *testing.T) {
	cs := Build(lighterInput(10))
	if keys(cs) != "lighter-flow:a" || len(cs[0].Tasks) != 10 {
		t.Fatalf("ten aged clean tasks: %+v", cs)
	}

	if cs := Build(lighterInput(9)); len(cs) != 0 {
		t.Errorf("nine tasks: %s", keys(cs))
	}

	young := lighterInput(10)
	young.Tasks[0].At = now.Add(-5 * 24 * time.Hour)

	if cs := Build(young); len(cs) != 0 {
		t.Errorf("one young task: %s", keys(cs))
	}

	// a regression found long before the lookback still disqualifies
	regressed := lighterInput(10)
	regressed.Events = append(regressed.Events,
		found("FT-99", 200, &ledger.RegressionFoundPayload{OriginTask: "FT-3", Class: regression.Missed}))

	if cs := Build(regressed); len(cs) != 0 {
		t.Errorf("one regression: %s", keys(cs))
	}

	// faulty lines in the area disqualify it, whatever task they came from
	faulty := lighterInput(10)
	faulty.Events = append(faulty.Events, found("FT-98", 200,
		&ledger.RegressionFoundPayload{OriginTask: "FT-0", Class: regression.Missed, Lines: []string{"a/x.go:3"}}))

	if cs := Build(faulty); len(cs) != 0 {
		t.Errorf("a regression on the area's lines: %s", keys(cs))
	}

	fixing := lighterInput(10)
	for i := 1; i <= 5; i++ {
		fixing.Events = append(fixing.Events, fix(fmt.Sprintf("FT-%d", i), "1"))
	}

	if cs := Build(fixing); len(cs) != 0 {
		t.Errorf("half the tasks fixed a finding: %s", keys(cs))
	}

	fixing.Events = fixing.Events[:len(fixing.Events)-1]
	if cs := Build(fixing); len(cs) != 1 {
		t.Errorf("four of ten fixed a finding: %s", keys(cs))
	}
}

func TestAreas(t *testing.T) {
	got := Areas([]string{"cli/a/x.go:1-3", "cli/a/y.go:9", "docs/z.md:2", ""})
	if !slices.Equal(got, []string{"cli/a", "docs"}) {
		t.Errorf("Areas = %v", got)
	}
}

// A process_changed row stores its key and is matched against these for as
// long as the ledger lives, so a key keeps its spelling.
func TestKeysKeepTheirSpelling(t *testing.T) {
	for want, e := range map[string]ledger.Event{
		"review-question:logic-flow": missed("FT-1", "logic-flow", 1),
		"flow-review:a":              unreviewed("FT-1", regression.NoReviewStep, "a/x.go", ""),
		"review-again":               unreviewed("FT-1", regression.ChangedAfterReview, "a/x.go", ""),
		"judge-guardrail:a": found("FT-1", 1, &ledger.RegressionFoundPayload{
			Class: regression.OutOfReach, FaultTrigger: "side-effect", Lines: []string{"a/x.go:1"},
		}),
		"plan-test:a:unit-test": found("FT-1", 1, &ledger.RegressionFoundPayload{
			Class: regression.OutOfReach, FaultTrigger: "simple-path", Lines: []string{"a/x.go:1"},
		}),
	} {
		p, _ := ledger.Decode[*ledger.RegressionFoundPayload](e)

		ks := Keys(history.Found{RegressionFoundPayload: p})
		if len(ks) != 1 || ks[0].Key != want {
			t.Errorf("keys = %+v, want %s", ks, want)
		}
	}
}
