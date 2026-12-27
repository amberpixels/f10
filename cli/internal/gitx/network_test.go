package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/seam"
)

// fakeGit puts a git on PATH that records its env. With hang it then stalls
// the way a fetch on a dead connection does: its child holds git's stderr
// open. Without, it exits at once, so a test reading the env races no timeout.
func fakeGit(t *testing.T, hang bool) string {
	t.Helper()

	bin := t.TempDir()
	env := filepath.Join(bin, "env")
	script := "#!/bin/sh\n" +
		"[ \"$1\" = config ] && exit 1\n" +
		"echo \"$GIT_SSH_COMMAND\" > " + env + "\n"

	if hang {
		script += "sleep 30 >&2 &\nsleep 30\n"
	}

	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_SSH", "")

	return env
}

// A fetch on a remote that never answers returns at NetworkTimeout, even
// though git's child still holds the stderr pipe.
func TestNetworkCallIsBounded(t *testing.T) {
	fakeGit(t, true)

	seam.Swap(t, &NetworkTimeout, 200*time.Millisecond)

	start := time.Now()
	_, err := Exec(t.Context(), t.TempDir(), "-c", "x.y=z", "fetch", "origin")

	if took := time.Since(start); took > networkWaitDelay+2*time.Second {
		t.Fatalf("fetch took %s, want about %s", took, NetworkTimeout+networkWaitDelay)
	}

	if err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Errorf("err = %v, want the timeout named", err)
	}
}

// A network call runs with the ssh keepalive.
func TestNetworkCallKeepsAlive(t *testing.T) {
	env := fakeGit(t, false)

	if _, err := Exec(t.Context(), t.TempDir(), "-c", "x.y=z", "fetch", "origin"); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(env)
	if !strings.Contains(string(raw), "ServerAliveInterval") {
		t.Errorf("GIT_SSH_COMMAND = %q, want the keepalive", strings.TrimSpace(string(raw)))
	}
}

// A user's own ssh command wins over the keepalive.
func TestNetworkCallKeepsTheUsersSSH(t *testing.T) {
	env := fakeGit(t, false)
	t.Setenv("GIT_SSH_COMMAND", "ssh -i mine")

	if _, err := Exec(t.Context(), t.TempDir(), "ls-remote", "origin"); err != nil {
		t.Fatal(err)
	}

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
		if got := remoteSubcommand(strings.Fields(args)) != ""; got != want {
			t.Errorf("remoteSubcommand(%q) = %t, want %t", args, got, want)
		}
	}
}

// A push runs the user's pre-push hook, which may outlast the fetch bound,
// so only the keepalive applies to it.
func TestPushIsNotCutAtTheFetchBound(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\nsleep 1\n"

	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	seam.Swap(t, &NetworkTimeout, 100*time.Millisecond)

	if _, err := Exec(t.Context(), t.TempDir(), "push", "origin", "x"); err != nil {
		t.Errorf("a push slower than the fetch bound failed: %v", err)
	}
}
