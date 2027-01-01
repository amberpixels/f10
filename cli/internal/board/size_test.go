package board

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/tasksize"
)

// The sizes recorded here lie over what the tracker showed at its read, on
// the listed tasks and the pool, and never in the facts other readers share.
func TestLaySizes(t *testing.T) {
	t.Setenv(ledger.PathEnv, t.TempDir()+"/f10.db")

	for _, row := range []tasksize.Row{
		{Task: "FT-1", Size: "large", By: tasksize.ByPlan, Held: "large", At: at.Add(time.Minute)},
		{Task: "FT-2", Size: "large", By: tasksize.ByPlan, Held: "large", At: at.AddDate(0, -3, 0)},
		{Task: "FT-3", Size: "very large", By: tasksize.ByCapture, At: at.AddDate(0, -3, 0)},
	} {
		e, err := tasksize.Event(row)
		if err != nil {
			t.Fatal(err)
		}

		e.Project, e.At = "p", row.At
		ledger.Record(t.Context(), e)
	}

	saved := lookaround.Facts{
		Tasks: []lookaround.Task{
			{ID: "FT-1", Size: "small"},
			{ID: "FT-2", Size: "small"},
			{ID: "FT-4", Size: "medium"},
		},
		Pool: []lookaround.PoolTask{{ID: "FT-3"}},
	}
	f := saved

	newest := laySizes(t.Context(), "p", &f, at)

	if f.Tasks[0].Size != "large" || f.Tasks[1].Size != "small" || f.Tasks[2].Size != "medium" {
		t.Errorf("tasks = %+v", f.Tasks)
	}

	if f.Pool[0].Size != "very large" {
		t.Errorf("a size no tracker kept = %+v", f.Pool[0])
	}

	if !newest.Equal(at.Add(time.Minute)) {
		t.Errorf("newest = %v", newest)
	}

	if saved.Tasks[0].Size != "small" || saved.Pool[0].Size != "" {
		t.Error("the sizes were written into the shared facts")
	}
}
