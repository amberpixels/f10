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
