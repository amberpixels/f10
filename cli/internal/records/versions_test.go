package records

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/storage"
)

func TestVersions(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name string
		a, b explain.Meta
		one  bool
	}{
		{"the same task", explain.Meta{Subject: "FT-1: Retry", Task: "FT-1"}, explain.Meta{Subject: "FT-1:  retry", Task: "ft-1"}, true},
		{"another question", explain.Meta{Subject: "FT-1: Retry", Task: "FT-1"}, explain.Meta{Subject: "FT-1: Retry", Task: "FT-1", Asked: "why?"}, false},
		{"another task", explain.Meta{Subject: "Retry", Task: "FT-1"}, explain.Meta{Subject: "Retry", Task: "FT-2"}, false},
		{
			"a concept with other paths",
			explain.Meta{Subject: "grace", Paths: []string{"a.go"}, About: "text grace"},
			explain.Meta{Subject: "grace", Paths: []string{"a.go", "b.go"}, About: "text grace"},
			true,
		},
		{"a session's concept with other paths", explain.Meta{Subject: "grace", Paths: []string{"a.go"}}, explain.Meta{Subject: "grace"}, true},
		{
			"a task renamed since",
			explain.Meta{Subject: "FT-1: Old", Task: "FT-1", About: "task FT-1"},
			explain.Meta{Subject: "FT-1: New", Task: "FT-1", About: "task FT-1"},
			true,
		},
		{
			"a session's and the daemon's",
			explain.Meta{Subject: "FT-1: Retry", Task: "FT-1"},
			explain.Meta{Subject: "FT-1: Retry", Task: "FT-1", About: "task FT-1"},
			true,
		},
		{
			"two files of one title",
			explain.Meta{Subject: "FT-1: Plan", Task: "FT-1", About: "file FT-1 plan FT-1"},
			explain.Meta{Subject: "FT-1: Plan", Task: "FT-1", About: "file FT-1 plan archive/FT-1"},
			false,
		},
	} {
		root := storage.Root(t.TempDir())

		for i, m := range []explain.Meta{c.a, c.b} {
			m.Written = time.Date(2026, 12, 30, 1, i, 0, 0, time.UTC)
			if _, err := explain.Save(
				root.Explains(),
				explain.Draft{Meta: m, Beats: []explain.Beat{{Text: "one"}}},
			); err != nil {
				t.Fatal(err)
			}
		}

		all, _ := List(root, Filter{Kind: Explain})
		rows, err := List(root, Filter{Kind: Explain, Latest: true})

		want := map[bool]int{true: 1, false: 2}[c.one]
		if err != nil || len(rows) != want || rows[0].Name != all[0].Name {
			t.Errorf("%s: %d rows (%s), %v, want %d", c.name, len(rows), names(rows), err, want)
		}

		// an older one leads to them all, and one written once has none
		got, err := Versions(root, all[1])
		if err != nil || (len(got) == 2) != c.one || !c.one && got != nil {
			t.Errorf("%s: versions %s, %v", c.name, names(got), err)
		}
	}
}

// The oldest has a key in common with each of the two after it, which have none
// with each other.
func TestAThirdVersionJoinsTwo(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())

	for i, m := range []explain.Meta{
		{Subject: "FT-1: Old", Task: "FT-1", About: "task FT-1"},
		{Subject: "FT-1: Old", Task: "FT-1"},
		{Subject: "FT-1: New", Task: "FT-1", About: "task FT-1"},
		{Subject: "Grace", Task: "FT-1"},
	} {
		m.Written = time.Date(2026, 12, 30, 1, i, 0, 0, time.UTC)
		if _, err := explain.Save(
			root.Explains(),
			explain.Draft{Meta: m, Beats: []explain.Beat{{Text: "one"}}},
		); err != nil {
			t.Fatal(err)
		}
	}

	all, _ := List(root, Filter{})

	rows, err := List(root, Filter{Latest: true})
	if err != nil || names(rows) != names(all[:2]) {
		t.Errorf("rows %s, %v, want the two newest", names(rows), err)
	}

	if got, err := Versions(root, all[2]); err != nil || names(got) != names(all[1:]) {
		t.Errorf("the session's versions %s, %v, want %s", names(got), err, names(all[1:]))
	}
}

// Before its name held a time, a record was archived under the name its
// successor took, whatever the two were titled.
func TestArchivedRecordsAreVersions(t *testing.T) {
	t.Parallel()

	root := store(t)
	write(t, filepath.Join(root.Explains(), "archive", "FT-1.2.md"), "# How it retries\n")

	rows, err := List(root, Filter{Kind: Explain, Latest: true, Task: "FT-1"})
	if err != nil || len(rows) != 2 {
		t.Errorf("rows %s, %v, want the grace period's and FT-1's", names(rows), err)
	}

	audits, err := List(root, Filter{Kind: Audit, Latest: true})
	if err != nil || len(audits) != 2 {
		t.Errorf("audits %s, %v, want both", names(audits), err)
	}
}
