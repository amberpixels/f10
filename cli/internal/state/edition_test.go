package state

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// A run keeps the edition of the session that started it, whichever
// edition's writer saves it later. Not parallel: it sets the process edition.
func TestRunKeepsItsEdition(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })

	dir := t.TempDir()

	if err := Fresh("f").Save(t.Context(), dir, time.Unix(1_800_000_000, 0)); err != nil {
		t.Fatal(err)
	}

	edition.SetProcess(edition.Of("acme"))

	r, _ := LoadOrFresh(dir, "f")
	if err := r.Save(t.Context(), dir, time.Unix(1_800_000_001, 0)); err != nil {
		t.Fatal(err)
	}

	if r, _ = LoadOrFresh(dir, "f"); r.Edition != "" {
		t.Errorf("an f10 run saved by acme reads edition %q, want none (f10)", r.Edition)
	}

	if a := Fresh("a"); a.Edition != "acme" {
		t.Errorf("a fresh run under acme has edition %q", a.Edition)
	}

	a := Fresh("a")
	if err := a.Save(t.Context(), dir, time.Unix(1_800_000_000, 0)); err != nil {
		t.Fatal(err)
	}

	if got, _ := LoadOrFresh(dir, "a"); got.Edition != "acme" {
		t.Errorf("an acme run reads back edition %q", got.Edition)
	}
}
