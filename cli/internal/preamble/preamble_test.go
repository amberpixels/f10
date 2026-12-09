package preamble

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// fake answers the preamble's commands by their last path element and verb.
type fake struct {
	calls   []string
	forward int
	read    int
	flow    string
	big     bool
	header  string // the task read's first line, else FT-1's
}

func (f *fake) run(_ context.Context, _, name string, args ...string) (string, int, error) {
	call := filepath.Base(name) + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call)

	switch {
	case strings.HasPrefix(call, "f10 forward"):
		return "task: FT-1\nworkspace: w\nsent: x\n", f.forward, nil
	case strings.HasPrefix(call, "f10 task read"):
		header := f.header
		if header == "" {
			header = "# FT-1: A task"
		}

		return header + "\n\nOPEN · https://example.com/issues/1\n", f.read, nil
	case strings.HasPrefix(call, "f10 flow"):
		return f.flow, 0, nil
	case strings.HasPrefix(call, "f10-load-conventions.sh"):
		if f.big {
			return strings.Repeat("conventions line\n", 3000), 0, nil
		}

		return "=== f10 conventions (static) ===\ncarries: context voice\n", 0, nil
	case strings.HasPrefix(call, "f10 help"):
		return "f10 commands\n", 0, nil
	case strings.HasPrefix(call, "f10-load-project.sh"):
		return "=== f10 project === steps: " + strings.Join(args, " ") + "\n", 0, nil
	}

	return "", 0, nil
}

func newEnv(t *testing.T, f *fake, skill, args string) Env {
	t.Helper()

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "modes"), 0o750); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"driven", "paced"} {
		body := []byte("# Mode · " + mode + "\n")
		if err := os.WriteFile(filepath.Join(root, "modes", mode+".md"), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return Env{
		Root: root, Self: "/x/f10", Cwd: t.TempDir(), StateDir: t.TempDir(), Session: "s1",
		Skill: skill, Args: args, Now: time.Unix(1_800_000_000, 0), Run: f.run,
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

	if a := ParseArgs("plans/FT-5.md"); !a.PlanFile() || a.TaskIDs() != nil || a.freeText() {
		t.Fatalf("a plan file read as %+v", a)
	}
}

func TestForwardedTaskStops(t *testing.T) {
	f := &fake{forward: 0}
	out := Build(context.Background(), newEnv(t, f, "ship", "FT-1"))

	if !strings.Contains(out, "then stop") || !strings.Contains(out, "sent: x") {
		t.Fatalf("no forward report:\n%s", out)
	}

	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "f10-load") }) {
		t.Fatalf("loaded after a forward: %v", f.calls)
	}
}

func TestForwardFailureIsAFailureBlock(t *testing.T) {
	out := Build(context.Background(), newEnv(t, &fake{forward: 1}, "plan", "FT-1"))
	if !strings.Contains(out, "f10 · plan FAILED") || !strings.Contains(out, "f10 forward FT-1") {
		t.Fatalf("no failure block:\n%s", out)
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

// A url subject is recorded, and its plan looked up, by the id the read
// prints, not by the url.
func TestTaskIDComesFromTheRead(t *testing.T) {
	f := &fake{forward: 3, header: "# FT-9: Nine", flow: "pace  medium\nplan\nimplement\npr\n"}
	env := newEnv(t, f, "ship", "https://github.com/o/r/issues/9")

	env.Storage = storage.Root(t.TempDir())
	writePlan(t, env.Storage, "FT-9", "# nine\n")

	Build(context.Background(), env)

	if !slices.Contains(f.calls, "f10 state task FT-9 https://example.com/issues/1") {
		t.Errorf("calls %v, want the task recorded as FT-9", f.calls)
	}

	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.Contains(c, "investigate") }) {
		t.Errorf("a saved plan was missed: %v", f.calls)
	}
}

// A tracker the binary cannot read is the fetch adapter's to read, so the
// loads still run and the model is told to fetch.
func TestUnreadTaskFallsBackToTheFetchStep(t *testing.T) {
	env := newEnv(t, &fake{forward: 3, read: 1}, "plan", "FT-1")

	out := Build(context.Background(), env)
	if strings.Contains(out, "FAILED") || !strings.Contains(out, "fetch step's point 1 yourself") ||
		!strings.Contains(out, "steps: fetch investigate plan") {
		t.Fatalf("no fallback:\n%s", out)
	}
}

func TestBundleIsReadWhole(t *testing.T) {
	f := &fake{forward: 3}
	Build(context.Background(), newEnv(t, f, "ship", "FT-1+FT-2 --driven"))

	if !slices.Contains(f.calls, "f10 task read FT-1+FT-2") {
		t.Fatalf("calls %v, want the bundle read whole", f.calls)
	}
}

// The marker is written only once the text carrying the conventions is out,
// so a failed parts write leaves the next skill to load them.
func TestMarkerFollowsDelivery(t *testing.T) {
	env := newEnv(t, &fake{forward: 3, big: true}, "plan", "FT-1")

	// a directory where the first part goes fails the parts, while the marker could be written
	block := filepath.Join(env.StateDir, "s1.preamble.1.md")
	if err := os.MkdirAll(filepath.Join(block, "keep"), 0o750); err != nil {
		t.Fatal(err)
	}

	if out := Build(context.Background(), env); !strings.Contains(out, "could not be written") {
		t.Fatalf("the parts were written:\n%s", out)
	}

	if _, err := os.Stat(filepath.Join(env.StateDir, "s1.conventions")); err == nil {
		t.Fatal("marker written although the parts were not")
	}
}

// Every skill that carries the preamble line has an entry in Loads, so its
// first load is never empty.
func TestEverySkillWithThePreambleLoads(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}

	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		name := filepath.Base(filepath.Dir(f))
		if strings.Contains(string(b), "preamble --root") && len(Loads[name]) == 0 {
			t.Errorf("skills/%s/SKILL.md runs the preamble, which has no Loads entry for it", name)
		}
	}
}

func TestPlanLoadsEverythingOnce(t *testing.T) {
	f := &fake{forward: 3}
	env := newEnv(t, f, "plan", "FT-1 --driven")
	out := Build(context.Background(), env)

	for _, want := range []string{
		"f10 conventions (static)", "f10 commands", "# Mode · driven", "OPEN · https://example.com/issues/1",
		"steps: fetch investigate plan", "end f10 preamble",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	if !slices.Contains(f.calls, "f10 state task FT-1 https://example.com/issues/1") ||
		!slices.Contains(f.calls, "f10 state set plan running") {
		t.Errorf("badge calls %v", f.calls)
	}

	// the chained skill finds the marker and skips the conventions
	f2 := &fake{forward: 3}
	env.Run, env.Skill = f2.run, "ship"

	if out := Build(context.Background(), env); strings.Contains(out, "conventions (static)") {
		t.Errorf("conventions loaded twice:\n%s", out)
	}
}

// --paced loads its mode for explain alone, and never reads as the subject.
func TestPacedLoadsItsModeForExplain(t *testing.T) {
	if a := ParseArgs("--paced steps/explain.md"); !a.Paced || a.Subject != "steps/explain.md" {
		t.Fatalf("parsed %+v", a)
	}

	for _, c := range []struct {
		skill, args string
		want        bool
	}{
		{"explain", "--paced grace period", true},
		{"explain", "grace period", false},
		{"review", "--paced", false},
	} {
		out := Build(context.Background(), newEnv(t, &fake{}, c.skill, c.args))
		if got := strings.Contains(out, "# Mode · paced"); got != c.want {
			t.Errorf("/f10:%s %s loaded the paced mode: %v, want %v\n%s", c.skill, c.args, got, c.want, out)
		}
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

func TestShipPreloadsUpToFirstPR(t *testing.T) {
	f := &fake{flow: "pace          medium (default)\nplan\njudge\nimplement\npr\nreview:local\ncleanup\npr\nfinish\n"}
	env := newEnv(t, f, "ship", "FT-1")
	env.Storage = storage.Root(t.TempDir())
	writePlan(t, env.Storage, "FT-1", "# one\n")

	got := StepsFor(context.Background(), env, ParseArgs(env.Args))
	if want := []string{"fetch", "judge", "implement", "catchup", "pr", "handoff"}; !slices.Equal(got, want) {
		t.Fatalf("steps %v, want %v", got, want)
	}

	env.Storage = storage.Root(t.TempDir())
	if got := StepsFor(context.Background(), env, ParseArgs(env.Args)); got[1] != "investigate" {
		t.Fatalf("no plan: steps %v", got)
	}

	env.FlowByArea = true
	if got := StepsFor(context.Background(), env, ParseArgs(env.Args)); len(got) != 3 {
		t.Fatalf("flow_by_area: steps %v", got)
	}

	env.FlowByArea = false
	if got := StepsFor(context.Background(), env, ParseArgs("plans/FT-1.md")); got[0] != "judge" {
		t.Fatalf("plan file: steps %v, want the flow alone", got)
	}
}

func TestLongTextGoesToParts(t *testing.T) {
	env := newEnv(t, &fake{forward: 3, big: true}, "plan", "FT-1")
	out := Build(context.Background(), env)

	paths := regexp.MustCompile(`(?m)^- (/.+\.md)$`).FindAllStringSubmatch(out, -1)
	if len(paths) < 2 {
		t.Fatalf("no parts listed:\n%s", out)
	}

	var whole strings.Builder

	for _, p := range paths {
		b, err := os.ReadFile(p[1])
		if err != nil {
			t.Fatal(err)
		}

		if len(b) > PartLimit {
			t.Errorf("%s is %d characters", p[1], len(b))
		}

		whole.Write(b)
	}

	if !strings.Contains(whole.String(), "steps: fetch investigate plan") || len(out) > InlineLimit {
		t.Fatalf("parts lost the load, or the header is too long")
	}
}

// Loads must name what each skill's Run block loads, so the preamble and the
// skill's own text cannot drift.
func TestLoadsMatchSkills(t *testing.T) {
	loadRe := regexp.MustCompile("f10-load-project\\.sh((?: [a-z][a-z-]*)+)`")

	for skill, steps := range Loads {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "skills", skill, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}

		var named []string
		for _, m := range loadRe.FindAllStringSubmatch(string(b), -1) {
			named = append(named, strings.Fields(m[1])...)
		}

		for _, s := range steps {
			if !slices.Contains(named, s) {
				t.Errorf("%s: the preamble loads %s, which skills/%s/SKILL.md never names in a load", skill, s, skill)
			}
		}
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
	flow := "pace  medium\nplan\njudge\nimplement\npr\n"

	t.Run("ship builds every plan", func(t *testing.T) {
		f := &fake{forward: 3, flow: flow}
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

		if strings.Contains(out, "investigate") {
			t.Errorf("a planned bundle loads investigate:\n%s", out)
		}
	})

	t.Run("ship plans a rider with none first", func(t *testing.T) {
		f := &fake{forward: 3, flow: flow}
		env := newEnv(t, f, "ship", "FT-1+FT-2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-1", "# one\n")

		out := Build(context.Background(), env)
		if !strings.Contains(out, "steps: fetch investigate plan") ||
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
		f := &fake{forward: 3, flow: flow, header: "# FT-1: One\n\n# FT-2: Two"}
		env := newEnv(t, f, "ship", "FT-1+2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-1", "# one\n")
		writePlan(t, env.Storage, "FT-2", "# two\n")

		out := Build(context.Background(), env)
		if !strings.Contains(out, "- FT-2: ") || strings.Contains(out, "investigate") {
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
		f := &fake{forward: 3, flow: flow}
		env := newEnv(t, f, "ship", "FT-1+FT-2 --driven")
		env.Storage = storage.Root(t.TempDir())
		writePlan(t, env.Storage, "FT-1", "# one\n\nBundle: FT-1+FT-2\n")

		out := Build(context.Background(), env)
		if strings.Contains(out, "f10 plans (bundle)") || strings.Contains(out, "investigate") {
			t.Fatalf("a bundled plan changed the load:\n%s", out)
		}
	})
}

// The record counts the words the model is handed, inline or in parts, and
// names the plugin files they came from, so the eval runner can sum a run.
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

	env := newEnv(t, &fake{forward: 3}, "plan", "FT-1 --driven")
	if err := os.MkdirAll(filepath.Join(env.Root, "steps"), 0o750); err != nil {
		t.Fatal(err)
	}

	for _, s := range []string{"fetch", "plan"} {
		if err := os.WriteFile(filepath.Join(env.Root, "steps", s+".md"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	out := Build(context.Background(), env)
	body := out[strings.Index(out, "do not run these loads again.")+len("do not run these loads again."):]
	body = strings.TrimSuffix(strings.TrimSpace(body), "=== end f10 preamble ===")

	recs := readRecords(env)
	if len(recs) != 1 || recs[0].Skill != "plan" || recs[0].Words != len(strings.Fields(body)) {
		t.Fatalf("records %+v, want one for plan of %d words", recs, len(strings.Fields(body)))
	}

	// investigate has no steps/ file here, so it names none
	want := []string{
		"conventions/context.md",
		"conventions/voice.md",
		"modes/driven.md",
		"steps/fetch.md",
		"steps/plan.md",
	}
	if !slices.Equal(recs[0].Files, want) {
		t.Errorf("files %v, want %v", recs[0].Files, want)
	}

	big := newEnv(t, &fake{forward: 3, big: true}, "plan", "FT-1")
	out = Build(context.Background(), big)

	var parts int

	for _, p := range regexp.MustCompile(`(?m)^- (/.+\.md)$`).FindAllStringSubmatch(out, -1) {
		b, err := os.ReadFile(p[1])
		if err != nil {
			t.Fatal(err)
		}

		parts += len(strings.Fields(string(b)))
	}

	if recs := readRecords(big); len(recs) != 1 || recs[0].Words != parts {
		t.Errorf("records %+v, want the parts' %d words", recs, parts)
	}
}
