package skillrun

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
)

func TestFind(t *testing.T) {
	s, err := Find(edition.Default, Audit)
	if err != nil {
		t.Fatal(err)
	}

	args, err := s.Args("since   v1.0")
	if err != nil {
		t.Fatal(err)
	}

	if got := s.Prompt(edition.Default, args); got != "/f10:audit since v1.0 --driven" {
		t.Errorf("prompt = %q", got)
	}

	if got := s.Prompt(edition.Default, ""); got != "/f10:audit --driven" {
		t.Errorf("prompt with no window = %q", got)
	}

	if _, err := s.Args("all && /f10:ship"); err == nil {
		t.Error("a second command was taken as a window")
	}

	for _, name := range []string{"ship", "", "Audit"} {
		if _, err := Find(edition.Default, name); !errors.Is(err, ErrNotListed) {
			t.Errorf("Find(%q) = %v, want it not listed", name, err)
		}
	}

	if _, err := Find(edition.Of("acme").WithCuts([]string{Audit}, nil), Audit); !errors.Is(err, ErrNotListed) {
		t.Errorf("a cut skill = %v, want it not listed", err)
	}
}

func TestStore(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "runs")}

	if runs, err := s.List(); err != nil || runs != nil {
		t.Fatalf("no dir yet: %v, %v", runs, err)
	}

	old := Run{ID: "a", Skill: Audit, Worktree: "/w/a", Started: time.Unix(1, 0)}
	newer := Run{ID: "b", Skill: Audit, Worktree: "/w/b", Started: time.Unix(2, 0)}

	for _, r := range []Run{old, newer} {
		if err := s.Save(r); err != nil {
			t.Fatal(err)
		}
	}

	if runs, _ := s.List(); len(runs) != 2 || runs[0].ID != "b" {
		t.Errorf("list = %+v, want the newest first", runs)
	}

	if r, ok := s.At("/w/a"); !ok || r.ID != "a" {
		t.Errorf("at /w/a = %+v, %v", r, ok)
	}

	if _, ok := s.At("/w"); ok {
		t.Error("a parent directory is not the run's")
	}

	if err := errors.Join(s.Remove("a"), s.Remove("a")); err != nil {
		t.Error(err)
	}
}
