package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The stand-in links the running binary as gh, which under go test is this one.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == ghName {
		os.Exit(ghMain(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}

	os.Exit(m.Run())
}
