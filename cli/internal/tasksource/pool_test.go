package tasksource_test

import (
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

func rowIDs(rows []hostops.Row) string {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}

	return strings.Join(ids, " ")
}

const driverRows = `[
{"id":"FT-7","title":"Add the index","status":"Todo","parent":"3","body":"Follow-up of FT-5"},
{"id":"FT-8","title":"Later work","status":"Backlog"},
{"id":"FT-9","title":"Being built","status":"In progress"}]`

// A driver with the in-status verb is asked for the statuses by name.
func TestInStatusAsksTheDriversVerb(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

	f.Script("driver in-status Todo Backlog", driverRows)

	rows, err := tasksource.InStatus(t.Context(), tg, []string{"Todo", "Backlog"}, 100)
	if err != nil || rowIDs(rows) != "FT-7 FT-8 FT-9" {
		t.Fatalf("rows = %s, %v", rowIDs(rows), err)
	}

	if rows[0].Parent != "FT-3" || strings.Join(rows[0].Mentions, " ") != "FT-5" {
		t.Errorf("links = %+v", rows[0])
	}
}

// A driver without the verb gives its list filtered by status, which is
// its first page. With no status to ask for it gives the whole list.
func TestInStatusFallsBackToTheDriversList(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.DeclaredTracker(t, facts.TrackerNotion)
	testkit.WriteDriver(t, tg.Layout.StorageRoot.Path())

	f.Fail("driver in-status Todo backlog", shell.Result{Code: trackerdriver.ExitUnsupported})
	f.Script("driver list", driverRows, driverRows)

	rows, err := tasksource.InStatus(t.Context(), tg, []string{"Todo", "backlog"}, 100)
	if err != nil || rowIDs(rows) != "FT-7 FT-8" {
		t.Errorf("filtered = %s, %v", rowIDs(rows), err)
	}

	rows, err = tasksource.InStatus(t.Context(), tg, nil, 100)
	if err != nil || rowIDs(rows) != "FT-7 FT-8 FT-9" {
		t.Errorf("every open task = %s, %v", rowIDs(rows), err)
	}
}
