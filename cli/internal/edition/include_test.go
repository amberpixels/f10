package edition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// includeSource is a fixture source with a step, a convention and a skill.
func includeSource(t *testing.T, skill string, files map[string]string) (string, Spec) {
	t.Helper()

	src := fixture(t, "plan", "review")
	for rel, text := range files {
		path := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(src, "skills", "plan", "SKILL.md"), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}

	e, err := New(src, DefaultName, nil)
	if err != nil {
		t.Fatal(err)
	}

	e.Commands = []byte("f10 task read - read a task\n")

	return src, e
}

func TestInclude(t *testing.T) {
	skill := "# plan\n" +
		"<!-- edition: include conventions/voice.md commands -->\n" +
		"<!-- edition: if review -->\n" +
		"<!-- edition: include steps/review.md -->\n" +
		"<!-- edition: end -->\n" +
		"<!-- edition: include steps/fetch.md -->\n"
	src, e := includeSource(t, skill, map[string]string{
		"conventions/voice.md": "# voice\n",
		"steps/fetch.md":       "# fetch\n<!-- edition: if review -->\nreview kept\n<!-- edition: end -->\n",
		"steps/review.md":      "# review\n",
	})

	got, err := renderExpanded(src, "skills/plan/SKILL.md", []byte(skill), e)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		LabelLine("conventions/voice.md") + "# voice\n",
		LabelLine(CommandsInclude) + "f10 task read - read a task\n",
		LabelLine("steps/fetch.md") + "# fetch\nreview kept\n" + OverlayPointer("fetch"),
		LabelLine("steps/review.md"),
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("the expanded skill has no %q:\n%s", want, got)
		}
	}

	if n := strings.Count(string(got), LabelNote); n != 1 ||
		!strings.Contains(string(got), "# plan\n\n"+LabelNote+"\n"+LabelLine("conventions/voice.md")) {
		t.Errorf("want the label note once, right before the first label:\n%s", got)
	}

	plain, err := renderExpanded(src, "skills/plan/SKILL.md", []byte("# plan\n"), e)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(plain), LabelNote) {
		t.Errorf("a skill with no include got the label note:\n%s", plain)
	}

	if steps := CarriedSteps(got); strings.Join(steps, " ") != "review fetch" {
		t.Errorf("CarriedSteps = %v, want [review fetch]", steps)
	}

	cut, err := New(src, "acme", []string{"plan"})
	if err != nil {
		t.Fatal(err)
	}

	cut.Commands = e.Commands

	got, err = renderExpanded(src, "skills/plan/SKILL.md", []byte(skill), cut)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(got), "steps/review.md") || strings.Contains(string(got), "review kept") {
		t.Errorf("an edition without review kept its include:\n%s", got)
	}

	if !strings.Contains(string(got), "acme task read") {
		t.Errorf("the included command reference was not renamed:\n%s", got)
	}
}

func TestIncludeErrors(t *testing.T) {
	files := map[string]string{
		"steps/fetch.md":  "# fetch\n",
		"steps/nested.md": "<!-- edition: include steps/fetch.md -->\n",
	}

	cases := []struct{ skill, want string }{
		{"<!-- edition: include steps/gone.md -->\n", "include steps/gone.md"},
		{"<!-- edition: include docs/x.md -->\n", "cannot include"},
		{"<!-- edition: include steps/../x.md -->\n", "cannot include"},
		{"<!-- edition: include steps/fetch.md steps/fetch.md -->\n", "included twice"},
		{"<!-- edition: include steps/nested.md -->\n", "only in a skill or a subagent brief"},
	}

	for _, c := range cases {
		src, e := includeSource(t, c.skill, files)
		if _, err := renderExpanded(src, "skills/plan/SKILL.md", []byte(c.skill), e); err == nil ||
			!strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.skill, err, c.want)
		}
	}

	src, e := includeSource(t, "x\n", files)
	e.Commands = nil

	commands := []byte("<!-- edition: include commands -->\n")
	if _, err := renderExpanded(src, "skills/plan/SKILL.md", commands, e); err == nil ||
		!strings.Contains(err.Error(), "no command reference") {
		t.Errorf("commands with no reference: %v", err)
	}

	if _, err := Render("steps/fetch.md", []byte("<!-- edition: include steps/fetch.md -->\n"), e); err == nil {
		t.Error("Render expanded an include outside a skill")
	}
}

func TestCheck(t *testing.T) {
	cases := []struct{ skill, want string }{
		{"Follow the **review** step.\n" + LabelLine("steps/fetch.md") + "x\n", "follows the review step"},
		{"Run it as `steps/review.md` point 2 says.\n", "SKILL.md:1: names steps/review.md"},
		{"Read `${CLAUDE_PLUGIN_ROOT}/modes/help.md`.\n", "does not write"},
		{
			"Follow the **fetch** step.\n" + LabelLine("steps/fetch.md") + "Then the **review** step.\n",
			"follows the review step",
		},
		// a mention inside a carried mode counts as much as the skill's own
		{"Follow the **fetch** step.\n" + LabelLine("steps/fetch.md") + "# fetch\n" + LabelLine("modes/x.md") +
			"as `steps/review.md` point 1 says\n", "names steps/review.md"},
		{"See (conventions/core.md) and the rest.\n", "names conventions/core.md"},
		{"Defer to **steps/review.md** for gaps.\n", "names steps/review.md"},
		{"Read \"steps/review.md\" or [modes/x.md].\n", "names steps/review.md"},
		{"Follow the **fetch** step (`steps/fetch.md`).\n" + LabelLine("steps/fetch.md") + "# fetch\n", ""},
		{"Rules live in .f10/instructions/steps/fetch.md and docs/steps/x.md.\n", ""},
		{"```\nwhere: steps/resolve.md:62\n```\n", ""},
		{BakedOverlayLabel("fetch", "acme") + "x\n", ""},
	}

	for _, c := range cases {
		src := t.TempDir()
		out := t.TempDir()

		for _, rel := range []string{"steps/fetch.md", "steps/review.md"} {
			path := filepath.Join(src, rel)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(path, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}

		path := filepath.Join(out, "skills", "plan", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(c.skill), 0o644); err != nil {
			t.Fatal(err)
		}

		err := Check(src, out)

		switch {
		case c.want == "" && err != nil:
			t.Errorf("%q: %v", c.skill, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%q: %v, want %q", c.skill, err, c.want)
		}
	}
}

// An entry is read beside its skill's SKILL.md and never beside another
// entry, and a brief is read alone.
func TestCheckEntryMentions(t *testing.T) {
	out := t.TempDir()
	files := map[string]string{
		"skills/ship/SKILL.md":        "# ship\n" + LabelLine("modes/driven.md") + "driven\n",
		"skills/ship/entries/plan.md": LabelLine("steps/fetch.md") + "# fetch\n",
		"skills/ship/entries/review.md": LabelLine(
			"steps/review.md",
		) + "see `modes/driven.md` and `steps/fetch.md`\n",
		"subagents/judge.md":               LabelLine("steps/review.md") + "see `modes/driven.md`\n",
		"skills/ship/entries/implement.md": LabelLine("steps/review.md") + "x\n",
	}

	for rel, text := range files {
		path := filepath.Join(out, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	err := Check(t.TempDir(), out)
	if err == nil {
		t.Fatal("Check passed mentions an entry and a brief do not carry")
	}

	for _, want := range []string{
		"skills/ship/entries/review.md:4: names steps/fetch.md",
		"subagents/judge.md:4: names modes/driven.md",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Check: %v, want %q", err, want)
		}
	}

	if strings.Contains(err.Error(), "entries/review.md:4: names modes/driven.md") {
		t.Errorf("an entry was refused a section its SKILL.md carries: %v", err)
	}
}
