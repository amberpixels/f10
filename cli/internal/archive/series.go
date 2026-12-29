package archive

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/amberpixels/f10/cli/internal/seriesend"
)

// A SeriesEnd is what an archived series records in its closed file
// (seriesend.End): the PR, the commit it ended at, when, and a declared part.
type SeriesEnd = seriesend.End

// ReadSeriesEnd is zero for a series archived before the file existed.
func ReadSeriesEnd(dir string) SeriesEnd { return seriesend.Read(dir) }

const seriesClosedFile = seriesend.ClosedFile

func seriesName(id string, n int) string { return seriesend.Name(id, n) }

func seriesNumber(name, id string) (int, bool) { return seriesend.Number(name, id) }

// SeriesNumbers is the archived series of id, ascending.
func SeriesNumbers(archived, id string) []int { return seriesend.Numbers(archived, id) }

func NextSeries(archived, id string) string {
	n := 1
	if have := SeriesNumbers(archived, id); len(have) > 0 {
		n = have[len(have)-1] + 1
	}

	return filepath.Join(archived, seriesName(id, n))
}

// ClosedPRs is the archived series that each ended a PR, oldest first: a
// restart is left out.
func ClosedPRs(dir string) []string { return seriesend.ClosedPRs(dir) }

// ChangeOf is the lore change of the task's open series: the task id for its
// first PR, <id>.<n> for its n-th, counted from the PRs archived.
func ChangeOf(dir string) string {
	return SeriesChange(filepath.Base(dir), len(ClosedPRs(dir))+1)
}

func SeriesChange(id string, n int) string {
	if n <= 1 {
		return id
	}

	return seriesName(id, n)
}

// LoreSeries is the changes a show of id reads: every <id>.<n> newest first,
// then id itself; a change named with its number, or a task with one PR,
// is that change alone.
func LoreSeries(changes []string, id string) []string {
	var later []int

	for _, c := range changes {
		if n, ok := seriesNumber(c, id); ok && n > 1 {
			later = append(later, n)
		}
	}

	slices.Sort(later)
	slices.Reverse(later)

	out := make([]string, 0, len(later)+1)
	for _, n := range later {
		out = append(out, seriesName(id, n))
	}

	return append(out, id)
}

// SeriesStart is when the task's open series began, the newest archived
// PR's end; zero for a first series.
func SeriesStart(dir string) time.Time {
	closed := ClosedPRs(dir)
	if len(closed) == 0 {
		return time.Time{}
	}

	return SeriesEndAt(closed[len(closed)-1])
}

// SeriesEndAt is when an archived series closed: its closed file's time,
// else the directory's, for a series archived before the file recorded one.
func SeriesEndAt(dir string) time.Time {
	if e := ReadSeriesEnd(dir); !e.At.IsZero() {
		return e.At
	}

	return ModTime(dir)
}
