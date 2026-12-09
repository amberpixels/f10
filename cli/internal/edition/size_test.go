package edition

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The skill's own text is one section, each label opens another, a label
// seen twice adds to its first, and the sections come largest first.
func TestSkillSize(t *testing.T) {
	t.Parallel()

	text := "# plan\none two\n" +
		LabelLine("steps/plan.md") + "a b c d e\n" +
		LabelLine("commands") + "x\n" +
		LabelLine("steps/plan.md") + "f\n"

	got := SkillSize([]byte(text))

	want := []SectionWords{{"steps/plan.md", 6}, {"SKILL.md", 4}, {"commands", 1}}
	if got.Words != 11 || !slices.Equal(got.Sections, want) {
		t.Errorf("SkillSize = %+v, want 11 words in %+v", got, want)
	}
}

func TestSkillCap(t *testing.T) {
	t.Parallel()

	if got := SkillCap("status"); got != MaxSkillWords {
		t.Errorf("SkillCap(status) = %d, want %d", got, MaxSkillWords)
	}

	if got := SkillCap("ship"); got <= MaxSkillWords {
		t.Errorf("SkillCap(ship) = %d, want its allowance above %d", got, MaxSkillWords)
	}
}

// withAllowance sets one allowance for the test. Not parallel with others
// that build, since the map is shared.
func withAllowance(t *testing.T, skill string, words int) {
	t.Helper()

	was, had := skillAllowance[skill]
	skillAllowance[skill] = words

	t.Cleanup(func() {
		if had {
			skillAllowance[skill] = was
		} else {
			delete(skillAllowance, skill)
		}
	})
}

func buildErr(t *testing.T, out string) error {
	t.Helper()

	e, err := New(repoRoot, DefaultName, nil)
	if err != nil {
		t.Fatal(err)
	}

	e.Commands = []byte(testCommands)
	_, err = Build(repoRoot, out, e)

	return err
}

// A skill over its cap fails the build, naming the skill and its largest
// sections, and leaves the previous build as it was.
func TestBuildRefusesASkillOverItsCap(t *testing.T) {
	out := build(t, DefaultName, nil)

	before, err := os.ReadFile(filepath.Join(out, "skills", "plan", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}

	withAllowance(t, "plan", 100)

	err = buildErr(t, out)
	if err == nil || !strings.Contains(err.Error(), "skills/plan/SKILL.md is ") ||
		!strings.Contains(err.Error(), "over its cap of 100; largest sections: steps/") {
		t.Fatalf("Build = %v, want a refusal naming plan and its sections", err)
	}

	after, err := os.ReadFile(filepath.Join(out, "skills", "plan", "SKILL.md"))
	if err != nil || !bytes.Equal(after, before) {
		t.Errorf("a refused build changed the previous one: %v", err)
	}
}

// An allowance on a skill that fits under MaxSkillWords fails the build, so
// it is dropped once the skill thins out.
func TestBuildRefusesAnAllowanceNoLongerNeeded(t *testing.T) {
	withAllowance(t, "status", MaxSkillWords+1000)

	err := buildErr(t, filepath.Join(t.TempDir(), "f10"))
	if err == nil || !strings.Contains(err.Error(), "skills/status/SKILL.md is ") ||
		!strings.Contains(err.Error(), "drop its allowance") {
		t.Fatalf("Build = %v, want a refusal naming status's allowance", err)
	}
}
