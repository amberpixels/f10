package skilldiff

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// CoveredFile is the file a built skill's side gets beside its sections:
// the passages the workbook's procedures produce, so a reader sees which
// prose a skill can drop for a pointer to the workbook.
const CoveredFile = "workbook.md"

// An Anchor is a phrase of a source file a workbook procedure stands in
// for, and the procedures that do.
type Anchor struct {
	File  string   // steps/plan.md, or skills/<skill>/SKILL.md
	Quote string   // occurs once in the file
	By    []string // the procedures, such as "step plan"
}

// A Passage is the lines of one built section that an anchor sits in: the
// quote's own lines and the lines that continue its paragraph or list item.
type Passage struct {
	Section string
	Start   int // 1-based, inclusive
	End     int
	Text    string
	By      []string
}

// Covered finds every anchor in the skill's built sections. A skill's own
// SKILL.md anchors under skills/<skill>/ and splits as the SKILL.md section.
func Covered(skill string, built Sections, anchors []Anchor) []Passage {
	var out []Passage

	for _, a := range anchors {
		section := a.File
		if s, ok := strings.CutPrefix(a.File, "skills/"); ok {
			if s != skill+"/SKILL.md" {
				continue
			}

			section = "SKILL.md"
		}

		text, ok := built[section]
		if !ok {
			continue
		}

		if p, ok := passage(section, text, a); ok {
			out = append(out, p)
		}
	}

	slices.SortFunc(out, cmpPassage)

	return merge(out)
}

func cmpPassage(a, b Passage) int {
	if c := strings.Compare(a.Section, b.Section); c != 0 {
		return c
	}

	return a.Start - b.Start
}

// passage is the lines the quote sits in, widened to its paragraph: lines
// indented deeper than its first line that start no new item of their own.
func passage(section, text string, a Anchor) (Passage, bool) {
	at := strings.Index(text, a.Quote)
	if at < 0 {
		return Passage{}, false
	}

	lines := strings.Split(text, "\n")
	start := strings.Count(text[:at], "\n")
	end := start + strings.Count(a.Quote, "\n")
	indent := indentOf(lines[start])

	for end+1 < len(lines) {
		next := lines[end+1]
		if strings.TrimSpace(next) == "" || indentOf(next) <= indent || startsItem(next) {
			break
		}

		end++
	}

	return Passage{
		Section: section,
		Start:   start + 1,
		End:     end + 1,
		Text:    strings.Join(lines[start:end+1], "\n"),
		By:      a.By,
	}, true
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " \t")) }

func startsItem(line string) bool {
	t := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") {
		return true
	}

	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}

	return i > 0 && strings.HasPrefix(t[i:], ". ")
}

// merge joins passages that overlap or touch in one section, so a line
// counts once and a run of covered lines reads as one passage.
func merge(ps []Passage) []Passage {
	var out []Passage

	for _, p := range ps {
		n := len(out)
		if n > 0 && out[n-1].Section == p.Section && p.Start <= out[n-1].End+1 {
			last := &out[n-1]
			if p.End > last.End {
				extra := strings.Split(p.Text, "\n")[max(last.End-p.Start+1, 0):]
				last.Text += "\n" + strings.Join(extra, "\n")
				last.End = p.End
			}

			last.By = union(last.By, p.By)

			continue
		}

		out = append(out, p)
	}

	return out
}

func union(a, b []string) []string {
	set := map[string]bool{}
	for _, s := range slices.Concat(a, b) {
		set[s] = true
	}

	return slices.Sorted(maps.Keys(set))
}

// CoveredWords counts the words of the passages.
func CoveredWords(ps []Passage) int {
	n := 0
	for _, p := range ps {
		n += len(strings.Fields(p.Text))
	}

	return n
}

// RenderCovered is the workbook.md a skill's built side carries: each
// passage under its section and lines, with the procedures that produce it.
func RenderCovered(skill string, ps []Passage, words, total int) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# %s: prose the workbook produces\n\n", skill)
	fmt.Fprintf(&b, "%d of %d words, in %d passages.\n", words, total, len(ps))

	for _, p := range ps {
		fmt.Fprintf(&b, "\n## %s:%d-%d - %s\n\n", p.Section, p.Start, p.End, strings.Join(p.By, ", "))

		for line := range strings.SplitSeq(p.Text, "\n") {
			fmt.Fprintf(&b, "    %s\n", line)
		}
	}

	return b.String()
}
