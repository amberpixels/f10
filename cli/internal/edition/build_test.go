package edition

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// repoRoot is the plugin source: this checkout's root.
var repoRoot = filepath.Join("..", "..", "..")

// testCommands stands in for `f10 help --agent`, which only the command tree
// can print. cmd/f10's edition test checks the real one reaches the skills.
const testCommands = "f10 0.0.0 commands, one per line\nf10 task read [task-id] - write the task to stdout\n"

func build(t *testing.T, name string, skills []string) string {
	t.Helper()

	e, err := New(repoRoot, name, skills)
	if err != nil {
		t.Fatal(err)
	}

	e.Commands = []byte(testCommands)

	out := filepath.Join(t.TempDir(), name)
	if _, err := Build(repoRoot, out, e); err != nil {
		t.Fatal(err)
	}

	return out
}

// files lists every file under root, relative to it.
func files(t *testing.T, root string) []string {
	t.Helper()

	var out []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, err := filepath.Rel(root, path)
		out = append(out, rel)

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// The default edition writes skills with their prose inlined, the subagent
// briefs and bin/. hooks.json and plugin.json match the source byte for byte.
// It writes no steps/, conventions/ or modes/ of its own.
func TestDefaultEdition(t *testing.T) {
	out := build(t, DefaultName, nil)

	for _, rel := range []string{pluginFile, hooksFile} {
		want, err := os.ReadFile(filepath.Join(repoRoot, rel))
		if err != nil {
			t.Fatal(err)
		}

		have, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(have, want) {
			t.Errorf("%s differs from its source", rel)
		}
	}

	for _, dir := range []string{"steps", "conventions", "modes"} {
		if _, err := os.Stat(filepath.Join(out, dir)); err == nil {
			t.Errorf("the build wrote %s/, whose text the skills carry", dir)
		}
	}

	want := []string{
		filepath.Join("skills", "plan", "SKILL.md"), filepath.Join("bin", "f10"),
		filepath.Join(briefsDir, "review-local.md"), filepath.Join(briefsDir, "judge.md"),
	}

	for _, rel := range want {
		if _, err := os.Stat(filepath.Join(out, rel)); err != nil {
			t.Errorf("the default build has no %s", rel)
		}
	}

	for _, rel := range files(t, out) {
		if filepath.Ext(rel) != ".md" {
			continue
		}

		data, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil {
			t.Fatal(err)
		}

		if bytes.Contains(data, fenceStart) {
			t.Errorf("%s keeps an edition fence", rel)
		}
	}

	src, err := os.Stat(filepath.Join(repoRoot, "bin", "f10"))
	if err != nil {
		t.Fatal(err)
	}

	built, err := os.Stat(filepath.Join(out, "bin", "f10"))
	if err != nil {
		t.Fatal(err)
	}

	if built.Mode().Perm() != src.Mode().Perm() {
		t.Errorf("bin/f10 mode %v, want %v", built.Mode().Perm(), src.Mode().Perm())
	}
}

// Every step a run used to load is in the built skill, ship's flow steps in
// its entry files. The lists are frozen from the old preamble table: plan's
// preloads on a task id, and ship's on the default flow up to its review.
func TestSameProseReachesTheModel(t *testing.T) {
	out := build(t, DefaultName, nil)

	// the core is all a skill carries of the conventions, and no command
	// reference: a run reads a command's --help when it needs a flag
	conventions := []string{"core"}

	for skill, steps := range map[string][]string{
		// a description reaches plan and ship as a transient task, so neither
		// carries capture
		"plan":    {"investigate", "plan"},
		"capture": {"capture", "capture-adapter"},
		"ship": {
			"investigate", "plan", "judge", "implement", "catchup", "pr", "handoff", "review", "resolve",
			"cleanup", "ci",
		},
		"debug":   {"debug"},
		"judge":   {"judge"},
		"resolve": {"review", "resolve", "review-ci"},
		"ci":      {"ci", "catchup"},
	} {
		data, err := os.ReadFile(filepath.Join(out, "skills", skill, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}

		carried, err := SkillSteps(filepath.Join(out, "skills", skill))
		if err != nil {
			t.Fatal(err)
		}

		for _, s := range steps {
			if !slices.Contains(carried, s) {
				t.Errorf("skills/%s carries %v, without %s", skill, carried, s)
			}
		}

		for _, c := range conventions {
			if !bytes.Contains(data, []byte(LabelLine("conventions/"+c+".md"))) {
				t.Errorf("skills/%s does not carry conventions/%s.md", skill, c)
			}
		}

		if bytes.Contains(data, []byte(testCommands)) {
			t.Errorf("skills/%s carries the command reference", skill)
		}
	}
}

// Claude Code 2.1.340 loaded a 254 KB skill whole, so a skill past
// shipCeiling must be measured again before it ships. A driven batch runs plan,
// then ship, in one session, each with its own copy of the conventions.
// pairCeiling keeps the two near half of a 200k-token context.
const (
	shipCeiling = 260_000
	pairCeiling = 400_000
)

func TestBuiltSkillSizes(t *testing.T) {
	out := build(t, DefaultName, nil)

	size := func(skill string) int {
		info, err := os.Stat(filepath.Join(out, "skills", skill, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}

		return int(info.Size())
	}

	skills, err := SourceSkills(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range skills {
		if n := size(s); n > shipCeiling {
			t.Errorf("skills/%s is %d bytes, past the %d measured to load whole", s, n, shipCeiling)
		}
	}

	if n := size("plan") + size("ship"); n > pairCeiling {
		t.Errorf("plan and ship together are %d bytes, past %d", n, pairCeiling)
	}
}

// identifier is a token the name rule leaves alone on purpose. A token outside
// it means new prose put the word in a context the rule does not foresee.
var (
	tokenRe    = regexp.MustCompile(`[\w.~/@$-]*f10[\w.~/@$-]*`)
	identifier = regexp.MustCompile(`[./-]f10|f10[-@_/]|f10\.\w|\wf10|f10\w`)
)

func TestProbeEdition(t *testing.T) {
	all, err := SourceSkills(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	var kept []string

	for _, s := range all {
		if s != "review" {
			kept = append(kept, s)
		}
	}

	out := build(t, "acme", kept)

	if _, err := os.Stat(filepath.Join(out, "skills", "review")); err == nil {
		t.Error("the cut review skill was written")
	}

	// the runtime reads the cuts back from the marker
	if m, err := ReadMarker(out); err != nil || m.Name != "acme" || !slices.Equal(m.CutSkills, []string{"review"}) ||
		slices.Contains(m.Skills, "review") {
		t.Errorf("the marker reads %+v, %v; want acme cutting review", m, err)
	}

	var plugin struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}

	readJSON(t, filepath.Join(out, pluginFile), &plugin)

	var source struct {
		Version string `json:"version"`
	}

	readJSON(t, filepath.Join(repoRoot, pluginFile), &source)

	if plugin.Name != "acme" || plugin.Version != source.Version {
		t.Errorf("plugin.json name %q version %q, want acme %q", plugin.Name, plugin.Version, source.Version)
	}

	hooks, err := os.ReadFile(filepath.Join(out, hooksFile))
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Contains(hooks, []byte(`"matcher": "acme:.*"`)) || bytes.Contains(hooks, []byte(`"f10:.*"`)) {
		t.Errorf("hooks.json's skill matcher was not renamed:\n%s", hooks)
	}

	for _, rel := range files(t, out) {
		if strings.HasPrefix(rel, "bin"+string(filepath.Separator)) {
			continue
		}

		data, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil {
			t.Fatal(err)
		}

		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "/f10:") {
				t.Errorf("%s:%d: /f10: survived: %s", rel, i+1, line)
			}

			for _, tok := range tokenRe.FindAllString(line, -1) {
				if !identifier.MatchString(strings.TrimRight(tok, ".")) {
					t.Errorf("%s:%d: f10 survived outside an identifier: %q", rel, i+1, tok)
				}
			}
		}
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func TestBuildReplacesAPreviousBuild(t *testing.T) {
	e, err := DefaultSpec(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	e.Commands = []byte(testCommands)

	out := filepath.Join(t.TempDir(), "dist", "f10")

	if _, err := Build(repoRoot, out, e); err != nil {
		t.Fatal(err)
	}

	stray := filepath.Join(out, "skills", "gone", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(stray), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(stray, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Build(repoRoot, out, e); err != nil {
		t.Fatalf("a second build into the same out: %v", err)
	}

	if _, err := os.Stat(stray); err == nil {
		t.Error("the second build kept a file the first one's out held")
	}

	entries, err := os.ReadDir(filepath.Dir(out))
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 {
		t.Errorf("the build left temporary directories beside out: %v", entries)
	}
}

func TestBuildRefusesOut(t *testing.T) {
	e, err := DefaultSpec(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	notBuild := t.TempDir()
	if err := os.WriteFile(filepath.Join(notBuild, "notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	// another plugin checkout holds a plugin.json but no build marker
	plugin := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plugin, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(plugin, pluginFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	abs, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(t.TempDir(), "src")
	if err := os.Symlink(abs, link); err != nil {
		t.Fatal(err)
	}

	skillsLink := filepath.Join(t.TempDir(), "skills")
	if err := os.Symlink(filepath.Join(abs, "skills"), skillsLink); err != nil {
		t.Fatal(err)
	}

	cases := []struct{ out, want string }{
		{repoRoot, "holds the source"},
		{filepath.Join(repoRoot, ".."), "holds the source"},
		{filepath.Join(repoRoot, "skills", "x"), "inside the source's skills/"},
		{notBuild, "not a previous build"},
		{plugin, "not a previous build"},
		{link, "holds the source"},
		{skillsLink, "inside the source's skills/"},
	}

	for _, c := range cases {
		if _, err := Build(repoRoot, c.out, e); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Build into %s: %v, want %q", c.out, err, c.want)
		}
	}

	if data, err := os.ReadFile(filepath.Join(notBuild, "notes.txt")); err != nil || string(data) != "mine" {
		t.Error("a refused build touched the out directory")
	}

	if _, err := os.Stat(filepath.Join(plugin, pluginFile)); err != nil {
		t.Error("a refused build touched the other plugin checkout")
	}
}

// A build that cuts a command its kept skills run fails, naming the line.
func TestBuildRefusesACutCommandASkillRuns(t *testing.T) {
	t.Parallel()

	e, err := New(repoRoot, "acme", nil)
	if err != nil {
		t.Fatal(err)
	}

	e.Commands = []byte(testCommands)
	e.CutCommands = []string{"lab", "task"}

	_, err = Build(repoRoot, filepath.Join(t.TempDir(), "acme"), e)
	if err == nil || !strings.Contains(err.Error(), "runs acme task, which the edition cuts") {
		t.Fatalf("Build = %v, want a refusal naming acme task", err)
	}

	if strings.Contains(err.Error(), "runs acme lab") {
		t.Errorf("no skill runs acme lab, yet the build names it:\n%v", err)
	}
}

// A cut command named only in a ship entry file still fails the build, because
// flow next prints that file to the model.
func TestBuildRefusesACutCommandAnEntryRuns(t *testing.T) {
	t.Parallel()

	e, err := New(repoRoot, "acme", nil)
	if err != nil {
		t.Fatal(err)
	}

	e.Commands = []byte(testCommands)
	e.CutCommands = []string{"demo"}

	_, err = Build(repoRoot, filepath.Join(t.TempDir(), "acme"), e)
	if err == nil || !strings.Contains(err.Error(), "skills/ship/"+EntriesDir+"/") {
		t.Fatalf("Build = %v, want a refusal naming a ship entry file", err)
	}
}

// A custom edition's skills type its own name, so its build names the shim
// after it. The default edition's shim keeps f10's.
func TestBuildNamesTheShimAfterTheEdition(t *testing.T) {
	if p := LauncherPath(build(t, DefaultName, nil), DefaultName); p != "" {
		t.Errorf("the default edition has a shim of its own name at %s", p)
	}

	out := build(t, "acme", nil)
	bin := LauncherPath(out, "acme")

	info, err := os.Stat(bin)
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("bin/acme = %v, %v; want an executable file", info, err)
	}

	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}

	stub := filepath.Join(t.TempDir(), "stub")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(t.Context(), bin, "--shim-resolve")
	cmd.Env = append(os.Environ(), "F10_SHIM_BIN="+stub, "F10_BIN_DIR="+t.TempDir())

	got, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(got)) != stub {
		t.Errorf("bin/acme --shim-resolve = %q, %v; want %s", got, err, stub)
	}
}

// A build carries the reference pages its prose cites, since the installed
// plugin has no docs/ of its own, and carries no page nothing cites.
func TestBuildCarriesTheCitedDocs(t *testing.T) {
	out := build(t, "f10", nil)

	cited := map[string]bool{}

	for _, f := range files(t, out) {
		// a carried page's own citations are not followed
		if strings.HasPrefix(filepath.ToSlash(f), docsDir+"/") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(out, f))
		if err != nil {
			t.Fatal(err)
		}

		for _, m := range docCitation.FindAllSubmatch(data, -1) {
			cited[string(m[1])] = true
		}
	}

	if len(cited) == 0 {
		t.Fatal("the built prose cites no reference page, so this test checks nothing")
	}

	for name := range cited {
		if _, err := os.Stat(filepath.Join(out, docsDir, name)); err != nil {
			t.Errorf("%s/%s is cited and not carried: %v", docsDir, name, err)
		}
	}

	carried, err := os.ReadDir(filepath.Join(out, docsDir))
	if err != nil {
		t.Fatal(err)
	}

	for _, d := range carried {
		if !cited[d.Name()] {
			t.Errorf("%s/%s is carried and nothing cites it", docsDir, d.Name())
		}
	}
}

// A citation of a page the source lacks fails the build, naming the file
// that cites it.
func TestBuildRefusesAMissingCitedDoc(t *testing.T) {
	built := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(built, "SKILL.md"),
		[]byte("See `docs/absent-page.md`.\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	err := writeCitedDocs(repoRoot, built, Spec{Name: DefaultName}, &Summary{})
	if err == nil || !strings.Contains(err.Error(), "SKILL.md cites docs/absent-page.md") {
		t.Errorf("err = %v, want the citing file and the page named", err)
	}
}

// A skill carries only the steps it follows: the binary prepares its input,
// so plan holds no step that reads or readies a task, and debug ends at its
// brief with no step that makes or plans one.
func TestSkillsCarryNoPreparingSteps(t *testing.T) {
	out := build(t, DefaultName, nil)

	for skill, absent := range map[string][]string{
		"plan":  {"fetch", "stale", "judge", "debug"},
		"debug": {"plan", "judge", "capture", "capture-adapter", "fetch", "stale", "investigate"},
	} {
		data, err := os.ReadFile(filepath.Join(out, "skills", skill, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}

		for _, s := range absent {
			if bytes.Contains(data, []byte(LabelLine("steps/"+s+".md"))) {
				t.Errorf("skills/%s still carries steps/%s.md", skill, s)
			}
		}
	}
}
