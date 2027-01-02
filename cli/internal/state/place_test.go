package state

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/flow"
)

// shipAt is a run ship walks over road, at the pipeline's at-th entry.
func shipAt(t *testing.T, road []string, at int, unit string) *Run {
	t.Helper()

	r := Fresh("s1")

	full := flow.Of(road)
	if err := r.SetPipeline(full.Ship().Written()); err != nil {
		t.Fatal(err)
	}

	r.SetRoad(full)
	r.Ship, r.Plan, r.At, r.Leaf, r.Unit = "running", "done", at, r.Pipeline[at-1], unit

	return r
}

func TestStepDoingCountsInTheWholeFlow(t *testing.T) {
	whole := []string{"plan", "judge", "implement", "pr", "review:local", "judge", "cleanup", "pr", "finish"}

	for name, c := range map[string]struct {
		road  []string
		at    int
		unit  string
		doing string
		named string
	}{
		"the plan judge":        {whole, 1, "step", "Judging the plan (2 of 9)", "Judge the plan (2 of 9)"},
		"the build":             {whole, 2, "step", "Building (3 of 9)", "Build (3 of 9)"},
		"a review's fixes":      {whole, 4, "resolve", "Settling the findings (5 of 9)", "Settle the findings (5 of 9)"},
		"the change judge":      {whole, 5, "step", "Judging the change (6 of 9)", "Judge the change (6 of 9)"},
		"red checks":            {whole, 6, "ci", "Fixing the checks (7 of 9)", "Fix the checks (7 of 9)"},
		"the base brought in":   {whole, 7, "catchup", "Catching up with the base (8 of 9)", "Catch up (8 of 9)"},
		"the second pr":         {whole, 7, "", "Updating the PR (8 of 9)", "Update the PR (8 of 9)"},
		"no plan and no finish": {[]string{"implement", "commit"}, 2, "", "Committing (2 of 2)", "Commit (2 of 2)"},
		"two reviews":           {[]string{"implement", "review", "pr", "review:ci"}, 4, "", "Reviewing (4 of 4)", "Review (4 of 4)"},
		"a spike":               {[]string{"plan", "judge", "implement"}, 2, "", "Building (3 of 3)", "Build (3 of 3)"},
		"a labelled entry":      {[]string{"plan", "implement[make it]"}, 1, "", "At make it (2 of 2)", "make it (2 of 2)"},
	} {
		r := shipAt(t, c.road, c.at, c.unit)
		if got := r.StepDoing(); got != c.doing {
			t.Errorf("%s: doing %q, want %q", name, got, c.doing)
		}

		r.Ship = "blocked"
		if got := r.StepName(); got != c.named {
			t.Errorf("%s: stopped on %q, want %q", name, got, c.named)
		}
	}
}

func TestPlaceIsNeverGuessed(t *testing.T) {
	r := shipAt(t, []string{"plan", "implement", "finish"}, 1, "")
	r.Road = nil

	if got := r.StepDoing(); got != "Building" {
		t.Errorf("with no road: %q", got)
	}

	for name, c := range map[string]struct {
		road []string
		leaf string
		want string
	}{
		"a flow that plans":      {[]string{"plan", "implement"}, "", "Planning (1 of 2)"},
		"a planless flow":        {[]string{"implement", "pr"}, "", "Planning"},
		"no flow known yet":      {nil, "", "Planning"},
		"a bug's debug":          {[]string{"plan", "implement"}, "debug", "Debugging (1 of 2)"},
		"a stale task's verdict": {[]string{"plan", "implement"}, "judge", "Judging the task (1 of 2)"},
	} {
		r := Fresh("s1")
		r.Plan, r.Leaf = "running", c.leaf
		r.RecordRoad(flow.Of(c.road))

		if got := r.StepDoing(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A driven catchup writes no phase, and the next skill starts a road of its own.
func TestRoadLivesAsLongAsItsRun(t *testing.T) {
	dir := t.TempDir()
	r := shipAt(t, []string{"plan", "implement", "pr", "finish"}, 2, "")

	r.BeginTurn(TurnCatchup)

	if err := r.SetDone(TurnCatchup, time.Now()); err != nil {
		t.Fatal(err)
	}

	r.EndTurn()

	if err := r.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	back, err := Load(Path(dir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if got := back.StepDoing(); got != "Opening the PR (3 of 4)" {
		t.Errorf("after a catchup and a load: %q", got)
	}

	if back.RecordRoad(flow.Of([]string{"implement"})) {
		t.Error("a run ship walks took another road")
	}

	back.Seed(t.Context(), "plan", "FT-9", "")

	if back.Road != nil {
		t.Errorf("the next skill kept the road %q", back.Road)
	}
}

func TestStepLine(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	r := shipAt(t, []string{"plan", "implement", "pr"}, 1, "")

	save := func(at time.Time) {
		t.Helper()

		if err := r.Save(t.Context(), dir, at); err != nil {
			t.Fatal(err)
		}
	}
	script, err := filepath.Abs("../../../bin/f10-state.sh")
	if err != nil {
		t.Fatal(err)
	}

	shows := func(what, want string) {
		t.Helper()

		cmd := exec.Command(script, "render", "s1")
		cmd.Env = append(
			os.Environ(),
			dirEnv+"="+dir,
			"F10_RUN_DIR="+t.TempDir(),
			"NO_COLOR=1",
			"F10_INBOX_DIR="+t.TempDir(),
		)

		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}

		if string(out) != want {
			t.Errorf("%s: renders %q, want %q", what, out, want)
		}
	}

	shows("no run", "")
	save(now)
	shows("the build", " 󱊴 building (2 of 3)")

	// the daemon's own step is the true one while the agent is idle
	if err := os.WriteFile(ProjectPath(dir, "s1"), []byte("0a0a0a0a\n"+CheckoutHash("/r")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := WriteWork(WorkPath(dir, "/r"), WorkLine{PID: os.Getpid(), Text: "merging"}); err != nil {
		t.Fatal(err)
	}

	shows("the daemon at work", " 󱊴 󰥔 merging")

	if err := WriteWork(WorkPath(dir, "/r"), WorkLine{}); err != nil {
		t.Fatal(err)
	}

	if err := r.Set("ship", "running", "pr"); err != nil {
		t.Fatal(err)
	}

	save(now)
	shows("the next step", " 󱊴 opening the PR (3 of 3)")
	save(now.Add(-TTL() - time.Minute))
	shows("a line older than the run lives", " 󱊴")

	if err := r.Set("ship", "blocked", "pr"); err != nil {
		t.Fatal(err)
	}

	save(now)
	shows("a stop", " 󱊴")

	if err := r.Set("ship", "running", "pr"); err != nil {
		t.Fatal(err)
	}

	save(now)
	Clear(dir, "s1")
	shows("a cleared run", " 󱊴")

	stray := strconv.FormatInt(now.Unix(), 10) + "x building\n"
	if err := os.WriteFile(StepPath(dir, "s1"), []byte(stray), 0o600); err != nil {
		t.Fatal(err)
	}

	shows("stray content", " 󱊴")
}
