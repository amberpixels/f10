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
		{"a bundle and a profile", []string{"FT-T1:opus"}, []string{"FT-1:opus"}},
		{"--after names a task", []string{"FT-9", "--after", "FT-T1"}, []string{"FT-9", "--after", "FT-1"}},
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
			if promoted != !slices.Equal(c.argv, c.want) {
				t.Errorf("promoted = %v", promoted)
			}
		})
	}
}

// A flag's value is never read as a task, so a branch or a profile that
// holds t<digits> neither fails the start nor publishes an unrelated idea.
func TestPromoteArgsSkipsFlagValues(t *testing.T) {
	tg := transientTarget(t)
	argv := []string{"FT-12", "--base", "fix/t1-cache", "--agent", "claude:t1:high"}

	got, notes, err := PromoteArgs(t.Context(), tg, argv)
	if err != nil || len(notes) > 0 || !slices.Equal(got, argv) {
		t.Errorf("argv = %v, notes %v, err %v; want it unchanged", got, notes, err)
	}

	if transient.Promoted(tg.Layout.StorageRoot, "FT-T1") != "" {
		t.Error("an idea named only inside a flag's value was promoted")
	}
}
