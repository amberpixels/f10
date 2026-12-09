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
		{"Run it as `steps/review.md` point 2 says.\n", "defers to steps/review.md"},
		{"Read `${CLAUDE_PLUGIN_ROOT}/modes/help.md`.\n", "does not write"},
		{
			"Follow the **fetch** step.\n" + LabelLine("steps/fetch.md") + "Then the **review** step.\n",
			"follows the review step",
		},
		{"Follow the **fetch** step.\n" + LabelLine("steps/fetch.md") + "# fetch\n" + LabelLine("modes/x.md") +
			"as `steps/review.md` point 1 says\n", ""},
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
