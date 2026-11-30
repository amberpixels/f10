package testenv

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A child go run under a moved HOME must keep the caches of the HOME the dirs
// were pinned from. Otherwise its read-only module cache lands in a temp dir,
// which t.TempDir cleanup cannot remove.
func TestPinGoDirs(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH")
	}

	for _, name := range []string{"GOPATH", "GOMODCACHE", "GOCACHE", "GOENV"} {
		t.Setenv(name, "") // restores the runner's value after the test
		_ = os.Unsetenv(name)
	}

	pinned, moved := t.TempDir(), t.TempDir()
	PinGoDirs(pinned)

	cmd := exec.Command("go", "env", "GOMODCACHE", "GOCACHE")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HOME=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}

	cmd.Env = append(cmd.Env, "HOME="+moved)

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go env: %v", err)
	}

	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if strings.HasPrefix(line, moved) {
			t.Errorf("%q is under the moved HOME %q", line, moved)
		}
	}
}
