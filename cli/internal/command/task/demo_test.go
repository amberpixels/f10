package task_test

import (
	"path/filepath"
	"strings"
	"testing"

	taskcmd "github.com/amberpixels/f10/cli/internal/command/task"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A hands-on demo with no report points at its script, and one with nothing
// at all names only the report it looked for.
func TestNoDemoReport(t *testing.T) {
	root := storage.Root(t.TempDir())

	err := taskcmd.NoDemoReport(root, "GH-1", "GH-1")
	if err == nil || strings.Contains(err.Error(), "demo script") {
		t.Errorf("empty demo dir: %v", err)
	}

	testkit.WriteFile(t, filepath.Join(root.Demo("GH-1"), storage.DemoScript), "1. open the app\n")

	err = taskcmd.NoDemoReport(root, "GH-1", "GH-1")
	if err == nil || !strings.Contains(err.Error(), "neither") ||
		!strings.Contains(err.Error(), "demo script GH-1") {
		t.Errorf("script only: %v", err)
	}
}
