package edition

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// embed keeps no mode bits, so the shim and the scripts under bin/ must come
// out executable.
func TestMaterializeSource(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	fsys := fstest.MapFS{
		"bin/f10":                    {Data: []byte("#!/bin/sh\n")},
		"skills/plan/SKILL.md":       {Data: []byte("# plan\n")},
		".claude-plugin/plugin.json": {Data: []byte(`{"name": "f10", "version": "1.2.3"}`)},
	}

	if err := MaterializeSource(fsys, dir); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Join(dir, "bin", "f10"))
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("bin/f10 is not executable: %v %v", info, err)
	}

	info, err = os.Stat(filepath.Join(dir, "skills", "plan", "SKILL.md"))
	if err != nil || info.Mode().Perm()&0o111 != 0 {
		t.Errorf("SKILL.md: %v %v, want a plain file", info, err)
	}

	if v, err := SourceVersion(dir); err != nil || v != "1.2.3" {
		t.Errorf("SourceVersion = %q, %v", v, err)
	}
}

// A team step lands where the build carries it: steps/ for its text, and a
// ship entry that includes it, so flow next prints it with its overlay.
func TestBuildCarriesATeamStep(t *testing.T) {
	t.Parallel()

	src := t.TempDir()
	if err := CopySource(repoRoot, src); err != nil {
		t.Fatal(err)
	}

	step := filepath.Join(t.TempDir(), "e2e.md")
	if err := os.WriteFile(step, []byte("# Step · e2e - run the browser suite\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	name, err := AddTeamStep(src, step)
	if err != nil || name != "e2e" {
		t.Fatalf("AddTeamStep = %q, %v", name, err)
	}

	e, err := New(src, "acme", nil)
	if err != nil {
		t.Fatal(err)
	}

	e.Commands = []byte(testCommands)
	e.Runtime, e.PluginVersion = "0.100.0", "1.2.0"

	out := filepath.Join(t.TempDir(), "acme")
	if _, err := Build(src, out, e); err != nil {
		t.Fatal(err)
	}

	entry, err := os.ReadFile(filepath.Join(out, "skills", "ship", EntriesDir, "e2e.md"))
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Contains(CarriedSteps(entry), "e2e") || !strings.Contains(string(entry), "run the browser suite") {
		t.Errorf("the entry does not carry the team step:\n%s", entry)
	}

	m, err := ReadMarker(out)
	if err != nil || m.Runtime != "0.100.0" {
		t.Errorf("marker = %+v, %v; want runtime 0.100.0", m, err)
	}

	src10, err := os.ReadFile(filepath.Join(repoRoot, pluginFile))
	if err != nil {
		t.Fatal(err)
	}

	built, err := os.ReadFile(filepath.Join(out, pluginFile))
	if err != nil {
		t.Fatal(err)
	}

	// only the version moves: key order and indentation stay as written
	want := strings.Replace(
		string(RenameWord(src10, "acme")),
		`"version": "`+mustVersion(t)+`"`,
		`"version": "1.2.0"`,
		1,
	)
	if string(built) != want {
		t.Errorf("plugin.json:\n%s\nwant:\n%s", built, want)
	}
}

func mustVersion(t *testing.T) string {
	t.Helper()

	v, err := SourceVersion(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	return v
}

func TestAddTeamStepRefusesAnF10Step(t *testing.T) {
	t.Parallel()

	src := t.TempDir()
	if err := CopySource(repoRoot, src); err != nil {
		t.Fatal(err)
	}

	step := filepath.Join(t.TempDir(), "review.md")
	if err := os.WriteFile(step, []byte("# mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := AddTeamStep(src, step); err == nil || !strings.Contains(err.Error(), "already has a review") {
		t.Fatalf("AddTeamStep = %v, want a refusal", err)
	}
}
