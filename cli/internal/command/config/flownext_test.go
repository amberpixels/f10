package config

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// nextFixture is a checkout declaring flows, a plugin root holding ship's
// entry files, and a session whose run state flow next writes. The reads an
// entry needs answer from the fields.
type nextFixture struct {
	t        *testing.T
	repo     string
	root     string
	stateDir string
	checks   string // what `pr checks --brief` prints
	guard    string // what `pr catchup --guard` prints
	dirty    bool   // git status shows uncommitted work
	reads    []string
}

func newNextFixture(t *testing.T, flows string) *nextFixture {
	t.Helper()

	home := testkit.IsolateEnv(t)
	t.Setenv(storage.UserDirEnv, filepath.Join(home, ".f10"))

	f := &nextFixture{
		t: t, repo: testkit.MkRepo(t), root: t.TempDir(), stateDir: t.TempDir(),
		checks: "checks: none", guard: "method: skip\nwhy: no recorded base",
	}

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

	seam.Swap(t, &nextRunner, func(_ context.Context, _ string, args ...string) (string, int) {
		f.reads = append(f.reads, strings.Join(args, " "))
		if args[0] == "pr" && args[1] == "checks" {
			return f.checks, 0
		}

		return f.guard, 0
	})
	seam.Swap(t, &nextGit, func(context.Context, string, ...string) (string, int) {
		if f.dirty {
			return " M main.go\n", 0
		}

		return "", 0
	})

	return f
}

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

// A plan judge that folds its changes into the plan file writes it while ship
// runs; the hook's plan write must leave the place, so implement comes next.
func TestFlowNextMovesOnAfterTheJudgeEditsThePlan(t *testing.T) {
	f := newNextFixture(t, "  default: plan judge implement pr finish\n")
	f.plan("FT-3", "Size: small\n")

	if out := f.must("--start", "default", "--task", "FT-3"); !strings.Contains(out, "entry: judge (1 of 3)") {
		t.Fatalf("first unit is not the plan judge:\n%s", out)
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

	f.guard = "method: merge\nbase: origin/main"

	out := f.must()
	if !strings.Contains(out, "catchup guard before pr") || !strings.Contains(out, "# Step · catchup") ||
		!strings.Contains(out, "guard: method: merge") {
		t.Fatalf("no catchup unit before pr:\n%s", out)
	}

	if out = f.must(); !strings.HasPrefix(out, "=== f10 flow next: pr ===") ||
		!strings.Contains(out, "# Step · handoff") {
		t.Fatalf("pr unit missing after the guard:\n%s", out)
	}

	f.checks = "checks: red (2 failed)"

	if out = f.must(); !strings.Contains(out, "ci on red checks before cleanup") ||
		!strings.Contains(out, "# Step · ci") {
		t.Fatalf("no ci unit on red checks:\n%s", out)
	}

	if out = f.must(); !strings.HasPrefix(out, "=== f10 flow next: cleanup ===") {
		t.Fatalf("cleanup did not follow ci:\n%s", out)
	}
}

// Every change judge is guarded, a pre-pr one included, and a dirty tree
// skips the guard in one line.
func TestFlowNextGuardsEveryChangeJudge(t *testing.T) {
	f := newNextFixture(t, "  default: implement commit judge pr\n")

	f.must("--start", "default", "--task", "FT-5")
	f.guard = "method: merge"

	if out := f.must(); !strings.HasPrefix(out, "=== f10 flow next: commit ===") {
		t.Fatalf("not at commit:\n%s", out)
	}

	out := f.must()
	if !strings.Contains(out, "catchup guard before judge") {
		t.Fatalf("a clean-tree change judge before pr was not guarded:\n%s", out)
	}

	g := newNextFixture(t, "  default: implement judge pr\n")
	g.must("--start", "default", "--task", "FT-6")
	g.guard, g.dirty = "method: merge", true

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

	if r := f.run(); r.Unit != unitResolve || r.Leaf != "review:local" {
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

	f.checks = "checks: red (2 failed)"

	out := f.must("--driven")
	if !strings.Contains(out, "ci on red checks before cleanup") {
		t.Fatalf("not the ci unit:\n%s", out)
	}

	askAndAnswer(t, f, out)

	if r := f.run(); r.Unit != unitCI || r.Leaf != "cleanup" {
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

	f.checks = "checks: pending (redis, shredder)"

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
