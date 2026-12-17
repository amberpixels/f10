//go:build unix

package shell_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// clientEnv runs the test binary as a stand-in client: it detaches a target
// that writes its pid to the dir, records that Detached returned, then waits.
const clientEnv = "F10_TEST_DETACH_CLIENT"

func runClient(dir string) {
	err := shell.Detached("/bin/sh", "-c", `echo $$ > "$0/pid.tmp" && mv "$0/pid.tmp" "$0/pid" && exec sleep 30`, dir)
	if err != nil {
		_ = os.WriteFile(filepath.Join(dir, "error"), []byte(err.Error()), 0o600)
		os.Exit(1)
	}

	_ = os.WriteFile(filepath.Join(dir, "returned"), nil, 0o600)

	time.Sleep(30 * time.Second)
	os.Exit(0)
}

// An agent host stops a background command by killing its process tree, by
// parent pid. A detached process must already be out of that tree once
// Detached returns, so it outlives the client that started it.
func TestDetachedOutlivesTheClientsTree(t *testing.T) {
	dir := t.TempDir()

	client := exec.Command(os.Args[0], "-test.run=^$")
	client.Env = append(os.Environ(), clientEnv+"="+dir)

	if err := client.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = client.Process.Kill(); _ = client.Wait() })

	target := waitPid(t, dir)
	t.Cleanup(func() { _ = syscall.Kill(target, syscall.SIGKILL) })

	tree := descendants(t, client.Process.Pid)
	if ppid := parentOf(t, target); ppid == client.Process.Pid || tree[target] {
		t.Fatalf("the detached process (ppid %d) is still in the client's (pid %d) tree", ppid, client.Process.Pid)
	}

	for pid := range tree {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}

	_ = client.Process.Kill()
	_ = client.Wait()

	time.Sleep(100 * time.Millisecond)

	if err := syscall.Kill(target, 0); err != nil {
		t.Errorf("the detached process died with the client's tree: %v", err)
	}
}

// waitPid waits for the client to report Detached returned and the target to
// write its pid, and fails on the client's error.
func waitPid(t *testing.T, dir string) int {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)

	for time.Now().Before(deadline) {
		if msg, err := os.ReadFile(filepath.Join(dir, "error")); err == nil {
			t.Fatalf("Detached: %s", msg)
		}

		_, returned := os.Stat(filepath.Join(dir, "returned"))

		raw, err := os.ReadFile(filepath.Join(dir, "pid"))
		if err == nil && returned == nil {
			pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
			if err != nil {
				t.Fatal(err)
			}

			return pid
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatal("Detached did not return with the target running")

	return 0
}

// descendants is every process under root, by parent pid, as a tree kill
// finds them.
func descendants(t *testing.T, root int) map[int]bool {
	t.Helper()

	children := map[int][]int{}

	for line := range strings.SplitSeq(ps(t, "-A", "-o", "pid=,ppid="), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}

		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		children[ppid] = append(children[ppid], pid)
	}

	tree := map[int]bool{}
	queue := []int{root}

	for len(queue) > 0 {
		for _, c := range children[queue[0]] {
			if !tree[c] {
				tree[c] = true
				queue = append(queue, c)
			}
		}

		queue = queue[1:]
	}

	return tree
}

func parentOf(t *testing.T, pid int) int {
	t.Helper()

	ppid, err := strconv.Atoi(strings.TrimSpace(ps(t, "-o", "ppid=", "-p", strconv.Itoa(pid))))
	if err != nil {
		t.Fatal(err)
	}

	return ppid
}

func ps(t *testing.T, args ...string) string {
	t.Helper()

	out, err := exec.Command("ps", args...).Output()
	if err != nil {
		t.Fatalf("ps %v: %v", args, err)
	}

	return string(out)
}

// The caller's Stdout and Stderr, the daemon log for a spawned daemon, reach
// the target as its fd 1 and 2, each on its own stream.
func TestDetachHandsTheTargetItsOutput(t *testing.T) {
	dir := t.TempDir()
	stdout, stderr := create(t, filepath.Join(dir, "out")), create(t, filepath.Join(dir, "err"))

	d := shell.Detach{Exe: "/bin/sh", Args: []string{"-c", "echo out; echo err >&2"}, Stdout: stdout, Stderr: stderr}
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)

	for {
		out, _ := os.ReadFile(stdout.Name())
		errOut, _ := os.ReadFile(stderr.Name())

		if string(out) == "out\n" && string(errOut) == "err\n" {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("stdout = %q, stderr = %q; want \"out\" and \"err\" on their own streams", out, errOut)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func create(t *testing.T, path string) *os.File {
	t.Helper()

	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = f.Close() })

	return f
}
