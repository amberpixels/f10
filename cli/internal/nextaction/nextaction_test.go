package nextaction

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/state"
)

func TestAfter(t *testing.T) {
	e := edition.Of("acme")

	if got, ok := After(e, "task create", "ABC-1", false); !ok || got != "next: /acme:plan ABC-1" {
		t.Errorf("task create = %q, %v", got, ok)
	}

	if got, ok := After(e, "pr create", "ABC-1", false); !ok || got != "next: /acme:review ABC-1" {
		t.Errorf("pr create = %q, %v", got, ok)
	}

	for _, c := range []struct {
		name, path, id string
		held           bool
	}{
		{"a run holds the task", "task create", "ABC-1", true},
		{"no task", "task create", "", false},
		{"no entry", "task read", "ABC-1", false},
	} {
		if got, ok := After(e, c.path, c.id, c.held); ok {
			t.Errorf("%s: printed %q", c.name, got)
		}
	}
}

func TestCommandFor(t *testing.T) {
	e := edition.Of("acme")

	if got := Resume.For(e, "ABC-1"); got != "acme resume ABC-1" {
		t.Errorf("resume = %q", got)
	}

	if got := Catchup.For(e, "ABC-1"); got != "/acme:catchup" {
		t.Errorf("catchup = %q", got)
	}
}

// A session whose plan or ship phase is under way holds its task, so a
// command run inside it prints no static next line; a finished one does not.
func TestHeldBySessionRun(t *testing.T) {
	dir := t.TempDir()

	for _, c := range []struct {
		plan, ship string
		held       bool
	}{
		{"running", "upcoming", true},
		{"done", "running", true},
		{"done", "blocked", true},
		{"done", "done", false},
	} {
		r := state.Fresh("s1")
		r.Plan, r.Ship = c.plan, c.ship

		r.Root = dir
		if err := r.Save(t.Context(), dir, time.Now()); err != nil {
			t.Fatal(err)
		}

		if got := Held(dir, "s1", "", "ABC-1"); got != c.held {
			t.Errorf("plan %s ship %s: held = %v, want %v", c.plan, c.ship, got, c.held)
		}
	}

	if Held(dir, "", "", "ABC-1") {
		t.Error("no session held the task")
	}
}
