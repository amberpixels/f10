package auditmap

import (
	"testing"
	"time"
)

func TestPrimaryAreas(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC) }
	files := func(fs ...FileStat) []FileStat { return fs }

	commits := []Commit{
		// most of the task's lines are in b/, over two commits and two spellings of its id
		{Task: "FT-1", At: day(1), Files: files(
			FileStat{Path: "a/x.go", Added: 5},
			FileStat{Path: "b/y.go", Added: 3},
		)},
		{Task: "ft-1", At: day(3), Files: files(FileStat{Path: "b/y.go", Added: 2, Deleted: 2})},
		// a tie goes to the first directory by name
		{Task: "FT-2", At: day(2), Files: files(
			FileStat{Path: "b/y.go", Added: 4},
			FileStat{Path: "a/x.go", Added: 4},
		)},
		// test data, a lockfile and a declared upkeep path decide nothing
		{Task: "FT-3", At: day(2), Files: files(
			FileStat{Path: "a/testdata/big.txt", Added: 900},
			FileStat{Path: "go.sum", Added: 500},
			FileStat{Path: "dist/a/x.go", Added: 700},
			FileStat{Path: "c/z.go", Added: 1},
		)},
		{Task: "FT-4", At: day(2), Files: files(FileStat{Path: "dist/a/x.go", Added: 7})},
		{Task: "", At: day(2), Files: files(FileStat{Path: "a/x.go", Added: 99})},
	}

	got := PrimaryAreas(commits, []string{"dist/**"})

	want := []struct {
		id, area string
		at       time.Time
	}{
		{"FT-1", "b", day(3)},
		{"FT-2", "a", day(2)},
		{"FT-3", "c", day(2)},
		{"FT-4", "", day(2)},
	}

	if len(got) != len(want) {
		t.Fatalf("tasks = %+v, want %d", got, len(want))
	}

	for i, w := range want {
		if got[i].ID != w.id || got[i].Area != w.area || !got[i].At.Equal(w.at) {
			t.Errorf("task %d = %+v, want %+v", i, got[i], w)
		}
	}

	if undeclared := PrimaryAreas(commits, nil); undeclared[2].Area != "dist/a" {
		t.Errorf("with no upkeep declared FT-3's area = %q, want dist/a", undeclared[2].Area)
	}
}
