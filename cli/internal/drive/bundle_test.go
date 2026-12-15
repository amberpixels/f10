package drive

import (
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func TestDriveParsesABundle(t *testing.T) {
	a, err := drivectl.ParseDriveArgs(strings.Fields("GH-1+GH-2:opus GH-3"))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Join(a.Tasks, " ") != "GH-1+GH-2 GH-3" || a.Profiles[0] != "opus" {
		t.Errorf("tasks %v profiles %v, want the bundle whole with its profile", a.Tasks, a.Profiles)
	}

	in := &DriveInput{
		Args: drivectl.DriveArgs{Tasks: []string{"GH-1+GH-2", "GH-5"}, Span: true},
	}
	if _, _, err := in.span(t.Context()); err == nil {
		t.Error("a bundle as a range end was taken")
	}

	in.Args.Tasks = []string{"GH-T1", "GH-5"}
	if _, _, err := in.span(t.Context()); err == nil || !strings.Contains(err.Error(), "transient") {
		t.Errorf("a transient range end: %v", err)
	}
}

// A task after a rider waits for the bundle the rider ships in.
func TestDriveIndexesEveryMember(t *testing.T) {
	tasks := []DriveTask{{Ref: testkit.Bundle12}, {Ref: ref.Ref{ID: "GH-3"}, Base: "GH-2"}}

	index := listIndex(tasks)
	if index["GH-2"] != 0 || index["GH-1"] != 0 || index["GH-3"] != 1 {
		t.Errorf("index = %v, want both members at the bundle's place", index)
	}

	order, err := topoOrder(tasks, index)
	if err != nil || len(order) != 2 || order[0] != 0 {
		t.Errorf("order = %v, %v; want the bundle first", order, err)
	}
}

func TestSkillPromptForABundle(t *testing.T) {
	for skill, want := range map[string]string{
		"plan":   "/f10:plan GH-1+GH-2 --driven",
		"ship":   "/f10:ship GH-1+GH-2 --driven",
		"review": "/f10:review GH-1 --driven",
		"finish": "/f10:finish GH-1 --driven",
	} {
		if got := skillPrompt(edition.Default, skill, "GH-1+GH-2", nil, runplan.ShipFlow{}, false); got != want {
			t.Errorf("skillPrompt(edition.Default, %s) = %q, want %q", skill, got, want)
		}
	}
}

// A bundle planned member by member counts as planned once every member has
// a plan, unless the lead's plan covers the riders. A --plan dependent waits
// on the same rule.
func TestBundlePlannedMemberByMember(t *testing.T) {
	for _, tc := range []struct {
		name  string
		plans map[string]string
		want  bool
	}{
		{name: "lead alone, no Bundle: line", plans: map[string]string{"GH-1": "# one\n"}, want: false},
		{name: "every member planned", plans: map[string]string{"GH-1": "# one\n", "GH-2": "# two\n"}, want: true},
		{name: "lead plan covers the riders", plans: map[string]string{"GH-1": "# one\n\nBundle: GH-1+GH-2\n"}, want: true},
		{name: "no plan", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := &DriveInput{Storage: storage.Root(t.TempDir())}
			for id, body := range tc.plans {
				testkit.WriteFile(t, in.Storage.Plan(id), body)
			}

			if got := in.planned(testkit.Bundle12, in.Storage.Plan("GH-1")); got != tc.want {
				t.Errorf("planned = %v, want %v", got, tc.want)
			}

			b := &DriveRun{Task: DriveTask{Ref: testkit.Bundle12}}
			if got := in.standing(b).Planned; got != tc.want {
				t.Errorf("standing planned = %v, want %v", got, tc.want)
			}
		})
	}
}
