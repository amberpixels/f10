package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/seam"
)

// fakeGit puts a git on PATH that records its env, then hangs the way a
// fetch on a dead connection does: its child holds git's stderr open.
func fakeGit(t *testing.T) string {
	t.Helper()

	bin := t.TempDir()
	env := filepath.Join(bin, "env")
	script := "#!/bin/sh\n" +
		"[ \"$1\" = config ] && exit 1\n" +
		"echo \"$GIT_SSH_COMMAND\" > " + env + "\n" +
		"sleep 30 >&2 &\n" +
		"sleep 30\n"

	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_SSH", "")

	return env
}

// A fetch on a remote that never answers returns at NetworkTimeout, even
// though git's child still holds the stderr pipe, and runs with keepalive.
func TestNetworkCallIsBoundedAndKeepsAlive(t *testing.T) {
	env := fakeGit(t)

	seam.Swap(t, &NetworkTimeout, 200*time.Millisecond)

	start := time.Now()
	_, err := Exec(t.Context(), t.TempDir(), "-c", "x.y=z", "fetch", "origin")

	if took := time.Since(start); took > networkWaitDelay+2*time.Second {
		t.Fatalf("fetch took %s, want about %s", took, NetworkTimeout+networkWaitDelay)
	}

	if err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Errorf("err = %v, want the timeout named", err)
	}

	raw, _ := os.ReadFile(env)
	if !strings.Contains(string(raw), "ServerAliveInterval") {
		t.Errorf("GIT_SSH_COMMAND = %q, want the keepalive", strings.TrimSpace(string(raw)))
	}
}

// A user's own ssh command wins over the keepalive.
func TestNetworkCallKeepsTheUsersSSH(t *testing.T) {
	env := fakeGit(t)
	t.Setenv("GIT_SSH_COMMAND", "ssh -i mine")

	seam.Swap(t, &NetworkTimeout, 500*time.Millisecond)

	_, _ = Exec(t.Context(), t.TempDir(), "ls-remote", "origin")

	if raw, _ := os.ReadFile(env); strings.TrimSpace(string(raw)) != "ssh -i mine" {
		t.Errorf("GIT_SSH_COMMAND = %q, want the user's", strings.TrimSpace(string(raw)))
	}
}

func TestTalksToRemote(t *testing.T) {
	t.Parallel()

	for args, want := range map[string]bool{
		"fetch origin":           true,
		"-C dir push origin x":   true,
		"-c a=b ls-remote o":     true,
		"--no-pager pull":        true,
		"rev-parse HEAD":         false,
		"-c remote.fetch=x log":  false,
		"config --get push.auto": false,
	} {
		if got := talksToRemote(strings.Fields(args)); got != want {
			t.Errorf("talksToRemote(%q) = %t, want %t", args, got, want)
		}
	}
}
