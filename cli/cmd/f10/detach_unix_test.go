//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// main hands Detach's middle process to the detach hook before the command
// tree parses its argv: otherwise "/bin/sh" is an unknown command and the
// target never runs. That the hook is main's first statement is kept by
// main's own comment, not shown here.
func TestMainRunsTheDetachHook(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")

	if err := (shell.Detach{Exe: "/bin/sh", Args: []string{"-c", `: > "$0"`, ran}}).Start(); err != nil {
		t.Fatalf("Detach through main: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ran); err == nil {
			return
		}

		if time.Now().After(deadline) {
			t.Fatal("the middle process did not start its target")
		}

		time.Sleep(20 * time.Millisecond)
	}
}
