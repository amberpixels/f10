package task_test

import (
	"slices"
	"testing"

	taskcmd "github.com/amberpixels/f10/cli/internal/command/task"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// A task whose driver gives the API's address gets an api row under its url,
// so an agent updates the task with no search; one without keeps the block as it was.
func TestTaskRowsCarryTheAPIURL(t *testing.T) {
	k := ledger.TaskRef{ID: "FT-7", Title: "Rate limits", URL: "https://x/p/7"}

	if rows := taskcmd.TaskRows("7", "FT-7", k); len(rows) != 3 {
		t.Errorf("rows = %q, want task, title and url", rows)
	}

	k.APIURL = "https://api.x/pages/abc7"
	if rows := taskcmd.TaskRows("7", "FT-7", k); !slices.Contains(rows, [3]string{"api:", "↗", k.APIURL}) {
		t.Errorf("rows = %q, want an api row", rows)
	}
}
