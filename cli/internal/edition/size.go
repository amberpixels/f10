package edition

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// MaxSkillWords caps a built skill's SKILL.md, everything inlined, because
// the whole file loads into the context on every run. It is meant to come
// down towards about 5,000 tokens as the skills thin out. Lower it to just
// above the largest skill each time one shrinks.
const MaxSkillWords = 20000

// The caps CheckSizes applies, apart from the constants so a test can lower them.
var (
	skillWordsCap = MaxSkillWords
	entryCharsCap = MaxEntryChars
)

// SkillCap is the most words a skill's built SKILL.md may hold.
func SkillCap(string) int { return skillWordsCap }

// MaxEntryChars caps a skill's built entry file. `flow next` prints one per
// unit in a single Bash call, so the file, its overlay and its procedure must
// stay under the host's 30,000-character inline output; the rest is margin.
const MaxEntryChars = 26000

// SectionWords is one part of a built SKILL.md: the skill's own text, named
// SKILL.md, or a file a label line opens.
type SectionWords struct {
	Name  string
	Words int
}

// Size is a built SKILL.md's word count, in total and by section, the
// sections largest first.
type Size struct {
	Words    int
	Sections []SectionWords
}

// SkillSize counts words the way skilldiff does, whitespace-separated, so the
// build and lab skills agree.
func SkillSize(text []byte) Size {
	counts := map[string]int{}
	order := []string{"SKILL.md"}
	name := "SKILL.md"

	for line := range strings.SplitSeq(string(text), "\n") {
		if label, ok := SectionLabel(line); ok {
			name = label
			if _, seen := counts[name]; !seen {
				order = append(order, name)
				counts[name] = 0
			}

			continue
		}

		counts[name] += len(strings.Fields(line))
	}

	var s Size

	for _, n := range order {
		s.Words += counts[n]
		s.Sections = append(s.Sections, SectionWords{Name: n, Words: counts[n]})
	}

	slices.SortStableFunc(s.Sections, func(a, b SectionWords) int { return b.Words - a.Words })

	return s
}

// largestShown is how many sections an over-cap error names.
const largestShown = 5

// CheckSizes fails on every kept skill whose built SKILL.md is over its cap,
// naming its largest sections, and on every entry file over MaxEntryChars.
func CheckSizes(out string, e Spec) error {
	var errs []string

	for _, skill := range e.Skills {
		text, err := os.ReadFile(filepath.Join(out, "skills", skill, "SKILL.md"))
		if err != nil {
			return err
		}

		size, limit := SkillSize(text), SkillCap(skill)

		if size.Words > limit {
			var parts []string
			for _, s := range size.Sections[:min(largestShown, len(size.Sections))] {
				parts = append(parts, fmt.Sprintf("%s %d", s.Name, s.Words))
			}

			errs = append(errs, fmt.Sprintf("skills/%s/SKILL.md is %d words, over its cap of %d; largest sections: %s",
				skill, size.Words, limit, strings.Join(parts, ", ")))
		}

		entries, err := filepath.Glob(filepath.Join(out, "skills", skill, EntriesDir, "*.md"))
		if err != nil {
			return err
		}

		for _, f := range entries {
			data, err := os.ReadFile(f)
			if err != nil {
				return err
			}

			if n := len(data); n > entryCharsCap {
				errs = append(errs, fmt.Sprintf("skills/%s/%s/%s is %d characters, over the entry cap of %d: split it",
					skill, EntriesDir, filepath.Base(f), n, entryCharsCap))
			}
		}
	}

	if len(errs) > 0 {
		return errors.New("skills over the size cap:\n" + strings.Join(errs, "\n"))
	}

	return nil
}
