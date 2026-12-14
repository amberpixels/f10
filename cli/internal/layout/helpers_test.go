package layout

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx"
)

// binDir is the plugin source's bin/, found from this source file.
func binDir(t *testing.T) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this source file")
	}

	dir, err := filepath.Abs(filepath.Join(filepath.Dir(file), "..", "..", "..", "bin"))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}

	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("the plugin's bin/ not found at %s: %v", dir, err)
	}

	return dir
}

func mkRepo(t *testing.T) string {
	t.Helper()

	dir := gitx.Resolved(t.TempDir())
	run(t, dir, "init", "-q")
	run(t, dir,
		"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false",
		"commit", "--allow-empty", "-q", "-m", "init")

	return dir
}

func addWorktree(t *testing.T, mainRoot string) string {
	t.Helper()

	wt := filepath.Join(t.TempDir(), "wt")
	run(t, mainRoot, "worktree", "add", "-q", wt, "-b", "wt")

	return gitx.Resolved(wt)
}

func writeInstr(t *testing.T, root string, files map[string]string) {
	t.Helper()

	dir := filepath.Join(root, ".f10", "instructions")
	mkdir(t, dir)

	for name, body := range files {
		writeFile(t, filepath.Join(dir, name), body)
	}
}

func mkdir(t *testing.T, dir string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}
