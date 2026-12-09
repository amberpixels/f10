package state

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
)

func TestDirOfNamesTheEdition(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(dirEnv, "")

	if got, want := DirOf(edition.Default), filepath.Join(home, ".claude", "f10", "state"); got != want {
		t.Errorf("f10's state dir = %s, want %s", got, want)
	}

	if got, want := DirOf(edition.Of("acme")), filepath.Join(home, ".claude", "acme", "state"); got != want {
		t.Errorf("acme's state dir = %s, want %s", got, want)
	}

	t.Setenv(dirEnv, "/elsewhere")

	for _, e := range []edition.Edition{edition.Default, edition.Of("acme")} {
		if got := DirOf(e); got != "/elsewhere" {
			t.Errorf("%s's state dir under %s = %s, want the override", e.Name(), dirEnv, got)
		}
	}
}

// The daemon finds every edition's sessions: each ~/.claude/<name>/state
// whose name is an edition's, never a Claude Code dir that is not one.
func TestDirsFindsEveryEdition(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(dirEnv, "")

	for _, d := range []string{"acme/state", "projects", "Bad_Name/state", "plugins/cache"} {
		if err := os.MkdirAll(filepath.Join(home, ".claude", d), 0o750); err != nil {
			t.Fatal(err)
		}
	}

	var got []string
	for _, d := range Dirs() {
		got = append(got, d.Edition.Name()+"="+d.Dir)
	}

	want := []string{
		"f10=" + filepath.Join(home, ".claude", "f10", "state"),
		"acme=" + filepath.Join(home, ".claude", "acme", "state"),
	}
	if !slices.Equal(got, want) {
		t.Errorf("Dirs = %v, want %v", got, want)
	}

	t.Setenv(dirEnv, "/elsewhere")

	if d := Dirs(); len(d) != 1 || d[0].Dir != "/elsewhere" {
		t.Errorf("Dirs under %s = %v, want the override alone", dirEnv, d)
	}
}

// bin/f10-state.sh reads its own edition's state dir, both run from the
// plugin and through the ~/.claude/<edition>/statusline link.
func TestRenderReadsItsEditionsDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this source file")
	}

	home := t.TempDir()
	plugin := filepath.Join(t.TempDir(), "acme")

	for _, d := range []string{filepath.Join(plugin, "bin"), filepath.Join(plugin, ".claude-plugin"), filepath.Join(home, ".claude", "acme")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	manifest := filepath.Join(plugin, ".claude-plugin", "plugin.json")
	if err := os.WriteFile(manifest, []byte(`{"name": "acme"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	src, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh"))
	if err != nil {
		t.Fatal(err)
	}

	script := filepath.Join(plugin, "bin", "f10-state.sh")
	if err := os.WriteFile(script, src, 0o755); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(home, ".claude", "acme", "statusline")
	if err := os.Symlink(script, link); err != nil {
		t.Fatal(err)
	}

	// a project record in f10's dir alone: acme's render shows nothing
	f10Dir, acmeDir := filepath.Join(home, ".claude", "f10", "state"), filepath.Join(home, ".claude", "acme", "state")
	for _, d := range []string{f10Dir, acmeDir} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	r := Run{Session: "s", Root: "/work/app"}
	if err := r.Save(t.Context(), f10Dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(ProjectPath(f10Dir, "s"), []byte("0a0a0a0a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	render := func(path string) string {
		t.Helper()

		// the link is the status line's command, which renders with no verb
		args := []string{"render", "s"}
		if filepath.Base(path) == "statusline" {
			args = []string{"s"}
		}

		cmd := exec.Command(path, args...)
		cmd.Env = append(os.Environ(),
			"HOME="+home, dirEnv+"=", "F10_INBOX_DIR=", "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1")

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("render %s: %v", path, err)
		}

		return string(out)
	}

	for _, path := range []string{script, link} {
		if got := render(path); got != "" {
			t.Errorf("%s renders %q from f10's state, want nothing", path, got)
		}
	}

	if err := os.WriteFile(ProjectPath(acmeDir, "s"), []byte("0a0a0a0a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{script, link} {
		if got := render(path); got != " acme" {
			t.Errorf("%s renders %q from acme's state, want its name", path, got)
		}
	}
}
