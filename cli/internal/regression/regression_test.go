package regression

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

func TestMain(m *testing.M) {
	_ = os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	_ = os.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	os.Exit(m.Run())
}

type fixture struct {
	t       *testing.T
	dir     string
	storage string
}

func newFixture(t *testing.T) fixture {
	t.Helper()

	f := fixture{t: t, dir: t.TempDir(), storage: t.TempDir()}
	f.git("init", "-q", "-b", "main")
	f.git("config", "user.email", "dev@example.com")
	f.git("config", "user.name", "Dev")

	return f
}

func (f fixture) git(args ...string) string {
	f.t.Helper()

	cmd := exec.CommandContext(f.t.Context(), "git", args...)
	cmd.Dir = f.dir

	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}

	return strings.TrimSpace(string(out))
}

func (f fixture) commit(msg, content string) string {
	f.t.Helper()

	if err := os.WriteFile(filepath.Join(f.dir, "calc.go"), []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}

	f.git("add", "-A")
	f.git("commit", "-q", "-m", msg)

	return f.git("rev-parse", "HEAD")
}

// review writes round one of FT-414 on sha into dir; body is its findings.
func (f fixture) review(dir, sha, body string) {
	f.t.Helper()

	path := filepath.Join(f.storage, "reviews", dir, "1.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}

	text := "task: FT-414\nround: 1\nreviewed: " + sha + "\nreviewer: local\nverdict: findings\n\n" +
		"## Categories\n\n- correctness and logic: 1\n\n## Findings\n\n" + body

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) attribute(commit string) *ledger.RegressionFoundPayload {
	return Attribute(f.t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT",
		Commit: commit, Lines: []Range{{Path: "calc.go", Start: 3, End: 3}},
		FoundBy: "bisect", Confidence: "confirmed", Repro: "full",
	})
}

const (
	good = "package calc\n\nfunc Last(n int) int { return n - 1 }\n"
	bad  = "package calc\n\nfunc Last(n int) int { return n }\n"
)

func TestAttribute(t *testing.T) {
	t.Parallel()

	skipFinding := "### 1.1 Off by one in Last\nwhere: calc.go:3\ncategory: correctness and logic\n" +
		"verdict: skip\nreason: intended\n"
	otherFinding := "### 1.1 Naming\nwhere: calc.go:40\ncategory: correctness and logic\nverdict: fix\n"

	for name, tc := range map[string]struct {
		build func(f fixture) string // returns the guilty commit
		want  *ledger.RegressionFoundPayload
	}{
		"missed: the round saw the line and no finding touched it": {
			build: func(f fixture) string {
				f.commit("init", good)
				sha := f.commit("change Last\n\nTask: FT-414", bad)
				f.review("FT-414", sha, otherFinding)

				return sha
			},
			want: &ledger.RegressionFoundPayload{OriginTask: "FT-414", Origin: OriginTask, Class: Missed},
		},
		"skipped: a skipped finding pointed at the line": {
			build: func(f fixture) string {
				f.commit("init", good)
				sha := f.commit("change Last\n\nTask: FT-414", bad)
				f.review("FT-414", sha, skipFinding)

				return sha
			},
			want: &ledger.RegressionFoundPayload{
				OriginTask: "FT-414", Origin: OriginTask, Class: Skipped, Round: "1", Finding: "1.1",
			},
		},
		"unreviewed: a commit after the round wrote the line": {
			build: func(f fixture) string {
				f.commit("init", good)
				reviewed := f.commit("touch\n\nTask: FT-414", good+"// note\n")
				f.review("FT-414", reviewed, otherFinding)

				return f.commit("resolve fix\n\nTask: FT-414", bad+"// note\n")
			},
			want: &ledger.RegressionFoundPayload{OriginTask: "FT-414", Origin: OriginTask, Class: Unreviewed},
		},
		"archived rounds count too": {
			build: func(f fixture) string {
				f.commit("init", good)
				sha := f.commit("change Last\n\nTask: FT-414", bad)
				f.review(filepath.Join("archive", "FT-414.1"), sha, skipFinding)

				return sha
			},
			want: &ledger.RegressionFoundPayload{
				OriginTask: "FT-414", Origin: OriginTask, Class: Skipped, Round: "1", Finding: "1.1",
			},
		},
		"a Change: trailer names the task": {
			build: func(f fixture) string {
				f.commit("init", good)

				return f.commit("change Last\n\nChange: FT-414.2", bad)
			},
			want: &ledger.RegressionFoundPayload{OriginTask: "FT-414", Origin: OriginTask, Class: Unreviewed},
		},
		"a squash subject names the task": {
			build: func(f fixture) string {
				f.commit("init", good)

				return f.commit("FT-414: change Last (#9)", bad)
			},
			want: &ledger.RegressionFoundPayload{OriginTask: "FT-414", Origin: OriginTask, Class: Unreviewed},
		},
		"pre-f10: older than the first Task: commit": {
			build: func(f fixture) string {
				sha := f.commit("init", bad)
				f.commit("later\n\nTask: FT-1", bad+"// x\n")

				return sha
			},
			want: &ledger.RegressionFoundPayload{Origin: PreF10},
		},
		"outside-f10: no commit carries a task": {
			build: func(f fixture) string {
				return f.commit("init", bad)
			},
			want: &ledger.RegressionFoundPayload{Origin: OutsideF10},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			sha := tc.build(f)
			got := f.attribute(sha)

			if got.GetOriginTask() != tc.want.GetOriginTask() || got.GetOrigin() != tc.want.GetOrigin() ||
				got.GetClass() != tc.want.GetClass() ||
				got.GetRound() != tc.want.GetRound() ||
				got.GetFinding() != tc.want.GetFinding() {
				t.Errorf("got %+v\nwant %+v", got, tc.want)
			}

			if got.GetCommit() != sha || got.GetRepro() != "full" || got.GetConfidence() != "confirmed" ||
				got.GetFoundBy() != "bisect" ||
				len(got.GetLines()) != 1 ||
				got.GetLines()[0] != "calc.go:3-3" {
				t.Errorf("the agent's fields changed: %+v", got)
			}
		})
	}
}

// Only a judge that read the code covers its lines: a plan judge does not.
func TestJudgedProceedWithoutAReview(t *testing.T) {
	t.Parallel()

	for subject, want := range map[string]string{
		"pr #9":       JudgedProceed,
		"plan FT-414": Unreviewed,
	} {
		f := newFixture(t)
		f.commit("init", good)
		sha := f.commit("change Last\n\nTask: FT-414", bad)

		dir := filepath.Join(f.storage, "verdicts", "FT-414")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}

		verdict := "task: FT-414\nsubject: " + subject + "\nverdict: proceed\nreason: fine\nrun: ship before pr\n"
		if err := os.WriteFile(filepath.Join(dir, "1.md"), []byte(verdict), 0o644); err != nil {
			t.Fatal(err)
		}

		if got := f.attribute(sha); got.GetClass() != want {
			t.Errorf("%s: class %q, want %q", subject, got.GetClass(), want)
		}
	}
}

// The file moved between the review and the bug: the skipped finding is
// matched where the round saw the line, not where the base has it.
func TestASkipIsMatchedInTheRoundsNumbering(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.commit("init", good)
	sha := f.commit("change Last\n\nTask: FT-414", bad)
	f.review("FT-414", sha, "### 1.1 Off by one\nwhere: calc.go:3\ncategory: correctness and logic\nverdict: skip\n")

	padding := strings.Repeat("// pad\n", 20)
	f.commit("later\n\nTask: FT-500", "package calc\n\n"+padding+"func Last(n int) int { return n }\n")

	got := Attribute(t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT", Commit: sha,
		Lines: []Range{{Path: "calc.go", Start: 23, End: 23}}, FoundBy: "blame", Confidence: "likely", Repro: "full",
	})
	if got.GetClass() != Skipped || got.GetFinding() != "1.1" {
		t.Errorf("got %+v", got)
	}
}

// A dirty round read lines no sha holds, so it cannot say missed.
func TestADirtyRoundIsClassifiedFromTheFindings(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	parent := f.commit("init", good)
	sha := f.commit("change Last\n\nTask: FT-414", bad)
	f.review("FT-414", parent+" dirty", "")

	got := f.attribute(sha)
	if got.GetClass() != Missed || got.GetConfidence() != Unclear ||
		!strings.Contains(got.GetNote(), whyDirty+": 1 round") {
		t.Errorf("got %+v", got)
	}
}

// branchCommit commits content on a side branch and returns its sha, back on main.
func (f fixture) branchCommit(content string) string {
	f.t.Helper()

	f.git("checkout", "-q", "-b", "side")
	sha := f.commit("the tree a review read", content)
	f.git("checkout", "-q", "main")
	f.git("branch", "-q", "-D", "side")

	return sha
}

// A dirty round that kept its tree is read there, as a clean round is.
func TestADirtyRoundIsReadAtItsSnapshot(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		snapshot, want string
	}{
		"the snapshot held the line":           {bad, Missed},
		"a fix after the round wrote the line": {good + "// note\n", Unreviewed},
	} {
		f := newFixture(t)
		parent := f.commit("init", good)
		snap := f.branchCommit(tc.snapshot)
		sha := f.commit("change Last\n\nTask: FT-414", bad)
		f.review("FT-414", parent+" dirty\nsnapshot: "+snap, "")

		got := f.attribute(sha)
		if got.GetClass() != tc.want || got.GetConfidence() != "confirmed" || got.GetNote() != "" {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

// The commit after a dirty round moved the line, so only the snapshot's
// numbering matches the skipped finding.
func TestADirtyRoundsSkipIsMatchedInItsSnapshot(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	parent := f.commit("init", good)
	snap := f.branchCommit(bad)

	padding := strings.Repeat("// pad\n", 20)
	sha := f.commit("change Last\n\nTask: FT-414", "package calc\n\n"+padding+"func Last(n int) int { return n }\n")
	f.review("FT-414", parent+" dirty\nsnapshot: "+snap,
		"### 1.1 Off by one\nwhere: calc.go:3\ncategory: correctness and logic\nverdict: skip\n")

	got := Attribute(t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT", Commit: sha,
		Lines: []Range{{Path: "calc.go", Start: 23, End: 23}}, FoundBy: "blame", Confidence: "likely", Repro: "full",
	})
	if got.GetClass() != Skipped || got.GetFinding() != "1.1" {
		t.Errorf("got %+v", got)
	}
}

// A snapshot the clone lost is a missing commit, not a certain read.
func TestALostSnapshotFallsBackToTheFindings(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	parent := f.commit("init", good)
	sha := f.commit("change Last\n\nTask: FT-414", bad)
	f.review("FT-414", parent+" dirty\nsnapshot: 0123456789abcdef0123456789abcdef01234567", "")

	got := f.attribute(sha)
	if got.GetClass() != Missed || got.GetConfidence() != Unclear || !strings.Contains(got.GetNote(), whyGone) {
		t.Errorf("got %+v", got)
	}
}

// A round that names no PR reaches its commit through the PR the squash
// merge's subject ends in.
func TestASquashSubjectsPRReachesTheReviewedCommit(t *testing.T) {
	t.Parallel()

	origin := newFixture(t)
	origin.commit("init", good)
	reviewed := origin.commit("change Last", bad)
	origin.git("update-ref", "refs/pull/9/head", reviewed)

	for subject, want := range map[string]string{
		"FT-414: change Last (#9)": "confirmed",
		"FT-414: change Last":      Unclear,
	} {
		f := newFixture(t)
		f.git("remote", "add", "origin", origin.dir)
		f.commit("init", good)
		sha := f.commit(subject, bad)
		f.review("FT-414", reviewed, "")

		got := f.attribute(sha)
		if got.GetClass() != Missed || got.GetConfidence() != want {
			t.Errorf("%s: got %+v", subject, got)
		}
	}
}

func TestSubjectPR(t *testing.T) {
	t.Parallel()

	for subject, want := range map[string]int{
		"FT-1: fix (#12)": 12, "FT-1: fix": 0, "FT-1: see (#12) again": 0, "Revert \"x (#3)\" (#40)": 40,
	} {
		if got := SubjectPR(subject); got != want {
			t.Errorf("%s: %d, want %d", subject, got, want)
		}
	}
}

// A faulty line found only inside a longer one is not held.
func TestHoldsMatchesWholeLines(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	reviewed := f.commit("init\n\nTask: FT-414", "package calc\n\nfunc Last(n int) int {\n\treturn n - 1\n}\n")
	f.review("FT-414", reviewed, "")
	sha := f.commit("fix\n\nTask: FT-414", "package calc\n\nfunc Last(n int) int {\n\treturn n\n}\n")

	got := Attribute(t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT", Commit: sha,
		Lines: []Range{{Path: "calc.go", Start: 4, End: 4}}, FoundBy: "blame", Confidence: "likely", Repro: "full",
	})
	if got.GetClass() != Unreviewed {
		t.Errorf("class %q, want %q", got.GetClass(), Unreviewed)
	}
}

// A range the base cannot read leaves a note and an unclear confidence.
func TestAnUnreadableRangeIsNoted(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.commit("init", good)
	sha := f.commit("change Last\n\nTask: FT-414", bad)
	f.review("FT-414", sha, "")

	got := Attribute(t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT", Commit: sha,
		Lines:   []Range{{Path: "cli/calc.go", Start: 3, End: 3}},
		FoundBy: "blame", Confidence: "confirmed", Repro: "full",
	})
	if got.GetConfidence() != Unclear || !strings.Contains(got.GetNote(), "cli/calc.go") {
		t.Errorf("got %+v", got)
	}
}

func TestOutOfReachIsTheAgentsCall(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.commit("init", good)
	sha := f.commit("change Last\n\nTask: FT-414", bad)
	f.review("FT-414", sha, "")

	got := Attribute(t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT", Commit: sha, Class: OutOfReach,
		Lines: []Range{{Path: "calc.go", Start: 3, End: 3}}, FoundBy: "blame", Confidence: "likely", Repro: "full",
	})
	if got.GetClass() != OutOfReach || got.GetOriginTask() != "FT-414" {
		t.Errorf("got %+v", got)
	}
}

func TestAnUnreachableReviewedCommitFallsBackToTheFindings(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.commit("init", good)
	sha := f.commit("change Last\n\nTask: FT-414", bad)
	f.review("FT-414", "0123456789abcdef0123456789abcdef01234567", "")

	got := f.attribute(sha)
	if got.GetClass() != Missed || got.GetConfidence() != Unclear ||
		!strings.Contains(got.GetNote(), whyGone+": 1 round") ||
		!strings.HasSuffix(got.GetNote(), "classified from the findings alone") {
		t.Errorf("got %+v", got)
	}
}

func TestNoCommitStillRecordsTheRepro(t *testing.T) {
	t.Parallel()

	got := Attribute(t.Context(), Input{Dir: t.TempDir(), Repro: "unconfirmed", FoundBy: "blame", Confidence: "likely"})
	if got.GetFoundBy() != "none" || got.GetConfidence() != Unclear || got.GetRepro() != "unconfirmed" ||
		got.GetOriginTask() != "" {
		t.Errorf("got %+v", got)
	}

	if line := Line(got); line != "none (no introducing commit found)" {
		t.Errorf("line %q", line)
	}
}

// The fault pattern is the agent's reading of the cause, so it records
// whether or not a commit was found.
func TestTheFaultPatternRecordsWithAndWithoutACommit(t *testing.T) {
	t.Parallel()

	in := Input{
		Dir: t.TempDir(), Repro: "traced",
		FaultType: "checking", FaultQualifier: "missing", FaultTrigger: "test-variation",
		Question: "  What if n is zero?\nand more  ",
	}

	f := newFixture(t)
	f.commit("init", good)
	withCommit := f.attribute(f.commit("change Last\n\nTask: FT-414", bad))

	if withCommit.GetFaultType() != "" || withCommit.GetReviewerQuestion() != "" {
		t.Errorf("a pattern nobody gave was recorded: %+v", withCommit)
	}

	for name, got := range map[string]*ledger.RegressionFoundPayload{
		"no commit": Attribute(t.Context(), in),
		"a commit": Attribute(t.Context(), Input{
			Dir: f.dir, StorageRoot: f.storage, Prefix: "FT", Commit: withCommit.GetCommit(),
			Lines:     []Range{{Path: "calc.go", Start: 3, End: 3}},
			FaultType: in.FaultType, FaultQualifier: in.FaultQualifier, FaultTrigger: in.FaultTrigger,
			Question: in.Question,
		}),
	} {
		if got.GetFaultType() != "checking" || got.GetFaultQualifier() != "missing" ||
			got.GetFaultTrigger() != "test-variation" || got.GetReviewerQuestion() != "What if n is zero?" {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

// Every stored word has a meaning for --help, no word is listed twice, and
// every trigger rolls up to its group.
func TestFaultValues(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}

	for _, v := range slices.Concat(FaultTypes, FaultQualifiers, FaultTriggers()) {
		if v.Name == "" || v.Means == "" || seen[v.Name] || v.Name != strings.ToLower(v.Name) {
			t.Errorf("value %+v", v)
		}

		seen[v.Name] = true
	}

	if n := len(FaultTriggers()); n != 20 {
		t.Errorf("%d triggers", n)
	}

	for _, v := range FaultTriggers() {
		if TriggerGroupOf(v.Name) == "" {
			t.Errorf("%s has no group", v.Name)
		}
	}

	if TriggerGroupOf("concurrency") != "review" || TriggerGroupOf("workload-stress") != "system-test" ||
		TriggerGroupOf("load") != "" {
		t.Error("a trigger is in the wrong group")
	}
}

func TestAFindingPointsWithinThreeLines(t *testing.T) {
	t.Parallel()

	ranges := []Range{{Path: "calc.go", Start: 10, End: 12}}

	for where, want := range map[string]bool{
		"calc.go:7": true, "calc.go:6": false, "calc.go:15": true, "calc.go:16": false, "other.go:11": false,
	} {
		f := findingAt(where)
		if got := points(f, ranges); got != want {
			t.Errorf("%s: %v, want %v", where, got, want)
		}
	}
}

func TestParseRange(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]Range{
		"a/b.go:3-5": {"a/b.go", 3, 5},
		"a/b.go:7":   {"a/b.go", 7, 7},
	} {
		got, err := ParseRange(in)
		if err != nil || got != want {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}

	for _, in := range []string{"a/b.go", "a/b.go:5-3", "a/b.go:0"} {
		if _, err := ParseRange(in); err == nil {
			t.Errorf("%s: no error", in)
		}
	}
}

func findingAt(where string) findings.Finding { return findings.Finding{ID: "1.1", Where: where} }

// Ids restart in each PR's series: an archived series' skip of 1.1 does not
// decide the live series' 1.1.
func TestVerdictsStayInTheirSeries(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.commit("init", good)
	sha := f.commit("change Last\n\nTask: FT-414", bad)
	f.review(filepath.Join("archive", "FT-414.1"), sha,
		"### 1.1 Naming\nwhere: calc.go:40\ncategory: correctness and logic\nverdict: skip\n")
	f.review("FT-414", sha, "### 1.1 Off by one\nwhere: calc.go:3\ncategory: correctness and logic\nverdict: fix\n")

	if got := f.attribute(sha); got.GetClass() != Missed {
		t.Errorf("class %q, want %q", got.GetClass(), Missed)
	}
}

// A dirty round numbered the working tree that became the next commit, so
// its skip is matched there.
func TestADirtyRoundsSkipIsMatchedInTheNextCommit(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	parent := f.commit("init", good)
	sha := f.commit("change Last\n\nTask: FT-414", bad)
	f.review("FT-414", parent+" dirty",
		"### 1.1 Off by one\nwhere: calc.go:3\ncategory: correctness and logic\nverdict: skip\n")

	padding := strings.Repeat("// pad\n", 20)
	f.commit("later\n\nTask: FT-500", "package calc\n\n"+padding+"func Last(n int) int { return n }\n")

	got := Attribute(t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT", Commit: sha,
		Lines: []Range{{Path: "calc.go", Start: 23, End: 23}}, FoundBy: "blame", Confidence: "likely", Repro: "full",
	})
	if got.GetClass() != Skipped {
		t.Errorf("got %+v", got)
	}
}

// A line the reviewed file already had elsewhere is no proof the review saw
// the faulty copy.
func TestARepeatedLineIsNotHeld(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	reviewed := f.commit("init\n\nTask: FT-414",
		"package calc\n\nfunc A() error {\n\treturn err\n}\n\nfunc B() error {\n\treturn nil\n}\n")
	f.review("FT-414", reviewed, "")
	sha := f.commit("fix\n\nTask: FT-414",
		"package calc\n\nfunc A() error {\n\treturn err\n}\n\nfunc B() error {\n\treturn err\n}\n")

	got := Attribute(t.Context(), Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT", Commit: sha,
		Lines: []Range{{Path: "calc.go", Start: 8, End: 8}}, FoundBy: "blame", Confidence: "likely", Repro: "full",
	})
	if got.GetClass() != Missed || got.GetConfidence() != Unclear || !strings.Contains(got.GetNote(), whyRepeated) {
		t.Errorf("a repeated line read as a confident miss: %+v", got)
	}
}

func TestNearestOccurrence(t *testing.T) {
	t.Parallel()

	text := []string{"a", "x", "b", "x", "c", "x"}
	if got := locate(text, []string{"x"}); !slices.Equal(got, []int{2, 4, 6}) {
		t.Errorf("locate %v", got)
	}

	if got := nearest([]int{2, 4, 6}, 5); got != 4 {
		t.Errorf("nearest %d", got)
	}
}

// why builds a fixture, attributes its guilty commit and returns the row.
func why(
	t *testing.T,
	flow func() (FlowFacts, bool),
	stated string,
	build func(f fixture) string,
) *ledger.RegressionFoundPayload {
	t.Helper()

	f := newFixture(t)
	sha := build(f)

	in := Input{
		Dir: f.dir, StorageRoot: f.storage, Prefix: "FT",
		Commit: sha, Lines: []Range{{Path: "calc.go", Start: 3, End: 3}},
		FoundBy: "bisect", Confidence: "confirmed", Repro: "full", UnreviewedReason: stated,
	}
	if flow != nil {
		in.Flow = func(context.Context, string) (FlowFacts, bool) { return flow() }
	}

	return Attribute(t.Context(), in)
}

// landed is a commit of FT-414 that no round saw.
func landed(f fixture) string {
	f.commit("init", good)

	return f.commit("change Last\n\nTask: FT-414", bad)
}

// With no round, the reason is read off the flow the ledger recorded, and
// every doubt leaves it empty with a note.
func TestTheFlowSaysWhyNothingReviewed(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		flow       FlowFacts
		want, note string
	}{
		"entries with no review": {
			flow: FlowFacts{Ran: true, Entries: []string{"implement", "pr"}}, want: NoReviewStep,
		},
		"leaves alone cannot show a flow had no review": {
			flow: FlowFacts{Ran: true}, note: "the origin's flow entries were not recorded",
		},
		"a review entry and no round": {
			flow: FlowFacts{Ran: true, Review: true, Entries: []string{"implement", "review:local"}}, want: ReviewNotRun,
		},
		"a round on the ledger whose file is gone": {
			flow: FlowFacts{Ran: true, Review: true, Round: true}, note: "a round was opened and its file is not readable",
		},
		"flows with a review and without one": {
			flow: FlowFacts{Ran: true, Review: true, Mixed: true, Entries: []string{"implement", "pr"}},
			note: "the origin ran flows with a review and without one",
		},
		"no flow, on a ledger that existed": {flow: FlowFacts{Covered: true}, want: NoFlow},
		"no flow, before the ledger":        {note: "the origin is older than this ledger"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := why(t, func() (FlowFacts, bool) { return tc.flow, true }, "", landed)
			if got.GetClass() != Unreviewed || got.GetUnreviewedReason() != tc.want || got.GetNote() != tc.note {
				t.Errorf("reason %q note %q, want %q %q", got.GetUnreviewedReason(), got.GetNote(), tc.want, tc.note)
			}
		})
	}

	// no lookup, or one that fails, leaves the reason alone
	for _, flow := range []func() (FlowFacts, bool){nil, func() (FlowFacts, bool) { return FlowFacts{}, false }} {
		if got := why(t, flow, "", landed); got.GetUnreviewedReason() != "" || got.GetNote() != "" {
			t.Errorf("reason %q note %q without flow facts", got.GetUnreviewedReason(), got.GetNote())
		}
	}
}

// roundOn writes round one of FT-414 into dir, reviewed at sha, for PR pr.
func (f fixture) roundOn(dir, sha string, pr int) {
	f.t.Helper()

	f.review(dir, sha, "### 1.1 Naming\nwhere: calc.go:40\ncategory: correctness and logic\nverdict: fix\n")

	if pr == 0 {
		return
	}

	path := filepath.Join(f.storage, "reviews", dir, "1.md")

	raw, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}

	text := strings.Replace(string(raw), "reviewer:", "pr: #"+strconv.Itoa(pr)+"\nreviewer:", 1)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// closed writes an archived series' closed file.
func (f fixture) closed(series, body string) {
	f.t.Helper()

	path := filepath.Join(f.storage, "reviews", "archive", series, "closed")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func TestChangedAfterReview(t *testing.T) {
	t.Parallel()

	noFlow := func() (FlowFacts, bool) { return FlowFacts{Covered: true}, true }

	for name, tc := range map[string]struct {
		build      func(f fixture) string
		want, note string
	}{
		"a commit after the round wrote the line": {
			build: func(f fixture) string {
				f.commit("init", good)
				f.roundOn("FT-414", f.commit("touch\n\nTask: FT-414", good+"// note\n"), 0)

				return f.commit("resolve fix\n\nTask: FT-414", bad+"// note\n")
			},
			want: ChangedAfterReview,
		},
		"the rounds are another PR's, so the flow decides": {
			build: func(f fixture) string {
				f.commit("init", good)
				f.roundOn(filepath.Join("archive", "FT-414.1"), f.commit("FT-414: first (#8)", good+"// note\n"), 8)

				return f.commit("FT-414: change Last (#9)", bad+"// note\n")
			},
			want: NoFlow,
		},
		"a Change: trailer places the commit in its series": {
			build: func(f fixture) string {
				f.commit("init", good)
				f.roundOn(filepath.Join("archive", "FT-414.1"), f.commit("first\n\nChange: FT-414", good+"// note\n"), 0)

				return f.commit("change Last\n\nChange: FT-414.2", bad+"// note\n")
			},
			want: NoFlow,
		},
		"a restart is still the first PR, whatever its directory's number": {
			build: func(f fixture) string {
				f.commit("init", good)
				reviewed := f.commit("first\n\nChange: FT-414", good+"// note\n")

				// rounds a rebase ended before the PR opened, then the PR's own
				f.roundOn(filepath.Join("archive", "FT-414.1"), reviewed, 0)
				f.closed("FT-414.1", "pr: none\nrestart: yes\n")
				f.roundOn(filepath.Join("archive", "FT-414.2"), reviewed, 0)
				f.closed("FT-414.2", "pr: 8\n")

				return f.commit("change Last\n\nChange: FT-414.2", bad+"// note\n")
			},
			want: NoFlow,
		},
		"a round with no pr line takes its series' PR": {
			build: func(f fixture) string {
				f.commit("init", good)
				f.roundOn(filepath.Join("archive", "FT-414.1"), f.commit("FT-414: first (#8)", good+"// note\n"), 0)
				f.closed("FT-414.1", "pr: 8\n")

				return f.commit("FT-414: change Last (#9)", bad+"// note\n")
			},
			want: NoFlow,
		},
		"several PRs and a round that cannot be placed": {
			build: func(f fixture) string {
				f.commit("init", good)
				reviewed := f.commit("touch\n\nTask: FT-414", good+"// note\n")
				f.roundOn(filepath.Join("archive", "FT-414.1"), reviewed, 0)
				f.roundOn("FT-414", reviewed, 0)

				return f.commit("change Last\n\nTask: FT-414", bad+"// note\n")
			},
			note: "cannot tell which PR landed the commit",
		},
		"one round of two could not be read": {
			build: func(f fixture) string {
				f.commit("init", good)
				reviewed := f.commit("touch\n\nTask: FT-414", good+"// note\n")
				f.roundOn("FT-414", reviewed, 0)

				// round two reviewed a commit the clone lacks
				two := filepath.Join(f.storage, "reviews", "FT-414", "2.md")
				text := "task: FT-414\nround: 2\nreviewed: 0123456789abcdef0123456789abcdef01234567\n" +
					"reviewer: local\nverdict: clean\n\n## Categories\n\n## Findings\n"

				if err := os.WriteFile(two, []byte(text), 0o644); err != nil {
					f.t.Fatal(err)
				}

				return f.commit("resolve fix\n\nTask: FT-414", bad+"// note\n")
			},
			note: "a round could not be read",
		},
		"a later task edited the line again": {
			build: func(f fixture) string {
				f.commit("init", good)
				f.roundOn("FT-414", f.commit("touch\n\nTask: FT-414", good+"// note\n"), 0)
				sha := f.commit("resolve fix\n\nTask: FT-414", "package calc\n\nfunc Last(n int) int { return n + 0 }\n")
				f.commit("tidy\n\nTask: FT-500", bad)

				return sha
			},
			note: "the lines changed again after they landed",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := why(t, noFlow, "", tc.build)
			if got.GetClass() != Unreviewed || got.GetUnreviewedReason() != tc.want || got.GetNote() != tc.note {
				t.Errorf("class %q reason %q note %q, want %q %q",
					got.GetClass(), got.GetUnreviewedReason(), got.GetNote(), tc.want, tc.note)
			}
		})
	}
}

// The agent's reading fills only what the evidence left open, and says so.
func TestAStatedReasonYieldsToEvidence(t *testing.T) {
	t.Parallel()

	open := func() (FlowFacts, bool) { return FlowFacts{}, true }
	if got := why(t, open, NoFlow, landed); got.GetUnreviewedReason() != NoFlow ||
		got.GetNote() != "the origin is older than this ledger; "+StatedNote {
		t.Errorf("stated: reason %q note %q", got.GetUnreviewedReason(), got.GetNote())
	}

	settled := func() (FlowFacts, bool) { return FlowFacts{Ran: true, Entries: []string{"implement"}}, true }
	if got := why(t, settled, NoFlow, landed); got.GetUnreviewedReason() != NoReviewStep || got.GetNote() != "" {
		t.Errorf("evidence lost: reason %q note %q", got.GetUnreviewedReason(), got.GetNote())
	}

	missed := why(t, open, NoFlow, func(f fixture) string {
		f.commit("init", good)
		sha := f.commit("change Last\n\nTask: FT-414", bad)
		f.roundOn("FT-414", sha, 0)

		return sha
	})
	if missed.GetClass() != Missed || missed.GetUnreviewedReason() != "" {
		t.Errorf("a missed row took a reason: %+v", missed)
	}

	for _, v := range UnreviewedReasons {
		if v.Means == "" {
			t.Errorf("%s has no meaning", v.Name)
		}
	}
}
