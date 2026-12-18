package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func runState(t *testing.T, args ...string) (string, int) {
	t.Helper()

	r := runApp(t, append([]string{"state"}, args...)...)
	if r.err == nil {
		return r.combined, 0
	}

	// the exit handler prints the message; the test's handler keeps it in err
	return r.combined + r.err.Error(), testkit.ExitCode(r.err)
}

func TestStateCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("F10_STATE_DIR", dir)
	t.Setenv("F10_SESSION_ID", "s1")

	for _, args := range [][]string{
		{"task", "GH-7", "https://github.com/acme/app/issues/7"},
		{"set", "ship", "blocked", "judge"},
		// free prose: a leading dash and a help word are text, not flags
		{"note", "push rejected", "-f was needed"},
		{"ask", "--help\n1. retry? [no | yes]"},
		{"wait", "GH-6"},
	} {
		if out, code := runState(t, args...); code != 0 {
			t.Fatalf("%q: exit %d\n%s", args, code, out)
		}
	}

	r, err := state.Load(state.Path(dir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if r.Task != "GH-7" || r.Ship != "blocked" || r.Leaf != "judge" || r.Next != "-f was needed" ||
		r.Ask != "--help 1. retry? [no | yes]" || r.Wait != "GH-6" {
		t.Errorf("state %+v", r)
	}

	// running clears the wait with the ask, so a resumed ship carries neither
	if out, code := runState(t, "set", "ship", "running", "implement"); code != 0 {
		t.Fatalf("running: exit %d\n%s", code, out)
	}

	if r, err = state.Load(state.Path(dir, "s1")); err != nil || r.Wait != "" || r.Ask != "" {
		t.Errorf("after running: %+v, %v", r, err)
	}

	// a typo exits 2 and names itself, so step prose cannot hide it
	if out, code := runState(t, "set", "shp", "running"); code != 2 || !strings.Contains(out, "unknown phase 'shp'") {
		t.Errorf("typo: exit %d\n%s", code, out)
	}

	if out, code := runState(t, "note"); code != 2 || !strings.Contains(out, "note needs a reason") {
		t.Errorf("missing argument: exit %d\n%s", code, out)
	}

	// no session: nothing written, still exit 0
	t.Setenv("F10_SESSION_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")

	if out, code := runState(t, "set", "plan", "done"); code != 0 {
		t.Errorf("no session: exit %d\n%s", code, out)
	}
}

// bin/f10-state.sh only renders: a writer verb is a usage error, and the
// binary beside it is never called, so prose that still types the script
// fails loudly instead of writing.
func TestStateScriptRefusesWriters(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, _ := runtime.Caller(0)
	src, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh"))
	if err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	script := filepath.Join(bin, "f10-state.sh")
	called := filepath.Join(bin, "called")

	if err := os.WriteFile(script, src, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bin, "f10"), []byte("#!/bin/sh\ntouch "+called+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"set", "ship", "done"}, {"done", "catchup"}, {"show"}} {
		var stderr bytes.Buffer

		cmd := exec.Command(script, args...)
		cmd.Stderr = &stderr

		err := cmd.Run()

		ee, ok := err.(*exec.ExitError) //nolint:errorlint // exec returns it unwrapped
		if !ok || ee.ExitCode() != 2 || !strings.Contains(stderr.String(), "render") {
			t.Errorf("%v: err %v, stderr %q", args, err, stderr.String())
		}
	}

	if _, err := os.Stat(called); err == nil {
		t.Error("the script called the binary")
	}
}
