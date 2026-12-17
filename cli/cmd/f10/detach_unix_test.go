//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// main hands Detach's middle process to the hook before the command tree
// parses its argv, where "/bin/sh" would be an unknown command.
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
