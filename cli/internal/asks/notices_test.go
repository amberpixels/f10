package asks_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/asks"
)

func noticeNames(t *testing.T, dir string) []string {
	t.Helper()

	entries, _ := os.ReadDir(asks.NoticesDir(dir))

	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}

	return names
}

// A batch's end replaces its halts, the user's read clears clean ends
// alone, and a batch taken up again loses every notice it had.
func TestNoticesAreClearedByWhatSettlesThem(t *testing.T) {
	t.Parallel()

	dir, root, other := t.TempDir(), "/repo/.f10", "/other/.f10"
	h, o := asks.ProjectHash(root), asks.ProjectHash(other)

	must := func(err error) {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}
	}

	must(asks.NoticeHalt(dir, root, 1, "ft-1", "FT-1 halted"))
	must(asks.NoticeEnd(dir, root, 2, false, "FT-2 done"))
	must(asks.NoticeEnd(dir, other, 1, false, "X-1 done"))

	want := []string{h + ".1.halt.FT-1", h + ".2.done", o + ".1.done"}
	slices.Sort(want)

	if got := noticeNames(t, dir); !slices.Equal(got, want) {
		t.Fatalf("notices = %q, want %q", got, want)
	}

	// a halted end adds nothing beside a task's halt, and a read keeps both
	must(asks.NoticeEnd(dir, root, 1, true, "FT-1 halted"))
	must(asks.NoticeEnd(dir, root, 3, true, "FT-3 halted"))
	asks.ClearDoneNotices(dir, root)

	want = []string{h + ".1.halt.FT-1", h + ".3.halt", o + ".1.done"}
	slices.Sort(want)

	if got := noticeNames(t, dir); !slices.Equal(got, want) {
		t.Fatalf("after a read, notices = %q, want %q", got, want)
	}

	if text, _ := os.ReadFile(filepath.Join(asks.NoticesDir(dir), h+".3.halt")); string(text) != "FT-3 halted\n" {
		t.Errorf("notice text = %q", text)
	}

	// a batch taken up again has not ended, and its halted task stays shown
	// until the batch runs that task
	asks.ClearEndNotices(dir, root, 1)
	asks.ClearEndNotices(dir, root, 3)

	want = []string{h + ".1.halt.FT-1", o + ".1.done"}
	slices.Sort(want)

	if got := noticeNames(t, dir); !slices.Equal(got, want) {
		t.Fatalf("after a resume, notices = %q, want %q", got, want)
	}

	// finishing a task drops its halt whatever batch it halted in, and
	// leaves another project's
	must(asks.NoticeHalt(dir, other, 5, "FT-1", "FT-1 halted"))
	asks.ClearTaskHalts(dir, root, "", "ft-1")

	want = []string{o + ".1.done", o + ".5.halt.FT-1"}
	slices.Sort(want)

	if got := noticeNames(t, dir); !slices.Equal(got, want) {
		t.Fatalf("after a finish, notices = %q, want %q", got, want)
	}

	asks.ClearTaskHalts(dir, other, "", "FT-1")
	asks.ClearTaskNotice(dir, root, 1, "ft-1")

	if got := noticeNames(t, dir); !slices.Equal(got, []string{o + ".1.done"}) {
		t.Fatalf("after the task ran again, notices = %q", got)
	}

	// a parent closed with no batch is a clean end of its project
	must(asks.NoticeClosed(dir, root, "ft-9"))

	want = []string{h + ".0.done.FT-9", o + ".1.done"}
	slices.Sort(want)

	if got := noticeNames(t, dir); !slices.Equal(got, want) {
		t.Fatalf("after a parent closed, notices = %q, want %q", got, want)
	}

	asks.ClearDoneNotices(dir, root)

	if got := noticeNames(t, dir); !slices.Equal(got, []string{o + ".1.done"}) {
		t.Fatalf("after a read, notices = %q", got)
	}

	asks.PruneNotices(dir, time.Now().Add(23*time.Hour))

	if got := noticeNames(t, dir); len(got) != 1 {
		t.Fatalf("a fresh notice was pruned: %q", got)
	}

	asks.PruneNotices(dir, time.Now().Add(25*time.Hour))

	if got := noticeNames(t, dir); len(got) != 0 {
		t.Fatalf("a day-old notice was kept: %q", got)
	}
}

// A batch's end that names several halted tasks keeps the ones that did not
// run again.
func TestClearTaskHaltsRewritesABatchsEnd(t *testing.T) {
	dir, root := t.TempDir(), "/r"
	end := filepath.Join(asks.NoticesDir(dir), asks.ProjectHash(root)+".1.halt")

	if err := asks.NoticeEnd(dir, root, 1, true, "FT-1+FT-2+FT-3 halted"); err != nil {
		t.Fatal(err)
	}

	asks.ClearTaskHalts(dir, root, "", "FT-1", "FT-2")

	if text, _ := os.ReadFile(end); string(text) != "FT-3 halted\n" {
		t.Errorf("notice = %q, want FT-3 alone", text)
	}

	asks.ClearTaskHalts(dir, root, "", "FT-3")

	if _, err := os.Stat(end); !os.IsNotExist(err) {
		t.Errorf("the end stayed with no task left: %v", err)
	}
}

// Two attempts at one task halt apart: one that runs again leaves the other's
// halt, in its own notice and in the batch's end.
func TestClearTaskHaltsKeepsAnotherAttempts(t *testing.T) {
	dir, root := t.TempDir(), "/r"

	for _, row := range []string{"FT-1-b", "FT-1-c"} {
		if err := asks.NoticeHalt(dir, root, 1, row, row+" halted"); err != nil {
			t.Fatal(err)
		}
	}

	if err := asks.NoticeEnd(dir, root, 2, true, "FT-1-b+FT-1-c halted"); err != nil {
		t.Fatal(err)
	}

	asks.ClearTaskHalts(dir, root, "FT-1/x-b", "FT-1")

	h := asks.ProjectHash(root)
	if got, want := noticeNames(t, dir), []string{h + ".1.halt.FT-1-C", h + ".2.halt"}; !slices.Equal(got, want) {
		t.Errorf("notices = %q, want %q", got, want)
	}

	if text, _ := os.ReadFile(filepath.Join(asks.NoticesDir(dir), h+".2.halt")); string(text) != "FT-1-c halted\n" {
		t.Errorf("the end = %q, want FT-1-c alone", text)
	}
}
