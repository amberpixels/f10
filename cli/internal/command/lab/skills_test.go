package lab

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/lab"
	"github.com/amberpixels/f10/cli/internal/skilldiff"
)

const preambleBang = "!`\"${CLAUDE_PLUGIN_ROOT}/bin/f10\" preamble --root \"${CLAUDE_PLUGIN_ROOT}\" plan`\n"

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeRun answers the release's preamble with a long load spilled to a part
// file, the build's with its facts alone, and records each call's env.
type fakeRun struct {
	mu   sync.Mutex
	envs map[string][]string
}

func (f *fakeRun) run(_ context.Context, _ string, env []string, name string, args ...string) (string, int, error) {
	f.mu.Lock()
	f.envs[strings.Join(append([]string{filepath.Base(filepath.Dir(filepath.Dir(name)))}, args...), " ")] = env
	f.mu.Unlock()

	stateDir := ""

	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "F10_STATE_DIR="); ok {
			stateDir = v
		}
	}

	switch {
	case args[0] == "flow":
		return "pace: medium\nplan\nimplement\npr\nreview:local\nfinish\n", 0, nil
	case args[0] == "help":
		return "f10 init - register\n", 0, nil
	case strings.Contains(name, "/old/"):
		part := filepath.Join(stateDir, "lab-skills.preamble.1.md")
		if err := os.MkdirAll(stateDir, 0o750); err != nil {
			return "", -1, err
		}

		load := "=== f10 conventions (static) ===\n--- voice ---\n# Voice\n=== end f10 conventions ===\n" +
			"=== f10 command reference (f10 help --agent) ===\nf10 init - register\n" +
			"=== f10 project @ /w ===\n--- step: fetch (generic) ---\n# Fetch\n--- step: plan (generic) ---\n# Plan\n" +
			"layering: single\n=== end f10 project ===\n"
		if err := os.WriteFile(part, []byte(load), 0o600); err != nil {
			return "", -1, err
		}

		return "=== f10 preamble: /f10:plan ===\npreamble: the loaded text is in 1 files.\n- " + part +
			"\n=== end f10 preamble ===\n", 0, nil
	default:
		return "=== f10 preamble: /f10:plan ===\n=== f10 project @ /w ===\nfacts\n=== end f10 project ===\n" +
			"=== end f10 preamble ===\n", 0, nil
	}
}

// The build dropped steps/fetch.md from plan's include list while the source
// still holds it, so plan's row fails on it and the run folder holds it on
// the release's side only.
// A skill that runs no preamble and a step loaded on demand line up.
func TestCollectDroppedInclude(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	oldRoot, newRoot := filepath.Join(dir, "old"), filepath.Join(dir, "new")

	// the checkout still holds the step, so dropping it is no retirement
	writeTree(t, dir, map[string]string{"steps/fetch.md": "# Fetch\n"})

	writeTree(t, oldRoot, map[string]string{
		"skills/plan/SKILL.md":   "# plan\n" + preambleBang + "Run `f10-load-project.sh debug` on a bug.\n",
		"skills/status/SKILL.md": "# status\n!`f10 status --plain`\n",
		"steps/debug.md":         "# Debug\n",
		"steps/review.md":        "# Review\n",
		"steps/resolve.md":       "# Resolve\n",
		"steps/judge.md":         "# Judge\n",
		"conventions/voice.md":   "# Voice\n",
	})
	writeTree(t, newRoot, map[string]string{
		"skills/plan/SKILL.md": "# plan\n" + preambleBang + "Run `f10-load-project.sh debug` on a bug.\n" +
			edition.LabelLine(
				"conventions/voice.md",
			) + "# Voice\n" + edition.LabelLine("commands") + "f10 init - register\n" +
			edition.LabelLine("steps/plan.md") + "# Plan\n" + edition.OverlayPointer("plan") +
			edition.LabelLine("steps/debug.md") + "# Debug\n" + edition.OverlayPointer("debug"),
		"skills/status/SKILL.md": "# status\n!`f10 status --plain`\n",
		"subagents/judge.md": "# brief\n" + edition.LabelLine(
			"steps/judge.md",
		) + "# Judge\n" + edition.LabelLine(
			"commands",
		) + "f10 init - register\n",
	})

	f := &fakeRun{envs: map[string][]string{}}
	tmp := t.TempDir()
	c := collector{run: f.run, cwd: dir, tmp: tmp}

	rows, err := c.collect(t.Context(), sides{
		oldRoot: oldRoot, oldBin: filepath.Join(oldRoot, "bin", "f10"),
		newRoot: newRoot, newBin: filepath.Join(newRoot, "bin", "f10"),
	})
	if err != nil {
		t.Fatal(err)
	}

	byName := map[string]int{}
	for i, r := range rows {
		byName[r.Skill] = i
	}

	plan, status, brief := rows[byName["plan"]], rows[byName["status"]], rows[byName["subagents/judge"]]

	switch {
	case !slices.Equal(plan.OnlyOld, []string{"steps/fetch.md"}):
		t.Errorf("plan only old = %v, want steps/fetch.md", plan.OnlyOld)
	case len(plan.Changed) != 0 || len(plan.OnlyNew) != 0 || len(plan.Errors) != 0:
		t.Errorf("plan = %+v, want only the dropped step", plan)
	case !slices.Equal(plan.OnDemand, []string{"steps/debug.md"}):
		t.Errorf("plan on demand = %v", plan.OnDemand)
	case status.Failing() || len(status.Changed)+len(status.OnlyNew) != 0:
		t.Errorf("status = %+v, want it to line up", status)
	case brief.Failing() || !slices.Equal(brief.OnlyNew, []string{"brief.md"}):
		t.Errorf("brief = %+v", brief)
	}

	// the row carries the build's own count, the one edition build caps
	planMD, _ := readFile(filepath.Join(newRoot, "skills", "plan", "SKILL.md"))
	if want := edition.SkillSize([]byte(planMD)).Words; plan.Built != want || plan.Cap != edition.MaxSkillWords {
		t.Errorf("plan built %d/%d, want %d/%d", plan.Built, plan.Cap, want, edition.MaxSkillWords)
	}

	if brief.Built != 0 || brief.Cap != 0 {
		t.Errorf("brief built %d/%d, want no count", brief.Built, brief.Cap)
	}

	if _, ok := f.envs["new preamble --root "+newRoot+" status"]; ok {
		t.Error("a preamble ran for a skill that runs none")
	}

	// each preamble gets a state dir of its own, never the user's session
	seen := map[string]bool{}

	for call, env := range f.envs {
		if !strings.Contains(call, "preamble") {
			continue
		}

		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "F10_STATE_DIR="); ok {
				if seen[v] || !strings.HasPrefix(v, tmp) {
					t.Errorf("%s: state dir %s shared or outside the run", call, v)
				}

				seen[v] = true
			}

			if strings.HasPrefix(kv, "CLAUDE_CODE_SESSION_ID=") {
				t.Errorf("%s: carried the user's session", call)
			}
		}
	}

	src, err := lab.OpenPath(filepath.Join(tmp, skillsRun))
	if err != nil {
		t.Fatal(err)
	}

	runs, _ := src.Runs(t.Context())
	if len(runs) != 1 || !strings.Contains(runs[0].Note, "3 skills, 1 with") {
		t.Fatalf("runs = %+v", runs)
	}

	run, _ := src.Open(t.Context(), runs[0].ID)
	files, _ := run.Files(t.Context())

	statuses := map[string]lab.Status{}
	for _, f := range files {
		statuses[f.Path] = f.Status
	}

	if statuses["plan/steps/fetch.md"] != lab.Deleted || statuses["plan/steps/plan.md"] != lab.Unchanged {
		t.Errorf("statuses = %v", statuses)
	}
}

func TestReleaseTag(t *testing.T) {
	t.Parallel()

	for v, want := range map[string]string{"0.77.0": "f10--v0.77.0", "v0.78.1": "f10--v0.78.1"} {
		if got := releaseTag(v); got != want {
			t.Errorf("releaseTag(%q) = %q, want %q", v, got, want)
		}
	}
}

// A release that ships its built edition is split at its labels too, so a
// step dropped from a skill or a file dropped from a brief fails its row.
func TestCollectBuiltRelease(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	oldRoot, newRoot := filepath.Join(dir, "old"), filepath.Join(dir, "new")
	plan := func(steps ...string) string {
		var b strings.Builder

		b.WriteString("# plan\n")

		for _, s := range steps {
			b.WriteString(edition.LabelLine("steps/"+s+".md") + "# " + s + "\n" + edition.OverlayPointer(s))
		}

		return b.String()
	}
	brief := func(files ...string) string {
		var b strings.Builder

		b.WriteString("# brief\n")

		for _, f := range files {
			b.WriteString(edition.LabelLine(f) + "# " + f + "\n")
		}

		return b.String()
	}

	// each dropped file is still carried elsewhere in the build, so each is a
	// list that forgot it: fetch by the brief, forward by plan
	forward := edition.LabelLine("modes/forward.md") + "# modes/forward.md\n"

	writeTree(t, oldRoot, map[string]string{
		"skills/plan/SKILL.md": plan("fetch", "plan") + forward,
		"subagents/judge.md":   brief("modes/forward.md", "steps/judge.md", "steps/fetch.md"),
	})
	writeTree(t, newRoot, map[string]string{
		"skills/plan/SKILL.md": plan("plan") + forward,
		"subagents/judge.md":   brief("steps/judge.md", "steps/fetch.md"),
	})

	f := &fakeRun{envs: map[string][]string{}}
	c := collector{run: f.run, cwd: dir, tmp: t.TempDir()}

	rows, err := c.collect(t.Context(), sides{
		oldRoot: oldRoot, oldBin: filepath.Join(oldRoot, "bin", "f10"),
		newRoot: newRoot, newBin: filepath.Join(newRoot, "bin", "f10"),
	})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string][]string{"plan": {"steps/fetch.md"}, "subagents/judge": {"modes/forward.md"}}

	for _, r := range rows {
		if !slices.Equal(r.OnlyOld, want[r.Skill]) || len(r.Changed) != 0 || len(r.OnlyNew) != 0 {
			t.Errorf("%s = %+v, want only old %v", r.Skill, r, want[r.Skill])
		}
	}
}

// The built side carries the passages the workbook produces, and the row
// counts their words.
func TestCollectMarksWorkbookProse(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	oldRoot, newRoot := filepath.Join(dir, "old"), filepath.Join(dir, "new")

	writeTree(t, oldRoot, map[string]string{"skills/judge/SKILL.md": "# judge\n"})
	writeTree(t, newRoot, map[string]string{
		"skills/judge/SKILL.md": "# judge\n" + edition.LabelLine("steps/judge.md") +
			"1. **Gather.**\n   Run the history call.\n   It names files.\n2. **Think.**\n",
	})

	tmp := t.TempDir()
	c := collector{run: (&fakeRun{envs: map[string][]string{}}).run, cwd: dir, tmp: tmp, anchors: []skilldiff.Anchor{
		{File: "steps/judge.md", Quote: "Run the history call.", By: []string{"step judge"}},
	}}

	rows, err := c.collect(t.Context(), sides{
		oldRoot: oldRoot, oldBin: filepath.Join(oldRoot, "bin", "f10"),
		newRoot: newRoot, newBin: filepath.Join(newRoot, "bin", "f10"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if rows[0].Workbook != 4 {
		t.Errorf("workbook words = %d, want the 4 of the quoted line", rows[0].Workbook)
	}

	if !strings.Contains(skilldiff.Render(rows), "workbook: 4 of") {
		t.Errorf("print lacks the workbook column:\n%s", skilldiff.Render(rows))
	}

	body, err := os.ReadFile(filepath.Join(tmp, skillsRun, lab.AfterDir, "judge", skilldiff.CoveredFile))
	if err != nil || !strings.Contains(string(body), "steps/judge.md:2-2 - step judge") {
		t.Errorf("workbook.md = %q, %v", body, err)
	}
}

// Both sides of a built release read the skill's entry files and run its
// preamble, so a release compared with itself shows no difference, and a
// step dropped from an entry file shows on the release's side only.
func TestCollectBuiltEntriesBothSides(t *testing.T) {
	t.Parallel()

	ship := "# ship\n" + preambleBang + edition.LabelLine("steps/implement.md") + "# implement\n"
	review := func(steps ...string) string {
		var b strings.Builder

		for _, s := range steps {
			b.WriteString(edition.LabelLine("steps/"+s+".md") + "# " + s + "\n")
		}

		return b.String()
	}

	for _, tc := range []struct {
		name     string
		newSteps []string
		onlyOld  []string
	}{
		{"same release", []string{"review", "resolve"}, nil},
		{"dropped from an entry file", []string{"review"}, []string{"steps/resolve.md"}},
	} {
		// the source still holds resolve, so its drop is a list that forgot it
		dir := t.TempDir()
		oldRoot, newRoot := filepath.Join(dir, "release"), filepath.Join(dir, "build")
		writeTree(t, dir, map[string]string{"steps/resolve.md": "# resolve\n"})

		writeTree(t, oldRoot, map[string]string{
			"skills/ship/SKILL.md":          ship,
			"skills/ship/entries/review.md": review("review", "resolve"),
		})
		writeTree(t, newRoot, map[string]string{
			"skills/ship/SKILL.md":          ship,
			"skills/ship/entries/review.md": review(tc.newSteps...),
		})

		c := collector{run: (&fakeRun{envs: map[string][]string{}}).run, cwd: dir, tmp: t.TempDir()}

		rows, err := c.collect(t.Context(), sides{
			oldRoot: oldRoot, oldBin: filepath.Join(oldRoot, "bin", "f10"),
			newRoot: newRoot, newBin: filepath.Join(newRoot, "bin", "f10"),
		})
		if err != nil {
			t.Fatal(err)
		}

		for _, r := range rows {
			if r.Skill != "ship" {
				continue
			}

			if !slices.Equal(r.OnlyOld, tc.onlyOld) || len(r.OnlyNew) != 0 || len(r.Changed) != 0 {
				t.Errorf("%s: ship = %+v, want only old %v", tc.name, r, tc.onlyOld)
			}
		}
	}
}
