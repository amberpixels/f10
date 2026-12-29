package finish

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/services"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A project with no service and no run is not read at all, and one that
// declares services names a server still listening from the worktree.
func TestStopServicesNotesAServerStartedOutside(t *testing.T) {
	old := listeners

	t.Cleanup(func() { listeners = old })

	checkout := t.TempDir()
	asked := 0
	listeners = func(context.Context) ([]services.Listener, error) {
		asked++

		return []services.Listener{
			{Port: 3000, PID: 4242, Command: "rails", Dir: filepath.Join(checkout, "web")},
			{Port: 5432, PID: 77, Command: "postgres", Dir: "/var/db"},
		}, nil
	}

	in := FinishInput{Storage: storage.Root(t.TempDir()), Task: ref.Ref{ID: "DM-1"}}

	if rows, notes := StopServices(t.Context(), in, checkout); rows != nil || notes != nil || asked != 0 {
		t.Fatalf("a project with no service: rows %v, notes %v, %d reads", rows, notes, asked)
	}

	in.Services = true

	rows, notes := StopServices(t.Context(), in, checkout)
	if len(rows) != 0 || len(notes) != 1 {
		t.Fatalf("rows %v, notes %v", rows, notes)
	}

	want := "a server started outside still listens on port 3000 from " + filepath.Join(checkout, "web") +
		" (rails, pid 4242): it is left running"
	if notes[0] != want {
		t.Errorf("note = %q; want %q", notes[0], want)
	}
}

// A run that already ended is forgotten with the task, another task's and
// a shared one are kept, and nothing is reported as stopped.
func TestStopServicesForgetsTheTasksEndedRuns(t *testing.T) {
	old := listeners

	t.Cleanup(func() { listeners = old })

	listeners = func(context.Context) ([]services.Listener, error) { return nil, nil }

	root := storage.Root(t.TempDir())
	reg := services.Registry{Dir: root.Services()}

	for _, s := range []services.Spec{
		{ID: "a", Service: "web", Task: "DM-1"},
		{ID: "b", Service: "web", Task: "DM-2"},
		{ID: "c", Service: "worker"},
	} {
		if err := reg.Save(s); err != nil {
			t.Fatal(err)
		}
	}

	rows, notes := StopServices(t.Context(), FinishInput{Storage: root, Task: ref.Ref{ID: "dm-1"}}, "")
	if len(rows) != 0 || len(notes) != 0 {
		t.Errorf("rows %v, notes %v", rows, notes)
	}

	left, _ := reg.List()

	var names []string
	for _, r := range left {
		names = append(names, r.Key()+"/"+r.Service)
	}

	if got := strings.Join(names, " "); got != "DM-2/web _shared/worker" {
		t.Errorf("left = %q", got)
	}
}
