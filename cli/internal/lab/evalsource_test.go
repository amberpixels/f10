package lab

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// runFolder writes a run folder covering each status, links and .f10/.
func runFolder(t *testing.T, dir string) {
	t.Helper()

	writeFiles(t, dir, map[string]string{
		"before/same.txt":      "same",
		"before/edited.txt":    "abc",
		"before/resized.txt":   "a",
		"before/gone.txt":      "x",
		"before/kind.txt":      "file",
		"after/same.txt":       "same",
		"after/edited.txt":     "abd",
		"after/resized.txt":    "ab",
		"after/new/added.txt":  "n",
		"after/.f10/plan.md":   "p",
		"inputs/task.md":       "# T\n",
		"inputs/scenario.json": `{"prompt":"go"}`,
		DiffFile:               "diff --git a/x b/x\n",
		TranscriptFile:         "{\"type\":\"system\"}\nbroken\n{\"type\":\"result\"}\n",
		TimesFile:              "0\n10\n20\n",
	})

	for _, l := range []struct{ side, name, target string }{
		{"before", "link", "same.txt"},
		{"after", "link", "same.txt"},
		{"before", "moved", "same.txt"},
		{"after", "moved", "edited.txt"},
		{"after", "kind.txt", "same.txt"},
		{"after", "out", "../../outside"},
	} {
		if err := os.Symlink(l.target, filepath.Join(dir, l.side, l.name)); err != nil {
			t.Fatal(err)
		}
	}
}

func openRun(t *testing.T, dir string) Run {
	t.Helper()

	src, err := OpenPath(dir)
	if err != nil {
		t.Fatal(err)
	}

	runs, err := src.Runs(context.Background())
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %v, %v", runs, err)
	}

	run, err := src.Open(context.Background(), runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}

	return run
}

func TestRunFiles(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "feature")
	runFolder(t, dir)

	files, err := openRun(t, dir).Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	want := []File{
		{".f10/plan.md", Added, false}, // the trees decide, though the patch leaves .f10/ out
		{"edited.txt", Modified, false},
		{"gone.txt", Deleted, false},
		{"kind.txt", Modified, true}, // a file on one side, a link on the other
		{"link", Unchanged, true},
		{"moved", Modified, true},
		{"new/added.txt", Added, false},
		{"out", Added, true},
		{"resized.txt", Modified, false},
		{"same.txt", Unchanged, false},
	}

	if len(files) != len(want) {
		t.Fatalf("files = %v\nwant %v", files, want)
	}

	for i := range want {
		if files[i] != want[i] {
			t.Errorf("file %d = %v, want %v", i, files[i], want[i])
		}
	}
}

func TestRunContent(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "feature")
	runFolder(t, dir)

	run := openRun(t, dir)
	ctx := context.Background()

	for _, c := range []struct {
		side Side
		path string
		want string
	}{
		{Before, "edited.txt", "abc"},
		{After, "edited.txt", "abd"},
		{After, "new/added.txt", "n"},
		{After, "out", "../../outside"}, // a link reads as its target, never followed
	} {
		body, err := run.Content(ctx, c.side, c.path)
		if err != nil || string(body) != c.want {
			t.Errorf("%s %s = %q, %v, want %q", c.side, c.path, body, err, c.want)
		}
	}

	if _, err := run.Content(ctx, Before, "new/added.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("before new/added.txt err = %v, want fs.ErrNotExist", err)
	}

	if _, err := run.Content(ctx, After, "../inputs/task.md"); err == nil {
		t.Error("a path out of the tree was read")
	}
}

func TestRunTranscriptInputsDiff(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "feature")
	runFolder(t, dir)

	run := openRun(t, dir)
	ctx := context.Background()

	events, err := run.Transcript(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(events) != 2 || events[0].AtMS != 0 || events[1].AtMS != 20 ||
		string(events[1].Event) != `{"type":"result"}` {
		t.Errorf("events = %+v, want the two JSON lines at 0 and 20", events)
	}

	inputs, err := run.Inputs(ctx)
	if err != nil || len(inputs) != 2 || inputs[0].Name != "scenario.json" || inputs[1].Text != "# T\n" {
		t.Errorf("inputs = %+v, %v", inputs, err)
	}

	diff, err := run.Diff(ctx)
	if err != nil || string(diff) != "diff --git a/x b/x\n" {
		t.Errorf("diff = %q, %v", diff, err)
	}
}

func TestOpenPathRunSummary(t *testing.T) {
	t.Parallel()

	set := t.TempDir()
	dir := filepath.Join(set, "feature")
	runFolder(t, dir)
	writeFiles(t, set, map[string]string{"feature.json": `{"run_dir":"feature","pass":true,"note":"2 skills"}`})

	info := openRun(t, dir).Info()
	if info.ID != "feature" || string(info.Summary) != `{"run_dir":"feature","pass":true,"note":"2 skills"}` ||
		info.Note != "2 skills" {
		t.Errorf("info = %+v", info)
	}

	alone := filepath.Join(t.TempDir(), "alone")
	runFolder(t, alone)

	if info := openRun(t, alone).Info(); info.Summary != nil {
		t.Errorf("summary = %s, want none without a report", info.Summary)
	}
}

func TestOpenPathSet(t *testing.T) {
	t.Parallel()

	set := t.TempDir()
	runFolder(t, filepath.Join(set, "a"))
	writeFiles(t, set, map[string]string{
		"a.json":    `{"run_dir":"a"}`,
		"old.json":  `{"scenario":"old"}`, // before run folders: listed by eval, not by lab
		"up.json":   `{"run_dir":"../a"}`,
		"dots.json": `{"run_dir":".."}`,
		"dot.json":  `{"run_dir":"."}`,
		"gone.json": `{"run_dir":"gone"}`, // the folder is not on this machine
	})

	src, err := OpenPath(set)
	if err != nil {
		t.Fatal(err)
	}

	runs, _ := src.Runs(context.Background())
	if len(runs) != 1 || runs[0].ID != "a" {
		t.Fatalf("runs = %+v, want a alone", runs)
	}

	if _, err := src.Open(context.Background(), "old"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("open old err = %v, want fs.ErrNotExist", err)
	}
}

func TestOpenPathSetWithoutFolders(t *testing.T) {
	t.Parallel()

	set := t.TempDir()
	writeFiles(t, set, map[string]string{"a.json": `{"run_dir":"a"}`})

	if _, err := OpenPath(set); err == nil {
		t.Error("a set with no run folders opened")
	}
}

func TestOpenPathNeither(t *testing.T) {
	t.Parallel()

	if _, err := OpenPath(t.TempDir()); err == nil {
		t.Error("an empty folder opened")
	}
}
