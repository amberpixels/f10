package services

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func mustCompile(t *testing.T, pattern string) *regexp.Regexp {
	t.Helper()

	re, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatal(err)
	}

	return re
}

func TestBaseEnvKeepsWhoThePersonIsAndNothingOfTheProcess(t *testing.T) {
	t.Parallel()

	got := BaseEnv([]string{"HOME=/h", "PATH=/daemon/bin", "SECRET=1", "SHELL=/bin/zsh", "F10_EDITION=x"})

	want := []string{"PATH=" + plainPath, "HOME=/h", "SHELL=/bin/zsh"}
	if !slices.Equal(got, want) {
		t.Errorf("base = %v; want %v", got, want)
	}
}

// A version manager set up in the rc file puts its tools on PATH only in
// an interactive shell, which is what the command must run under.
func TestShellEnvReadsWhatOnlyTheRcFileSets(t *testing.T) {
	t.Parallel()

	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("no zsh here")
	}

	home := t.TempDir()
	tools := filepath.Join(home, "tools")

	rc := "echo noise from the rc file\nexport PATH=\"" + tools + ":$PATH\"\nexport FROM_RC=yes\n"
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}

	env, err := ShellEnv(t.Context(), []string{"PATH=" + plainPath, "HOME=" + home, "SHELL=" + zsh})
	if err != nil {
		t.Fatal(err)
	}

	if path := lookup(env, "PATH"); !strings.HasPrefix(path, tools+":") {
		t.Errorf("PATH = %q; want the rc file's folder first", path)
	}

	if lookup(env, "FROM_RC") != "yes" || lookup(env, "HOME") != home {
		t.Errorf("env = %v", env)
	}

	for _, key := range shellOnly {
		if lookup(env, key) != "" {
			t.Errorf("%s was passed on", key)
		}
	}
}

func TestShellEnvFallsBackToTheBaseWhenTheShellNeverAnswers(t *testing.T) {
	old := shellEnvWait
	shellEnvWait = 300 * time.Millisecond

	t.Cleanup(func() { shellEnvWait = old })

	shell := filepath.Join(t.TempDir(), "stuck")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	base := []string{"PATH=" + plainPath, "SHELL=" + shell}

	env, err := ShellEnv(t.Context(), base)
	if err == nil || !strings.Contains(err.Error(), "did not answer") || !slices.Equal(env, base) {
		t.Errorf("env %v, err %v; want the base and a refusal", env, err)
	}
}

func TestWithVarsLetsTheProjectsOwnWin(t *testing.T) {
	t.Parallel()

	got := withVars([]string{"A=1", "PORT=9", "B=2"}, map[string]string{"PORT": "3000", "C": "3"})
	if want := []string{"A=1", "B=2", "C=3", "PORT=3000"}; !slices.Equal(got, want) {
		t.Errorf("got %v; want %v", got, want)
	}
}

func TestWrapperLineUnderSystemd(t *testing.T) {
	old, oldBus := systemdRun, userBus

	t.Cleanup(func() { systemdRun, userBus = old, oldBus })

	userBus = func() bool { return true }

	plain := Supervisor{Wrapper: []string{"f10", "service", "exec"}}
	scoped := Supervisor{Wrapper: plain.Wrapper, Scope: true}

	systemdRun = func() (string, bool) { return "/usr/bin/systemd-run", true }

	if got := strings.Join(plain.wrapperLine("/s/spec.json"), " "); got != "f10 service exec /s/spec.json" {
		t.Errorf("plain = %q", got)
	}

	want := "/usr/bin/systemd-run --user --scope --quiet --collect -- f10 service exec /s/spec.json"
	if got := strings.Join(scoped.wrapperLine("/s/spec.json"), " "); got != want {
		t.Errorf("scoped = %q", got)
	}

	// a process that only inherited systemd's marker, such as a CI job, has
	// no user bus to ask for a scope
	userBus = func() bool { return false }

	if got := strings.Join(scoped.wrapperLine("/s/spec.json"), " "); got != "f10 service exec /s/spec.json" {
		t.Errorf("with no user bus = %q", got)
	}

	userBus = func() bool { return true }
	systemdRun = func() (string, bool) { return "", false }

	if got := strings.Join(scoped.wrapperLine("/s/spec.json"), " "); got != "f10 service exec /s/spec.json" {
		t.Errorf("with no systemd-run = %q", got)
	}
}

// A command reads the ports of the services started with it and of the
// ones up now, never its own name, and the project's own env wins.
func TestCommandVars(t *testing.T) {
	t.Parallel()

	spec := Spec{
		Service: "web", Port: 3009, Peers: map[string]int{"renderer": 9100, "api-v2": 4009, "web": 1},
		Env: map[string]string{"PORT_API_V2": "7"},
	}

	got := commandVars(spec, func() map[string]int { return map[string]int{"renderer": 9200, "worker": 0} })

	want := map[string]string{"PORT": "3009", "PORT_RENDERER": "9200", "PORT_API_V2": "7"}
	if !maps.Equal(got, want) {
		t.Errorf("vars = %v; want %v", got, want)
	}
}
