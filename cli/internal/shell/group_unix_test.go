//go:build unix

package shell_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// A cancelled command takes its children with it.
func TestCaptureGroupKillsTheWholeGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan struct{})

	go func() {
		defer close(done)

		_, _ = shell.CaptureGroup(ctx, dir, "", "sh", "-c", "sleep 60 & echo $! > pid.tmp; mv pid.tmp pid; wait")
	}()

	var pid int

	for deadline := time.Now().Add(10 * time.Second); pid == 0; time.Sleep(5 * time.Millisecond) {
		raw, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))

		if time.Now().After(deadline) {
			t.Fatal("the child never started")
		}
	}

	cancel()
	<-done

	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("the child outlived the command")
		}
	}
}
