package target_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/target"
)

// A problem in the user's file names that file, so only the project's own
// errors take the project.md label, once per problem: a multi-line YAML
// error's continuation lines stay with their file.
func TestLabeledErrors(t *testing.T) {
	got := target.LabeledErrors([]facts.Problem{
		{
			Error:   true,
			File:    "/home/me/.f10/paces.md",
			Message: "/home/me/.f10/paces.md: yaml: line 3:\n  field x not found",
		},
		{Error: true, Message: "agents.x: no flow has an x entry"},
	})
	want := "/home/me/.f10/paces.md: yaml: line 3:\n  field x not found\nproject.md: agents.x: no flow has an x entry"

	if got != want {
		t.Errorf("labeled = %q, want %q", got, want)
	}
}

// The flow check takes the caller's edition from the context, as the daemon
// serves a call under the edition its header names, not its own.
func TestAtChecksTheCallersEdition(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}

	md := "---\nflows:\n  default: plan implement pr review:local pr finish\n---\n# demo\n"
	if err := os.MkdirAll(filepath.Join(dir, ".f10", "instructions"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, ".f10", "instructions", "project.md"), []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := target.At(t.Context(), dir, false, "task"); err != nil {
		t.Fatalf("the default edition refused the flow: %v", err)
	}

	acme := edition.With(t.Context(), edition.Of("acme").WithCuts([]string{"review"}, nil))

	_, err = target.At(acme, dir, false, "task")
	if err == nil || !strings.Contains(err.Error(), "review is a skill the acme edition cuts") {
		t.Errorf("At under acme cutting review = %v", err)
	}

	if _, err := target.At(acme, dir, false, "config"); err != nil {
		t.Errorf("config must still run to show the problem: %v", err)
	}
}
