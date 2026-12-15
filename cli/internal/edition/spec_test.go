package edition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixture is a source with the skills named and nothing else.
func fixture(t *testing.T, skills ...string) string {
	t.Helper()

	src := t.TempDir()
	for _, s := range skills {
		if err := os.MkdirAll(filepath.Join(src, "skills", s), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	return src
}

func edition(t *testing.T, name string, kept ...string) Spec {
	t.Helper()

	var skills []string
	if len(kept) > 0 {
		skills = kept
	}

	e, err := New(fixture(t, "plan", "review", "ship"), name, skills)
	if err != nil {
		t.Fatal(err)
	}

	return e
}

func TestRenameWord(t *testing.T) {
	cases := []struct{ in, want string }{
		{"run /f10:ship next", "run /acme:ship next"},
		{"`f10 task read <id>`", "`acme task read <id>`"},
		{"# f10 · plan", "# acme · plan"},
		{`"matcher": "f10:.*"`, `"matcher": "acme:.*"`},
		{`"name": "f10",`, `"name": "acme",`},
		{"f10's prose", "acme's prose"},
		{"ends with f10.", "ends with acme."},
		{"ends with f10.\nnext", "ends with acme.\nnext"},
		{"(f10)", "(acme)"},
		{"f10", "acme"},
		// identifiers stay
		{"under .f10/plans", "under .f10/plans"},
		{"~/.local/bin/f10", "~/.local/bin/f10"},
		{"$root/bin/f10", "$root/bin/f10"},
		{"~/.claude/f10/bin/f10-0.100.0", "~/.claude/f10/bin/f10-0.100.0"},
		{"f10-state.shx", "f10-state.shx"},
		{"amberpixels/f10/issues", "amberpixels/f10/issues"},
		{"~/.claude/f10/state", "~/.claude/f10/state"},
		{"f10@amberpixels", "f10@amberpixels"},
		{"f10.FT-716-worktree", "f10.FT-716-worktree"},
		{"F10_ROOTS", "F10_ROOTS"},
		{"f10x af10 f10_y x-f10", "f10x af10 f10_y x-f10"},
		{"f10--v0.1.0", "f10--v0.1.0"},
		// a file of the plugin's bin/ carries the edition's name
		{`"${CLAUDE_PLUGIN_ROOT}"/bin/f10 hook`, `"${CLAUDE_PLUGIN_ROOT}"/bin/acme hook`},
		{`\"${CLAUDE_PLUGIN_ROOT}\"/bin/f10-inject.sh`, `\"${CLAUDE_PLUGIN_ROOT}\"/bin/acme-inject.sh`},
		{`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble`, `"${CLAUDE_PLUGIN_ROOT}/bin/acme" preamble`},
		{"the `bin/f10` shim", "the `bin/acme` shim"},
		{"f10-state.sh set", "acme-state.sh set"},
		{"`f10-cleanup-check.sh prose`", "`acme-cleanup-check.sh prose`"},
	}

	for _, c := range cases {
		if got := string(RenameWord([]byte(c.in), "acme")); got != c.want {
			t.Errorf("RenameWord(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	in := "/f10:ship and `f10 task read`"
	if got := string(RenameWord([]byte(in), DefaultName)); got != in {
		t.Errorf("the default edition rewrote %q to %q", in, got)
	}
}

func TestFences(t *testing.T) {
	src := strings.Join([]string{
		"always",
		"<!-- edition: if review -->",
		"with review",
		"<!-- edition: else -->",
		"without review",
		"<!-- edition: end -->",
		"<!-- edition: if not review -->",
		"no review",
		"<!-- edition: end -->",
		"  <!-- edition: if plan review -->",
		"plan and review",
		"<!-- edition: if ship -->",
		"nested ship",
		"<!-- edition: end -->",
		"<!-- edition: end -->",
		"<!-- a plain comment -->",
		"last",
		"",
	}, "\n")

	cases := []struct {
		name string
		kept []string
		want []string
	}{
		{
			"every skill",
			nil,
			[]string{"always", "with review", "plan and review", "nested ship", "<!-- a plain comment -->", "last"},
		},
		{
			"no review",
			[]string{"plan", "ship"},
			[]string{"always", "without review", "no review", "<!-- a plain comment -->", "last"},
		},
		{
			"review without ship",
			[]string{"plan", "review"},
			[]string{"always", "with review", "plan and review", "<!-- a plain comment -->", "last"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Render("x.md", []byte(src), edition(t, DefaultName, c.kept...))
			if err != nil {
				t.Fatal(err)
			}

			if want := strings.Join(c.want, "\n") + "\n"; string(got) != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestFenceErrors(t *testing.T) {
	cases := []struct{ text, want string }{
		{
			"a\n<!-- edition: if revue -->\nb\n<!-- edition: end -->\n",
			`x.md:2: edition fence names unknown skill "revue"`,
		},
		{"<!-- edition: if review -->\nb\n", "x.md:1: edition if never ended"},
		{"b\n<!-- edition: end -->\n", "x.md:2: edition end with no open if"},
		{"<!-- edition: else -->\n", "x.md:1: edition else with no open if"},
		{
			"<!-- edition: if review -->\n<!-- edition: else -->\n<!-- edition: else -->\n",
			"x.md:3: a second edition else for the if at line 1",
		},
		{"<!-- edition: unless review -->\n", "x.md:1: malformed edition fence"},
		{"<!-- edition: if -->\n", "x.md:1: malformed edition fence"},
		{"<!-- edition: if not plan ship -->\n", "x.md:1: edition if names one or more skills"},
		{"<!-- edition: if review --> trailing\n", "x.md:1: malformed edition fence"},
		{"text <!-- edition: if review -->\n", "x.md:1: an edition fence must be alone on its line"},
	}

	e := edition(t, DefaultName)

	for _, c := range cases {
		_, err := Render("x.md", []byte(c.text), e)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Render(%q) error = %v, want %q", c.text, err, c.want)
		}
	}
}

func TestNew(t *testing.T) {
	src := fixture(t, "plan", "review")

	// the runtime's rule: a name the build takes, the binary must take too
	for _, name := range []string{"Acme", "1acme", "ac_me", "", strings.Repeat("a", 33)} {
		if _, err := New(src, name, nil); err == nil {
			t.Errorf("New(%q) took a bad name", name)
		}

		if _, err := Parse(name); err == nil && name != "" {
			t.Errorf("Parse(%q) takes a name New refuses", name)
		}
	}

	if _, err := New(src, strings.Repeat("a", 32), nil); err != nil {
		t.Errorf("New refuses a 32-letter name the runtime takes: %v", err)
	}

	if _, err := New(
		src,
		"acme",
		[]string{"plan", "deploy"},
	); err == nil ||
		!strings.Contains(err.Error(), `unknown skill "deploy"`) {
		t.Errorf("New with an unknown skill: %v", err)
	}

	e, err := New(src, "acme-2", []string{"review", "plan", "plan"})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Join(e.Skills, ",") != "plan,review" {
		t.Errorf("Skills = %v, want sorted and unique", e.Skills)
	}
}
