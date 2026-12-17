package stack_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// One rule decides a finished task for drive, status, children and drive
// list. A branch means unfinished. A tracker that states a close finishes
// it, even with a leftover live plan (FT-833). One that states it open does
// not. Where the tracker states nothing, a live plan holds the task back and
// the archive decides.
func TestFinishedTask(t *testing.T) {
	cases := []struct {
		name               string
		closed, stated     bool
		branched           bool
		archived, livePlan bool
		want               bool
	}{
		{name: "nothing"},
		{name: "archived", archived: true, want: true},
		{name: "closed", closed: true, want: true},
		{name: "archived, re-planned", archived: true, livePlan: true},
		{name: "closed, re-planned", closed: true, livePlan: true},
		{name: "closed with a branch", closed: true, branched: true},
		{name: "archived with a branch", archived: true, branched: true},
		{name: "open (stated), archived", stated: true, archived: true},
		{name: "open (stated), nothing", stated: true},
		{name: "closed (stated), archived", closed: true, stated: true, archived: true, want: true},
		{name: "closed (stated), plan left live", closed: true, stated: true, livePlan: true, want: true},
		{name: "open (stated), live plan", stated: true, livePlan: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := storage.Root(t.TempDir())
			if c.archived {
				testkit.WritePlan(t, filepath.Join(root.Archive(), "GH-1.2.md"))
			}

			if c.livePlan {
				testkit.WritePlan(t, root.Plan("GH-1"))
			}

			if got := stack.FinishedTask(
				tasksource.TaskInfo{Closed: c.closed, Stated: c.stated},
				root,
				"GH-1",
				c.branched,
			); got != c.want {
				t.Errorf("finishedTask = %v, want %v", got, c.want)
			}
		})
	}
}

// An archived spike report counts the task finished, as a plan does.
func TestFinishedTaskBySpikeReport(t *testing.T) {
	root := storage.Root(t.TempDir())
	testkit.WritePlan(t, filepath.Join(root.Archive(), "GH-1.spike.md"))

	if !stack.FinishedTask(tasksource.TaskInfo{}, root, "GH-1", false) {
		t.Error("an archived spike report did not count")
	}
}

// FT-833: a base the tracker states nothing about, with a live plan and no
// branch, finishes once a request of it merged after the plan was written.
// A plan written after the merge is a re-plan, and without a host the live
// plan holds it back as before.
func TestFinishedBase(t *testing.T) {
	plan := time.Now()
	cases := []struct {
		name   string
		info   tasksource.TaskInfo
		merged *time.Time
		want   bool
		kept   bool // a re-plan: finished, its plan not a leftover
		why    string
	}{
		{name: "merged after the plan", merged: new(plan.Add(time.Hour)), want: true},
		{name: "merged before the plan", merged: new(plan.Add(-time.Hour)), why: "re-planned"},
		{name: "nothing merged", why: "no merged request names it"},
		{
			name: "closed (stated), merged", info: tasksource.TaskInfo{Stated: true, Closed: true},
			merged: new(plan.Add(time.Hour)), want: true,
		},
		{
			name:   "open (stated), merged",
			info:   tasksource.TaskInfo{Stated: true},
			merged: new(plan.Add(time.Hour)),
			why:    "open",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := storage.Root(t.TempDir())
			testkit.WritePlan(t, root.Plan("GH-1"))

			if err := os.Chtimes(root.Plan("GH-1"), plan, plan); err != nil {
				t.Fatal(err)
			}

			tr := stack.Tracker{
				Info:    func(context.Context, ref.Ref) (tasksource.TaskInfo, error) { return c.info, nil },
				Storage: root,
				Merged: func(context.Context, string) (archive.SeriesEnd, bool, error) {
					if c.merged == nil {
						return archive.SeriesEnd{}, false, nil
					}

					return archive.SeriesEnd{PR: 12, At: *c.merged}, true, nil
				},
			}

			v, err := stack.FinishedBase(t.Context(), tr, ref.Ref{ID: "GH-1"})
			if err != nil {
				t.Fatal(err)
			}

			if v.Finished != c.want || !strings.Contains(v.Why, c.why) {
				t.Errorf("verdict %+v, want finished %v, why containing %q", v, c.want, c.why)
			}

			if c.kept && v.Leftover != "" {
				t.Errorf("verdict %+v, want the re-plan kept, not a leftover", v)
			}

			if c.want && !c.kept && (v.Leftover != root.Plan("GH-1") || v.SeriesEnd() == nil || v.End.PR != 12) {
				t.Errorf("verdict %+v, want the live plan as leftover, closed by #12", v)
			}
		})
	}

	root := storage.Root(t.TempDir())
	testkit.WritePlan(t, root.Plan("GH-1"))

	v, err := stack.FinishedBase(t.Context(), stack.Tracker{
		Info:    func(context.Context, ref.Ref) (tasksource.TaskInfo, error) { return tasksource.TaskInfo{}, nil },
		Storage: root,
	}, ref.Ref{ID: "GH-1"})
	if err != nil || v.Finished || !strings.Contains(v.Why, root.Plan("GH-1")) {
		t.Errorf("no host: %+v, %v; want held back by the live plan", v, err)
	}
}
