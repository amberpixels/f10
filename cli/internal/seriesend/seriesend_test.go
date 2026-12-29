package seriesend_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/seriesend"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// One listing of the archive gives every task's series in order, with how
// each PR ended, and leaves a restart out.
func TestAllReadsTheArchiveOnce(t *testing.T) {
	t.Parallel()

	reviews := filepath.Join(t.TempDir(), "reviews")

	write := func(name string, end seriesend.End) {
		t.Helper()

		dir := filepath.Join(storage.ArchiveOf(reviews), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := end.Write(dir); err != nil {
			t.Fatal(err)
		}
	}

	write("FT-1.2", seriesend.End{PR: 12, Head: "b", Outcome: seriesend.Merged})
	write("FT-1.1", seriesend.End{PR: 9, Head: "a", Outcome: seriesend.Closed})
	write("FT-1.10", seriesend.End{PR: 30, Head: "c"})
	write("FT-1.3", seriesend.End{Head: "r", Restart: true})
	write("FT-12.1", seriesend.End{PR: 40, Head: "d", Outcome: seriesend.Merged})

	all := seriesend.All(reviews)

	one := all["FT-1"]
	if len(one) != 3 || one[0].PR != 9 || one[0].Outcome != seriesend.Closed || one[1].PR != 12 ||
		one[2].PR != 30 || one[2].Outcome != "" {
		t.Errorf("FT-1 = %+v, want #9 closed, #12 merged, #30 with no outcome, in series order", one)
	}

	if other := all["FT-12"]; len(other) != 1 || other[0].PR != 40 {
		t.Errorf("FT-12 = %+v, want its own series alone", other)
	}

	if len(seriesend.All(filepath.Join(t.TempDir(), "none"))) != 0 {
		t.Error("a missing archive gave series")
	}
}
