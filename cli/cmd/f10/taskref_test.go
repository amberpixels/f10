package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/storage"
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

	root := filepath.Join(repo, ".f10")
	if got, want := readFile(t, filepath.Join(root, "stdin")),
		"# Add the index\n\nbody\n\nAfter: [FT-1041: Base \\[task\\]](https://tracker.example/1041)"; strings.TrimSpace(got) != want {
		t.Errorf("driver stdin = %q, want %q", got, want)
	}

	if got := readFile(t, filepath.Join(root, "args")); got != "create --after 1041\n" {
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

// A task's report finds its files itself: the current one of each kind, with
// no path passed. A flag stands in for the file found, and --report for the demo.
func TestTaskReportFindsTheTasksFiles(t *testing.T) {
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	repo := createRepo(t, `case "$1 $2" in
"read 109") echo "# FT-109: Base" ;;
*) echo "no task $2" >&2; exit 1 ;;
esac
`)
	// the report prints the root as git resolves it
	resolved, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}

	root := storage.InRepo(resolved)
	verdict := func(n string) string { return filepath.Join(root.Verdicts("FT-109"), n+".md") }
	demo := filepath.Join(root.Demo("FT-109"), storage.DemoHTML)

	for _, p := range []string{
		root.DebugBrief("FT-109"), root.Plan("FT-109"), filepath.Join(root.Archive(), "FT-109.md"),
		verdict("1"), verdict("2"), demo, filepath.Join(root.Demo("FT-109"), "a.png"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte("text"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	report := func(args ...string) string {
		out, _, err := runAppStdin(t, strings.NewReader(""),
			append([]string{"-C", repo, "task", "report"}, args...)...).streams()
		if err != nil {
			t.Fatalf("report %v: %v", args, err)
		}

		return out
	}

	row := func(label, value string) string { return fmt.Sprintf("%-8s   %s\n", label, value) }
	head := row("task:", "FT-109") + row("title:", "Base") + row("brief:", root.DebugBrief("FT-109"))

	want := head + row("plan:", root.Plan("FT-109")) + row("verdict:", verdict("2")) + row("demo:", demo)
	if out := report("FT-109"); out != want {
		t.Errorf("report =\n%s\nwant\n%s", out, want)
	}

	want = head + row("plan:", "/other.md") + row("verdict:", verdict("2")) + row("report:", demo)
	if out := report("FT-109", "--plan", "/other.md", "--report", demo); out != want {
		t.Errorf("with flags =\n%s\nwant\n%s", out, want)
	}

	// a tree of tasks has no row to say whose a file is
	if out := report("FT-109", "FT-7"); strings.Contains(out, ".md") {
		t.Errorf("several tasks = %q, want no files", out)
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
