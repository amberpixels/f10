package state

import "testing"

// A confirmation is the session's own, and a missing file confirms nothing.
func TestEditionConfirmed(t *testing.T) {
	dir := t.TempDir()

	if EditionConfirmed(dir, "s1", "acme") {
		t.Fatal("confirmed with no file")
	}

	for range 2 {
		if err := ConfirmEdition(dir, "s1", "acme"); err != nil {
			t.Fatal(err)
		}
	}

	if !EditionConfirmed(dir, "s1", "acme") {
		t.Fatal("a confirmation was not read back")
	}

	if EditionConfirmed(dir, "s2", "acme") || EditionConfirmed(dir, "s1", "other") {
		t.Fatal("a confirmation leaked to another session or edition")
	}
}
