package lab

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shared is the before tree both compared runs start from.
var shared = map[string]string{
	"before/one.txt":    "1",
	"before/both.txt":   "b",
	"before/differ.txt": "d",
	"before/gone.txt":   "g",
	"before/still.txt":  "s",
}

// pairRun writes a run folder of the shared before tree plus after, and
// opens it.
func pairRun(t *testing.T, dir string, before, after map[string]string) Run {
	t.Helper()

	files := maps.Clone(before)
	for p, body := range after {
		files["after/"+p] = body
	}

	writeFiles(t, dir, files)

	return openRun(t, dir)
}

func TestCompare(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	a := pairRun(t, filepath.Join(root, "a"), shared, map[string]string{
		"one.txt": "1a", "both.txt": "B", "differ.txt": "da", "still.txt": "s", "new.txt": "n",
	})
	b := pairRun(t, filepath.Join(root, "b"), shared, map[string]string{
		"one.txt": "1", "both.txt": "B", "differ.txt": "db", "still.txt": "s",
	})

	for _, run := range []string{"a", "b"} {
		if err := os.Symlink("still.txt", filepath.Join(root, run, "after", "link")); err != nil {
			t.Fatal(err)
		}
	}

	c, err := Compare(context.Background(), a, b)
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]ComparedFile{}
	for _, f := range c.Files {
		got[f.Path] = f
	}

	for _, want := range []ComparedFile{
		{Path: "both.txt", A: Modified, B: Modified, Same: true},
		{Path: "differ.txt", A: Modified, B: Modified},
		{Path: "gone.txt", A: Deleted, B: Deleted, Same: true},
		{Path: "link", A: Added, B: Added, Same: true, Link: true},
		{Path: "new.txt", A: Added, B: Unchanged},
		{Path: "one.txt", A: Modified, B: Unchanged},
		{Path: "still.txt", A: Unchanged, B: Unchanged, Same: true},
	} {
		if got[want.Path] != want {
			t.Errorf("%s = %+v, want %+v", want.Path, got[want.Path], want)
		}
	}

	if len(c.Files) != 7 || c.Files[0].Path != "both.txt" || c.A.ID != "a" || c.B.ID != "b" {
		t.Errorf("comparison = %+v", c)
	}

	s := c.Swapped()
	if s.A.ID != "b" || s.B.ID != "a" || c.Files[4].A != Added ||
		s.Files[4] != (ComparedFile{Path: "new.txt", A: Unchanged, B: Added}) {
		t.Errorf("swapped = %+v, original now %+v", s.Files[4], c.Files[4])
	}
}

func TestCompareRefusesDifferentBefore(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name  string
		other map[string]string
		path  string
	}{
		{"bytes", map[string]string{"before/one.txt": "1", "before/two.txt": "X"}, "two.txt"},
		{"paths", map[string]string{"before/one.txt": "1", "before/two.txt": "2", "before/three.txt": "3"}, "three.txt"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			before := map[string]string{"before/one.txt": "1", "before/two.txt": "2"}
			a := pairRun(t, filepath.Join(root, "a"), before, map[string]string{"one.txt": "1"})
			b := pairRun(t, filepath.Join(root, "b"), c.other, map[string]string{"one.txt": "1"})

			_, err := Compare(context.Background(), a, b)
			if !errors.Is(err, ErrNotComparable) || !strings.Contains(err.Error(), c.path) {
				t.Errorf("err = %v, want ErrNotComparable naming %s", err, c.path)
			}
		})
	}
}

func TestCompareRefusesDifferentTasks(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	a := pairRun(t, filepath.Join(root, "a"), shared, map[string]string{"one.txt": "1"})
	b := pairRun(t, filepath.Join(root, "b"), shared, map[string]string{"one.txt": "1"})

	with := func(r Run, summary string) Run {
		e := r.(*evalRun)
		c := *e
		c.info.Summary = []byte(summary)

		return &c
	}

	for _, c := range []struct {
		a, b string
		why  string
	}{
		{`{"scenario":"judge-stop"}`, `{"scenario":"judge-changes"}`, "different scenarios"},
		{`{"scenario":"s","arm":"raw"}`, `{"scenario":"s","arm":"f10"}`, "different arms"},
		{`{"scenario":"s","arm":"raw"}`, `{"scenario":"s"}`, "different arms"},
	} {
		_, err := Compare(context.Background(), with(a, c.a), with(b, c.b))
		if !errors.Is(err, ErrNotComparable) || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s against %s: err = %v, want %s", c.a, c.b, err, c.why)
		}
	}

	// a summary that names no scenario leaves the decision to the trees
	if _, err := Compare(context.Background(), with(a, `{"scenario":"s"}`), with(b, `{}`)); err != nil {
		t.Errorf("one scenario named: %v", err)
	}
}
