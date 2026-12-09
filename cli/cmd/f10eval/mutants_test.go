package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMutantsChecksFields(t *testing.T) {
	t.Parallel()

	ok := `"why":"w","file":"steps/a.md","find":"x","replace":"","check":"captured"`

	for name, c := range map[string]struct {
		body string
		err  string
	}{
		"valid":         {`{"no-split":{` + ok + `}}`, ""},
		"bad name":      {`{"No_Split":{` + ok + `}}`, "must be lower-kebab"},
		"no why":        {`{"m":{"file":"steps/a","find":"x"}}`, "mutant m: no why"},
		"no file":       {`{"m":{"why":"w","find":"x"}}`, "mutant m: no file"},
		"no find":       {`{"m":{"why":"w","file":"steps/a"}}`, "mutant m: no find"},
		"same":          {`{"m":{"why":"w","file":"steps/a","find":"x","replace":"x"}}`, "changes nothing"},
		"outside":       {`{"m":{"why":"w","file":"../a","find":"x"}}`, "outside the plugin"},
		"absolute":      {`{"m":{"why":"w","file":"/etc/a","find":"x"}}`, "outside the plugin"},
		"not copied":    {`{"m":{"why":"w","file":"cli/go.mod","find":"x","check":"captured"}}`, "in none of the plugin dirs"},
		"no check":      {`{"m":{"why":"w","file":"steps/a","find":"x"}}`, "mutant m: no check"},
		"unknown check": {`{"m":{"why":"w","file":"steps/a","find":"x","check":"rubric"}}`, `check "rubric" is not one the scenario runs`},
		"not an object": {`[]`, "mutants.json"},
	} {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "s", "scenario.json"),
			`{"prompt":"p","checks":["captured"],"captured":{"tasks":1}}`)
		writeFile(t, filepath.Join(dir, "s", mutantsFile), c.body)

		list, err := loadScenarios(dir, "")
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, want %q", name, err, c.err)
		}

		if c.err == "" && list[0].Mutants["no-split"].File != "steps/a.md" {
			t.Errorf("%s: mutants %+v", name, list[0].Mutants)
		}
	}

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "s", "scenario.json"), `{"prompt":"p"}`)

	if list, err := loadScenarios(dir, ""); err != nil || list[0].Mutants != nil {
		t.Errorf("no mutants.json: %v, %+v, want no mutants", err, list)
	}
}

func TestApplyMutant(t *testing.T) {
	t.Parallel()

	m := Mutant{Why: "w", File: "steps/a.md", Find: "keep\ndrop me\n", Replace: "keep\n"}

	for name, c := range map[string]struct {
		body, want, err string
	}{
		"once":    {"head\nkeep\ndrop me\ntail\n", "head\nkeep\ntail\n", ""},
		"absent":  {"head\n", "", "mutant m is stale: steps/a.md no longer contains its text"},
		"twice":   {"keep\ndrop me\nkeep\ndrop me\n", "", "mutant m is stale: steps/a.md contains its text 2 times"},
		"no file": {"", "", "mutant m is stale: steps/a.md does not exist"},
	} {
		dir := t.TempDir()
		if name != "no file" {
			writeFile(t, filepath.Join(dir, m.File), c.body)
		}

		err := applyMutant(dir, "m", m)
		if (err == nil) != (c.err == "") || err != nil && err.Error() != c.err {
			t.Errorf("%s: %v, want %q", name, err, c.err)

			continue
		}

		if c.want != "" {
			got, _ := os.ReadFile(filepath.Join(dir, m.File))
			if string(got) != c.want {
				t.Errorf("%s: %q, want %q", name, got, c.want)
			}
		}
	}
}

func TestCopyPluginKeepsTheRuntimeDirs(t *testing.T) {
	t.Parallel()

	root, dst := t.TempDir(), t.TempDir()
	for _, f := range []string{"bin/f10", "steps/capture.md", ".claude-plugin/plugin.json", ".git/HEAD", "ts/node_modules/x", "cli/go.mod"} {
		writeFile(t, filepath.Join(root, f), f)
	}

	if err := copyPlugin(root, filepath.Join(dst, "plugin")); err != nil {
		t.Fatal(err)
	}

	var got []string

	_ = filepath.WalkDir(dst, func(path string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			rel, _ := filepath.Rel(filepath.Join(dst, "plugin"), path)
			got = append(got, rel)
		}

		return nil
	})

	slices.Sort(got)

	if want := []string{".claude-plugin/plugin.json", "bin/f10", "steps/capture.md"}; !slices.Equal(got, want) {
		t.Errorf("copied %q, want %q", got, want)
	}
}

// fakeEditionBuild is an f10 whose `edition build` copies the source to the
// out dir unrendered, and also into the returned dir, which outlives the
// run's temp dir, so the test sees what the build was handed.
func fakeEditionBuild(t *testing.T) (string, string) {
	t.Helper()

	dir := t.TempDir()
	bin, seen := filepath.Join(dir, "f10"), filepath.Join(dir, "seen")
	script := `#!/bin/sh
[ "$1 $2 $3 $5" = "edition build --source --out" ] || exit 2
mkdir -p "$6" "` + seen + `" && cp -R "$4/." "$6" && cp -R "$4/." "` + seen + `"
`

	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	return bin, seen
}

// A mutant arm runs claude on a copy of the plugin, never the checkout, and
// the checkout's file stays as it was.
//
//nolint:paralleltest // fakeClaude sets PATH
func TestMutantArmRunsACopy(t *testing.T) {
	log := fakeClaude(t, "")
	root := turnsRoot(t)
	writeFile(t, filepath.Join(root, "steps", "capture.md"), "keep\ndrop me\n")

	bin, seen := fakeEditionBuild(t)
	s := Scenario{
		Name: "s", Task: "EV-1", Prompt: "p", arm: "mutant:m", bin: bin,
		Mutants: map[string]Mutant{"m": {Why: "w", File: "steps/capture.md", Find: "drop me\n"}},
	}

	def, _, _ := agentctl.Profile{}.Resolve()
	o := options{permission: "acceptEdits", budget: "1"}

	rep := runIn(t.Context(), root, s, o, def, runOut{}, nil)
	if rep.Error != "" || rep.Arm != "mutant:m" || rep.Plugin != mutantBuild {
		t.Fatalf("report %+v", rep)
	}

	body, _ := os.ReadFile(log)
	if !strings.Contains(string(body), "--plugin-dir ") || strings.Contains(string(body), "--plugin-dir "+root) {
		t.Errorf("call %q, want the mutant's own build, not the checkout", body)
	}

	if got, _ := os.ReadFile(filepath.Join(seen, "steps", "capture.md")); string(got) != "keep\n" {
		t.Errorf("the mutant's build holds %q, want the mutated source", got)
	}

	if got, _ := os.ReadFile(filepath.Join(root, "steps", "capture.md")); string(got) != "keep\ndrop me\n" {
		t.Errorf("the checkout's file changed: %q", got)
	}

	s.Mutants["m"] = Mutant{Why: "w", File: "steps/capture.md", Find: "gone"}

	rep = runIn(t.Context(), root, s, o, def, runOut{}, nil)
	if !strings.Contains(rep.Error, "mutant m is stale") {
		t.Errorf("a stale mutant at run time: %q", rep.Error)
	}
}

// A scenario with mutants and no arms field runs f10, then each mutant, and
// a stale mutant is refused before the build.
//
//nolint:paralleltest // fakeClaude sets PATH
func TestArmsWithMutantsOnly(t *testing.T) {
	s := Scenario{Name: "s", Mutants: map[string]Mutant{"b": {}, "a": {}}}

	plan, err := planRuns([]Scenario{s}, options{repeat: 1}, "/out", build{f10: "f10"}, armsOf, armProfile)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, p := range plan {
		got = append(got, filepath.Base(p.path)+"="+p.s.arm)
	}

	want := []string{"s.f10.json=f10", "s.mutant-a.json=mutant:a", "s.mutant-b.json=mutant:b"}
	if !slices.Equal(got, want) {
		t.Errorf("plan %q, want %q", got, want)
	}

	log := fakeClaude(t, "")
	root := turnsRoot(t)
	writeFile(t, filepath.Join(root, "evals", "scenarios", "s", "scenario.json"),
		`{"prompt":"p","checks":["rubric"],"rubric":{"lines":["a"],"reply":true}}`)
	writeFile(t, filepath.Join(root, "evals", "scenarios", "s", mutantsFile),
		`{"m":{"why":"w","file":"steps/capture.md","find":"gone","check":"rubric"}}`)
	writeFile(t, filepath.Join(root, "steps", "capture.md"), "here\n")

	err = armsMain(t.Context(), &bytes.Buffer{}, root, []string{"-scenario", "s"})
	if err == nil || !strings.Contains(err.Error(), "mutant m is stale: steps/capture.md no longer contains its text") {
		t.Errorf("err = %v, want the stale mutant named", err)
	}

	if _, err := os.Stat(log); err == nil {
		t.Error("claude was called for a stale mutant")
	}
}

func TestArmsTableMutantColumn(t *testing.T) {
	t.Parallel()

	var runs []Report

	for range 3 {
		f10 := armRun(armF10, true, 3, 30)
		f10.Checks = []Check{{Name: "captured", Pass: true}}
		mut := armRun("mutant:no-split", false, 3, 30)
		mut.Checks = []Check{{Name: "captured", Pass: false}}
		runs = append(runs, mut, f10)
	}

	var b bytes.Buffer
	writeArmsTable(&b, &styles{}, runs, map[string]Mutant{"no-split": {Check: "captured"}})
	out := b.String()

	if head := strings.Fields(row(out, "f10")); len(head) < 2 || head[0] != "f10" || head[1] != "mutant:no-split" {
		t.Errorf("header %q, want f10 before the mutant", head)
	}

	if !strings.Contains(out, "mutant:no-split is caught when its check captured row is worse than f10") ||
		strings.Contains(out, "each plain arm") {
		t.Errorf("want the mutant reading and no plain-arm line:\n%s", out)
	}

	for _, r := range []string{"check captured", "pass"} {
		got := row(out, r)
		if !strings.Contains(got, "0/3") || !strings.Contains(got, "worse") || strings.Contains(got, "f10 only") {
			t.Errorf("row %q = %q, want the mutant 0/3 and worse\n%s", r, got, out)
		}
	}
}

// Every mutant applies to this tree, so a change that rewrites a mutated rule
// fails here until it updates the mutant too.
func TestMutantsApplyToTree(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..", "..")

	scenarios, err := loadScenarios(filepath.Join(root, "evals", "scenarios"), "")
	if err != nil {
		t.Fatal(err)
	}

	n := 0

	for _, s := range scenarios {
		n += len(s.Mutants)

		if err := checkMutants(root, s); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}

	if n == 0 {
		t.Error("no scenario carries a mutant")
	}
}
