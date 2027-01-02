package preamble

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The plan phase is counted in the flow ship will walk: the one typed, else
// the branch's own, and none while the task's area still decides.
func TestRoadOf(t *testing.T) {
	const flows = "flows:\n  default: plan judge implement pr finish\n  prose: implement cleanup pr\n"

	for name, c := range map[string]struct {
		front, branch, typed, want string
	}{
		"the default":      {flows, "", "", "plan judge implement pr finish"},
		"a flow typed":     {flows, "", "prose", "implement cleanup pr"},
		"the branch's own": {flows, "prose", "", "implement cleanup pr"},
		"an area decides":  {flows + "flow_by_area:\n  docs: prose\n", "", "", ""},
		"an area, typed":   {flows + "flow_by_area:\n  docs: prose\n", "", "prose", "implement cleanup pr"},
		"no such flow":     {flows, "", "absent", ""},
	} {
		t.Run(name, func(t *testing.T) {
			home := testkit.IsolateEnv(t)
			t.Setenv(storage.UserDirEnv, filepath.Join(home, ".f10"))

			repo := testkit.MkRepo(t)

			dir := filepath.Join(repo, ".f10", "instructions")
			if err := os.MkdirAll(dir, 0o750); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(
				filepath.Join(dir, "project.md"),
				[]byte("---\n"+c.front+"---\n"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}

			testkit.Git(t, repo, "checkout", "-q", "-b", "FT-1/x")

			if c.branch != "" {
				testkit.Git(t, repo, "config", "branch.FT-1/x.f10-flow", c.branch)
			}

			tg, err := target.At(t.Context(), repo, false, "preamble")
			if err != nil {
				t.Fatal(err)
			}

			if got := strings.Join(roadOf(t.Context(), tg, c.typed, "").Written(), " "); got != c.want {
				t.Errorf("road %q, want %q", got, c.want)
			}
		})
	}
}
