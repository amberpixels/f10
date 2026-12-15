package start

import (
	"slices"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/transient"
)

func transientTarget(t *testing.T) *target.Target {
	t.Helper()

	tg := testkit.DeclaredTracker(t, facts.TrackerFiles)
	tg.Effective.TasksDir = tg.Layout.StorageRoot.Tasks()
	tg.Effective.Flows = map[string]flow.Flow{"chore": flow.Of([]string{"implement", "pr"})}
	tg.Effective.Untracked = []string{"chore"}

	repo := testkit.InitRepo(t, tg.Dir, "main")
	repo.Commit("2026-12-01T10:00:00Z", "a", "a\n", "init")

	if _, err := taskwrite.CreateTransient(t.Context(), tg, "Fix the linter"); err != nil {
		t.Fatal(err)
	}

	return tg
}

// A batch line naming a transient is promoted before anything is parsed
// for good, so the batch, its branch and its PR carry the tracker id.
func TestPromoteArgs(t *testing.T) {
	for _, c := range []struct {
		name string
		argv []string
		want []string
	}{
		{"a tracked flow promotes", []string{"FT-T1"}, []string{"FT-1"}},
		{"a plan-only start never promotes", []string{"FT-T1", "--plan"}, []string{"FT-T1", "--plan"}},
		{"an untracked flow never promotes", []string{"FT-T1", "--flow", "chore"}, []string{"FT-T1", "--flow", "chore"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tg := transientTarget(t)

			got, _, err := PromoteArgs(t.Context(), tg, c.argv)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, c.want) {
				t.Errorf("argv = %v, want %v", got, c.want)
			}

			promoted := transient.Promoted(tg.Layout.StorageRoot, "FT-T1") != ""
			if promoted != (c.want[0] == "FT-1") {
				t.Errorf("promoted = %v", promoted)
			}
		})
	}
}
