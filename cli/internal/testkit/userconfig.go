package testkit

import (
	"os"
	"path/filepath"
	"testing"
)

func WriteUserFile(t *testing.T, home, name, body string) {
	t.Helper()

	path := filepath.Join(home, ".f10", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
