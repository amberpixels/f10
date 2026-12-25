package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var repoRoot = filepath.Join("..", "..", "..")

func replayNames(t *testing.T) []string {
	t.Helper()

	dirs, err := filepath.Glob(filepath.Join(scenariosDir, "replay-*"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no replay scenarios (%v)", err)
	}

	names := make([]string, 0, len(dirs))
	for _, d := range dirs {
		names = append(names, filepath.Base(d))
	}

	return names
}

// Each replay starts and ends on the commits its behavior checks were proven
// on, and a plain eval run leaves them all out.
func TestReplayScenarios(t *testing.T) {
	t.Parallel()

	body, err := os.ReadFile(filepath.Join(repoRoot, "evals", "replay", "selftest.sh"))
	if err != nil {
		t.Fatal(err)
	}

	proven := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^(\S+) (base|merged) +(\w+) `).FindAllStringSubmatch(string(body), -1) {
		proven[m[1]+" "+m[2]] = m[3]
	}

	tasks := map[string]bool{}

	for _, name := range replayNames(t) {
		s := scenario(t, name)
		tasks[s.Task] = true

		if s.Replay == nil {
			t.Errorf("%s has no replay", name)

			continue
		}

		for what, sha := range map[string]string{"base": s.Replay.Base, "merged": s.Replay.Merged} {
			if want := proven[s.Task+" "+what]; want == "" || !strings.HasPrefix(sha, want) {
				t.Errorf("%s: %s is %s, and selftest.sh proved %q", name, what, sha, want)
			}
		}

		if _, err := os.Stat(filepath.Join(scenariosDir, name, "repo", "tasks", s.Task+".md")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	if want := len(proven) / 2; len(tasks) != want {
		t.Errorf("%d tasks have a scenario, and selftest.sh proves %d", len(tasks), want)
	}

	all, err := loadScenarios(scenariosDir, "")
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range all {
		if s.Replay != nil {
			t.Errorf("a plain run would include %s", s.Name)
		}
	}
}

// F10_REPLAY_BASES names the scenarios to set up and grade untouched, or all.
// Verify must pass and the behavior must be missing, else every arm would be
// graded wrong. It takes minutes per scenario and calls no model.
func TestReplayBases(t *testing.T) { //nolint:paralleltest // each builds and tests a whole repo
	picked := os.Getenv("F10_REPLAY_BASES")
	if picked == "" {
		t.Skip("set F10_REPLAY_BASES to a scenario, or to all")
	}

	ctx := t.Context()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range replayNames(t) {
		if picked != "all" && picked != name {
			continue
		}

		t.Run(name, func(t *testing.T) {
			list := []Scenario{scenario(t, name)}
			if err := bindReplays(ctx, root, list); err != nil {
				t.Fatal(err)
			}

			s := list[0]
			s.root, s.arm = root, armRaw

			tmp := t.TempDir()
			dir := filepath.Join(tmp, "repo")

			if s.host, err = setup(ctx, scenariosDir, tmp, dir, s); err != nil {
				t.Fatal(err)
			}

			box, err := s.confine(ctx, tmp, dir)
			if err != nil {
				t.Fatal(err)
			}

			_ = os.Remove(box.settings)
			s.tools = box.tools

			if c := checkVerify(ctx, dir, s); !c.Pass {
				t.Errorf("verify fails on the base: %s", c.Detail)
			} else {
				t.Logf("verify: %s", c.Detail)
			}

			if len(s.Checks) == 0 {
				return
			}

			if c := checkBehavior(ctx, dir, s); c.Pass || c.Behavior == nil {
				t.Errorf("behavior on the base: %+v", c)
			}

			if c := checkCommit(ctx, dir, s); c.Pass {
				t.Error("an untouched repo passes the commit check")
			}
		})
	}
}
