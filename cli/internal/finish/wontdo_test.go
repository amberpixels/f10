package finish

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// trackerRec records the won't-do's tracker writes: each move as
// "<id> <moment>" and each comment as "<id>: <body>".
type trackerRec struct{ moves, comments []string }

func (r *trackerRec) wire(in *FinishInput) {
	in.Move = func(_ context.Context, m ref.Ref, moment taskstatus.Moment) (bool, error) {
		r.moves = append(r.moves, m.ID+" "+string(moment))

		return true, nil
	}
	in.Comment = func(_ context.Context, m ref.Ref, body string) error {
		r.comments = append(r.comments, m.ID+": "+body)

		return nil
	}
}

const closeAsDuplicate = "gh pr close 9 --comment Closed without merging: duplicate of #12."

// wontDoDuplicate is GH-1, with its own open PR, closed as GH-12's duplicate
// on a tracker that is the host's issues.
func wontDoDuplicate(t *testing.T) (*finishFixture, *trackerRec) {
	t.Helper()

	fx := newFinishFixture(t)
	fx.f.Script(testkit.GhView, testkit.PrOpen)
	fx.f.Script(closeAsDuplicate, "")
	fx.in.HostCloses = true
	fx.in.Flags.WontDo = WontDoDuplicate
	fx.in.Other = ref.Ref{ID: "GH-12", Number: "12"}

	rec := &trackerRec{}
	rec.wire(&fx.in)

	return fx, rec
}

// The acceptance case: the open PR closes with the reason, the task closes
// as a duplicate of the other task, the plan is archived saying why, and the
// branch, worktree and workspace go.
func TestFinishWontDoClosesTheOpenPR(t *testing.T) {
	fx, rec := wontDoDuplicate(t)
	fx.plan(t, "# GH-1: the thing\n\nbody\n")

	out, err := fx.run(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	for _, call := range []string{
		closeAsDuplicate, testkit.GhDel, testkit.DropRemoteRef,
		"git worktree remove " + fx.wt, "herdr workspace close ws:9",
	} {
		if !fx.f.Called(call) {
			t.Errorf("not called: %s\n%s", call, strings.Join(fx.f.Calls, "\n"))
		}
	}

	if fx.f.Called("gh pr merge") || fx.f.Called("gh pr edit") {
		t.Errorf("a won't-do merged or retargeted: %v", fx.f.Calls)
	}

	if !slices.Equal(rec.moves, []string{"GH-1 duplicate"}) ||
		!slices.Equal(rec.comments, []string{"GH-1: Closed as duplicate of #12."}) {
		t.Errorf("tracker moves %v, comments %v", rec.moves, rec.comments)
	}

	if !strings.Contains(out, "https://gh/pr/9 closed unmerged") ||
		!strings.Contains(out, "closed GH-1 on the tracker as duplicate of GH-12") {
		t.Errorf("report:\n%s", out)
	}

	archived, _ := filepath.Glob(filepath.Join(fx.in.Storage.Archive(), "GH-1*.md"))
	if len(archived) != 1 {
		t.Fatalf("archived plans %v", archived)
	}

	data, _ := os.ReadFile(archived[0])
	if !strings.HasPrefix(string(data), "# GH-1: the thing\n\nClosed: duplicate of GH-12, not built (") {
		t.Errorf("archived plan:\n%s", data)
	}

	if len(fx.finished) != 1 {
		t.Fatalf("task_finished rows %v", fx.finished)
	}

	if p, _ := ledger.Decode[*ledger.TaskFinishedPayload](fx.finished[0]); p.GetWontDo() != "duplicate" {
		t.Errorf("task_finished carries reason %q", p.GetWontDo())
	}
}

// The flag is the user's answer, so from the task's own workspace it closes
// that workspace after the report, with no --yes.
func TestFinishWontDoFromItsOwnWorkspaceNeedsNoYes(t *testing.T) {
	fx, _ := wontDoDuplicate(t)
	fx.in.Cwd = filepath.Join(fx.wt, "cli")
	fx.watchTask()
	fx.f.Script("herdr workspace focus ws:1", "{}")

	out, err := fx.run(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if !fx.f.Called("herdr workspace close ws:9") || !strings.Contains(out, "this workspace closes after this report") {
		t.Errorf("workspace not closed after the report:\n%s\n%v", out, fx.f.Calls)
	}
}

// Each refusal comes before anything changes.
func TestFinishWontDoRefusals(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(*finishFixture)
		want  string
	}{
		{
			name: "requests stacked on the branch",
			setup: func(fx *finishFixture) {
				fx.f.Script(testkit.GhStack, `[{"number":12,"url":"https://gh/pr/12","headRefName":"GH-2/next"}]`)
			},
			want: "has requests built on it (https://gh/pr/12)",
		},
		{
			name: "someone else's PR",
			setup: func(fx *finishFixture) {
				fx.f.Script(testkit.GhView, prOpenBy("alice"))
				fx.f.Script(ghUser, `{"login":"me"}`)
			},
			want: "was opened by alice, and --wont-do closes only your own PR",
		},
		{
			name: "a spike",
			setup: func(fx *finishFixture) {
				fx.spike(t)
				fx.noPull()
			},
			want: "is a spike",
		},
		{
			name: "an earlier landing",
			setup: func(fx *finishFixture) {
				fx.emptyBranch()
				fx.landedBefore()
			},
			want: "landed before",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx, rec := wontDoDuplicate(t)
			c.setup(fx)

			_, err := fx.run(t)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}

			if fx.f.Called("gh pr close") || fx.f.Called("git worktree remove") ||
				fx.f.Called("herdr workspace close") || len(rec.moves)+len(rec.comments) > 0 {
				t.Errorf("something changed before the refusal: %v %v", fx.f.Calls, rec)
			}
		})
	}
}

// A branch never pushed that holds its own commits is discarded with the
// command that brings it back; nothing is asked of the host.
func TestFinishWontDoDiscardsAnUnpushedBranch(t *testing.T) {
	fx := newFinishFixture(t)
	fx.noPull()
	fx.f.Script(testkit.GhRepo, testkit.AllowAll) // the landing read a branch never pushed takes
	fx.f.Script("git rev-parse --short refs/heads/GH-1", "t1")
	fx.in.Flags.WontDo = WontDoPlain

	rec := &trackerRec{}
	rec.wire(&fx.in)

	out, err := fx.run(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if !strings.Contains(out, "GH-1 is discarded, nothing merged; git branch GH-1 t1 brings it back") {
		t.Errorf("no recovery note:\n%s", out)
	}

	if fx.f.Called("gh pr close") || fx.f.Called(testkit.GhDel) || fx.f.Called("git update-ref refs/heads/main") {
		t.Errorf("an unpushed won't-do touched the host or merged: %v", fx.f.Calls)
	}

	if !slices.Equal(rec.moves, []string{"GH-1 dropped"}) ||
		!slices.Equal(rec.comments, []string{"GH-1: Closed as won't do."}) {
		t.Errorf("tracker moves %v, comments %v", rec.moves, rec.comments)
	}
}

// A tracker with no status writes keeps the comment and names what to close.
func TestFinishWontDoWithoutTrackerStatuses(t *testing.T) {
	fx, rec := wontDoDuplicate(t)
	fx.in.Move = nil

	out, err := fx.run(t)
	if err != nil || !strings.Contains(out, "here: close GH-1 there") || len(rec.comments) != 1 {
		t.Fatalf("%v, comments %v\n%s", err, rec.comments, out)
	}
}

// A merged PR finished from the task's workspace, named by its id alone
// (HERDR_WORKSPACE_ID, the shell elsewhere), needs no --yes, and the API's
// caller closes the workspace itself after printing the report.
func TestFinishMergedSelfCloseByWorkspaceIDNeedsNoYes(t *testing.T) {
	fx := merged(newFinishFixture(t))
	fx.in.Workspace = "ws:9"
	fx.in.Caller = CallerRemote

	var outcome Finished
	fx.in.Outcome = &outcome

	out, err := fx.run(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if outcome.CloseWorkspace != "ws:9" || fx.f.Called("herdr workspace close ws:9") {
		t.Errorf("close left to the caller = %q, daemon closed it: %v", outcome.CloseWorkspace,
			fx.f.Called("herdr workspace close ws:9"))
	}

	if !strings.Contains(out, "this workspace closes after this report") {
		t.Errorf("the self-close note is missing:\n%s", out)
	}
}

func TestRefuseWontDoMix(t *testing.T) {
	for _, c := range []struct {
		req  Request
		want string
	}{
		{Request{Flags: Flags{WontDo: WontDoPlain, Merge: true}}, "takes no --merge"},
		{Request{Flags: Flags{WontDo: WontDoPlain}, Close: "all"}, "takes no --close"},
		{Request{Flags: Flags{WontDo: WontDoDuplicate}}, "names the other task"},
		{Request{Flags: Flags{WontDo: WontDoPlain}, WontDoOf: "GH-2"}, "only as duplicate or superseded"},
		{Request{WontDoOf: "GH-2"}, "goes with --wont-do"},
		{Request{Flags: Flags{WontDo: WontDoSuperseded}, WontDoOf: "GH-2"}, ""},
		{Request{}, ""},
	} {
		err := refuseWontDoMix(c.req)
		if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%+v: err = %v, want %q", c.req, err, c.want)
		}
	}
}

func TestParseWontDo(t *testing.T) {
	for in, want := range map[string]WontDo{"": "", "Duplicate": WontDoDuplicate, "\twont-do": WontDoPlain} {
		if got, err := ParseWontDo(in); err != nil || got != want {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}

	if _, err := ParseWontDo("obsolete"); err == nil {
		t.Error("an unknown reason parsed")
	}
}

// A plan with no title line still gets the closing line, on top.
func TestMarkArchivedPlanWithoutTitle(t *testing.T) {
	p := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(p, []byte("body\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	in := FinishInput{Flags: Flags{WontDo: WontDoPlain}}
	if err := markArchivedPlan(p, in, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	if data, _ := os.ReadFile(p); string(data) != "Closed: won't do, not built (2026-12-20)\n\nbody\n" {
		t.Errorf("plan = %q", data)
	}
}

// A won't-do of the last open subtask asks about the parent before anything
// changes, as a plain finish does: the task is still open when it is asked.
func TestFinishWontDoAsksAboutTheParent(t *testing.T) {
	fx, _ := wontDoDuplicate(t)
	parentOf(t, fx, stack.ChildRow{ID: "GH-2", State: "closed"})
	rec := &trackerRec{}
	rec.wire(&fx.in)

	_, err := fx.run(t)

	var pe ParentError
	if !errors.As(err, &pe) || pe.Parent != "GH-5" {
		t.Fatalf("err = %v, want the parent question", err)
	}

	if fx.f.Called("gh pr close") || len(rec.moves) > 0 {
		t.Errorf("something changed before the answer: %v %v", fx.f.Calls, rec.moves)
	}
}

// A local branch started on the task still carries its commits, so a
// won't-do refuses it as it refuses a stacked PR.
func TestFinishWontDoRefusesLocalDependents(t *testing.T) {
	fx, rec := wontDoDuplicate(t)
	fx.dependent()

	_, err := fx.run(t)
	if err == nil || !strings.Contains(err.Error(), "has branches started on it (GH-2)") {
		t.Fatalf("err = %v", err)
	}

	if fx.f.Called("gh pr close") || fx.f.Called("git worktree remove") || len(rec.moves) > 0 {
		t.Errorf("something changed before the refusal: %v", fx.f.Calls)
	}
}

// neverStarted is GH-1 with no branch anywhere and no request, on a tracker
// that is the host's issues and states the task open.
func neverStarted(t *testing.T, reason WontDo) (*finishFixture, *trackerRec) {
	t.Helper()

	fx := newFinishFixture(t)
	fx.f.Script(testkit.RefsLocal, "")
	fx.f.Script("git fetch origin", "")
	fx.f.Script(testkit.GhOpenAll, "[]")
	fx.in.HostCloses = true
	fx.in.Flags.WontDo = reason
	fx.in.Open = func(context.Context, ref.Ref) (bool, error) { return true, nil }

	if reason.NeedsOther() {
		fx.in.Other = ref.Ref{ID: "GH-12", Number: "12"}
	}

	rec := &trackerRec{}
	rec.wire(&fx.in)

	return fx, rec
}

// assertUntouched fails when a refused won't-do wrote anything.
func assertUntouched(t *testing.T, fx *finishFixture, rec *trackerRec) {
	t.Helper()

	if len(rec.moves)+len(rec.comments)+len(fx.finished) > 0 {
		t.Errorf("something changed before the refusal: %v %v", rec, fx.finished)
	}
}

// A task nobody began has no branch to remove, so a won't-do only closes it.
func TestFinishWontDoClosesATaskNeverStarted(t *testing.T) {
	for _, c := range []struct {
		reason        WontDo
		move, comment string
	}{
		{WontDoPlain, "GH-1 dropped", "GH-1: Closed as won't do."},
		{WontDoDuplicate, "GH-1 duplicate", "GH-1: Closed as duplicate of #12."},
		{WontDoSuperseded, "GH-1 superseded", "GH-1: Closed as superseded by #12."},
	} {
		t.Run(string(c.reason), func(t *testing.T) {
			fx, rec := neverStarted(t, c.reason)

			var outcome Finished
			fx.in.Outcome = &outcome

			out, err := fx.run(t)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}

			if !slices.Equal(rec.moves, []string{c.move}) || !slices.Equal(rec.comments, []string{c.comment}) {
				t.Errorf("tracker moves %v, comments %v", rec.moves, rec.comments)
			}

			if !strings.Contains(out, "GH-1 has no branch here or on origin, so there was none to remove") {
				t.Errorf("report:\n%s", out)
			}

			if len(fx.finished) != 1 {
				t.Fatalf("task_finished rows %v", fx.finished)
			}

			if p, _ := ledger.Decode[*ledger.TaskFinishedPayload](fx.finished[0]); p.GetWontDo() != string(c.reason) {
				t.Errorf("task_finished carries reason %q", p.GetWontDo())
			}

			if outcome.RemovedBranch || outcome.RemovedWorktree {
				t.Errorf("the outcome claims a removal: %+v", outcome)
			}

			for _, call := range []string{"gh pr close", "gh api -X DELETE", "git branch -D", "git worktree remove"} {
				if fx.f.Called(call) {
					t.Errorf("called %s", call)
				}
			}
		})
	}
}

func TestFinishWontDoNeverStartedArchivesThePlan(t *testing.T) {
	fx, _ := neverStarted(t, WontDoDuplicate)
	live := fx.plan(t, "# GH-1: the thing\n\nbody\n")

	if out, err := fx.run(t); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	data, err := os.ReadFile(filepath.Join(fx.in.Storage.Archive(), "GH-1.md"))
	if err != nil || !strings.HasPrefix(string(data), "# GH-1: the thing\n\nClosed: duplicate of GH-12, not built (") {
		t.Errorf("archived plan: %v\n%s", err, data)
	}

	if _, err := os.Stat(live); err == nil {
		t.Error("the plan is still live")
	}
}

// A plan that cannot be archived names the rerun, and promises no branch.
func TestFinishWontDoNeverStartedWhenThePlanStays(t *testing.T) {
	fx, _ := neverStarted(t, WontDoPlain)
	fx.plan(t, "# GH-1: the thing\n")

	// a file where the archive directory goes
	if err := os.WriteFile(fx.in.Storage.Archive(), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := fx.run(t)
	if err == nil || !strings.Contains(err.Error(), "rerun") || strings.Contains(err.Error(), "branch") {
		t.Errorf("err = %v", err)
	}
}

// The tracker's close is all a task never started needs, so a failed one
// keeps the plan and writes no finish, and the rerun does the whole close.
func TestFinishWontDoNeverStartedStopsOnAFailedClose(t *testing.T) {
	fx, rec := neverStarted(t, WontDoPlain)
	fx.in.Open = nil // a driver states nothing
	live := fx.plan(t, "# GH-1: the thing\n")
	move := fx.in.Move
	fx.in.Move = func(context.Context, ref.Ref, taskstatus.Moment) (bool, error) {
		return false, errors.New("tracker down")
	}

	_, err := fx.run(t)
	if err == nil || !strings.Contains(err.Error(), "closing GH-1 failed: tracker down") {
		t.Fatalf("err = %v", err)
	}

	if _, err := os.Stat(live); err != nil || len(fx.finished) > 0 {
		t.Errorf("the plan moved (%v) or a finish was recorded: %v", err, fx.finished)
	}

	fx.in.Move = move

	out, err := fx.run(t)
	if err != nil || !slices.Equal(rec.moves, []string{"GH-1 dropped"}) || len(fx.finished) != 1 {
		t.Errorf("rerun: %v, moves %v, rows %v\n%s", err, rec.moves, fx.finished, out)
	}
}

// Work that exists somewhere else is refused by name, before anything changes.
func TestFinishWontDoRefusesWorkWithNoBranchHere(t *testing.T) {
	origin := strings.ReplaceAll(testkit.RefsLocal, "refs/heads/", "refs/remotes/origin/")
	riders := "git for-each-ref --format=%(refname) " +
		strings.Join(append(stack.TaskRefs("refs/remotes/origin/", "GH-1"),
			stack.RiderRefs("refs/remotes/origin/", "GH-1")...), " ")

	for _, c := range []struct {
		name  string
		setup func(*testing.T, *finishFixture)
		want  string
	}{
		{"a branch on origin alone", func(_ *testing.T, fx *finishFixture) {
			fx.f.Script(origin, "refs/remotes/origin/GH-1/the-thing")
		}, "origin/GH-1/the-thing"},
		{"a bundle on origin it rides in", func(_ *testing.T, fx *finishFixture) {
			fx.f.Script(riders, "refs/remotes/origin/GH-7+GH-1")
		}, "origin/GH-7+GH-1"},
		{"a branch on origin with the id past a prefix", func(_ *testing.T, fx *finishFixture) {
			fx.f.Script("git for-each-ref --format=%(refname) refs/remotes/origin/",
				"refs/remotes/origin/feat/GH-12-other\nrefs/remotes/origin/feat/GH-1-slug")
		}, "origin/feat/GH-1-slug"},
		{"a task closed already", func(_ *testing.T, fx *finishFixture) {
			fx.in.Closed = func(context.Context, ref.Ref) (bool, error) { return true, nil }
		}, "is closed on the tracker already"},
		{"origin that cannot be fetched", func(_ *testing.T, fx *finishFixture) {
			fx.f.Answers["git fetch origin"] = []shell.Result{{Code: 1, Stderr: "no network"}}
			fx.f.Script("git config --get remote.origin.url", "git@gh:a/b.git")
		}, "no network"},
		{"an open request by its head", func(_ *testing.T, fx *finishFixture) {
			fx.f.Script(testkit.GhOpenAll, `[{"number":8,"state":"OPEN","url":"https://gh/pr/8","headRefName":"GH-1"}]`)
		}, "https://gh/pr/8"},
		{"an open request by its closing line", func(_ *testing.T, fx *finishFixture) {
			fx.f.Script(testkit.GhOpenAll, `[{"number":8,"state":"OPEN","title":"Fix the crash","url":"https://gh/pr/8",`+
				`"headRefName":"fix-crash","body":"Closes #1"}]`)
		}, "https://gh/pr/8"},
		{"open requests that cannot be read", func(_ *testing.T, fx *finishFixture) {
			fx.f.Answers[testkit.GhOpenAll] = []shell.Result{{Code: 1, Stderr: "boom"}}
		}, "boom"},
		{"a spike", func(t *testing.T, fx *finishFixture) {
			fx.spike(t)
		}, "is a spike"},
		{"an earlier landing", func(_ *testing.T, fx *finishFixture) {
			fx.landedBefore()
		}, "landed before"},
		{"a subtask still open", func(_ *testing.T, fx *finishFixture) {
			fx.in.Subtasks = func(context.Context, ref.Ref) ([]stack.ChildRow, error) {
				return []stack.ChildRow{{ID: "GH-2", State: "open"}}, nil
			}
		}, "GH-2 is open"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx, rec := neverStarted(t, WontDoPlain)
			c.setup(t, fx)

			_, err := fx.run(t)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}

			// with no branch a plain finish has nothing to finish
			if strings.Contains(err.Error(), "f10 finish GH-1") {
				t.Errorf("the refusal names a finish that fails too: %v", err)
			}

			assertUntouched(t, fx, rec)
		})
	}
}

// A parent dropped with its subtasks done closes for the reason, and is not
// marked finished.
func TestFinishWontDoClosesAParentForItsReason(t *testing.T) {
	fx, rec := neverStarted(t, WontDoPlain)
	fx.f.Script(strings.ReplaceAll(testkit.RefsLocal, "GH-1", "GH-2"), "")
	fx.in.Subtasks = func(context.Context, ref.Ref) ([]stack.ChildRow, error) {
		return []stack.ChildRow{{ID: "GH-2", State: "closed"}}, nil
	}

	out, err := fx.run(t)
	if err != nil || !slices.Equal(rec.moves, []string{"GH-1 dropped"}) {
		t.Errorf("err = %v, moves %v\n%s", err, rec.moves, out)
	}
}

// An archived plan is a finished task unless the tracker states it open: a
// driver states nothing, and there a rerun must not comment or record again.
func TestFinishWontDoWithAnArchivedPlan(t *testing.T) {
	for _, c := range []struct {
		name   string
		open   func(context.Context, ref.Ref) (bool, error)
		closes bool
	}{
		{"stated open", func(context.Context, ref.Ref) (bool, error) { return true, nil }, true},
		{"not stated", func(context.Context, ref.Ref) (bool, error) { return false, nil }, false},
		{"unread", func(context.Context, ref.Ref) (bool, error) { return true, errors.New("boom") }, false},
		{"no reader", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx, rec := neverStarted(t, WontDoPlain)
			fx.in.Open = c.open

			if err := os.Rename(fx.plan(t, "# GH-1"), archivedPlan(t, fx)); err != nil {
				t.Fatal(err)
			}

			out, err := fx.run(t)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}

			if c.closes {
				if len(rec.moves) != 1 || len(fx.finished) != 1 {
					t.Errorf("moves %v, rows %v", rec.moves, fx.finished)
				}

				return
			}

			if !strings.Contains(out, "already finished") {
				t.Errorf("report:\n%s", out)
			}

			assertUntouched(t, fx, rec)
		})
	}
}

func archivedPlan(t *testing.T, fx *finishFixture) string {
	t.Helper()

	if err := os.MkdirAll(fx.in.Storage.Archive(), 0o755); err != nil {
		t.Fatal(err)
	}

	return filepath.Join(fx.in.Storage.Archive(), "GH-1.md")
}
