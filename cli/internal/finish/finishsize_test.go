package finish

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The branch marks its build generated in a .gitattributes main does not
// have yet, so the size must read the attribute at the branch head.
func TestMeasureBranchSkipsGeneratedAtHead(t *testing.T) {
	r := testkit.InitRepo(t, t.TempDir(), "main")
	r.Commit(testkit.Before, "a.go", "package a\n", "base")
	r.Git("checkout", "-q", "-b", "task")
	r.Commit(testkit.During, ".gitattributes", "dist/** linguist-generated=true\n", "mark the build")
	if err := os.MkdirAll(filepath.Join(r.Dir, "dist"), 0o750); err != nil {
		t.Fatal(err)
	}
	r.Commit(testkit.During, "dist/skill.md", "one\ntwo\nthree\nfour\n", "build")
	r.Commit(testkit.During, "b.go", "package b\n", "code")
	r.Git("checkout", "-q", "main")

	s, ok := measureBranch(t.Context(), r.Dir, "task", "refs/heads/task", "main", "main", true)
	if !ok {
		t.Fatal("no size")
	}

	if s.Files != 2 || s.Lines != 2 || s.Md != 0 {
		t.Fatalf("got %+v, want .gitattributes and b.go alone, one line each", s)
	}
}
