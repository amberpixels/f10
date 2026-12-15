package edition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// plugin writes a built plugin's marker, and its baked layer when baked.
func plugin(t *testing.T, name string, baked bool) string {
	t.Helper()

	root := t.TempDir()

	marker, err := Marker{Name: name, Baked: baked}.encode()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, markerFile), marker, 0o600); err != nil {
		t.Fatal(err)
	}

	if baked {
		if err := writeFile(
			filepath.Join(root, instructionsDir, "project.md"),
			[]byte("---\ntraces: on\n---\n"),
			0o644,
		); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func TestBakedDir(t *testing.T) {
	t.Parallel()

	acme := Of("acme")

	t.Run("the process's own root", func(t *testing.T) {
		t.Parallel()

		root := plugin(t, "acme", true)
		if dir, problem := BakedDir(
			acme,
			root,
			t.TempDir(),
		); dir != filepath.Join(root, "instructions") ||
			problem != "" {
			t.Errorf("dir = %q, problem = %q", dir, problem)
		}
	})

	t.Run("an edition that bakes nothing", func(t *testing.T) {
		t.Parallel()

		if dir, problem := BakedDir(acme, plugin(t, "acme", false), t.TempDir()); dir != "" || problem != "" {
			t.Errorf("dir = %q, problem = %q", dir, problem)
		}
	})

	t.Run("no root, and the edition never ran here", func(t *testing.T) {
		t.Parallel()

		if dir, problem := BakedDir(acme, "", t.TempDir()); dir != "" || problem != "" {
			t.Errorf("dir = %q, problem = %q", dir, problem)
		}
	})

	// the daemon, the batch child, MCP and the remote service
	t.Run("no root, read from the record", func(t *testing.T) {
		t.Parallel()

		home, root := t.TempDir(), plugin(t, "acme", true)
		RecordRoot(home, acme, root)

		if dir, problem := BakedDir(acme, "", home); dir != filepath.Join(root, "instructions") || problem != "" {
			t.Errorf("dir = %q, problem = %q", dir, problem)
		}

		// another edition's root in this process's environment lends nothing
		if dir, _ := BakedDir(acme, plugin(t, "other", true), home); dir != filepath.Join(root, "instructions") {
			t.Errorf("dir = %q, want the recorded root's", dir)
		}
	})

	t.Run("a root of another edition is never recorded", func(t *testing.T) {
		t.Parallel()

		home := t.TempDir()
		RecordRoot(home, acme, plugin(t, "other", true))

		if _, err := os.Stat(rootRecord(home, acme)); err == nil {
			t.Error("another edition's root was recorded")
		}
	})

	// a failed write must not read as an edition that bakes nothing
	t.Run("an empty record", func(t *testing.T) {
		t.Parallel()

		home := t.TempDir()
		if err := writeFile(rootRecord(home, acme), nil, 0o600); err != nil {
			t.Fatal(err)
		}

		if dir, problem := BakedDir(acme, "", home); dir != "" || !strings.Contains(problem, "is empty") {
			t.Errorf("dir = %q, problem = %q", dir, problem)
		}
	})

	// a session from a build that was since removed, such as a task worktree's
	t.Run("a recorded root that is gone, of a build that bakes nothing", func(t *testing.T) {
		t.Parallel()

		home, old := t.TempDir(), plugin(t, "acme", false)
		RecordRoot(home, acme, old)

		if err := os.RemoveAll(old); err != nil {
			t.Fatal(err)
		}

		if dir, problem := BakedDir(acme, "", home); dir != "" || problem != "" {
			t.Errorf("dir = %q, problem = %q; want neither, since nothing is baked", dir, problem)
		}
	})

	// an edition that stops baking must not keep its old root's error
	t.Run("the record follows a build that no longer bakes", func(t *testing.T) {
		t.Parallel()

		home, old := t.TempDir(), plugin(t, "acme", true)
		RecordRoot(home, acme, old)
		RecordRoot(home, acme, plugin(t, "acme", false))

		if err := os.RemoveAll(old); err != nil {
			t.Fatal(err)
		}

		if dir, problem := BakedDir(acme, "", home); dir != "" || problem != "" {
			t.Errorf("dir = %q, problem = %q", dir, problem)
		}
	})

	// F10_STATE_DIR is one dir for every edition
	t.Run("two editions record in one dir", func(t *testing.T) {
		t.Parallel()

		dir, a, b := t.TempDir(), plugin(t, "acme", true), plugin(t, "other", true)
		RecordRoot(dir, acme, a)
		RecordRoot(dir, Of("other"), b)

		if got, _ := BakedDir(acme, "", dir); got != filepath.Join(a, "instructions") {
			t.Errorf("acme reads %q, want its own root's", got)
		}
	})

	// a plugin update moves the plugin's directory
	t.Run("a recorded root that is gone, then recorded again", func(t *testing.T) {
		t.Parallel()

		home, old := t.TempDir(), plugin(t, "acme", true)
		RecordRoot(home, acme, old)

		if err := os.RemoveAll(old); err != nil {
			t.Fatal(err)
		}

		dir, problem := BakedDir(acme, "", home)
		if dir != "" || !strings.Contains(problem, "is gone") || !strings.Contains(problem, old) {
			t.Errorf("dir = %q, problem = %q", dir, problem)
		}

		now := plugin(t, "acme", true)
		RecordRoot(home, acme, now)

		if dir, problem := BakedDir(acme, "", home); dir != filepath.Join(now, "instructions") || problem != "" {
			t.Errorf("after the update: dir = %q, problem = %q", dir, problem)
		}
	})
}
