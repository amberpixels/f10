package start

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// baseTracker answers GH-7, the --after base, as closed or open.
func baseTracker(closed bool) stack.Tracker {
	return stack.Tracker{
		Resolve: func(_ context.Context, id string) (ref.Ref, error) { return ref.Ref{ID: id}, nil },
		Info: func(context.Context, ref.Ref) (tasksource.TaskInfo, error) {
			return tasksource.TaskInfo{Stated: true, Closed: closed}, nil
		},
		Storage: testkit.Storage,
	}
}

// FT-826: a typed base can merge and lose its branch after the task already
// branched. The task's branch is then reused as it is.
func TestStartReusesTheBranchAfterAFinishedBase(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Has["wt"] = true
	f.Script(testkit.RefsLocal, testkit.Heads("GH-1"))
	f.Script(testkit.RefsAfter, "")
	f.Script(testkit.RefsAfterO, "")
	f.Script(testkit.Worktrees, testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	f.Script("herdr worktree open --cwd /code/repo --path /code/repo.GH-1 --label GH-1", testkit.Reopened)
	f.Script("herdr agent get pane:7", testkit.AgentFound)

	var out bytes.Buffer

	err := Start(t.Context(), &out, StartInput{
		Main:    "/code/repo",
		Storage: testkit.Storage,
		Task:    testkit.Gh1,
		After:   "GH-7",
		Tracker: baseTracker(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	if f.Called("wt ") || f.Called("git worktree add") {
		t.Error("a worktree was created for a branch that has one")
	}

	if f.Called("f10-after") {
		t.Errorf("a dependency was recorded on a finished base: %q", f.Calls)
	}

	if got := strings.Count(out.String(), "GH-7 is finished"); got != 1 {
		t.Errorf("want one line that GH-7 landed, got %d:\n%s", got, out.String())
	}
}

// A task not branched yet after a finished base starts from the default
// branch, as an After: line naming it does.
func TestStartFromTheDefaultBranchAfterAFinishedBase(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Has["wt"] = true
	f.Script(testkit.RefsLocal, "")
	f.Script(testkit.RefsAfter, "")
	f.Script(testkit.RefsAfterO, "")

	s, err := branchFor(t.Context(), StartInput{
		Main:    "/code/repo",
		Storage: testkit.Storage,
		Task:    testkit.Gh1,
		After:   "GH-7",
		Tracker: baseTracker(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	if s.base.ref != "" || s.dep != nil || s.existing.Name != "" {
		t.Errorf(
			"base %+v, dep %+v, existing %+v; want a new branch from the default branch",
			s.base,
			s.dep,
			s.existing,
		)
	}

	want := "--after GH-7 is finished, so the branch is based on the default branch"
	if s.baseNote != want {
		t.Errorf("note = %q, want %q", s.baseNote, want)
	}
}

// A base with no branch that is not finished is still refused for a task
// not branched yet: nothing says its work is anywhere.
func TestStartRefusesAnUnfinishedBaseWithNoBranch(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.RefsLocal, "")
	f.Script(testkit.RefsAfter, "")
	f.Script(testkit.RefsAfterO, "")

	err := Start(t.Context(), &bytes.Buffer{}, StartInput{
		Main:    "/code/repo",
		Storage: testkit.Storage,
		Task:    testkit.Gh1,
		After:   "GH-7",
		Tracker: baseTracker(false),
	})
	if err == nil || !strings.Contains(err.Error(), "--after GH-7: no branch for it locally or on origin") ||
		!strings.Contains(err.Error(), "GH-7 is not finished: the tracker has it open") {
		t.Errorf("err = %v, want the missing base refused, naming the open tracker", err)
	}
}

// FT-833: a base the tracker closed counts as finished though its plan is
// still live, and the start archives that plan as the janitor would.
func TestStartArchivesTheLivePlanOfAClosedBase(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Has["wt"] = true
	f.Script(testkit.RefsLocal, "")
	f.Script(testkit.RefsAfter, "")
	f.Script(testkit.RefsAfterO, "")

	tr := baseTracker(true)
	tr.Storage = storage.Root(t.TempDir())
	testkit.WritePlan(t, tr.Storage.Plan("GH-7"))

	s, err := branchFor(t.Context(), StartInput{
		Main:    "/code/repo",
		Storage: tr.Storage,
		Task:    testkit.Gh1,
		After:   "GH-7",
		Tracker: tr,
	})
	if err != nil {
		t.Fatal(err)
	}

	if !s.base.finished || s.base.landed.Leftover != tr.Storage.Plan("GH-7") {
		t.Fatalf("base %+v, want finished with its plan left over", s.base)
	}

	lines := ArchiveLeftover(tr.Storage, s.base.landed)
	if tr.Storage.PlanLive("GH-7") || len(lines) == 0 ||
		!strings.HasPrefix(lines[0], "archived "+tr.Storage.Plan("GH-7")) {
		t.Errorf("lines %q, plan live %v; want the plan archived and said so", lines, tr.Storage.PlanLive("GH-7"))
	}
}

// A task already branched keeps its branch whatever its typed base became,
// because the base matters only before the task branches: a resumed batch
// must not fail on it.
func TestBranchedTaskKeepsItsBranchWhateverItsBase(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.RefsLocal, testkit.Heads("GH-1"))
	f.Script(testkit.RefsAfter, "")
	f.Script(testkit.RefsAfterO, "")

	s, err := branchFor(t.Context(), StartInput{
		Main:    "/code/repo",
		Storage: testkit.Storage,
		Task:    testkit.Gh1,
		After:   "GH-7",
		Tracker: baseTracker(false),
	})
	if err != nil {
		t.Fatal(err)
	}

	if s.existing.Name == "" || s.dep != nil || s.base.ref != "" {
		t.Errorf("existing %+v, dep %+v, base %+v; want the branch kept with no new base", s.existing, s.dep, s.base)
	}

	if !strings.Contains(s.baseNote, "keeps its base") {
		t.Errorf("note = %q, want it to say the branch keeps its base", s.baseNote)
	}
}

// FT-833: the body's After: path is the one the report hit. It archives the
// plan a closed base left live and says so beneath the finished note.
func TestAfterFromBodyArchivesTheLivePlanOfAClosedBase(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.RefsAfter, "")
	f.Script(testkit.RefsAfterO, "")

	tr := stack.Tracker{
		Resolve: func(_ context.Context, id string) (ref.Ref, error) { return ref.Ref{ID: id}, nil },
		Info: func(_ context.Context, r ref.Ref) (tasksource.TaskInfo, error) {
			if r.ID == "GH-7" {
				return tasksource.TaskInfo{Stated: true, Closed: true}, nil
			}

			return tasksource.TaskInfo{Stated: true, Body: "work\n\nAfter: GH-7"}, nil
		},
		Storage: storage.Root(t.TempDir()),
	}
	testkit.WritePlan(t, tr.Storage.Plan("GH-7"))

	after, notes, err := AfterFromBody(t.Context(), tr, "/code/repo", testkit.Gh1)
	if err != nil || after != "" {
		t.Fatalf("after %q, err %v; want the finished base dropped", after, err)
	}

	if tr.Storage.PlanLive("GH-7") || len(notes) < 2 || !strings.Contains(notes[0], "GH-7 is finished") ||
		!strings.HasPrefix(notes[1], "archived "+tr.Storage.Plan("GH-7")) {
		t.Errorf(
			"notes %q, plan live %v; want the finished note and the plan archived",
			notes,
			tr.Storage.PlanLive("GH-7"),
		)
	}
}
