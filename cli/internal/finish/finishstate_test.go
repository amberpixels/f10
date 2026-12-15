package finish

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// One row per state, refusal and choice set: classify is pure, so each row
// is the facts a finish read and what it decides from them.
func TestClassify(t *testing.T) {
	open := forge.PR{URL: "https://gh/pr/9", Status: forge.Open, Base: "main", Author: "someone"}
	merged := forge.PR{URL: "https://gh/pr/9", Status: forge.Merged, Base: "main", Body: "Closes #1"}
	closed := forge.PR{URL: "https://gh/pr/9", Status: forge.Closed, Base: "main"}
	ws := &agentctl.Workspace{ID: "ws:9", Label: "GH-1"}

	unpushed := func(f finishFacts) finishFacts {
		f.unpushed = true
		if f.method == "" {
			f.method = "--squash"
		}

		return f
	}

	cases := []struct {
		name    string
		facts   finishFacts
		flags   Flags
		caller  Caller
		task    ref.Ref
		kind    landingKind
		refuse  string // a substring of the refusal, "" for none
		choices []string
	}{
		{name: "an open PR merges", facts: finishFacts{pull: open}, kind: landingPull},
		{name: "a merged PR", facts: finishFacts{pull: merged}, kind: landingPull},
		{
			name: "work past a merge", facts: finishFacts{pull: merged, workPast: errors.New("holds 1 commit(s) past")},
			refuse: "holds 1 commit",
		},
		{
			name:  "a merged PR on a closed task",
			facts: finishFacts{pull: merged, trackerClosed: true},
			kind:  landingPull,
		},
		{name: "an open PR on a closed task", facts: finishFacts{pull: open, trackerClosed: true}, refuse: "--local"},
		{
			name: "a stacked PR", facts: finishFacts{pull: forge.PR{URL: "u", Status: forge.Open, Base: "GH-0/x"}},
			refuse: "stacked on GH-0/x",
		},
		{name: "a closed PR", facts: finishFacts{pull: closed}, refuse: "closed without a merge"},
		{
			name:  "a closed PR, --local",
			facts: finishFacts{pull: closed},
			flags: Flags{LeaveOpen: true},
			kind:  landingLeftOpen,
		},
		{
			name: "someone else's PR", facts: finishFacts{pull: open, owner: forge.OwnerOther},
			kind: landingPull, choices: []string{"opened by someone"},
		},
		{
			name:   "the watcher on an open PR",
			facts:  finishFacts{pull: open},
			caller: CallerWatcher,
			refuse: "only merged",
		},
		{name: "dirty", facts: finishFacts{dirty: []string{" M a.go"}, path: "/wt"}, refuse: "uncommitted changes"},
		{
			name:  "a spike closes",
			facts: unpushed(finishFacts{spike: "/s.md", dirty: []string{"?? x"}}),
			kind:  landingSpike,
		},
		{
			name:   "--keep with no spike",
			facts:  finishFacts{pull: open},
			flags:  Flags{Keep: true},
			refuse: "no spike report",
		},
		{name: "a branch never pushed lands", facts: unpushed(finishFacts{}), kind: landingUnpushed},
		{name: "nothing, never landed", facts: unpushed(finishFacts{empty: true}), kind: landingNothing},
		{
			name: "nothing, never landed, for a batch", facts: unpushed(finishFacts{empty: true}),
			caller: CallerBatch, refuse: "adds nothing",
		},
		{
			name: "shipped elsewhere, nothing of its own", facts: unpushed(finishFacts{empty: true, landedAt: "sq1"}),
			caller: CallerBatch, kind: landingNothing,
		},
		{
			name:   "shipped elsewhere, on that attempt's old commits",
			facts:  unpushed(finishFacts{landedAt: "sq1", own: "f0", onBase: false, method: "--merge"}),
			refuse: "git rebase --onto main f0",
		},
		{
			name:  "shipped elsewhere, its own work squashed alone",
			facts: unpushed(finishFacts{landedAt: "sq1", own: "f0", onBase: false}), kind: landingUnpushed,
		},
		{
			name:   "closed on the tracker with work",
			facts:  unpushed(finishFacts{trackerClosed: true}),
			refuse: "--discard",
		},
		{
			name: "closed on the tracker, --discard", facts: unpushed(finishFacts{trackerClosed: true}),
			flags: Flags{Discard: true}, kind: landingDiscard,
		},
		{
			name:  "closed on the tracker, landed before",
			facts: unpushed(finishFacts{trackerClosed: true, landedAt: "sq1"}),
			kind:  landingUnpushed,
		},
		{
			name:   "--discard on an open task",
			facts:  unpushed(finishFacts{}),
			flags:  Flags{Discard: true},
			refuse: "not one",
		},
		{name: "a conflict", facts: unpushed(finishFacts{conflict: true}), refuse: "/f10:catchup"},
		{
			name:   "a rebase behind",
			facts:  unpushed(finishFacts{method: "--rebase", onBase: true}),
			refuse: "fast-forward",
		},
		{
			name:  "a rebase that fast-forwards",
			facts: unpushed(finishFacts{method: "--rebase", onBase: true, ff: true}),
			kind:  landingUnpushed,
		},
		{
			name: "on another task's commits, by merge", facts: unpushed(finishFacts{own: "f0", method: "--merge"}),
			refuse: "another task's commits",
		},
		{
			name:   "a live base",
			facts:  unpushed(finishFacts{liveBase: errors.New("built on GH-7/base")}),
			refuse: "GH-7/base",
		},
		{
			name: "a merge in its own workspace", facts: finishFacts{pull: open, self: true, ws: ws},
			kind: landingPull, choices: []string{"close its own workspace"},
		},
		{name: "merged in its own workspace", facts: finishFacts{pull: merged, self: true, ws: ws}, kind: landingPull},
		{
			name: "merged in a shell with no workspace", facts: finishFacts{pull: merged, self: true, path: "/wt"},
			kind: landingPull, choices: []string{"this shell is in"},
		},
		{
			name: "every choice at once", task: testkit.Bundle12,
			facts: finishFacts{pull: open, owner: forge.OwnerOther, self: true, ws: ws},
			kind:  landingPull, choices: []string{"opened by someone", "ships with riders", "close its own workspace"},
		},
		{
			name: "a refusal before any choice",
			task: testkit.Bundle12,
			facts: finishFacts{
				pull:  forge.PR{URL: "u", Status: forge.Open, Base: "GH-0/x"},
				owner: forge.OwnerOther,
				self:  true,
			},
			refuse: "stacked",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.facts
			f.def, f.name = "main", "GH-1"

			task := testkit.Gh1
			if c.task.ID != "" {
				task = c.task
			}

			in := FinishInput{Task: task, Flags: c.flags, Caller: c.caller, HostCloses: true}

			d, choices, err := classify(f, in)

			switch {
			case c.refuse != "":
				if err == nil || !strings.Contains(err.Error(), c.refuse) {
					t.Fatalf("err = %v, want a refusal naming %q", err, c.refuse)
				}

				if len(choices) > 0 {
					t.Errorf("a refusal came with choices %v", choices)
				}

				return
			case err != nil:
				t.Fatalf("err = %v", err)
			}

			if d.kind != c.kind {
				t.Errorf("kind = %d, want %d", d.kind, c.kind)
			}

			if len(choices) != len(c.choices) {
				t.Fatalf("choices = %v, want %d naming %v", choices, len(c.choices), c.choices)
			}

			for i, want := range c.choices {
				if !strings.Contains(choices[i].Error(), want) {
					t.Errorf("choice %d = %v, want %q", i+1, choices[i], want)
				}
			}
		})
	}
}

// One choice keeps its own exit code; the self-close question, or several
// choices at once, exit 9, all asked in one message.
func TestChoicesExit(t *testing.T) {
	fp := ForeignPullError{URL: "u", Author: "a"}
	re := RidersError{task: testkit.Bundle12}
	sc := SelfCloseError{"would close its own workspace: run it from the main checkout, or pass --yes"}

	for _, c := range []struct {
		choices []error
		code    int
	}{
		{[]error{fp}, ui.ExitDeclined},
		{[]error{re}, ui.ExitRiders},
		{[]error{sc}, ui.ExitChoices},
		{[]error{fp, re, sc}, ui.ExitChoices},
	} {
		err := exitOf(choicesError(edition.Default, "GH-1", c.choices))
		if testkit.ExitCode(err) != c.code {
			t.Errorf("%v: exit %d, want %d", c.choices, testkit.ExitCode(err), c.code)
		}

		if len(c.choices) > 1 {
			for _, want := range []string{"1. ", "2. ", "3. ", "--merge", "--close", "--yes"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the combined question lacks %q:\n%v", want, err)
				}
			}
		}
	}
}

// The tracker is settled once per outcome: on the host the lead the merge's
// keyword did not close, on a driver the finished word, else one note.
func TestSettleTracker(t *testing.T) {
	var closedIDs, moved []string

	closeTask := func(_ context.Context, r ref.Ref, _ taskstatus.Moment) (bool, error) {
		closedIDs = append(closedIDs, r.ID)

		return true, nil
	}
	finished := func(_ context.Context, r ref.Ref, _ taskstatus.Moment) (bool, error) {
		moved = append(moved, r.ID)

		return true, nil
	}

	cases := []struct {
		name      string
		in        FinishInput
		d         finishDecision
		closed    []string
		moved     []string
		note      string
		nothingTo bool
	}{
		{
			name:      "the host, the keyword closes it",
			in:        FinishInput{Task: testkit.Gh1, HostCloses: true, Move: closeTask},
			d:         finishDecision{kind: landingPull, def: "main", pull: forge.PR{Body: "Closes #1", Base: "main"}},
			nothingTo: true,
		},
		{
			name:      "the host, a PR delivering part of the task",
			in:        FinishInput{Task: testkit.Gh1, HostCloses: true, Move: closeTask},
			d:         finishDecision{kind: landingPull, def: "main", pull: forge.PR{Body: "Part of #1", Base: "main"}},
			nothingTo: true,
		},
		{
			name:   "the host, a keyword merged into another branch",
			in:     FinishInput{Task: testkit.Gh1, HostCloses: true, Move: closeTask},
			d:      finishDecision{kind: landingPull, def: "main", pull: forge.PR{Body: "Closes #1", Base: "GH-0/x"}},
			closed: []string{"GH-1"},
		},
		{
			name: "the host, an empty attempt of a landed task",
			in:   FinishInput{Task: testkit.Gh1, HostCloses: true, Move: closeTask, Main: t.TempDir()},
			d:    finishDecision{kind: landingNothing, landedAt: "sq1", def: "main"},
			note: "no PR closes GH-1: close it on the tracker",
		},
		{
			name:   "the host, a spike",
			in:     FinishInput{Task: testkit.Gh1, HostCloses: true, Move: closeTask},
			d:      finishDecision{kind: landingSpike},
			closed: []string{"GH-1"},
		},
		{
			name:  "a driver's finished word, with a chosen rider",
			in:    FinishInput{Task: testkit.Bundle12, Close: []string{"GH-2"}, Move: finished},
			d:     finishDecision{kind: landingPull, pull: forge.PR{Body: "Closes #1"}},
			moved: []string{"GH-1", "GH-2"},
		},
		{
			name: "no word: one note for every open member",
			in:   FinishInput{Task: testkit.Gh1},
			d:    finishDecision{kind: landingUnpushed},
			note: "no PR closes GH-1: close it on the tracker",
		},
		{
			name: "a member the tracker states closed is left out",
			in: FinishInput{
				Task: testkit.Gh1, Move: finished,
				Closed: func(context.Context, ref.Ref) (bool, error) { return true, nil },
			},
			d:         finishDecision{kind: landingUnpushed},
			nothingTo: true,
		},
		{
			name: "a PR left open closes nothing", in: FinishInput{Task: testkit.Gh1, Move: finished},
			d: finishDecision{kind: landingLeftOpen}, nothingTo: true,
		},
		{
			name: "a discarded branch closes nothing", in: FinishInput{Task: testkit.Gh1, Move: finished},
			d: finishDecision{kind: landingDiscard}, nothingTo: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			closedIDs, moved = nil, nil

			notes := settleTracker(t.Context(), c.in, c.d)
			if c.nothingTo && (len(notes) > 0 || closedIDs != nil || moved != nil) {
				t.Fatalf("notes %v, closed %v, moved %v; want nothing done", notes, closedIDs, moved)
			}

			if strings.Join(closedIDs, ",") != strings.Join(c.closed, ",") ||
				strings.Join(moved, ",") != strings.Join(c.moved, ",") {
				t.Errorf("closed %v, moved %v; want %v, %v", closedIDs, moved, c.closed, c.moved)
			}

			if c.note != "" && !strings.Contains(strings.Join(notes, "\n"), c.note) {
				t.Errorf("notes = %v, want %q", notes, c.note)
			}
		})
	}
}

// A transient task is closed and archived once its work lands, and never
// reaches the tracker. One whose work did not land stays as it is.
func TestSettleTrackerTransient(t *testing.T) {
	var closed []string

	in := FinishInput{
		Task: ref.Ref{ID: "GH-T3", Number: "T3"}, HostCloses: true,
		Move: func(context.Context, ref.Ref, taskstatus.Moment) (bool, error) {
			t.Error("the tracker was asked about a transient task")

			return true, nil
		},
		CloseTransient: func(_ context.Context, r ref.Ref) error {
			closed = append(closed, r.ID)

			return nil
		},
	}

	if notes := settleTracker(t.Context(), in, finishDecision{kind: landingUnpushed}); len(notes) > 0 {
		t.Errorf("notes = %v", notes)
	}

	if len(closed) != 1 || closed[0] != "GH-T3" {
		t.Errorf("closed %v, want GH-T3", closed)
	}

	closed = nil
	settleTracker(t.Context(), in, finishDecision{kind: landingDiscard})

	if len(closed) != 0 {
		t.Errorf("a discarded branch closed %v", closed)
	}

	if got := closingLines(in); got != "" {
		t.Errorf("closing lines for a transient: %q", got)
	}
}
