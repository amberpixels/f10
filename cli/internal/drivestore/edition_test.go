package drivestore

import (
	"os"
	"path/filepath"
	"testing"
)

// A record keeps the edition its batch started under, and one written
// before the field reads with none, which is f10's.
func TestRecordKeepsItsEdition(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	rec := &Record{Args: []string{"GH-1"}, Edition: "acme"}
	if err := Create(root, rec); err != nil {
		t.Fatal(err)
	}

	got, err := Read(root, rec.Number)
	if err != nil {
		t.Fatal(err)
	}

	if got.Edition != "acme" {
		t.Errorf("edition = %q, want acme", got.Edition)
	}

	old := filepath.Join(root, "state", "batches", "90.yaml")
	if err := os.WriteFile(old, []byte("number: 90\nargs: [GH-2]\ntasks: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err = Read(root, 90)
	if err != nil {
		t.Fatal(err)
	}

	if got.Edition != "" {
		t.Errorf("an old record reads edition %q, want none", got.Edition)
	}
}
