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

	for _, skill := range []string{"status", "ship"} {
		if got := SkillCap(skill); got != MaxSkillWords {
			t.Errorf("SkillCap(%s) = %d, want %d with no allowance", skill, got, MaxSkillWords)
		}
	}
}

// withCaps lowers the caps for one test. Not parallel with others that
// build, since the caps are shared.
func withCaps(t *testing.T, words, chars int) {
	t.Helper()

	wasWords, wasChars := skillWordsCap, entryCharsCap
	skillWordsCap, entryCharsCap = words, chars

	t.Cleanup(func() { skillWordsCap, entryCharsCap = wasWords, wasChars })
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

	withCaps(t, 100, MaxEntryChars)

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

// An entry file past the entry cap fails the build, naming the file, so a
// unit flow next prints never spills.
func TestBuildRefusesAnEntryOverItsCap(t *testing.T) {
	withCaps(t, MaxSkillWords, 100)

	err := buildErr(t, filepath.Join(t.TempDir(), "f10"))
	if err == nil || !strings.Contains(err.Error(), "skills/ship/entries/judge.md is ") ||
		!strings.Contains(err.Error(), "over the entry cap of 100") {
		t.Fatalf("Build = %v, want a refusal naming ship's judge entry", err)
	}
}

// The source's own build passes the caps with no allowance: ship included.
func TestSourceSkillsFitTheCaps(t *testing.T) {
	if err := buildErr(t, filepath.Join(t.TempDir(), "f10")); err != nil {
		t.Fatalf("Build = %v, want every skill and entry under its cap", err)
	}
}
