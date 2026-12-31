package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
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

	t.Setenv("XDG_CONFIG_HOME", "") // go's config follows HOME, never the developer's own

	pinned, moved := newGoHome(t), newGoHome(t)
	PinGoDirs(pinned)
	t.Setenv("HOME", moved)

	out, err := exec.Command("go", "env", "GOMODCACHE", "GOCACHE").Output()
	if err != nil {
		t.Fatalf("go env: %v", err)
	}

	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if strings.HasPrefix(line, moved) {
			t.Errorf("%q is under the moved HOME %q", line, moved)
		}
	}
}

// newGoHome is an empty HOME with go's telemetry off. In a new HOME go starts
// a process that writes telemetry after go itself ended, which can race the
// cleanup of the dir.
func newGoHome(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)

	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(config, "go", "telemetry")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("off"), 0o600); err != nil {
		t.Fatal(err)
	}

	return home
}
