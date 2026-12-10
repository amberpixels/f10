package workbook

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// repoRoot holds steps/, conventions/, modes/ and skills/.
const repoRoot = "../../.."

// each builds every procedure under every fixture and argument set.
func each(t *testing.T, fn func(label string, f Facts, p Procedure)) {
	t.Helper()

	for fname, f := range Fixtures() {
		for aname, a := range ArgSets() {
			for _, kind := range []string{KindSkill, KindStep} {
				for _, n := range slices.Sorted(maps.Keys(registry[kind])) {
					name := n
					if kind == KindStep {
						name = StepPrefix + n
					}

					p, err := Lookup(name, f, a)
					if err != nil {
						t.Fatalf("%s/%s %s: %v", fname, aname, name, err)
					}

					fn(fname+"/"+aname+" "+kind+" "+n, f, p)
				}
			}
		}
	}
}

// TestAnchorsResolve holds every anchor to a phrase found exactly once in
// its file, so editing the prose under an anchor fails here rather than
// leaving a mark on text the workbook no longer matches.
func TestAnchorsResolve(t *testing.T) {
	seen := map[Anchor]bool{}

	each(t, func(label string, _ Facts, p Procedure) {
		for _, a := range p.Actions {
			for _, an := range a.Replaces {
				if seen[an] {
					continue
				}

				seen[an] = true

				body, err := os.ReadFile(filepath.Join(repoRoot, an.File))
				if err != nil {
					t.Errorf("%s: anchor file %s: %v", label, an.File, err)
					continue
				}

				if n := strings.Count(string(body), an.Quote); n != 1 {
					t.Errorf("%s: %s holds %q %d times, want once", label, an.File, an.Quote, n)
				}
			}
		}
	})
}

var includeFence = regexp.MustCompile(`<!-- edition: include ([^>]*?) -->`)

// fences maps each skill to the steps its include fences name.
func fences(t *testing.T) map[string][]string {
	t.Helper()

	dirs, err := os.ReadDir(filepath.Join(repoRoot, "skills"))
	if err != nil {
		t.Fatal(err)
	}

	out := map[string][]string{}

	for _, d := range dirs {
		// a skill's entry files (ship's flow units) are its text too
		files, err := filepath.Glob(filepath.Join(repoRoot, "skills", d.Name(), edition.EntriesDir, "*.md"))
		if err != nil {
			t.Fatal(err)
		}

		out[d.Name()] = nil

		for _, f := range append([]string{filepath.Join(repoRoot, "skills", d.Name(), "SKILL.md")}, files...) {
			body, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}

			for _, m := range includeFence.FindAllStringSubmatch(string(body), -1) {
				for name := range strings.FieldsSeq(m[1]) {
					if s, ok := strings.CutPrefix(
						name,
						"steps/",
					); ok &&
						!slices.Contains(out[d.Name()], strings.TrimSuffix(s, ".md")) {
						out[d.Name()] = append(out[d.Name()], strings.TrimSuffix(s, ".md"))
					}
				}
			}
		}
	}

	return out
}

// TestCoversEveryIncludedStep is the coverage check: every step a built
// skill inlines has a procedure, every skill has one, and StepCarriers
// matches the include fences.
func TestCoversEveryIncludedStep(t *testing.T) {
	carriers := map[string][]string{}

	for sk, steps := range fences(t) {
		if _, ok := registry[KindSkill][sk]; !ok {
			t.Errorf("skill %s has no procedure", sk)
		}

		for _, s := range steps {
			if _, ok := registry[KindStep][s]; !ok {
				t.Errorf("step %s (included by %s) has no procedure", s, sk)
			}

			if !slices.Contains(carriers[s], sk) {
				carriers[s] = append(carriers[s], sk)
			}
		}
	}

	for s := range carriers {
		slices.Sort(carriers[s])
	}

	for s, want := range carriers {
		if got := StepCarriers[s]; !slices.Equal(got, want) {
			t.Errorf("StepCarriers[%s] = %v, the include fences say %v", s, got, want)
		}
	}

	for s := range StepCarriers {
		if _, ok := carriers[s]; !ok {
			t.Errorf("StepCarriers names %s, which no skill includes", s)
		}
	}

	for s := range registry[KindStep] {
		if _, ok := carriers[s]; !ok {
			t.Errorf("step procedure %s matches no step a skill includes", s)
		}
	}
}

// TestStealthNamesNoPlanInPRText checks the pr procedure carries the stealth rule.
func TestStealthNamesNoPlanInPRText(t *testing.T) {
	f := Fixtures()["github-stealth"]

	p, err := Lookup("pr", f, Args{Task: "ABC-1"})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(Render(p, f), "stealth: never name f10") {
		t.Error("pr under stealth does not say what stays off the PR")
	}
}
