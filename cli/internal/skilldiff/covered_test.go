package skilldiff

import (
	"testing"
)

func TestCovered(t *testing.T) {
	built := Sections{
		"SKILL.md": "# plan\nRun `x` first.\n",
		"steps/plan.md": "1. **Save.**\n   Write the file.\n   Then archive the old one.\n" +
			"   - a bullet stays out\n2. **Hand off.**\n   Report it.",
	}

	ps := Covered("plan", built, []Anchor{
		{File: "steps/plan.md", Quote: "Write the file.", By: []string{"step plan"}},
		{File: "steps/plan.md", Quote: "Then archive", By: []string{"skill ship"}},
		{File: "skills/plan/SKILL.md", Quote: "Run `x` first.", By: []string{"skill plan"}},
		{File: "skills/ship/SKILL.md", Quote: "Run `x` first.", By: []string{"skill ship"}},
		{File: "steps/judge.md", Quote: "absent", By: []string{"step judge"}},
	})

	if len(ps) != 2 {
		t.Fatalf("passages = %+v, want SKILL.md and one merged plan passage", ps)
	}

	if ps[0].Section != "SKILL.md" || ps[0].Start != 2 || ps[0].By[0] != "skill plan" {
		t.Errorf("skill passage = %+v", ps[0])
	}

	if p := ps[1]; p.Start != 2 || p.End != 3 || len(p.By) != 2 {
		t.Errorf("merged passage = %+v, want lines 2-3 by both procedures", p)
	}

	if n := CoveredWords(ps); n != 3+3+5 {
		t.Errorf("words = %d", n)
	}
}
