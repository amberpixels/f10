package preamble

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/workbook"
)

// fake answers the preamble's commands by their last path element and verb.
type fake struct {
	calls   []string
	forward int
	read    int
	flow    string
	big     bool
	near    bool   // a load just under the limit, which the procedure pushes over
	header  string // the task read's first line, else FT-1's
	status  string // the task read's status line, else an open task's
	current string // what task current prints, "" for no task
}

func (f *fake) run(_ context.Context, _, name string, args ...string) (string, int, error) {
	call := filepath.Base(name) + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call)

	switch {
	case strings.HasPrefix(call, "f10 task current"):
		if f.current == "" {
			return "", 1, nil
		}

		return f.current + "\n", 0, nil
	case strings.HasPrefix(call, "f10 task create --transient"):
		return "FT-T1\n", 0, nil
	case strings.HasPrefix(call, "f10 forward"):
		return "task: FT-1\nworkspace: w\nsent: x\n", f.forward, nil
	case strings.HasPrefix(call, "f10 task read"):
		header := f.header
		if header == "" {
			header = "# FT-1: A task"
		}

		status := f.status
		if status == "" {
			status = "OPEN · https://example.com/issues/1"
		}

		return header + "\n\n" + status + "\n", f.read, nil
	case strings.HasPrefix(call, "f10 flow"):
		return f.flow, 0, nil
	}

	return "", 0, nil
}

// procedure stands in for the in-process workbook, its call recorded as the
// command it stands for.
func (f *fake) procedure(_ context.Context, skill string, a workbook.Args) (string, error) {
	call := []string{"f10", "workbook", skill}

	for _, flag := range [][2]string{{"--task", a.Task}, {"--flow", a.Flow}, {"--pace", a.Pace}} {
		if flag[1] != "" {
			call = append(call, flag[0], flag[1])
		}

		if flag[0] == "--task" && a.Driven {
			call = append(call, "--driven")
		}
	}

	f.calls = append(f.calls, strings.Join(call, " "))

	if f.near {
		return strings.Repeat("procedure line\n", 200), nil
	}

	return "f10 workbook · skill " + skill + "\n1. Run the procedure.\n", nil
}

// load stands in for the project load, which the preamble takes as a function.
func (f *fake) load(_ context.Context, steps []string) string {
	f.calls = append(f.calls, strings.TrimSpace("project load "+strings.Join(steps, " ")))

	if f.big && len(steps) > 0 {
		return strings.Repeat("overlay line\n", 3000)
	}

	if f.near && len(steps) > 0 {
		return strings.Repeat("overlay line\n", 2150)
	}

	return "=== f10 project === steps: " + strings.Join(steps, " ") + "\n"
}

// builtSteps is what each fixture skill carries, written as the build labels it.
var builtSteps = map[string][]string{
	"now":    {"now"},
	"plan":   {"capture", "investigate", "plan"},
	"ship":   {"capture", "investigate", "plan", "judge", "implement", "pr"},
	"review": {"review"},
}

func newEnv(t *testing.T, f *fake, skill, args string) Env {
	t.Helper()

	root := t.TempDir()

	for name, steps := range builtSteps {
		var b strings.Builder

		b.WriteString("# " + name + "\n")

		for _, s := range steps {
			b.WriteString(edition.LabelLine("steps/" + s + ".md"))
			b.WriteString("# Step · " + s + "\n")
		}

		path := filepath.Join(root, "skills", name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return Env{
		Root: root, Self: "/x/f10", Cwd: t.TempDir(), StateDir: t.TempDir(), Session: "s1",
		Skill: skill, Args: args, Now: time.Unix(1_800_000_000, 0), Run: f.run, Load: f.load,
		Procedure: f.procedure,
	}
}

func TestParseArgs(t *testing.T) {
	a := ParseArgs("local: FT-1+FT-2 --pace fast note && /f10:ship FT-1 --driven")
	if a.Flow != "local" || a.Pace != "fast" || !a.Driven || a.Subject != "FT-1+FT-2" {
		t.Fatalf("parsed %+v", a)
	}

	if got := a.TaskIDs(); !slices.Equal(got, []string{"FT-1", "FT-2"}) {
		t.Fatalf("ids %v", got)
	}

	if ids := ParseArgs("add a --shout flag").TaskIDs(); ids != nil {
		t.Fatalf("a description read as ids %v", ids)
	}

	if ids := ParseArgs("#12").TaskIDs(); !slices.Equal(ids, []string{"#12"}) {
		t.Fatalf("a number %v", ids)
	}

	if ids := ParseArgs("x86-64 builds crash on start").TaskIDs(); ids != nil {
		t.Fatalf("an id-shaped first word of a description read as ids %v", ids)
	}

	if a := ParseArgs("plans/FT-5.md"); !a.PlanFile() || a.TaskIDs() != nil || a.FreeText() {
		t.Fatalf("a plan file read as %+v", a)
	}
}

func TestForwardedTaskStops(t *testing.T) {
	f := &fake{forward: 0}
	out := Build(context.Background(), newEnv(t, f, "ship", "FT-1"))

	if !strings.Contains(out, "then stop") || !strings.Contains(out, "sent: x") {
		t.Fatalf("no forward report:\n%s", out)
	}

	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "project load") }) {
		t.Fatalf("loaded after a forward: %v", f.calls)
	}
}

func TestForwardFailureIsAFailureBlock(t *testing.T) {
	out := Build(context.Background(), newEnv(t, &fake{forward: 1}, "plan", "FT-1"))
	if !strings.Contains(out, "f10 · plan FAILED") || !strings.Contains(out, "f10 forward FT-1") {
		t.Fatalf("no failure block:\n%s", out)
	}
}

// An overlay under the step's old name would extend nothing, so a skill that
// carries the step stops and says the new name. Another skill never reads it.
func TestAnOverlayUnderTheOldNameStops(t *testing.T) {
	env := newEnv(t, &fake{}, "now", "")
	env.OldOverlay = "/code/widgets/.f10/instructions/dashboard.md"

	out := Build(context.Background(), env)
	if !strings.Contains(out, "f10 · now FAILED") || !strings.Contains(out, env.OldOverlay) ||
		!strings.Contains(out, "rename it to now.md") {
		t.Fatalf("no failure block:\n%s", out)
	}

	other := newEnv(t, &fake{}, "review", "")
	other.OldOverlay = env.OldOverlay

	if out := Build(context.Background(), other); strings.Contains(out, "FAILED") {
		t.Fatalf("a skill without the step stops too:\n%s", out)
	}
}

// A failed preamble marks the running phase failed with a note, else the
// phase the skill opens. A skill that opens no phase writes nothing.
func TestFailureMarksTheRunningPhase(t *testing.T) {
	f := &fake{forward: 1}
	env := newEnv(t, f, "plan", "FT-1 --driven")

	r := state.Fresh(env.Session)
	if err := r.Set("plan", "running", ""); err != nil {
		t.Fatal(err)
	}

	if err := r.Save(context.Background(), env.StateDir, env.Now); err != nil {
		t.Fatal(err)
	}

	Build(context.Background(), env)

	if !slices.Contains(f.calls, "f10 state set plan failed") ||
		!slices.ContainsFunc(f.calls, func(c string) bool {
			return strings.HasPrefix(c, "f10 state note the skill's preamble: f10 forward FT-1 failed")
		}) {
		t.Fatalf("calls %v, want plan failed and a note", f.calls)
	}

	// the seed opens no phase for a ship given a task id, so the skill's
	// own phase is marked
	f = &fake{forward: 1}
	Build(context.Background(), newEnv(t, f, "ship", "FT-1 --driven"))

	if !slices.Contains(f.calls, "f10 state set ship failed") {
		t.Fatalf("ship with nothing running: calls %v, want ship failed", f.calls)
	}

	f = &fake{forward: 1}
	Build(context.Background(), newEnv(t, f, "ci", "FT-1"))

	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "f10 state") }) {
		t.Fatalf("ci opens no phase, yet calls %v", f.calls)
	}
}

// With no hand-over the preamble cannot tell a skill given no argument from
// one whose argument was lost, so it says how to rerun it.
func TestMissingHandoverSaysSo(t *testing.T) {
	env := newEnv(t, &fake{}, "plan", "")
	env.NoHandover = true

	if out := Build(context.Background(), env); !strings.Contains(out, "run `f10 preamble plan -- <the arguments>`") {
		t.Fatalf("no hand-over line:\n%s", out)
	}

	out := Build(context.Background(), newEnv(t, &fake{}, "plan", ""))
	if strings.Contains(out, "f10 preamble plan --") {
		t.Fatalf("a hand-over that came says it did not:\n%s", out)
	}
}

// A url subject is recorded by the id the read prints, not by the url.
func TestTaskIDComesFromTheRead(t *testing.T) {
	f := &fake{forward: 3, header: "# FT-9: Nine", flow: "pace  medium\nplan\nimplement\npr\n"}
	env := newEnv(t, f, "ship", "https://github.com/o/r/issues/9")

	env.Storage = storage.Root(t.TempDir())
	writePlan(t, env.Storage, "FT-9", "# nine\n")

	Build(context.Background(), env)

	if !slices.Contains(f.calls, "f10 state task FT-9 https://example.com/issues/1") {
		t.Errorf("calls %v, want the task recorded as FT-9", f.calls)
	}
}

// A tracker the binary cannot read is the fetch adapter's to read, so the
// loads still run and the model is told how to read it.
func TestUnreadTaskFallsBackToTheFetchAdapter(t *testing.T) {
	env := newEnv(t, &fake{forward: 3, read: 1}, "plan", "FT-1")

	out := Build(context.Background(), env)
	if strings.Contains(out, "FAILED") || !strings.Contains(out, "Read the task with the Fetch adapter") ||
		!strings.Contains(
			out,
			"`f10 preamble --adapter [--created <YYYY-MM-DD>] [--kind <bug|refactor|spike>] plan -- 'FT-1'`",
		) ||
		!strings.Contains(out, "steps: capture investigate plan") {
		t.Fatalf("no fallback:\n%s", out)
	}
}

// Ship opens plan itself: running with no plan file, prior with one, so no
// step types either.
func TestShipOpensThePlan(t *testing.T) {
	f := &fake{forward: 3}
	env := newEnv(t, f, "ship", "FT-1 --driven")
	env.Storage = storage.Root(t.TempDir())
	Build(context.Background(), env)

	if !slices.Contains(f.calls, "f10 state set plan running") {
		t.Errorf("no plan file: calls %v, want plan running", f.calls)
	}

	if err := os.MkdirAll(env.Storage.Plans(), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(env.Storage.Plan("FT-1"), []byte("plan\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	f = &fake{forward: 3}
	env.Run = f.run
	Build(context.Background(), env)

	if !slices.Contains(f.calls, "f10 state set plan prior") {
		t.Errorf("a saved plan: calls %v, want plan prior", f.calls)
	}
}

// A ship chained after a plan in the same session keeps the plan's done.
func TestShipKeepsAPlanDoneThisSession(t *testing.T) {
	f := &fake{forward: 3}
	env := newEnv(t, f, "ship", "FT-1 --driven")
	env.Storage = storage.Root(t.TempDir())

	r := state.Fresh("s1")
	r.Skill, r.Task, r.Plan = "ship", "FT-1", "done"

	if err := r.Save(context.Background(), env.StateDir, env.Now); err != nil {
		t.Fatal(err)
	}

	Build(context.Background(), env)

	for _, c := range f.calls {
		if strings.HasPrefix(c, "f10 state set plan") {
			t.Errorf("rewrote a done plan: %s", c)
		}
	}
}

func TestBundleIsReadWhole(t *testing.T) {
	f := &fake{forward: 3}
	Build(context.Background(), newEnv(t, f, "ship", "FT-1+FT-2 --driven"))

	if !slices.Contains(f.calls, "f10 task read FT-1+FT-2") {
		t.Fatalf("calls %v, want the bundle read whole", f.calls)
	}
}

// The preamble prints the task and the project load, and neither the
// conventions nor the modes, which the built skill carries.
func TestPlanPrintsTheTaskAndTheProjectLoad(t *testing.T) {
	f := &fake{forward: 3}
	env := newEnv(t, f, "plan", "FT-1 --driven")
	out := Build(context.Background(), env)

	for _, want := range []string{
		"OPEN · https://example.com/issues/1", "steps: capture investigate plan", "end f10 preamble",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	// the skill carries its conventions and modes, so the preamble prints neither
	for _, never := range []string{"conventions", "# Mode"} {
		if strings.Contains(out, never) {
			t.Errorf("printed %q:\n%s", never, out)
		}
	}

	if !slices.Contains(f.calls, "f10 state task FT-1 https://example.com/issues/1") ||
		!slices.Contains(f.calls, "f10 state set plan running") {
		t.Errorf("badge calls %v", f.calls)
	}

	if _, err := os.Stat(filepath.Join(env.StateDir, "s1.conventions")); err == nil {
		t.Error("the preamble wrote a conventions marker")
	}
}

// A skill read from the source carries no labels, so its load names no step.
func TestSourceSkillLoadsFactsOnly(t *testing.T) {
	if got := CarriedSteps(t.TempDir(), "plan"); got != nil {
		t.Fatalf("no built skill: steps %v", got)
	}
}

func TestHelpLoadsNothing(t *testing.T) {
	f := &fake{}
	if out := Build(context.Background(), newEnv(t, f, "plan", "--help")); !strings.Contains(out, "nothing loaded") {
		t.Fatalf("help:\n%s", out)
	}

	if len(f.calls) != 0 {
		t.Fatalf("help ran %v", f.calls)
	}
}

// Ship's load names only the steps its SKILL.md carries: a flow entry's
// overlay, a project-defined one's included, comes with its unit from flow next.
func TestShipLoadsOnlyCarriedSteps(t *testing.T) {
	f := &fake{flow: "pace          medium (default)\nplan\njudge\nimplement\ne2e\npr\nreview:local\nfinish\n"}
	env := newEnv(t, f, "ship", "FT-1")

	got := StepsFor(context.Background(), env, ParseArgs(env.Args))
	want := CarriedSteps(env.Root, "ship")

	if !slices.Equal(got, want) || slices.Contains(got, "e2e") {
		t.Fatalf("steps %v, want the carried %v and no flow entry", got, want)
	}

	review := newEnv(t, f, "review", "")
	if got := StepsFor(context.Background(), review, ParseArgs("")); !slices.Equal(got, []string{"review"}) {
		t.Fatalf("review: steps %v", got)
	}
}

// Overlays too long to inject are named, never spilled to a file.
func TestLongOverlaysAreNamed(t *testing.T) {
	env := newEnv(t, &fake{forward: 3, big: true}, "plan", "FT-1")
	out := Build(context.Background(), env)

	if len(out) > InlineLimit || !strings.Contains(out, "overlays not printed") ||
		!strings.Contains(out, "capture, investigate, plan") {
		t.Fatalf("got %d characters:\n%.600s", len(out), out)
	}

	if parts, _ := filepath.Glob(filepath.Join(env.StateDir, "*.preamble.*.md")); len(parts) > 0 {
		t.Fatalf("wrote parts %v", parts)
	}
}

func writePlan(t *testing.T, root storage.Root, id, body string) {
	t.Helper()

	if err := os.MkdirAll(root.Plans(), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(root.Plan(id), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Members planned one by one ship every plan, lead first. A member with no
// plan beside another's is planned before the flow, and only that member.
func TestBundlePlannedMemberByMember(t *testing.T) {
	declared := "pace  medium\nplan\njudge\nimplement\npr\n"

	t.Run("ship builds every plan", func(t *testing.T) {
		f := &fake{forward: 3, flow: declared}
		env := newEnv(t, f, "ship", "FT-1+FT-2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-1", "# one\n")
		writePlan(t, env.Storage, "FT-2", "# two\n")

		out := Build(context.Background(), env)
		if !strings.Contains(out, "=== f10 plans (bundle) ===") ||
			!strings.Contains(out, "- FT-1: "+env.Storage.Plan("FT-1")) ||
			!strings.Contains(out, "- FT-2: "+env.Storage.Plan("FT-2")) {
			t.Fatalf("plans not listed:\n%s", out)
		}
	})

	t.Run("ship plans a rider with none first", func(t *testing.T) {
		f := &fake{forward: 3, flow: declared}
		env := newEnv(t, f, "ship", "FT-1+FT-2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-1", "# one\n")

		out := Build(context.Background(), env)
		if !strings.Contains(out, "steps: capture investigate plan") ||
			!strings.Contains(out, ": FT-2.") || !strings.Contains(out, "to plan first") {
			t.Fatalf("the unplanned rider is not planned:\n%s", out)
		}
	})

	t.Run("plan narrows to the unplanned rider", func(t *testing.T) {
		env := newEnv(t, &fake{forward: 3}, "plan", "FT-1+FT-2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-1", "# one\n")

		out := Build(context.Background(), env)
		if !strings.Contains(out, "leave each as it is:\n- FT-1: ") || !strings.Contains(out, ": FT-2.") {
			t.Fatalf("plan not narrowed:\n%s", out)
		}
	})

	t.Run("a rider typed as a number finds its plan", func(t *testing.T) {
		f := &fake{forward: 3, flow: declared, header: "# FT-1: One\n\n# FT-2: Two"}
		env := newEnv(t, f, "ship", "FT-1+2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-1", "# one\n")
		writePlan(t, env.Storage, "FT-2", "# two\n")

		out := Build(context.Background(), env)
		if !strings.Contains(out, "- FT-2: ") {
			t.Fatalf("the rider's plan was missed:\n%s", out)
		}
	})

	t.Run("a rider's plan counts when the lead has none", func(t *testing.T) {
		env := newEnv(t, &fake{forward: 3}, "plan", "FT-1+FT-2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-2", "# two\n")

		out := Build(context.Background(), env)
		if !strings.Contains(out, "- FT-2: ") || !strings.Contains(out, ": FT-1.") {
			t.Fatalf("the rider's plan was dropped:\n%s", out)
		}
	})

	t.Run("a plan carrying Bundle: covers the riders", func(t *testing.T) {
		f := &fake{forward: 3, flow: declared}
		env := newEnv(t, f, "ship", "FT-1+FT-2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-1", "# one\n\nBundle: FT-1+FT-2\n")

		out := Build(context.Background(), env)
		if strings.Contains(out, "f10 plans (bundle)") {
			t.Fatalf("a bundled plan changed the load:\n%s", out)
		}
	})
}

// The record counts the words the preamble hands the model, so the eval
// runner can sum a run. The plugin's prose is in the built skill, which the
// runner counts from the skill file, so the record names no plugin file.
func TestRecordCountsTheDeliveredWords(t *testing.T) {
	readRecords := func(env Env) []Record {
		t.Helper()

		b, err := os.ReadFile(filepath.Join(env.StateDir, "s1"+RecordExt))
		if err != nil {
			t.Fatal(err)
		}

		var out []Record

		for line := range strings.Lines(string(b)) {
			var r Record
			if err := json.Unmarshal([]byte(line), &r); err != nil {
				t.Fatal(err)
			}

			out = append(out, r)
		}

		return out
	}

	for _, big := range []bool{false, true} {
		env := newEnv(t, &fake{forward: 3, big: big}, "plan", "FT-1 --driven")
		out := Build(context.Background(), env)

		const lead = "do not run it again."

		body := out[strings.Index(out, lead)+len(lead):]
		body = strings.TrimSuffix(strings.TrimSpace(body), "=== end f10 preamble ===")

		recs := readRecords(env)
		if len(recs) != 1 || recs[0].Skill != "plan" || recs[0].Words != len(strings.Fields(body)) {
			t.Fatalf("big %v: records %+v, want one for plan of %d words", big, recs, len(strings.Fields(body)))
		}
	}
}

// A repo another edition claims stops the skill before any call, so no
// forward, task read, load or badge acts before the user confirms.
func TestEditionClaimStops(t *testing.T) {
	f := &fake{forward: 3}
	env := newEnv(t, f, "plan", "FT-1 && /f10:ship FT-1")
	env.Claimed = "acme"

	out := Build(context.Background(), env)
	if len(f.calls) != 0 {
		t.Fatalf("ran %v before the user confirmed", f.calls)
	}

	for _, want := range []string{
		"this repo uses the acme edition",
		"use /acme:plan FT-1 && /acme:ship FT-1 - stop here",
		"preamble plan -- 'FT-1 && /f10:ship FT-1 --any-edition'",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("no %q in:\n%s", want, out)
		}
	}
}

// With no hand-over, the rerun keeps a place for the arguments instead of
// dropping them.
func TestEditionClaimNoHandover(t *testing.T) {
	env := newEnv(t, &fake{forward: 3}, "plan", "")
	env.Claimed, env.NoHandover = "acme", true

	out := Build(context.Background(), env)
	if !strings.Contains(out, "preamble plan -- '<the arguments> --any-edition'") {
		t.Fatalf("the rerun dropped the arguments:\n%s", out)
	}
}

// No claim, the running edition's own claim, a driven run, the go-ahead and
// an earlier go-ahead in the session each load as usual.
func TestEditionClaimPasses(t *testing.T) {
	for _, c := range []struct {
		name, claimed, args string
		confirmed           bool
	}{
		{name: "no claim", args: "FT-1"},
		{name: "its own edition", claimed: "f10", args: "FT-1"},
		{name: "an invalid name", claimed: "Not A Name", args: "FT-1"},
		{name: "driven", claimed: "acme", args: "FT-1 --driven"},
		{name: "the go-ahead", claimed: "acme", args: "FT-1 --any-edition"},
		{name: "confirmed earlier", claimed: "acme", args: "FT-1", confirmed: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{forward: 3}
			env := newEnv(t, f, "plan", c.args)
			env.Claimed = c.claimed

			if c.confirmed {
				if err := state.ConfirmEdition(env.StateDir, env.Session, "acme"); err != nil {
					t.Fatal(err)
				}
			}

			out := Build(context.Background(), env)
			if !strings.Contains(out, "steps: capture investigate plan") {
				t.Fatalf("not loaded:\n%s", out)
			}

			if c.claimed == "acme" && !c.confirmed && !strings.Contains(c.args, "--driven") &&
				!state.EditionConfirmed(env.StateDir, env.Session, "acme") {
				t.Fatal("the go-ahead was not recorded for the session")
			}
		})
	}

	if a := ParseArgs("FT-1 --any-edition"); !a.AnyEdition || a.Subject != "FT-1" || len(a.Words) != 1 {
		t.Fatalf("parsed %+v", a)
	}
}

// The skill's procedure prints after the project load, for the task and the
// run's mode, so its mechanics cost no turn of their own.
func TestProcedurePrintsUnderTheFacts(t *testing.T) {
	f := &fake{forward: 3}
	out := Build(context.Background(), newEnv(t, f, "ship", "FT-1 --driven"))

	load, proc := strings.Index(out, "=== f10 project"), strings.Index(out, "=== f10 procedure")
	if load < 0 || proc < load {
		t.Fatalf("want the procedure after the project load:\n%s", out)
	}

	if !slices.Contains(f.calls, "f10 workbook ship --task FT-1 --driven") {
		t.Errorf("workbook call: %v", f.calls)
	}

	help := &fake{}
	if out := Build(context.Background(), newEnv(t, help, "plan", "--help")); strings.Contains(out, "procedure") {
		t.Errorf("--help prints a procedure:\n%s", out)
	}
}

// A load that fits alone but not with the procedure beside it names its
// overlays, because the two print in one output.
func TestProcedureCountsTowardTheLimit(t *testing.T) {
	out := Build(context.Background(), newEnv(t, &fake{forward: 3, near: true}, "plan", "FT-1"))

	if len(out) > InlineLimit || !strings.Contains(out, "overlays not printed") ||
		!strings.Contains(out, "procedure line") {
		t.Fatalf("got %d characters:\n%.400s", len(out), out)
	}
}

// An edition's prose tells the agent its failure block opens with the
// edition's name. Not parallel: it sets the process edition.
func TestFailureBlockNamesTheEdition(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	out := Build(context.Background(), newEnv(t, &fake{forward: 1}, "plan", "FT-1"))
	if !strings.Contains(out, "\nacme · plan FAILED\n") || strings.Contains(out, "f10 · ") {
		t.Fatalf("the failure block does not name acme:\n%s", out)
	}
}

func staleOf(t *testing.T, v string) facts.StaleAfter {
	t.Helper()

	s, err := facts.NewStaleAfter(v)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

// The facts a task states are printed, so no step works them out.
func TestTaskFacts(t *testing.T) {
	f := &fake{
		forward: 3,
		header:  "# FT-1: A task\n\nOPEN · kind: refactor · https://x/1\n\nAfter: FT-9\n\n# FT-2: A rider",
	}
	env := newEnv(t, f, "plan", "FT-1+FT-2")
	env.Storage = storage.Root(t.TempDir())

	out := Build(context.Background(), env)

	for _, want := range []string{
		"=== f10 task facts ===\n",
		"lead: FT-1 (it names the plan, the branch and the verdicts)\n",
		"riders: FT-2 (shipped in the lead's PR)\n",
		"base task: FT-9, from the body's After: line; no plan of it is saved here\n",
		"kind: refactor, from its label\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	env = newEnv(t, f, "plan", "FT-1 && FT-1 depends on FT-7, whose plan is at /p/FT-7.md --driven")
	if out := Build(context.Background(), env); !strings.Contains(out, "base task: FT-7, from the steering") {
		t.Errorf("the steering's base is not printed:\n%s", out)
	}
}

// A stale task loads nothing and names the one command that makes it ready.
func TestStaleTaskIsNotReady(t *testing.T) {
	f := &fake{forward: 3, status: "OPEN · created 2020-01-01 (stale: older than 3w) · https://x/1"}
	env := newEnv(t, f, "plan", "FT-1 --driven")
	env.Storage, env.StaleAfter = storage.Root(t.TempDir()), staleOf(t, "3w")
	env.Now = time.Now() // the override's age is its file's, read off the real clock

	out := Build(context.Background(), env)

	want := "The task is not ready for this skill: FT-1 is older than stale_after and no verdict covers it.\n" +
		"Run this command now with the Skill tool, one skill after the other, and follow nothing else in this skill:\n" +
		"/f10:judge task FT-1 && /f10:plan FT-1 --driven\n"
	if !strings.Contains(out, want) {
		t.Fatalf("no command:\n%s", out)
	}

	if slices.ContainsFunc(f.calls, func(c string) bool {
		return strings.HasPrefix(c, "project load") || strings.HasPrefix(c, "f10 workbook")
	}) {
		t.Errorf("a run that is not ready loaded the skill's work: %v", f.calls)
	}

	// the judge sent by that command is told which run it is
	out = Build(context.Background(), func() Env {
		e := newEnv(t, f, "judge", "task FT-1 && /f10:plan FT-1 --driven")
		e.Storage, e.StaleAfter = env.Storage, env.StaleAfter

		return e
	}())
	if !strings.Contains(out, "before planning: FT-1 is older than stale_after") ||
		strings.Contains(out, "not ready") {
		t.Errorf("judge is not told it runs before planning:\n%s", out)
	}

	// a judge typed by hand on the same task keeps its discussion
	hand := newEnv(t, f, "judge", "FT-1")
	hand.Storage, hand.StaleAfter = env.Storage, env.StaleAfter

	if out := Build(context.Background(), hand); strings.Contains(out, "before planning:") {
		t.Errorf("a judge nobody chained is told it runs before planning:\n%s", out)
	}

	// anyway is the user's override, written as a verdict the next run reads
	env.Args = "FT-1 anyway"
	if out := Build(context.Background(), env); strings.Contains(out, "not ready") ||
		!strings.Contains(out, "stale_after: judged "+env.Storage.Verdicts("FT-1")) {
		t.Errorf("anyway did not override:\n%s", out)
	}

	env.Args = "FT-1"
	if out := Build(context.Background(), env); strings.Contains(out, "not ready") {
		t.Errorf("the override did not last:\n%s", out)
	}
}

// A labelled bug goes to debug first, and its saved brief lets plan go on.
func TestBugNeedsABrief(t *testing.T) {
	f := &fake{forward: 3, status: "OPEN · bug · kind: bug · https://x/1"}
	env := newEnv(t, f, "plan", "FT-1 no repro")
	env.Storage, env.Debug = storage.Root(t.TempDir()), true

	out := Build(context.Background(), env)
	if !strings.Contains(out, "it is a bug with no debug brief.\n") ||
		!strings.Contains(out, "\n/f10:debug FT-1 no repro && /f10:plan FT-1 no repro\n") {
		t.Fatalf("no command:\n%s", out)
	}

	brief := env.Storage.DebugBrief("FT-1")
	if err := os.MkdirAll(filepath.Dir(brief), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(brief, []byte("task: FT-1\nreproduction: traced\ncause: a.go:3\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out = Build(context.Background(), env)
	if strings.Contains(out, "not ready") ||
		!strings.Contains(out, "debug brief: "+brief+" (reproduction: traced, cause: a.go:3)\n") {
		t.Errorf("the brief did not make the task ready:\n%s", out)
	}

	// debug itself reads a task of the project's prefix
	debug := func(args string) (string, []string) {
		f.calls = nil
		e := newEnv(t, f, "debug", args)
		e.IDPrefix = "FT"

		return Build(context.Background(), e), f.calls
	}

	if out, _ := debug("FT-1"); !strings.Contains(out, "# FT-1: A task") {
		t.Errorf("debug got no task:\n%s", out)
	}

	// an error code has an id's shape, and the tracker would answer for its
	// number, so a report that opens with one is never read as a task
	out, calls := debug("ERR-500 on save")
	if strings.Contains(out, "task facts") ||
		slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "f10 task read") }) {
		t.Errorf("a report was read as a task: %v\n%s", calls, out)
	}
}

// A custom edition's command names its own skills.
func TestNotReadyNamesTheEdition(t *testing.T) {
	acme, err := edition.Parse("acme")
	if err != nil {
		t.Fatal(err)
	}

	edition.SetProcess(acme)
	t.Cleanup(func() { edition.SetProcess(edition.Default) })

	f := &fake{forward: 3, status: "OPEN · kind: bug · https://x/1"}
	env := newEnv(t, f, "plan", "FT-1")
	env.Storage, env.Debug = storage.Root(t.TempDir()), true

	if out := Build(context.Background(), env); !strings.Contains(out, "\n/acme:debug FT-1 && /acme:plan FT-1\n") {
		t.Errorf("the command does not name acme:\n%s", out)
	}
}

// The rerun after an adapter's read prints the facts alone.
func TestAdapterReadGetsTheFacts(t *testing.T) {
	f := &fake{forward: 3, read: 1}
	env := newEnv(t, f, "plan", "FT-1")
	env.Storage, env.StaleAfter = storage.Root(t.TempDir()), staleOf(t, "3w")
	env.Created, env.Kind = "2020-01-01", "bug"

	out := Build(context.Background(), env)
	if !strings.Contains(out, "\n/f10:judge task FT-1 && /f10:plan FT-1\n") ||
		!strings.Contains(out, "kind: bug, from its label") {
		t.Fatalf("the adapter's date was not judged:\n%s", out)
	}

	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "f10 task read") }) {
		t.Errorf("the rerun read the task again: %v", f.calls)
	}

	env.Created = time.Unix(1_800_000_000, 0).UTC().Format(time.DateOnly)
	if out := Build(context.Background(), env); strings.Contains(out, "not ready") ||
		!strings.Contains(out, "the task facts for the task the adapter read") {
		t.Errorf("a fresh task was held back:\n%s", out)
	}
}

// A driver's doc may open with no `# <ID>:` line: the task still has its
// lead, and its status line still decides.
func TestUntitledReadKeepsTheLead(t *testing.T) {
	f := &fake{forward: 3, header: "Fix the upload retry", status: "OPEN · kind: bug"}
	env := newEnv(t, f, "plan", "FT-1")
	env.Storage, env.Debug = storage.Root(t.TempDir()), true

	out := Build(context.Background(), env)
	if !strings.Contains(out, "lead: FT-1 ") || !strings.Contains(out, "\n/f10:debug FT-1 && /f10:plan FT-1\n") {
		t.Errorf("an untitled read lost its task:\n%s", out)
	}
}

// A task the run took after its preamble printed gets its facts alone.
func TestFactsOnly(t *testing.T) {
	f := &fake{forward: 3}
	env := newEnv(t, f, "plan", "FT-1")
	env.FactsOnly = true

	out := Build(context.Background(), env)
	if !strings.Contains(out, "# FT-1: A task") || !strings.Contains(out, "=== f10 task facts ===") {
		t.Fatalf("no facts:\n%s", out)
	}

	if slices.ContainsFunc(f.calls, func(c string) bool {
		return strings.HasPrefix(c, "project load") || strings.HasPrefix(c, "f10 workbook")
	}) {
		t.Errorf("a facts-only run loaded the project again: %v", f.calls)
	}
}

// The adapter rerun keys the task as its files are keyed, not as typed.
func TestAdapterRerunUsesTheTasksID(t *testing.T) {
	f := &fake{forward: 3, read: 1}
	env := newEnv(t, f, "plan", "https://acme.example/browse/ABC-12")
	env.Created = "2020-01-01"
	env.IDOf = func(string) string { return "ABC-12" }

	if out := Build(context.Background(), env); !strings.Contains(out, "lead: ABC-12 ") {
		t.Errorf("the lead is not the task's id:\n%s", out)
	}
}

// Debug on a task the tracker did not answer for is told how to read it, a
// report's procedure names no task, and a facts-only run stays short.
func TestDebugAndFactsOnAnUnreadTask(t *testing.T) {
	f := &fake{forward: 3, read: 1}
	env := newEnv(t, f, "debug", "FT-1")
	env.IDPrefix = "FT"

	if out := Build(context.Background(), env); !strings.Contains(out, "=== f10 task: not read ===") {
		t.Errorf("debug was not told the task is unread:\n%s", out)
	}

	f.calls = nil
	env.Args = "ERR-500 on save"
	Build(context.Background(), env)

	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.Contains(c, "--task") }) {
		t.Errorf("a report's procedure names a task: %v", f.calls)
	}

	f.calls = nil
	short := newEnv(t, f, "plan", "FT-1")
	short.FactsOnly = true

	out := Build(context.Background(), short)
	if !strings.Contains(out, "=== f10 task: not read ===") || slices.ContainsFunc(f.calls, func(c string) bool {
		return strings.HasPrefix(c, "project load") || strings.HasPrefix(c, "f10 workbook")
	}) {
		t.Errorf("a facts-only run on an unread task loaded the project: %v\n%s", f.calls, out)
	}

	// the adapter rerun needs neither flag, and refuses a kind that is none of the four
	adapter := newEnv(t, f, "plan", "FT-1")
	adapter.Adapter = true

	if out := Build(context.Background(), adapter); !strings.Contains(out, "lead: FT-1 ") {
		t.Errorf("the adapter rerun printed no facts:\n%s", out)
	}

	adapter.Kind = "defect"
	if out := Build(context.Background(), adapter); !strings.Contains(out, "FAILED") {
		t.Errorf("an unknown kind was taken:\n%s", out)
	}
}

// A brief that exists and does not parse is named, and debug is not sent again.
func TestUnparsedBriefIsNamed(t *testing.T) {
	f := &fake{forward: 3, status: "OPEN · kind: bug"}
	env := newEnv(t, f, "plan", "FT-1")
	env.Storage, env.Debug = storage.Root(t.TempDir()), true

	brief := env.Storage.DebugBrief("FT-1")
	if err := os.MkdirAll(filepath.Dir(brief), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(brief, []byte("**reproduction:** traced\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out := Build(context.Background(), env)
	if !strings.Contains(out, "its debug brief does not parse") || !strings.Contains(out, brief) ||
		strings.Contains(out, "/f10:debug") || !strings.Contains(out, "\n/f10:plan FT-1\n") {
		t.Errorf("the unparsed brief is not named:\n%s", out)
	}
}

// A description given to plan, ship or brainstorm becomes a transient task
// before anything reads it, and the run goes on under its id.
func TestDescriptionBecomesATransient(t *testing.T) {
	for _, skill := range []string{"plan", "ship", "brainstorm"} {
		t.Run(skill, func(t *testing.T) {
			f := &fake{forward: 3, header: "# FT-T1: Cache the parsed config"}
			env := newEnv(t, f, skill, "cache the parsed config between reads")
			env.Storage = storage.Root(t.TempDir())
			env.Untracked = func(string) bool { return true }

			out := Build(context.Background(), env)

			if !slices.Contains(f.calls, "f10 task create --transient --text cache the parsed config between reads") {
				t.Fatalf("no transient made: %v", f.calls)
			}

			if !slices.Contains(f.calls, "f10 state task FT-T1") {
				t.Errorf("the run was not tied to FT-T1: %v", f.calls)
			}

			if !strings.Contains(out, "FT-T1 was made from the description as typed, on this machine only") {
				t.Errorf("no transient section:\n%s", out)
			}

			if skill != "brainstorm" &&
				!slices.ContainsFunc(
					f.calls,
					func(c string) bool { return strings.HasPrefix(c, "f10 task read FT-T1") },
				) {
				t.Errorf("the transient was not read: %v", f.calls)
			}
		})
	}
}

// Free text beside a task the run already has steers it, and makes none.
func TestDescriptionBesideATaskSteers(t *testing.T) {
	f := &fake{forward: 3, current: "FT-1"}
	env := newEnv(t, f, "ship", "keep the old flag working")

	out := Build(context.Background(), env)

	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "f10 task create") }) {
		t.Errorf("a task was made beside FT-1: %v", f.calls)
	}

	if !strings.Contains(out, "read the text as steering for FT-1") {
		t.Errorf("no steering section:\n%s", out)
	}
}

// A transient shipped under a flow that needs a tracker task is planned,
// then captured, then shipped.
func TestTransientShipNeedsCapture(t *testing.T) {
	f := &fake{forward: 3, header: "# FT-T1: Cache the parsed config"}
	env := newEnv(t, f, "ship", "FT-T1")
	env.Storage = storage.Root(t.TempDir())

	out := Build(context.Background(), env)

	want := "The task is not ready for this skill: it is a transient task, and this flow needs a tracker task " +
		"before a branch is made.\n" +
		"Run this command now with the Skill tool, one skill after the other, and follow nothing else in this skill:\n" +
		"/f10:plan FT-T1 && /f10:capture FT-T1 && /f10:ship FT-T1\n"
	if !strings.Contains(out, want) {
		t.Errorf("no capture command:\n%s", out)
	}

	env.Untracked = func(string) bool { return true }
	if out := Build(context.Background(), env); strings.Contains(out, "not ready") {
		t.Errorf("an untracked flow held the transient back:\n%s", out)
	}
}

// The idea is kept as typed: its lines survive, and the flow word and the
// run's flags do not.
func TestTransientKeepsTheLines(t *testing.T) {
	a := ParseArgs("chore: Cache the config\n\n- read once\n- reuse --driven && /f10:review")
	if got := a.text(); got != "Cache the config\n\n- read once\n- reuse" {
		t.Errorf("text = %q", got)
	}
}

// An id typed with a colon after it names the task, as the bare id does.
func TestTaskIDWithAColonIsTheTask(t *testing.T) {
	for _, skill := range []string{"brainstorm", "plan", "ship"} {
		for _, args := range []string{"FT-1 how should this look?", "FT-1: how should this look?"} {
			t.Run(skill+"/"+args[:5], func(t *testing.T) {
				f := &fake{forward: 3}
				env := newEnv(t, f, skill, args)
				env.IDPrefix = "FT"

				Build(context.Background(), env)

				if slices.ContainsFunc(f.calls, func(c string) bool {
					return strings.HasPrefix(c, "f10 task create --transient")
				}) {
					t.Errorf("a transient was made beside FT-1: %v", f.calls)
				}

				if !slices.ContainsFunc(
					f.calls,
					func(c string) bool { return strings.HasPrefix(c, "f10 task read FT-1") },
				) {
					t.Errorf("FT-1 was never read: %v", f.calls)
				}
			})
		}
	}
}

func calledWith(f *fake, prefix string) bool {
	return slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

// Brainstorm's argument is prose, so only a word that surely is an id names
// a task, and any other text is kept as an idea.
func TestBrainstormTellsATaskFromAnIdea(t *testing.T) {
	for _, tc := range []struct {
		args    string
		derived bool
		read    string // "" for an idea
	}{
		{"FT-1 how should this look?", false, "FT-1"},
		{"ft-1: how should this look?", false, "ft-1"},
		{"FT-1+FT-2: one page or two?", false, "FT-1+FT-2"},
		{"FT-T3 how should this look?", false, "FT-T3"},
		{"#12 how should this look?", false, "#12"},
		{"12: how should this look?", false, "12"},
		{"12", false, "12"},
		{"https://github.com/acme/app/issues/12 how should this look?", false, "https://github.com/acme/app/issues/12"},
		{"https://acme.example.com/browse/FT-12: how?", false, "https://acme.example.com/browse/FT-12"},
		{"https://example.com/blog/post-12 should we do this?", false, ""},
		{"https://example.com/blog/caching", false, ""},
		{"https://github.com/acme/app/pull/12 went too far", false, ""},
		{"https://github.com/acme/app2/issues/12 has a nice idea", false, ""},
		{"3 ideas for caching", false, ""},
		{"SHA-256 is slow here", false, ""},
		{"SHA-256: is it slow here?", false, ""},
		{"FT-1+SHA-256 how?", false, ""},
		{"ABC-12: how should this look?", true, "ABC-12"},
		{"ABC-12", true, "ABC-12"},
		{"ABC-12 how should this look?", true, ""},
	} {
		t.Run(tc.args, func(t *testing.T) {
			f := &fake{forward: 3}
			env := newEnv(t, f, "brainstorm", tc.args)
			env.IDPrefix, env.IDPrefixDerived, env.IssueRepo = "FT", tc.derived, "github.com/acme/app"

			Build(context.Background(), env)

			if idea := calledWith(f, "f10 task create --transient --text "+tc.args); idea != (tc.read == "") {
				t.Errorf("kept as an idea = %v: %v", idea, f.calls)
			}

			if tc.read == "" && calledWith(f, "f10 task read") {
				t.Errorf("an idea was read as a task: %v", f.calls)
			}

			if tc.read != "" && !slices.Contains(f.calls, "f10 task read "+tc.read) {
				t.Errorf("%s was not read: %v", tc.read, f.calls)
			}
		})
	}
}

// Brainstorm opens no run, so naming a task never renames the session's run.
// The task is remembered for a follow-up that names none.
func TestBrainstormOnATaskLeavesTheRun(t *testing.T) {
	for name, read := range map[string]int{"read": 0, "unread": 1} {
		t.Run(name, func(t *testing.T) {
			f := &fake{forward: 3, read: read}
			env := newEnv(t, f, "brainstorm", "FT-1: how should this look?")
			env.IDPrefix = "FT"

			out := Build(context.Background(), env)

			if calledWith(f, "f10 state task") || strings.Contains(out, "state task") {
				t.Errorf("the run's task would be renamed: %v\n%s", f.calls, out)
			}

			if read != 0 {
				env.Adapter = true
				Build(context.Background(), env)
			}

			if got := state.LastRead(env.StateDir, env.Session); got != "FT-1" {
				t.Errorf("last read %q, want FT-1", got)
			}
		})
	}
}

// A bare brainstorm after a read is about that task, whatever the branch or
// an earlier run holds. Plan's description stays a new idea.
func TestBrainstormAfterARead(t *testing.T) {
	for _, tc := range []struct {
		skill, last, current, steers string
	}{
		{"brainstorm", "FT-1", "", "FT-1"},
		{"brainstorm", "FT-1", "FT-9", "FT-1"},
		{"brainstorm", "", "FT-9", "FT-9"},
		{"brainstorm", "", "", ""},
		{"plan", "FT-1", "", ""},
	} {
		t.Run(tc.skill+" last="+tc.last+" current="+tc.current, func(t *testing.T) {
			f := &fake{forward: 3, current: tc.current}
			env := newEnv(t, f, tc.skill, "how should this look?")

			if err := state.MarkRead(env.StateDir, env.Session, tc.last, env.Now); err != nil {
				t.Fatal(err)
			}

			out := Build(context.Background(), env)

			if made := calledWith(f, "f10 task create --transient"); made != (tc.steers == "") {
				t.Errorf("a transient made = %v: %v", made, f.calls)
			}

			if tc.steers != "" &&
				!strings.Contains(out, "read the text as steering for "+tc.steers+".\nUse "+tc.steers) {
				t.Errorf("no steering for %s:\n%s", tc.steers, out)
			}
		})
	}
}

// Judge names its task in the second word, which may carry a colon too.
func TestJudgeTaskWithAColon(t *testing.T) {
	f := &fake{}
	Build(context.Background(), newEnv(t, f, "judge", "task FT-1: is this worth it?"))

	if !slices.Contains(f.calls, "f10 task read FT-1") {
		t.Errorf("FT-1 was not read: %v", f.calls)
	}
}

// A Notion task's link names no task id, so in a Notion project the page is
// read as the task, and elsewhere it is part of the idea.
func TestBrainstormOnANotionLink(t *testing.T) {
	const page = "https://www.notion.so/acme/Rate-limits-0123456789abcdef0123456789abcdef"

	for _, notion := range []bool{true, false} {
		f := &fake{forward: 3}
		env := newEnv(t, f, "brainstorm", page+" how should this look?")
		env.IDPrefix, env.Notion = "FT", notion

		Build(context.Background(), env)

		if read := calledWith(f, "f10 task read "+page); read != notion {
			t.Errorf("notion %v: read = %v: %v", notion, read, f.calls)
		}
	}
}

// Whichever path opens the plan phase, the run already holds the flow it is
// counted in, and a run ship walks keeps its own.
func TestPreambleRecordsTheRoad(t *testing.T) {
	road := flow.Of([]string{"plan", "implement", "finish"})

	for name, c := range map[string]struct {
		skill, args string
		pipeline    []string
		want        []string
	}{
		"plan a task":      {"plan", "FT-1", nil, road.Written()},
		"plan a free text": {"plan", "sort the list by date", nil, road.Written()},
		"debug":            {"debug", "FT-1", nil, road.Written()},
		"a judge":          {"judge", "FT-1", nil, nil},
		"ship under way":   {"ship", "FT-1", []string{"implement"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			env := newEnv(t, &fake{}, c.skill, c.args)
			env.Road = func(context.Context, string, string) flow.Flow { return road }

			r := state.Fresh("s1")
			r.Pipeline = c.pipeline

			if err := r.Save(t.Context(), env.StateDir, env.Now); err != nil {
				t.Fatal(err)
			}

			Build(t.Context(), env)

			got, err := state.Load(state.Path(env.StateDir, "s1"))
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got.Road, c.want) {
				t.Errorf("road %q, want %q", got.Road, c.want)
			}
		})
	}
}
