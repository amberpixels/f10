package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// Create links the body's After: line to the base task before the driver
// sees it, and still passes the base's number as --after.
func TestTaskCreateLinksTheAfterLine(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	repo := createRepo(t, `case "$1" in
read) echo "# FT-1041: Base [task]" ;;
url) echo https://tracker.example/1041 ;;
create) echo 1043 ;;
esac
`)

	out, _, err := runAppStdin(t, strings.NewReader("# Add the index\n\nbody\n\nAfter: FT-1041\n"), "-C",
		repo, "task", "create").streams()
	if err != nil || out != "FT-1043\n" {
		t.Fatalf("create = %q, %v", out, err)
	}

	storage := filepath.Join(repo, ".f10")
	if got, want := readFile(t, filepath.Join(storage, "stdin")),
		"# Add the index\n\nbody\n\nAfter: [FT-1041: Base \\[task\\]](https://tracker.example/1041)"; strings.TrimSpace(got) != want {
		t.Errorf("driver stdin = %q, want %q", got, want)
	}

	if got := readFile(t, filepath.Join(storage, "args")); got != "create --after 1041\n" {
		t.Errorf("driver args = %q", got)
	}

	// the new task answers from the ledger without the tracker
	k := ledger.LookupRefs(t.Context(), target.ProjectOf(t.Context(), repo), []string{"FT-1043", "FT-1041"})
	if k["FT-1043"].Title != "Add the index" || k["FT-1043"].URL != "https://tracker.example/1041" ||
		k["FT-1041"].URL != "https://tracker.example/1041" {
		t.Errorf("ledger refs = %+v", k)
	}
}

// The command prints a line per argument, in order: a known task linked, an
// unknown one bare with a note and exit 0, a bundle as typed.
func TestTaskRefCommand(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	repo := createRepo(t, `case "$1 $2" in
"read 109") echo "# FT-109: Base" ;;
"url 109") echo https://tracker.example/109 ;;
*) echo "no task $2" >&2; exit 1 ;;
esac
`)

	out, warn, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "ref", "--md", "FT-7", "109",
		"FT-1+FT-2").streams()
	if err != nil {
		t.Fatalf("ref: %v", err)
	}

	if want := "FT-7\n[FT-109: Base](https://tracker.example/109)\nFT-1+FT-2\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}

	if !strings.Contains(warn, "FT-7") || strings.Contains(warn, "FT-109") {
		t.Errorf("stderr = %q, want a note for FT-7 alone", warn)
	}

	out, _, err = runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "ref", "FT-109").streams()
	if err != nil || out != "FT-109 (Base)\n" {
		t.Errorf("plain ref = %q, %v", out, err)
	}
}

// `task report` prints the facts block: one task's rows, else a row per
// task in order, a task the tracker does not know bare, and never exit 3.
func TestTaskReportCommand(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	repo := createRepo(t, `case "$1 $2" in
"read 109") echo "# FT-109: Base" ;;
"url 109") echo https://tracker.example/109 ;;
"read 110") echo "# FT-110: Next" ;;
"url 110") echo https://tracker.example/110 ;;
*) echo "no task $2" >&2; exit 1 ;;
esac
`)

	out, _, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "report", "FT-109").streams()
	if err != nil {
		t.Fatalf("report: %v", err)
	}

	if want := "task:    FT-109\ntitle:   Base\nurl:   ↗ https://tracker.example/109\n"; out != want {
		t.Errorf("one task = %q, want %q", out, want)
	}

	out, _, err = runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "report", "FT-109", "110", "FT-7").streams()
	if err != nil {
		t.Fatalf("report: %v", err)
	}

	if want := "FT-109:  ↗ https://tracker.example/109\nFT-110:  ↗ https://tracker.example/110\nFT-7\n"; out != want {
		t.Errorf("several tasks = %q, want %q", out, want)
	}
}

// One task's report asks the driver for the API's address when the ref it
// cached has none, so a task read before the driver gave one still gets it.
func TestTaskReportAsksForAMissingAPIURL(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	repo := createRepo(t, `case "$1 $2" in
"read 109") echo "# FT-109: Base" ;;
"url 109") echo https://tracker.example/109 ;;
"api-url 109") [ -f "$here/has-api" ] || exit 3; echo https://api.tracker.example/pages/109 ;;
*) echo "no task $2" >&2; exit 1 ;;
esac
`)

	report := func() string {
		out, _, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "report", "FT-109").streams()
		if err != nil {
			t.Fatalf("report: %v", err)
		}

		return out
	}

	if out := report(); strings.Contains(out, "api:") {
		t.Errorf("before the driver gives one = %q, want no api row", out)
	}

	if err := os.WriteFile(filepath.Join(repo, ".f10", "has-api"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if out := report(); !strings.Contains(out, "api:   ↗ https://api.tracker.example/pages/109\n") {
		t.Errorf("cached ref = %q, want the api row", out)
	}
}

// Artifact flags add their rows in the report's order, under the task's, the
// labels aligned to the widest, paths made absolute and empty flags dropped.
func TestTaskReportArtifacts(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	repo := createRepo(t, `case "$1 $2" in
"read 109") echo "# FT-109: Base" ;;
"url 109") echo https://tracker.example/109 ;;
*) echo "no task $2" >&2; exit 1 ;;
esac
`)
	branch := strings.TrimSpace(testkit.Git(t, repo, "branch", "--show-current"))

	out, _, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "report", "FT-109",
		"--pr", "https://github.com/acme/app/pull/4", "--commit", "abc1234", "--commit", "def5678",
		"--branch", "--plan", "plans/FT-109.md", "--handoff", "", "--checks", "green").streams()
	if err != nil {
		t.Fatalf("report: %v", err)
	}

	row := func(label, marker, value string) string { return fmt.Sprintf("%-7s %s %s\n", label, marker, value) }
	want := row("task:", " ", "FT-109") + row("title:", " ", "Base") + row("url:", "↗", "https://tracker.example/109") +
		row("plan:", " ", filepath.Join(repo, "plans", "FT-109.md")) + row("branch:", " ", branch) +
		row("commit:", " ", "abc1234") + row("commit:", " ", "def5678") +
		row("pr:", "↗", "https://github.com/acme/app/pull/4") + row("checks:", " ", "green")
	if out != want {
		t.Errorf("report =\n%s\nwant\n%s", out, want)
	}

	// several tasks keep their tree, and the artifacts follow as a block of their own
	out, _, err = runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "report", "FT-109", "FT-7",
		"--commit", "abc1234").streams()
	if err != nil || out != "FT-109:  ↗ https://tracker.example/109\nFT-7\ncommit:   abc1234\n" {
		t.Errorf("several tasks = %q, %v", out, err)
	}
}

// --children hangs the parent's open subtasks under it on tree lines, in
// After: order, each row with its title and url.
func TestTaskReportChildren(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	repo := createRepo(t, `case "$1 $2" in
"read 71") echo "# FT-71: Parent" ;;
"url 71") echo https://tracker.example/71 ;;
"children 71") echo '[
  {"id":"72","title":"one","url":"https://tracker.example/72","state":"open"},
  {"id":"73","title":"two","url":"https://tracker.example/73","state":"open","after":"72"},
  {"id":"75","title":"done","url":"https://tracker.example/75","state":"closed"},
  {"id":"74","title":"three","url":"https://tracker.example/74","state":"open"}]' ;;
*) echo "no task $2" >&2; exit 1 ;;
esac
`)

	out, _, err := runAppStdin(t, strings.NewReader(""), "-C", repo, "task", "report", "--children", "FT-71").streams()
	if err != nil {
		t.Fatalf("report: %v", err)
	}

	want := "FT-71        Parent\n" +
		"│            ↗ https://tracker.example/71\n" +
		"├─ FT-72     one\n" +
		"│  │         ↗ https://tracker.example/72\n" +
		"│  └─ FT-73  two\n" +
		"│            ↗ https://tracker.example/73\n" +
		"└─ FT-74     three\n" +
		"             ↗ https://tracker.example/74\n"
	if out != want {
		t.Errorf("children =\n%s\nwant\n%s", out, want)
	}
}
