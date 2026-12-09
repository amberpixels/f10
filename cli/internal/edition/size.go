package edition

import (
	"cmp"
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

// skillAllowance lets a skill already past MaxSkillWords build until the task
// that thins it lands. ship carries every step its flows may run, and
// FT-756 (Run ship one flow entry at a time) removes them. The allowance sits
// just above ship's size on purpose, so ship cannot grow. Text added to
// anything it inlines is paid for by a cut, or by raising this in review.
// It was raised once, for the `f10 workbook` line in the command reference,
// the command FT-755 and FT-756 move the skills onto.
var skillAllowance = map[string]int{
	"ship": 43535,
}

// SkillCap is the most words a skill's built SKILL.md may hold.
func SkillCap(skill string) int { return cmp.Or(skillAllowance[skill], MaxSkillWords) }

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
// naming its largest sections. It also fails on an allowance the skill no
// longer needs, so an allowance cannot outlive its reason.
func CheckSizes(out string, e Spec) error {
	var errs []string

	for _, skill := range e.Skills {
		text, err := os.ReadFile(filepath.Join(out, "skills", skill, "SKILL.md"))
		if err != nil {
			return err
		}

		size, limit := SkillSize(text), SkillCap(skill)

		switch {
		case size.Words > limit:
			var parts []string
			for _, s := range size.Sections[:min(largestShown, len(size.Sections))] {
				parts = append(parts, fmt.Sprintf("%s %d", s.Name, s.Words))
			}

			errs = append(errs, fmt.Sprintf("skills/%s/SKILL.md is %d words, over its cap of %d; largest sections: %s",
				skill, size.Words, limit, strings.Join(parts, ", ")))
		case limit > MaxSkillWords && size.Words <= MaxSkillWords:
			errs = append(errs, fmt.Sprintf(
				"skills/%s/SKILL.md is %d words, within the %d cap: drop its allowance of %d",
				skill, size.Words, MaxSkillWords, limit,
			))
		}
	}

	if len(errs) > 0 {
		return errors.New("skills over the size cap:\n" + strings.Join(errs, "\n"))
	}

	return nil
}
