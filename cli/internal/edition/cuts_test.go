package edition

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeMarker(t *testing.T, text string) string {
	t.Helper()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, markerFile), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return root
}

func TestLoad(t *testing.T) {
	t.Parallel()

	full := writeMarker(t, "name: acme\nskills: [plan, ship]\ncut_skills: [review]\ncut_commands: [edition, lab]\n")

	e, err := Load("acme", full, "")
	if err != nil {
		t.Fatal(err)
	}

	if !e.CutsSkill("review") || e.CutsSkill("plan") || !slices.Equal(e.CutCommands(), []string{"edition", "lab"}) {
		t.Errorf("Load(full) cut skills %v, commands %v", e.CutSkills(), e.CutCommands())
	}

	// a marker from before cuts holds the name alone
	if e, err := Load("acme", writeMarker(t, "acme\n"), ""); err != nil || len(e.CutSkills()) != 0 {
		t.Errorf("Load(name-only) = %v, %v", e.CutSkills(), err)
	}

	// a root another edition's process left behind lends nothing
	if e, err := Load("other", full, ""); err != nil || e.Name() != "other" || len(e.CutSkills()) != 0 {
		t.Errorf("Load(mismatched) = %q %v, %v", e.Name(), e.CutSkills(), err)
	}

	// no root: the batch's cuts come from the environment the daemon set
	e, err = Load("acme", "", "review, judge")
	if err != nil || !slices.Equal(e.CutSkills(), []string{"judge", "review"}) {
		t.Errorf("Load(env) = %v, %v", e.CutSkills(), err)
	}

	if e, err := Load("acme", t.TempDir(), ""); err != nil || len(e.CutSkills()) != 0 {
		t.Errorf("Load(no marker) = %v, %v", e.CutSkills(), err)
	}

	// cuts never break == between editions
	if Of("acme").WithCuts([]string{"b", "a"}, nil) != Of("acme").WithCuts([]string{"a", "b"}, nil) {
		t.Error("the same cuts in another order compare unequal")
	}
}

// The daemon learns a caller's cut skills from the call, beside its name.
func TestCutSkillsTravelToTheDaemon(t *testing.T) {
	t.Parallel()

	var got Edition

	h := Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = From(r.Context()) }))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	c := Client(http.DefaultClient, Of("acme").WithCuts([]string{"review"}, []string{"lab"}))

	req, err := http.NewRequest(http.MethodGet, srv.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if got.Name() != "acme" || !slices.Equal(got.CutSkills(), []string{"review"}) {
		t.Errorf("the daemon read %q cutting %v", got.Name(), got.CutSkills())
	}
}

func TestCutCommands(t *testing.T) {
	t.Parallel()

	cuttable, core := []string{"board", "edition", "lab"}, []string{"config", "hook"}

	cut, err := CutCommands([]string{"board", "config"}, cuttable, core)
	if err != nil || !slices.Equal(cut, []string{"edition", "lab"}) {
		t.Errorf("cut %v, %v; want edition lab", cut, err)
	}

	if cut, err := CutCommands(nil, cuttable, core); err != nil || cut != nil {
		t.Errorf("nil keep cut %v, %v", cut, err)
	}

	if _, err := CutCommands([]string{"nope"}, cuttable, core); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("an unknown command was kept: %v", err)
	}
}

// Only an invocation runs a command: a code span or a block's line, never
// the product named in prose.
func TestCutCommandRuns(t *testing.T) {
	t.Parallel()

	text := strings.Join([]string{
		`description: "acme board skill - what changed today"`,
		"Run `acme board --state` to see every task.",
		"Then `f10-state.sh set x; acme lab run` opens it.",
		"```",
		"acme edition build --out x",
		"```",
		"Read `acme board-ish` and `acme boardwalk`.",
		"    acme lab .",
	}, "\n")

	got := cutCommandRuns("skills/x/SKILL.md", text, "acme", []string{"board", "edition", "lab"})

	want := []string{
		"skills/x/SKILL.md:2: runs acme board, which the edition cuts",
		"skills/x/SKILL.md:3: runs acme lab, which the edition cuts",
		"skills/x/SKILL.md:5: runs acme edition, which the edition cuts",
		"skills/x/SKILL.md:8: runs acme lab, which the edition cuts",
	}
	if !slices.Equal(got, want) {
		t.Errorf("cutCommandRuns =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
