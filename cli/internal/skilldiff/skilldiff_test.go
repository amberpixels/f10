package skilldiff

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

func keys(s Sections) []string { return slices.Sorted(maps.Keys(s)) }

// A real v0.77.0 preamble, bodies cut short: each header kind lands in its
// source file's section, and the rest in the wrapper and the project load.
func TestSplitPreamble(t *testing.T) {
	t.Parallel()

	body, err := os.ReadFile("testdata/old-judge.txt")
	if err != nil {
		t.Fatal(err)
	}

	got := SplitPreamble(string(body))

	want := []string{
		Commands, "conventions/context.md", "conventions/failure.md", "conventions/gaps.md",
		"conventions/latency.md", "conventions/report.md", "conventions/voice.md",
		"modes/driven.md", Wrapper, ProjectLoad, "steps/judge.md",
	}
	slices.Sort(want)

	if k := keys(got); !slices.Equal(k, want) {
		t.Fatalf("sections = %v\nwant %v", k, want)
	}

	for name, check := range map[string]struct{ has, lacks string }{
		"steps/judge.md":         {"Role: a **senior architect", "layering:"},
		"conventions/context.md": {"# Convention · context", "--- context ---"},
		"conventions/voice.md":   {"how a run talks", "=== end"},
		"modes/driven.md":        {"# Mode · driven", "=== f10 mode"},
		Commands:                 {"f10 init - register", "command reference"},
		ProjectLoad:              {"layering: single layer", "Step · judge"},
		Wrapper:                  {"carries: context", "Convention"},
	} {
		if !strings.Contains(got[name], check.has) || strings.Contains(got[name], check.lacks) {
			t.Errorf("%s = %q\nwant it to hold %q and not %q", name, got[name], check.has, check.lacks)
		}
	}
}

// The text before the first label is the preface, the build's name for the
// command reference matches the release's, and a step loses its overlay
// pointer.
func TestSplitBuilt(t *testing.T) {
	t.Parallel()

	text := "---\nname: judge\n---\nThe skill.\n" +
		edition.LabelLine("conventions/voice.md") + "# Voice\n" +
		edition.LabelLine("commands") + "f10 init - register\n" +
		edition.LabelLine("steps/judge.md") + "# Step · judge\n" + edition.OverlayPointer("judge")

	got := SplitBuilt("SKILL.md", text)

	want := map[string]string{
		"SKILL.md":             "---\nname: judge\n---\nThe skill.",
		"conventions/voice.md": "# Voice",
		Commands:               "f10 init - register",
		"steps/judge.md":       "# Step · judge",
	}

	if len(got) != len(want) {
		t.Fatalf("sections = %v, want %d", keys(got), len(want))
	}

	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestExpandParts(t *testing.T) {
	t.Parallel()

	out := "=== f10 preamble: /f10:plan ===\n" +
		"preamble: the loaded text is in 2 files. Read every one of them.\n" +
		"- /s/x.preamble.1.md\n- /s/x.preamble.2.md\n=== end f10 preamble ===\n"
	parts := map[string]string{"/s/x.preamble.1.md": "--- context ---\nA\n", "/s/x.preamble.2.md": "B"}

	got, err := ExpandParts(out, func(p string) ([]byte, error) { return []byte(parts[p]), nil })
	if err != nil {
		t.Fatal(err)
	}

	if want := "--- context ---\nA\nB\n=== end"; !strings.Contains(got, want) {
		t.Errorf("expanded = %q, want it to hold %q", got, want)
	}

	if _, err := ExpandParts(
		out,
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
	); !errors.Is(
		err,
		os.ErrNotExist,
	) {
		t.Errorf("a missing part = %v, want ErrNotExist", err)
	}

	if got, _ := ExpandParts("inline\n", nil); got != "inline\n" {
		t.Errorf("inline output changed to %q", got)
	}
}

// A skill that only runs the binary, such as status, ran no preamble.
func TestRunsPreamble(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{
		"!`\"${CLAUDE_PLUGIN_ROOT}/bin/f10\" preamble --root \"${CLAUDE_PLUGIN_ROOT}\" judge`\n": true,
		"!`command -v f10 >/dev/null 2>&1 && f10 status --plain`\n":                              false,
		"Run `f10 preamble judge` by hand.\n":                                                    false,
	} {
		if got := RunsPreamble(text); got != want {
			t.Errorf("RunsPreamble(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestOnDemand(t *testing.T) {
	t.Parallel()

	text := "follow `${CLAUDE_PLUGIN_ROOT}/modes/help.md` and stop.\n" +
		"run `f10-load-project.sh debug` then `f10-load-project.sh <step>`.\n" +
		"the loads `f10 project load fetch investigate plan`, and steps/debug.md again.\n"

	want := []string{"modes/help.md", "steps/debug.md", "steps/fetch.md", "steps/investigate.md", "steps/plan.md"}
	if got := OnDemand(text); !slices.Equal(got, want) {
		t.Errorf("OnDemand = %v, want %v", got, want)
	}
}

func TestFlowSteps(t *testing.T) {
	t.Parallel()

	listing := "pace: medium (default)\nplan\njudge\nimplement\npr\nreview:local\njudge\ncleanup\npr[pr-polish]\npr\nfinish\n"

	want := []string{"steps/review.md", "steps/resolve.md", "steps/judge.md", "steps/cleanup.md", "steps/pr.md"}
	if got := FlowSteps(listing); !slices.Equal(got, want) {
		t.Errorf("FlowSteps = %v, want %v", got, want)
	}
}

// A file the build dropped fails the row. One only the build has, a changed
// file and the sections that differ by design do not.
func TestCompare(t *testing.T) {
	t.Parallel()

	old := Sections{
		"SKILL.md": "skill", "steps/plan.md": "plan", "steps/fetch.md": "fetch v1",
		Wrapper: "old wrapper", ProjectLoad: "old load",
	}
	built := Sections{
		"SKILL.md": "skill", "steps/fetch.md": "fetch v2", "modes/help.md": "help",
		Wrapper: "new wrapper", ProjectLoad: "new load",
	}

	r := Compare("plan", old, built, []string{"steps/plan.md"})

	switch {
	case !slices.Equal(r.OnlyOld, []string{"steps/plan.md"}):
		t.Errorf("only old = %v", r.OnlyOld)
	case !slices.Equal(r.OnlyNew, []string{"modes/help.md"}):
		t.Errorf("only new = %v", r.OnlyNew)
	case !slices.Equal(r.Changed, []string{"steps/fetch.md"}):
		t.Errorf("changed = %v", r.Changed)
	case !r.Failing():
		t.Error("a dropped file did not fail the row")
	case r.OldWords != 8 || r.NewWords != 8:
		t.Errorf("words = %d -> %d, want 8 -> 8", r.OldWords, r.NewWords)
	}

	if (Row{OnlyNew: []string{"modes/help.md"}}).Failing() {
		t.Error("a file only the build has failed the row")
	}

	if out := Render(
		[]Row{r},
	); !strings.Contains(out, "FAIL  plan") ||
		!strings.Contains(out, "only old: steps/plan.md") {
		t.Errorf("Render = %q", out)
	}
}

// A skill over its cap fails and says why. A brief has no cap, so it prints none.
func TestRenderCap(t *testing.T) {
	t.Parallel()

	rows := []Row{
		{Skill: "ship", Built: 120, Cap: 100},
		{Skill: "plan", Built: 80, Cap: 100},
		{Skill: "subagents/judge"},
	}

	out := Render(rows)

	for _, want := range []string{
		"FAIL  ship          words 0 -> 0 (+0)  built 120/100\n      over cap: 120/100 words\n",
		"ok    plan          words 0 -> 0 (+0)  built 80/100\n",
		"ok    subagents/judge  words 0 -> 0 (+0)\n",
		"3 skills, 1 with",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Render misses %q:\n%s", want, out)
		}
	}
}

// A file no built skill carries and the source no longer holds was retired
// on purpose and passes. One the source still holds, or one another skill
// still carries, is an include list that forgot it, and fails.
func TestRetireOnlyWhatTheSourceDropped(t *testing.T) {
	gone := func(string) bool { return false }
	kept := func(string) bool { return true }

	r := Row{
		OnlyOld: []string{"conventions/report.md", "steps/plan.md"},
	}.Retire(
		map[string]bool{"steps/plan.md": true},
		gone,
	)
	if !slices.Equal(r.Retired, []string{"conventions/report.md"}) ||
		!slices.Equal(r.OnlyOld, []string{"steps/plan.md"}) || !r.Failing() {
		t.Fatalf("retired %v, only old %v", r.Retired, r.OnlyOld)
	}

	if r := (Row{OnlyOld: []string{"steps/fetch.md"}}).Retire(map[string]bool{}, kept); !r.Failing() {
		t.Error("a step the source still holds, dropped from its only include list, must fail")
	}

	v := Row{OnlyOld: []string{"conventions/voice.md"}}
	if v.Retire(map[string]bool{"conventions/voice.md": true}, kept).Failing() {
		t.Error("a narrowed file must not fail")
	}

	carried := map[string]bool{"steps/debug.md": true}

	h := Row{Skill: "plan", OnlyOld: []string{"steps/debug.md"}}
	if h.Retire(carried, kept).Failing() {
		t.Error("a step plan hands to another skill must not fail")
	}

	h.Skill = "review"
	if !h.Retire(carried, kept).Failing() {
		t.Error("a hand-over is one skill's: another skill dropping the step must fail")
	}
}
