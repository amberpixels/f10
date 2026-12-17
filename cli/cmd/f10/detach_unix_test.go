//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// The detach hook must be main's first statement: Detach runs this test
// binary as its middle process, which goes through main, so the target runs
// only when main starts it before doing anything else.
func TestMainRunsTheDetachHookFirst(t *testing.T) {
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
