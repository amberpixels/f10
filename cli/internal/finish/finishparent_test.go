package finish

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

var gh5 = ref.Ref{ID: "GH-5", Number: "5"}

// parentOf makes GH-5 the parent of GH-1 with the given siblings, closes it
// on the host, and records each parent row in *recorded, as its id and outcome.
func parentOf(t *testing.T, fx *finishFixture, siblings ...stack.ChildRow) *[]string {
	t.Helper()

	kids := append([]stack.ChildRow{{ID: "GH-1", State: "open"}}, siblings...)
	fx.in.Parent = func(_ context.Context, r ref.Ref) (ref.Ref, error) {
		if r.ID == "GH-5" {
			return ref.Ref{}, nil
		}

		return gh5, nil
	}
	fx.in.Subtasks = func(_ context.Context, p ref.Ref) ([]stack.ChildRow, error) {
		if p.ID != "GH-5" {
			t.Errorf("subtasks of %s, want GH-5", p.ID)
		}

		return kids, nil
	}
	fx.in.Move = hostClose(fx.in.Host)
	fx.f.Script("gh issue close 5", "")
	fx.f.Script("gh issue close 1", "") // the lead's finished move on this tracker

	fx.f.Script(testkit.GhOpenAll, "[]")
	fx.f.Script(strings.ReplaceAll(testkit.RefsLocal, "GH-1", "GH-5"), "")

	for _, k := range siblings {
		fx.f.Script(strings.ReplaceAll(testkit.RefsLocal, "GH-1", k.ID), "")
	}

	var recorded []string

	seam.Swap(t, &recordParentDelivered, func(_ context.Context, _ FinishInput, p *deliveredParent, outcome string) {
		recorded = append(recorded, strings.TrimSpace(p.ref.ID+" "+outcome))
	})

	return &recorded
}

// merged scripts GH-1's PR as merged, so nothing waits on checks.
func merged(fx *finishFixture) *finishFixture {
	fx.f.Script(testkit.GhView, testkit.PrMerged)
	fx.f.Script(testkit.LsRem, "")

	return fx
}

// A person finishing the last open subtask is asked about the parent before
// anything lands, with exit 9.
func TestFinishAsksToCloseTheParent(t *testing.T) {
	fx := merged(newFinishFixture(t))
	parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed"})

	_, err := fx.run(t)

	var pe ParentError
	if !errors.As(err, &pe) || pe.Parent != "GH-5" || !strings.Contains(err.Error(), "--close-parent") {
		t.Fatalf("err = %v, want the parent question", err)
	}

	if fx.f.Called("git worktree remove") || fx.f.Called("gh issue close") {
		t.Errorf("something changed before the answer: %v", fx.f.Calls)
	}

	if exit := exitOf(err); exit == nil || !strings.Contains(exit.Error(), "last open subtask of GH-5") {
		t.Errorf("exitOf = %v", exit)
	}
}

// --close-parent closes the parent after the landing. --keep-parent leaves
// it open with the line that closes it, and records that a person kept it.
func TestFinishAnswersTheParentQuestion(t *testing.T) {
	fx := merged(newFinishFixture(t))
	recorded := parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed"})
	fx.in.Flags.CloseParent = true

	out, err := fx.run(t)
	if err != nil || !fx.f.Called("gh issue close 5") ||
		!strings.Contains(out, "GH-5 marked finished: delivered by GH-1, GH-2") {
		t.Errorf("close: err = %v, out:\n%s", err, out)
	}

	if len(*recorded) != 0 {
		t.Errorf("a closed parent was recorded as left open: %v", *recorded)
	}

	// without this row the janitor would take up an older one that left it open
	if last := fx.finished[len(fx.finished)-1]; last.FinishedTask() != "GH-5" {
		t.Errorf("the last finish on record is %s, want the parent", last.FinishedTask())
	}

	fx = merged(newFinishFixture(t))
	recorded = parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed"})
	fx.in.Flags.KeepParent = true

	var outcome Finished

	fx.in.Outcome = &outcome

	out, err = fx.run(t)
	if err != nil || fx.f.Called("gh issue close 5") ||
		!strings.Contains(out, ParentLeftOpen(edition.Default, "GH-5")) {
		t.Errorf("keep: err = %v, out:\n%s", err, out)
	}

	// a person who kept it open expects more subtasks: the row stops the janitor
	if !slices.Equal(*recorded, []string{"GH-5 kept"}) || outcome.Parent != "GH-5" {
		t.Errorf("keep: recorded %v, outcome parent %q", *recorded, outcome.Parent)
	}
}

// A driver's parent gets its finished word on a yes, as finish <parent> does.
func TestFinishClosesTheParentOnADriver(t *testing.T) {
	fx := merged(newFinishFixture(t))
	parentOf(t, fx)
	fx.in.HostCloses = false
	fx.in.Flags.CloseParent = true

	var moved []string

	fx.in.Move = func(_ context.Context, r ref.Ref, _ taskstatus.Moment) (bool, error) {
		moved = append(moved, r.ID)

		return true, nil
	}

	out, err := fx.run(t)
	if err != nil || !strings.Contains(strings.Join(moved, ","), "GH-5") ||
		!strings.Contains(out, "GH-5 marked finished: delivered by GH-1") {
		t.Errorf("err = %v, moved %v, out:\n%s", err, moved, out)
	}
}

// A batch or the watcher has nobody to ask, so it closes the delivered parent.
func TestFinishUnattendedClosesTheParent(t *testing.T) {
	for _, c := range []Caller{CallerBatch, CallerWatcher} {
		fx := merged(newFinishFixture(t))
		parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed"})
		fx.in.Caller = c

		out, err := fx.run(t)
		if err != nil || !fx.f.Called("gh issue close 5") ||
			!strings.Contains(out, "GH-5 marked finished: delivered by GH-1, GH-2") {
			t.Errorf("caller %d: err = %v, out:\n%s", c, err, out)
		}
	}
}

// No question while anything else keeps the parent open: a sibling open or
// still branched, the parent already closed, or no parent at all.
func TestFinishAsksNothingWhileTheParentIsNotDone(t *testing.T) {
	for name, setup := range map[string]func(fx *finishFixture){
		"sibling open": func(fx *finishFixture) { parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "open"}) },
		"sibling branched": func(fx *finishFixture) {
			parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed"})
			fx.f.Script(strings.ReplaceAll(testkit.RefsLocal, "GH-1", "GH-2"), testkit.Heads("GH-2"))
		},
		"parent closed": func(fx *finishFixture) {
			parentOf(t, fx)
			fx.in.Closed = func(_ context.Context, r ref.Ref) (bool, error) { return r.ID == "GH-5", nil }
		},
		"no parent": func(fx *finishFixture) {
			parentOf(t, fx)
			fx.in.Parent = func(context.Context, ref.Ref) (ref.Ref, error) { return ref.Ref{}, nil }
		},
	} {
		fx := merged(newFinishFixture(t))
		setup(fx)

		out, err := fx.run(t)
		if err != nil || strings.Contains(out, "GH-5") {
			t.Errorf("%s: err = %v, out:\n%s", name, err, out)
		}
	}
}

// A parent that cannot be read is a note, never a refusal.
func TestFinishParentReadFailsIsANote(t *testing.T) {
	fx := merged(newFinishFixture(t))
	parentOf(t, fx)
	fx.in.Parent = func(context.Context, ref.Ref) (ref.Ref, error) { return ref.Ref{}, errors.New("host down") }

	out, err := fx.run(t)
	if err != nil || !strings.Contains(out, "could not tell whether GH-1's parent is done: host down") {
		t.Errorf("err = %v, out:\n%s", err, out)
	}
}

// An outcome that leaves the subtask open never offers to close its parent.
// Two such outcomes: a host merge whose body says only Part of #1, and a
// branch that adds nothing and never landed.
func TestFinishAsksNothingWhenTheSubtaskStaysOpen(t *testing.T) {
	fx := newFinishFixture(t)
	fx.f.Script(testkit.GhView, `{"state":"MERGED","url":"https://gh/pr/9","number":9,"baseRefName":"main",`+
		`"body":"Part of #1","mergeCommit":{"oid":"m3rge"}}`)
	fx.f.Script(testkit.LsRem, "")
	parentOf(t, fx)
	fx.in.HostCloses = true

	if out, err := fx.run(t); err != nil || strings.Contains(out, "GH-5") {
		t.Errorf("part of: err = %v, out:\n%s", err, out)
	}

	fx = newFinishFixture(t)
	fx.emptyBranch()
	parentOf(t, fx)

	if out, err := fx.run(t); err != nil || strings.Contains(out, "GH-5") {
		t.Errorf("empty branch: err = %v, out:\n%s", err, out)
	}
}

// A merged PR whose worktree is gone takes the same question.
func TestFinishGoneAsksAboutTheParent(t *testing.T) {
	fx := merged(newFinishFixture(t))
	fx.f.Script(testkit.Worktrees, testkit.Porcelain())
	parentOf(t, fx)

	var pe ParentError
	if _, err := fx.run(t); !errors.As(err, &pe) {
		t.Errorf("err = %v, want the parent question", err)
	}
}

// A sibling rider counts as finishing while the riders question is open, so
// both questions come in one round. A --close that leaves it out drops the
// parent question.
func TestFinishAsksRidersAndParentTogether(t *testing.T) {
	fx := newFinishFixture(t)
	fx.f.Script(testkit.GhView, openWithBody("Closes #1\nCloses #2"))
	fx.f.Script(testkit.GhRepo, testkit.AllowAll)
	fx.in.Task = testkit.Bundle12
	parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "open"})

	_, err := fx.run(t)

	var (
		ce ChoicesError
		re RidersError
		pe ParentError
	)
	if !errors.As(err, &ce) || !errors.As(err, &re) || !errors.As(err, &pe) {
		t.Fatalf("err = %v, want the riders and parent questions together", err)
	}

	fx = newFinishFixture(t)
	fx.f.Script(testkit.GhView, openWithBody("Closes #1\nCloses #2"))
	fx.f.Script(testkit.GhRepo, testkit.AllowAll)
	fx.in.Task, fx.in.Close = testkit.Bundle12, []string{}
	fx.f.Script(testkit.GhMerge, "")
	parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "open"})

	if _, err := fx.run(t); errors.As(err, &pe) {
		t.Errorf("--close none still asked about the parent: %v", err)
	}
}

// leadCloses follows settleTracker: --local, an empty branch never landed and
// a host merge with no closing keyword for the lead leave the task open.
func TestLeadClosesCases(t *testing.T) {
	in := FinishInput{Task: testkit.Gh1}

	for name, c := range map[string]struct {
		in   FinishInput
		d    finishDecision
		want bool
	}{
		"left open":           {in, finishDecision{kind: landingLeftOpen}, false},
		"spike":               {in, finishDecision{kind: landingSpike}, true},
		"unpushed":            {in, finishDecision{kind: landingUnpushed}, true},
		"nothing, landed":     {in, finishDecision{kind: landingNothing, landedAt: "sq1"}, true},
		"nothing, never":      {in, finishDecision{kind: landingNothing}, false},
		"pull, other tracker": {in, finishDecision{kind: landingPull}, true},
		"pull, other tracker, a part": {
			in,
			finishDecision{kind: landingPull, pull: forge.PR{Body: partBody(t)}},
			false,
		},
		"pull, host, no keyword": {
			FinishInput{Task: testkit.Gh1, HostCloses: true},
			finishDecision{kind: landingPull},
			false,
		},
	} {
		if got := leadCloses(t.Context(), c.in, c.d); got != c.want {
			t.Errorf("%s: leadCloses = %v, want %v", name, got, c.want)
		}
	}
}

// A sibling the batch finished seconds ago may still read open on the host,
// whose closing keyword fires later, so the batch's own finishes count.
func TestFinishCountsTheBatchsFinishedSiblings(t *testing.T) {
	fx := merged(newFinishFixture(t))
	recorded := parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "open"})
	fx.in.Caller, fx.in.Done = CallerBatch, []string{"GH-2"}
	fx.finished = append(fx.finished, FinishedEvent("GH-2", "", time.Now().Add(-time.Hour)))

	out, err := fx.run(t)
	if err != nil || !strings.Contains(out, "GH-5 marked finished") ||
		!slices.Equal(*recorded, []string{"GH-5 closed"}) {
		t.Errorf("err = %v, recorded %v, out:\n%s", err, *recorded, out)
	}
}

// hostClose moves a task by closing its issue, as the host's tracker does
// without issue statuses.
func hostClose(h hostops.Host) func(context.Context, ref.Ref, taskstatus.Moment) (bool, error) {
	return func(ctx context.Context, r ref.Ref, _ taskstatus.Moment) (bool, error) {
		return true, h.SetIssueOpen(ctx, r.Number, false)
	}
}

// A delivered parent is closed in the host's words where the host is the
// tracker, and marked finished on a driver; no word leaves the note.
func TestCloseDeliveredWording(t *testing.T) {
	moved := func(applied bool) func(context.Context, ref.Ref, taskstatus.Moment) (bool, error) {
		return func(context.Context, ref.Ref, taskstatus.Moment) (bool, error) { return applied, nil }
	}

	for _, c := range []struct {
		name string
		in   FinishInput
		want string
		done bool
	}{
		{"the host", FinishInput{HostCloses: true, Move: moved(true)}, "closed: delivered by GH-1", true},
		{"a driver", FinishInput{Move: moved(true)}, "marked finished: delivered by GH-1", true},
		{"no word", FinishInput{Move: moved(false)}, "close GH-5 there", false},
		{"off", FinishInput{HostCloses: true}, "close GH-5 there", false},
	} {
		got, done, err := closeDelivered(t.Context(), c.in, ref.Ref{ID: "GH-5", Number: "5"}, []string{"GH-1"})
		if err != nil || done != c.done || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// A finish beside this one may close the parent between the question and the
// yes, which then closes nothing twice.
func TestFinishYesOnAParentClosedSince(t *testing.T) {
	fx := merged(newFinishFixture(t))
	parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed"})
	fx.in.Flags.CloseParent = true

	asked := 0
	fx.in.Closed = func(_ context.Context, r ref.Ref) (bool, error) {
		if r.ID == "GH-5" {
			asked++
		}

		return r.ID == "GH-5" && asked > 1, nil
	}

	out, err := fx.run(t)
	if err != nil || fx.f.Called("gh issue close 5") || !strings.Contains(out, "GH-5 is closed already") {
		t.Errorf("err = %v, out:\n%s", err, out)
	}
}
