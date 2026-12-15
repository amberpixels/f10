package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/testkit"
)

// task brief prints where the task's brief is saved, and --from moves a raw
// report's brief to the task made from it, naming the task in its header.
func TestTaskBriefCommand(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-5/fix", "")
	t.Chdir(repo)

	md := "---\ntracker:\n  id: DM-###\n---\n# demo\n"
	if err := os.WriteFile(filepath.Join(repo, ".f10", "instructions", "project.md"), []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}

	want := filepath.Join(repo, ".f10", "debug", "DM-5.md")

	r := runApp(t, "task", "brief", "DM-5")
	if r.err != nil || !strings.HasSuffix(strings.TrimSpace(r.combined), filepath.Join("debug", "DM-5.md")) {
		t.Fatalf("task brief = %q, %v", r.combined, r.err)
	}

	slug := filepath.Join(repo, ".f10", "debug", "save-loses-the-title.md")
	if err := os.MkdirAll(filepath.Dir(slug), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(slug, []byte("task:\nreproduction: full\ncause: a.go:3\n\n## Report\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if r := runApp(t, "task", "brief", "DM-5", "--from", slug); r.err != nil {
		t.Fatalf("task brief --from: %v\n%s", r.err, r.combined)
	}

	raw, err := os.ReadFile(want)
	if err != nil || !strings.HasPrefix(string(raw), "task: DM-5\nreproduction: full\n") {
		t.Errorf("the bound brief reads %q, %v", raw, err)
	}

	if _, err := os.Stat(slug); !os.IsNotExist(err) {
		t.Errorf("the brief still sits under its slug: %v", err)
	}

	// a file outside debug/ is refused and left where it is
	outside := filepath.Join(repo, "notes.md")
	if err := os.WriteFile(outside, []byte("reproduction: full\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if r := runApp(t, "task", "brief", "DM-6", "--from", outside); r.err == nil {
		t.Errorf("a file outside debug/ was bound:\n%s", r.combined)
	}
}
