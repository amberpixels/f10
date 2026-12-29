package statusview

import (
	"maps"
	"testing"

	"github.com/amberpixels/f10/cli/internal/drivestore"
)

// Only a batch that runs says a task is stuck, and only while the task has
// not ended. The note shows under the task's row and in its facts.
func TestStuckTasks(t *testing.T) {
	const note = "its agent still shows as working"

	root := t.TempDir()

	for _, rec := range []*drivestore.Record{
		{Tasks: []drivestore.Task{{ID: "FT-1", Stuck: note}}},
		{Tasks: []drivestore.Task{
			{ID: "FT-2+FT-3", Stuck: note},
			{ID: "FT-4", Stuck: note, Outcome: &drivestore.Outcome{Row: "ok"}},
			{ID: "FT-5"},
		}},
	} {
		if err := drivestore.Create(root, rec); err != nil {
			t.Fatal(err)
		}
	}

	lease, err := drivestore.Acquire(root, drivestore.DriveKey(2), 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lease.Release)

	got := stuckTasks(drivestore.Active(root))
	if want := map[string]string{"FT-2": note, "FT-3": note}; !maps.Equal(got, want) {
		t.Errorf("stuck = %v, want %v", got, want)
	}

	row := TaskRow{Stuck: got["FT-2"]}
	if subs := row.subLines(); len(subs) != 1 || subs[0] != [2]string{"stuck", note} {
		t.Errorf("lines under the row = %v", subs)
	}

	if facts := (&Shipment{Stuck: note}).stateFacts(); len(facts) != 1 || facts[0].Value != note {
		t.Errorf("facts = %+v", facts)
	}
}
