package lookaround

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/seriesend"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A round-two file's settled prior blocks are not open findings; one in a
// status that takes a verdict is.
func TestReadRootCountsOpenFindings(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dir := filepath.Join(root, "reviews", "FT-1")

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("1.md", "task: FT-1\nround: 1\nreviewed: a\nbase: main a\nreviewer: local\nverdict: findings\n\n"+
		"## Findings\n\n### 1.1 One\nsummary: s\nwhere: x.go:1\ncategory: correctness and logic\nverdict: fix\n")

	settled := "task: FT-1\nround: 2\nreviewed: b\nbase: main a\nreviewer: local\nverdict: clean\n\n" +
		"## Prior round\n\n### 1.1 One - fixed\nthe code shows it\n\n### 1.2 Two - explanation accepted\nfine\n\n" +
		"## Categories\n\n- correctness and logic: none found\n"

	write("2.md", settled)

	l := &Local{
		Findings: map[string]Findings{},
		Plans:    map[string]time.Time{},
		Archived: map[string]bool{},
		Verdicts: map[string]string{},
	}
	readRoot(storage.Root(root), l)

	if got := l.Findings["FT-1"]; got.Round != 2 || got.Open != 0 {
		t.Errorf("settled round two = %+v, want round 2 with nothing open", got)
	}

	reopened := strings.Replace(
		settled,
		"## Categories",
		"### 1.3 Three - still open\nstill there\nwhere: y.go:2\n\n## Categories",
		1,
	)
	write("2.md", reopened)

	l.Findings = map[string]Findings{}
	readRoot(storage.Root(root), l)

	if got := l.Findings["FT-1"]; got.Open != 1 {
		t.Errorf("reopened prior block = %+v, want one open", got)
	}
}

// Commits after the reviewed one count as new work unless a review step or
// a catchup made them, or they merge the base in.
func TestCompareReviewsCountsNewWork(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	gitxtest.Init(t, dir, "main")

	commit := func(name, message string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}

		gitxtest.Run(t, dir, "add", name)
		gitxtest.Run(t, dir, "commit", "-q", "-m", message)
	}

	commit("base.txt", "base")
	gitxtest.Run(t, dir, "checkout", "-q", "-b", "FT-1/slug")
	commit("work.txt", "work")

	reviewed := strings.TrimSpace(gitxtest.Run(t, dir, "rev-parse", "HEAD"))

	l := func() *Local {
		return &Local{
			Branches: map[string]Branch{"FT-1/slug": {}},
			Findings: map[string]Findings{"FT-1": {Round: 1, Reviewed: reviewed}},
		}
	}

	commit("fix.txt", "fix a finding\n\nStep: resolve")
	commit("tidy.txt", "tidy\n\nStep: cleanup")
	commit("catchup.txt", "settle the base\n\nStep: catchup")

	// a merge of the base, which carries no trailer
	gitxtest.Run(t, dir, "checkout", "-q", "main")
	commit("main2.txt", "main moves")
	gitxtest.Run(t, dir, "checkout", "-q", "FT-1/slug")
	gitxtest.Run(t, dir, "merge", "-q", "--no-ff", "-m", "merge main", "main")

	got := l()
	compareReviews(t.Context(), dir, "FT", got)

	if fd := got.Findings["FT-1"]; !fd.Compared || fd.Behind != 0 {
		t.Errorf("review steps, a catchup and a base merge = %+v, want compared with nothing behind", fd)
	}

	commit("more.txt", "one more thing\n\nStep: implement")
	commit("hand.txt", "a commit by hand")

	got = l()
	compareReviews(t.Context(), dir, "FT", got)

	if fd := got.Findings["FT-1"]; !fd.Compared || fd.Behind != 2 {
		t.Errorf("two commits of new work = %+v, want 2 behind", fd)
	}

	// a dirty round read uncommitted work: the commit that carries that tree
	// is the reviewed work, and only what follows it is new
	gitxtest.Run(t, dir, "checkout", "-q", "-b", "FT-2/slug", "main")
	commit("two.txt", "started")

	before := strings.TrimSpace(gitxtest.Run(t, dir, "rev-parse", "HEAD"))

	commit("reviewed.txt", "the reviewed work\n\nStep: implement")

	snapshot := strings.TrimSpace(gitxtest.Run(t, dir, "rev-parse", "HEAD"))
	dirty := func(snap string) *Local {
		return &Local{
			Branches: map[string]Branch{"FT-2/slug": {}},
			Findings: map[string]Findings{"FT-2": {Round: 1, Reviewed: before, Dirty: true, Snapshot: snap}},
		}
	}

	got = dirty(snapshot)
	compareReviews(t.Context(), dir, "FT", got)

	if fd := got.Findings["FT-2"]; !fd.Compared || fd.Behind != 0 {
		t.Errorf("a dirty round whose tree was committed = %+v, want compared with nothing behind", fd)
	}

	commit("after.txt", "more\n\nStep: implement")

	got = dirty(snapshot)
	compareReviews(t.Context(), dir, "FT", got)

	if fd := got.Findings["FT-2"]; !fd.Compared || fd.Behind != 1 {
		t.Errorf("one commit after a dirty round's work = %+v, want 1 behind", fd)
	}

	got = dirty("")
	compareReviews(t.Context(), dir, "FT", got)

	if fd := got.Findings["FT-2"]; fd.Compared {
		t.Errorf("a dirty round with no snapshot read as compared: %+v", fd)
	}

	// a branch rebased since the review no longer holds the reviewed commit
	gitxtest.Run(t, dir, "checkout", "-q", "main")
	commit("main3.txt", "main moves again")
	gitxtest.Run(t, dir, "checkout", "-q", "FT-2/slug")
	gitxtest.Run(t, dir, "rebase", "-q", "main")

	got = &Local{
		Branches: map[string]Branch{"FT-2/slug": {}},
		Findings: map[string]Findings{"FT-2": {Round: 1, Reviewed: snapshot}},
	}
	compareReviews(t.Context(), dir, "FT", got)

	if fd := got.Findings["FT-2"]; fd.Compared {
		t.Errorf("a rebased branch read as compared: %+v", fd)
	}

	// a sha this clone lacks leaves the round uncompared
	got = l()
	got.Findings["FT-1"] = Findings{Round: 1, Reviewed: "0123456789abcdef0123456789abcdef01234567"}
	compareReviews(t.Context(), dir, "FT", got)

	if fd := got.Findings["FT-1"]; fd.Compared {
		t.Errorf("an unknown sha read as compared: %+v", fd)
	}
}

// A finished task has no live rounds, and its archived series still give
// its merged requests and a declared part's line.
func TestReadRootReadsArchivedSeries(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())

	for n, end := range []seriesend.End{
		{PR: 10, Head: "a", Part: true, Left: "the CLI half"},
		{Head: "b", Restart: true},
		{PR: 12, Head: "c", Outcome: seriesend.Merged},
		{PR: 13, Head: "d", Outcome: seriesend.Closed},
	} {
		dir := filepath.Join(storage.ArchiveOf(root.Reviews("")), "FT-1."+strconv.Itoa(n+1))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := end.Write(dir); err != nil {
			t.Fatal(err)
		}
	}

	l := &Local{
		Findings: map[string]Findings{}, Plans: map[string]time.Time{}, Archived: map[string]bool{},
		Verdicts: map[string]string{}, Series: map[string][]SeriesPart{},
	}
	readRoot(root, l)

	got := l.Series["FT-1"]
	if len(got) != 2 || got[0].PR != 10 || !got[0].Part || got[0].Left != "the CLI half" || got[1].PR != 12 {
		t.Errorf("series = %+v, want #10 declared and #12: the restart and the PR closed unmerged left out", got)
	}
}
