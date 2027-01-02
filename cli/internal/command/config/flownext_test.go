package config

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command/flownext"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// nextFixture is a checkout declaring flows, a plugin root holding ship's
// entry files, and a session whose run state flow next writes. The reads an
// entry needs answer from the fields.
type nextFixture struct {
	t          *testing.T
	repo       string
	root       string
	stateDir   string
	checks     forge.HeadChecks // what the PR's checks read
	checksErr  error
	guard      stack.CatchupPlan // what the catchup guard decides
	warning    string            // the guard's failed fetch
	guardErr   error
	guardRoots []string // the checkout each guard ran in
	reads      []string
}

func newNextFixture(t *testing.T, flows string) *nextFixture {
	t.Helper()

	home := testkit.IsolateEnv(t)
	t.Setenv(storage.UserDirEnv, filepath.Join(home, ".f10"))

	f := &nextFixture{
		t: t, repo: testkit.MkRepo(t), root: t.TempDir(), stateDir: t.TempDir(),
		guard: stack.CatchupPlan{Method: stack.MethodSkip, Why: "no recorded base"},
	}

	// the project's files stay out of git status, which the judge's guard reads
	write(t, filepath.Join(f.repo, ".git", "info", "exclude"), ".f10/\n")

	write(t, filepath.Join(f.repo, ".f10", "instructions", "project.md"), "---\nflows:\n"+flows+"---\n")
	write(t, filepath.Join(f.repo, ".f10", "instructions", "e2e.md"), "# e2e overlay\nRun the browser suite.\n")

	for name, steps := range map[string][]string{
		"plan": {"plan"}, "judge": {"judge"}, "implement": {"implement"}, "catchup": {"catchup"}, "ci": {"ci"},
		"pr": {"pr", "handoff"}, "review": {"review", "review-host", "review-ci"}, "resolve": {"resolve"},
		"cleanup": {"cleanup"}, "commit": {"commit"},
	} {
		var b strings.Builder
		for _, s := range steps {
			b.WriteString(edition.LabelLine("steps/" + s + ".md"))
			b.WriteString("# Step · " + s + "\n")
		}

		write(t, filepath.Join(f.root, "skills", "ship", edition.EntriesDir, name+".md"), b.String())
	}

	t.Setenv("F10_STATE_DIR", f.stateDir)
	t.Setenv("F10_SESSION_ID", "next")
	t.Chdir(f.repo)

	seam.Swap(t, &flownext.ReadHeadChecks, func(context.Context, *target.Target) (forge.HeadChecks, error) {
		f.reads = append(f.reads, "pr checks")

		return f.checks, f.checksErr
	})
	seam.Swap(
		t,
		&flownext.Guard,
		func(_ context.Context, root, step string, _ bool) (stack.CatchupPlan, string, error) {
			f.reads = append(f.reads, "pr catchup --guard "+step)
			f.guardRoots = append(f.guardRoots, root)

			return f.guard, f.warning, f.guardErr
		},
	)

	return f
}

var redChecks = forge.HeadChecks{State: forge.Red, Failed: []forge.Check{{Name: "lint"}, {Name: "test"}}}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// next runs `flow next` with args and returns what it printed, or the error.
func (f *nextFixture) next(args ...string) (string, error) {
	f.t.Helper()

	var out bytes.Buffer

	app := &cli.Command{
		Name: "f10", Writer: &out, ErrWriter: io.Discard, Commands: []*cli.Command{FlowCommand()},
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
	}

	err := app.Run(f.t.Context(), append([]string{"f10", "flow", "next", "--root", f.root}, args...))

	return out.String(), err
}

func (f *nextFixture) must(args ...string) string {
	f.t.Helper()

	out, err := f.next(args...)
	if err != nil {
		f.t.Fatalf("flow next %v: %v\n%s", args, err, out)
	}

	return out
}

func (f *nextFixture) run() *state.Run {
	f.t.Helper()

	r, err := state.Load(state.Path(f.stateDir, "next"))
	if err != nil {
		f.t.Fatal(err)
	}

	return r
}

func (f *nextFixture) plan(id, body string) {
	f.t.Helper()

	main := f.repo
	write(f.t, filepath.Join(main, ".f10", "plans", id+".md"), body)
}

// titles walks the flow to its end and returns each unit's title line.
func (f *nextFixture) titles(start ...string) []string {
	f.t.Helper()

	var got []string

	out := f.must(start...)
	for range 20 {
		title, _, _ := strings.Cut(out, "\n")
		got = append(got, strings.TrimSuffix(strings.TrimPrefix(title, "=== f10 flow next: "), " ==="))

		if strings.Contains(out, "flow: done") {
			return got
		}

		out = f.must()
	}

	f.t.Fatalf("the flow never ended: %v", got)

	return nil
}

// A default flow walks unit by unit. The saved plan skips the leading plan,
// review takes resolve after it, a trailing finish never runs, and the
// badge follows each entry.
func TestFlowNextWalksTheFlow(t *testing.T) {
	f := newNextFixture(t, "  default: plan judge implement pr review:local judge cleanup pr finish\n")
	f.plan("FT-1", "Size: small\n")

	got := f.titles("--start", "default", "--task", "FT-1")
	want := []string{
		"judge", "implement", "pr", "review:local", "resolve after review:local", "judge", "cleanup", "pr", "done",
	}

	if !slices.Equal(got, want) {
		t.Fatalf("units %v, want %v", got, want)
	}

	r := f.run()
	if r.Flow != "default" || r.Ship != "running" || r.Leaf != "pr" || r.At != 7 ||
		!slices.Equal(r.Pipeline, []string{"judge", "implement", "pr", "review:local", "judge", "cleanup", "pr"}) {
		t.Errorf("run flow %q ship %q leaf %q at %d pipeline %v", r.Flow, r.Ship, r.Leaf, r.At, r.Pipeline)
	}
}

// A task in ship keeps the steps its ship began with, whatever the project's
// flow becomes.
func TestFlowNextKeepsItsStepsWhenTheFlowChanges(t *testing.T) {
	f := newNextFixture(t, "  default: implement commit\n")
	f.must("--start", "default", "--task", "FT-1")

	write(
		t,
		filepath.Join(f.repo, ".f10", "instructions", "project.md"),
		"---\nflows:\n  default: implement pr cleanup\n---\n",
	)

	if out := f.must(); !strings.Contains(out, "flow next: commit") {
		t.Errorf("the next unit is not commit:\n%s", out)
	}
}

// A plan judge that folds its changes into the plan file writes it while ship
// runs; the hook's plan write must leave the place, so implement comes next.
func TestFlowNextMovesOnAfterTheJudgeEditsThePlan(t *testing.T) {
	f := newNextFixture(t, "  default: plan judge implement pr finish\n")
	f.plan("FT-3", "Size: small\n")

	if out := f.must("--start", "default", "--task", "FT-3"); !strings.Contains(out, "entry: judge (1 of 3)") {
		t.Fatalf("first unit is not the plan judge:\n%s", out)
	}

	// people are told the place in the whole flow, its plan and finish included
	if got := f.run().StepDoing(); got != "Judging the plan (2 of 5)" {
		t.Errorf("the run says %q", got)
	}

	f.plan("FT-3", "Size: small\nJudge: folded\n")

	// the hook's plan write, as the badge applies it
	written := func(r *state.Run, _ bool) (bool, error) {
		r.PlanWritten("FT-3")

		return true, nil
	}
	if err := state.Update(t.Context(), f.stateDir, "next", time.Second, time.Now(), written); err != nil {
		t.Fatal(err)
	}

	if out := f.must(); !strings.Contains(out, "entry: implement (2 of 3)") {
		t.Fatalf("after the judge edited the plan, not implement:\n%s", out)
	}
}

// With no saved plan, the flow's leading plan is the first unit, and the
// flow refuses to move on until the plan is on disk.
func TestFlowNextPlansFirstWhenNoPlanIsSaved(t *testing.T) {
	f := newNextFixture(t, "  default: plan implement pr finish\n")

	if out := f.must("--start", "default", "--task", "FT-2"); !strings.Contains(out, "# Step · plan") {
		t.Fatalf("first unit is not the plan:\n%s", out)
	}

	if _, err := f.next(); err == nil || !strings.Contains(err.Error(), "no plan is saved for FT-2") {
		t.Fatalf("moved on with no plan saved: %v", err)
	}

	f.plan("FT-2", "Size: small\n")

	if out := f.must(); !strings.Contains(out, "entry: implement (1 of 2)") {
		t.Fatalf("after the plan, not implement:\n%s", out)
	}
}

// A spike's plan ends the flow after implement.
func TestFlowNextEndsASpikeAfterImplement(t *testing.T) {
	f := newNextFixture(t, "  default: plan implement pr review:local finish\n")
	f.plan("FT-3", "Kind: spike\nSize: normal\n")

	got := f.titles("--start", "default", "--task", "FT-3")
	if !slices.Equal(got, []string{"implement", "done"}) {
		t.Fatalf("units %v, want implement then done", got)
	}
}

// A guard with something to bring in loads catchup before the entry, and
// one with nothing loads none. Red checks after a pr insert the ci unit.
func TestFlowNextRunsTheGuardAndChecks(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr cleanup\n")

	f.must("--start", "default", "--task", "FT-4")

	f.guard = stack.CatchupPlan{Method: stack.MethodMerge}

	out := f.must()
	if !strings.Contains(out, "catchup guard before pr") || !strings.Contains(out, "# Step · catchup") ||
		!strings.Contains(out, "guard: method: merge") {
		t.Fatalf("no catchup unit before pr:\n%s", out)
	}

	if out = f.must(); !strings.HasPrefix(out, "=== f10 flow next: pr ===") ||
		!strings.Contains(out, "# Step · handoff") {
		t.Fatalf("pr unit missing after the guard:\n%s", out)
	}

	f.checks = redChecks

	if out = f.must(); !strings.Contains(out, "ci on red checks before cleanup") ||
		!strings.Contains(out, "# Step · ci") {
		t.Fatalf("no ci unit on red checks:\n%s", out)
	}

	if out = f.must(); !strings.HasPrefix(out, "=== f10 flow next: cleanup ===") {
		t.Fatalf("cleanup did not follow ci:\n%s", out)
	}
}

// Only the flow's last pr entry is told to bring the intent up to date.
func TestFlowNextNamesTheLastPREntry(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr cleanup pr\n")

	f.must("--start", "default", "--task", "FT-4")

	if out := f.must(); !strings.HasPrefix(out, "=== f10 flow next: pr ===") ||
		strings.Contains(out, flownext.LastPRNote) {
		t.Fatalf("the first of two pr entries is named the last:\n%s", out)
	}

	f.must() // cleanup

	if out := f.must(); !strings.HasPrefix(out, "=== f10 flow next: pr ===") ||
		!strings.Contains(out, flownext.LastPRNote) {
		t.Fatalf("the last pr entry is not named:\n%s", out)
	}

	if out := f.must("--again"); !strings.Contains(out, flownext.LastPRNote) {
		t.Fatalf("a reread drops the last pr line:\n%s", out)
	}
}

// A unit after the last pr entry is told that an addition written there
// supersedes the intent, since no later entry would.
func TestFlowNextNamesAUnitPastTheLastPREntry(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr cleanup\n")

	f.must("--start", "default", "--task", "FT-4")

	if out := f.must(); !strings.HasPrefix(out, "=== f10 flow next: pr ===") ||
		strings.Contains(out, flownext.PastLastPRNote) {
		t.Fatalf("the pr entry itself is named past the last pr:\n%s", out)
	}

	if out := f.must(); !strings.HasPrefix(out, "=== f10 flow next: cleanup ===") ||
		!strings.Contains(out, flownext.PastLastPRNote) {
		t.Fatalf("a unit after the last pr entry is not told:\n%s", out)
	}
}

// Every change judge is guarded, a pre-pr one included, and a dirty tree
// skips the guard in one line.
func TestFlowNextGuardsEveryChangeJudge(t *testing.T) {
	f := newNextFixture(t, "  default: implement commit judge pr\n")

	f.must("--start", "default", "--task", "FT-5")
	f.guard = stack.CatchupPlan{Method: stack.MethodMerge}

	if out := f.must(); !strings.HasPrefix(out, "=== f10 flow next: commit ===") {
		t.Fatalf("not at commit:\n%s", out)
	}

	out := f.must()
	if !strings.Contains(out, "catchup guard before judge") {
		t.Fatalf("a clean-tree change judge before pr was not guarded:\n%s", out)
	}

	g := newNextFixture(t, "  default: implement judge pr\n")
	g.must("--start", "default", "--task", "FT-6")
	g.guard = stack.CatchupPlan{Method: stack.MethodMerge}
	write(t, filepath.Join(g.repo, "main.go"), "package main\n")

	if out := g.must(); !strings.Contains(out, "guard: skipped, the tree holds uncommitted work") ||
		!strings.Contains(out, "judge: change judge") {
		t.Fatalf("a dirty-tree change judge was guarded:\n%s", out)
	}
}

// A stopped ship is never moved on. --again reprints without moving, and a
// driven answer's same-entry set running resumes after the unit it asked in.
func TestFlowNextRespectsAStop(t *testing.T) {
	f := newNextFixture(t, "  default: implement review:local pr\n")

	f.must("--start", "default", "--task", "FT-7")
	f.must() // review:local
	f.must() // resolve

	for _, status := range []string{"failed", "partial", "blocked"} {
		setShip(t, f, status, "review:local")

		if _, err := f.next(); err == nil || !strings.Contains(err.Error(), "ship is "+status+" at review") {
			t.Errorf("%s: moved on: %v", status, err)
		}

		if out := f.must(
			"--again",
		); !strings.Contains(out, "resolve after review:local") ||
			!strings.Contains(out, "reprinted") {
			t.Errorf("%s: --again printed:\n%s", status, out)
		}
	}

	setShip(t, f, "running", "review:local")

	if out := f.must(); !strings.HasPrefix(out, "=== f10 flow next: pr ===") {
		t.Fatalf("after the answer, not pr:\n%s", out)
	}
}

func setShip(t *testing.T, f *nextFixture, status, leaf string) {
	t.Helper()

	err := state.Update(
		t.Context(),
		f.stateDir,
		"next",
		time.Second,
		time.Now(),
		func(r *state.Run, _ bool) (bool, error) {
			return true, r.Set("ship", status, leaf)
		},
	)
	if err != nil {
		t.Fatal(err)
	}
}

// The daemon's resume steering starts at the named place, the badge walked
// there. A project-defined entry prints its overlay as the whole step.
func TestFlowNextResumesAndRunsProjectEntries(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr e2e pr\n")

	out := f.must("--start", "default", "--task", "FT-8", "--resume-at", "pr", "--entry", "4")
	if !strings.Contains(out, "entry: pr (4 of 4)") || f.run().At != 4 {
		t.Fatalf("did not resume at the second pr:\n%s", out)
	}

	g := newNextFixture(t, "  default: implement e2e\n")
	g.must("--start", "default", "--task", "FT-9")

	if out := g.must(); !strings.Contains(out, "--- overlay: e2e.md") ||
		!strings.Contains(out, "Run the browser suite.") {
		t.Fatalf("project entry printed no overlay:\n%s", out)
	}

	if _, err := g.next("--start", "default", "--resume-at", "deploy"); err == nil {
		t.Error("resumed at an entry the flow lacks")
	}
}

// With no flow started, and outside a session, flow next refuses and names
// the fix. --show prints a unit with neither.
func TestFlowNextRefusals(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr\n")

	if _, err := f.next(); err == nil || !strings.Contains(err.Error(), "fix: f10 flow next --start") {
		t.Errorf("no flow started: %v", err)
	}

	if out := f.must("--show", "catchup"); !strings.Contains(out, "# Step · catchup") {
		t.Errorf("--show catchup printed:\n%s", out)
	}

	if _, err := f.next("--show", "nope"); err == nil || !strings.Contains(err.Error(), "fix: pass one of") {
		t.Errorf("--show nope: %v", err)
	}

	t.Setenv("F10_SESSION_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")

	if _, err := f.next("--start", "default"); err == nil || !strings.Contains(err.Error(), "no session") {
		t.Errorf("no session: %v", err)
	}

	if len(f.reads) != 0 {
		t.Errorf("refusals ran reads: %v", f.reads)
	}
}

// A plan the flow's own plan unit writes as a spike cuts the flow after
// implement, and so does --kind spike for a planless run's inline plan.
func TestFlowNextCutsASpikePlannedThisRun(t *testing.T) {
	f := newNextFixture(t, "  default: plan implement pr review:local finish\n")

	f.must("--start", "default", "--task", "FT-10")
	f.plan("FT-10", "Kind: spike\nSize: normal\n")

	if out := f.must(); !strings.Contains(out, "entry: implement (1 of 1)") {
		t.Fatalf("the spike planned this run kept its later entries:\n%s", out)
	}

	if got := f.run().StepDoing(); got != "Building (2 of 2)" {
		t.Errorf("the cut spike says %q", got)
	}

	if out := f.must(); !strings.Contains(out, "flow: done") {
		t.Fatalf("the spike ran past implement:\n%s", out)
	}

	g := newNextFixture(t, "  direct: implement pr\n")
	if got := g.titles("--start", "direct", "--kind", "spike"); !slices.Equal(got, []string{"implement", "done"}) {
		t.Fatalf("a planless spike ran %v", got)
	}
}

// A start with no --task takes the task the run records, so a missing plan
// still leads with the plan unit.
func TestFlowNextStartTakesTheRunsTask(t *testing.T) {
	f := newNextFixture(t, "  default: plan implement pr finish\n")

	err := state.Update(
		t.Context(),
		f.stateDir,
		"next",
		time.Second,
		time.Now(),
		func(r *state.Run, _ bool) (bool, error) {
			return true, r.SetTask("FT-11", "", "")
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if out := f.must("--start", "default"); !strings.Contains(out, "no plan is saved for FT-11") {
		t.Fatalf("a start with no --task skipped the plan unit:\n%s", out)
	}
}

var (
	blockedLine = regexp.MustCompile(`set ship blocked (\S+)`)
	runningLine = regexp.MustCompile(`set ship running (\S+)`)
)

// askAndAnswer applies the driven ask's stop and the answer's set running
// as the unit's rendered procedure prints them, never a hand-written leaf.
func askAndAnswer(t *testing.T, f *nextFixture, out string) {
	t.Helper()

	blocked := blockedLine.FindStringSubmatch(out)
	if blocked == nil {
		t.Fatalf("the procedure renders no blocked line:\n%s", out)
	}

	setShip(t, f, "blocked", blocked[1])

	running := runningLine.FindStringSubmatch(out)
	if running == nil {
		t.Fatalf("the procedure renders no answer line beside `set ship blocked %s`", blocked[1])
	}

	setShip(t, f, "running", running[1])
}

// A driven ask inside resolve keeps the place: after the answer the flow
// goes on to the next entry, and resolve is not printed a second time.
func TestFlowNextKeepsThePlaceAfterAResolveAsk(t *testing.T) {
	f := newNextFixture(t, "  default: implement review:local pr\n")

	f.must("--driven", "--start", "default", "--task", "FT-7")
	f.must("--driven") // review:local

	out := f.must("--driven")
	if !strings.Contains(out, "resolve after review:local") {
		t.Fatalf("not the resolve unit:\n%s", out)
	}

	askAndAnswer(t, f, out)

	if r := f.run(); r.Unit != flownext.UnitResolve || r.Leaf != "review:local" {
		t.Errorf("after the answer: unit %q at %q, want resolve at review:local", r.Unit, r.Leaf)
	}

	if out = f.must("--driven"); !strings.HasPrefix(out, "=== f10 flow next: pr ===") {
		t.Fatalf("after a resolve ask, not pr:\n%s", out)
	}
}

// A driven ask inside the ci unit keeps the place: after the answer the
// entry it interrupted still runs its own step.
func TestFlowNextKeepsThePlaceAfterACIAsk(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr cleanup\n")

	f.must("--driven", "--start", "default", "--task", "FT-7")
	f.must("--driven") // pr

	f.checks = redChecks

	out := f.must("--driven")
	if !strings.Contains(out, "ci on red checks before cleanup") {
		t.Fatalf("not the ci unit:\n%s", out)
	}

	askAndAnswer(t, f, out)

	if r := f.run(); r.Unit != flownext.UnitCI || r.Leaf != "cleanup" {
		t.Errorf("after the answer: unit %q at %q, want ci at cleanup", r.Unit, r.Leaf)
	}

	if out = f.must("--driven"); !strings.HasPrefix(out, "=== f10 flow next: cleanup ===") {
		t.Fatalf("after a ci ask, cleanup was skipped:\n%s", out)
	}
}

// The ci unit reads the checks' state word, so a running job whose name
// holds "red" is not a red head.
func TestFlowNextReadsTheChecksStateWord(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr cleanup\n")

	f.must("--start", "default", "--task", "FT-7")
	f.must() // pr

	f.checks = forge.HeadChecks{State: forge.Pending, Running: []forge.Check{{Name: "redis"}, {Name: "shredder"}}}

	if out := f.must(); !strings.HasPrefix(out, "=== f10 flow next: cleanup ===") {
		t.Fatalf("a pending job named redis read as red:\n%s", out)
	}
}

// A unit whose step spawns a subagent prints that step's agent profile
// line, which the step reads its Agent tool call's model and effort from.
func TestFlowNextPrintsTheSpawningStepsProfile(t *testing.T) {
	f := newNextFixture(t, "  default: implement review:local pr\n")

	if out := f.must("--start", "default", "--task", "FT-7"); strings.Contains(out, "--- agent profiles ---") {
		t.Errorf("implement spawns no subagent, yet a profile is printed:\n%s", out)
	}

	out := f.must()
	if !strings.Contains(out, "--- agent profiles ---\nreview: ") {
		t.Fatalf("no review profile line:\n%s", out)
	}
}

// The checks note is the checks line, or why the checks were not read.
func TestFlowNextPrintsTheChecksNote(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr cleanup commit\n")

	f.must("--start", "default", "--task", "FT-12")
	f.must() // pr

	f.checks = redChecks

	if out := f.must(); !strings.Contains(out, "\nchecks: red (lint, test)\n") {
		t.Fatalf("no red checks note:\n%s", out)
	}

	f.must() // cleanup

	f.checks, f.checksErr = forge.HeadChecks{}, errors.New("no open PR for feature")

	out := f.must()
	if !strings.HasPrefix(out, "=== f10 flow next: commit ===") ||
		!strings.Contains(out, "\nchecks: not read (no open PR for feature)\n") {
		t.Fatalf("no not-read checks note before commit:\n%s", out)
	}
}

// The guard note is the guard's rows on one line, a fetch warning first,
// and a failed guard's error.
func TestFlowNextPrintsTheGuardNote(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr\n")

	f.warning = "fetching origin failed, deciding on the refs at hand: offline"
	f.guard = stack.CatchupPlan{Base: "origin/main", Method: stack.MethodMerge, Why: "catchup: merge"}

	out := f.must("--start", "default", "--task", "FT-13")
	if !strings.Contains(out, "\nguard: f10: fetching origin failed, deciding on the refs at hand: offline; "+
		"base: origin/main; method: merge; why: catchup: merge\n") ||
		!strings.Contains(out, "catchup guard before implement") {
		t.Fatalf("no guard note with the warning first:\n%s", out)
	}

	f.must() // implement

	f.warning, f.guard = "", stack.CatchupPlan{}
	f.guardErr = errors.New("HEAD is detached in /repo: a catchup needs a branch")

	out = f.must()
	if !strings.HasPrefix(out, "=== f10 flow next: pr ===") ||
		!strings.Contains(out, "\nguard: f10: HEAD is detached in /repo: a catchup needs a branch\n") {
		t.Fatalf("no failed guard note before pr:\n%s", out)
	}
}

// Under another edition the not-read note carries the read's error alone,
// with no CLI name left over from the exec's output.
func TestFlowNextChecksNoteUnderAnotherEdition(t *testing.T) {
	f := newNextFixture(t, "  default: implement pr cleanup\n")

	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	f.must("--start", "default", "--task", "FT-14")
	f.must() // pr

	f.checksErr = errors.New("no open PR for feature")

	if out := f.must(); !strings.Contains(out, "\nchecks: not read (no open PR for feature)\n") {
		t.Fatalf("the not-read note is not the error alone:\n%s", out)
	}
}

// Run from a subdirectory, the guard and the tree check still read the
// checkout root.
func TestFlowNextGuardsFromASubdirectory(t *testing.T) {
	f := newNextFixture(t, "  default: implement commit judge pr\n")

	sub := filepath.Join(f.repo, "pkg", "deep")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}

	t.Chdir(sub)

	f.must("--start", "default", "--task", "FT-15")
	f.must() // commit

	if out := f.must(); !strings.Contains(out, "entry: judge (3 of 4)") ||
		strings.Contains(out, "guard: skipped") {
		t.Fatalf("a clean-tree change judge run from a subdirectory was not guarded:\n%s", out)
	}

	if len(f.guardRoots) == 0 {
		t.Fatal("no guard ran")
	}

	for _, root := range f.guardRoots {
		if root != f.repo {
			t.Errorf("guard ran in %s, want the checkout root %s", root, f.repo)
		}
	}
}

// The overlay section prints each layer's overlay of each step the unit
// carries, in the project load's format. -update rewrites the golden.
func TestFlowNextOverlaysGolden(t *testing.T) {
	// the fixture moves into its checkout, so the golden is found from here first
	golden, err := filepath.Abs(filepath.Join("testdata", "flownext-overlays.golden"))
	if err != nil {
		t.Fatal(err)
	}

	f := newNextFixture(t, "  default: implement pr\n")
	f.plan("FT-1", "Size: small\n")
	write(t, filepath.Join(f.repo, ".f10", "instructions", "pr.md"), "# pr overlay\nTitle it plainly.\n")
	write(t, filepath.Join(f.repo, ".f10", "instructions", "handoff.md"), "# handoff overlay\nName the backfill.\n")

	f.must("--start", "default", "--task", "FT-1")
	out := f.must()

	start := strings.Index(out, "--- overlay:")
	end := strings.Index(out, edition.LabelLine("steps/pr.md"))

	if start < 0 || end < start {
		t.Fatalf("no overlay section before the entry's text:\n%s", out)
	}

	got := strings.ReplaceAll(out[start:end], f.repo, "<repo>")

	if *testkit.UpdateGolden {
		write(t, golden, got)

		return
	}

	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}

	if got != string(want) {
		t.Errorf("the overlay section differs from %s:\n--- got ---\n%s\n--- want ---\n%s", golden, got, want)
	}
}
