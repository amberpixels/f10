package findings

import (
	"errors"
	"reflect"
	"testing"
)

const roundTwo = `task: GH-13
round: 2
reviewed: e6af491 dirty
base: main e6af491
reviewer: local
verdict: findings

## Prior round

### 1.3 Asks fire once per round, not once per entry - explanation accepted
The reason cites the pipeline rule that a round with a fix holds its asks.
where: steps/resolve.md:62
verdict: skip +reply
reason: accepted as written

## Categories

- correctness and logic: 1
- architecture and guidelines: none found
- security and performance: none found
- tests and docs: 2

## Findings

### 2.1 A second review on an unsettled round burns the last round
summary: the round number comes from the file count
where: steps/review.md:128
category: correctness and logic
Round two exists so fixes get read. Fix: decline.
verdict: fix
reason: the Rounds section now declines

### 2.2 No test for the decline
where: steps/review.md:130
category: tests and docs
`

func TestParseReadsTheSnapshot(t *testing.T) {
	t.Parallel()

	f, err := Parse("task: GH-13\nround: 1\nreviewed: e6af491 dirty\nsnapshot: 0123abc\nverdict: clean\n")
	if err != nil || f.Snapshot != "0123abc" {
		t.Errorf("snapshot %q (%v)", f.Snapshot, err)
	}
}

func TestParse(t *testing.T) {
	t.Parallel()

	f, err := Parse(roundTwo)
	if err != nil {
		t.Fatal(err)
	}

	if f.Task != "GH-13" || f.Round != "2" || f.Reviewed != "e6af491 dirty" || f.Reviewer != "local" ||
		f.Verdict != "findings" {
		t.Errorf("header %+v", f)
	}

	wantCats := map[string]int{
		"correctness and logic":       1,
		"architecture and guidelines": 0,
		"security and performance":    0,
		"tests and docs":              2,
	}
	if !reflect.DeepEqual(f.Categories, wantCats) {
		t.Errorf("categories %v", f.Categories)
	}

	want := []Finding{
		{
			ID:      "1.3",
			Title:   "Asks fire once per round, not once per entry",
			Prior:   true,
			Status:  "explanation accepted",
			Verdict: "skip +reply",
			Reason:  "accepted as written",
			Where:   "steps/resolve.md:62",
		},
		{
			ID:       "2.1",
			Title:    "A second review on an unsettled round burns the last round",
			Category: "correctness and logic",
			Verdict:  "fix",
			Reason:   "the Rounds section now declines",
			Where:    "steps/review.md:128",
		},
		{ID: "2.2", Title: "No test for the decline", Category: "tests and docs", Where: "steps/review.md:130"},
	}
	if !reflect.DeepEqual(f.Findings, want) {
		t.Errorf("findings\n got %+v\nwant %+v", f.Findings, want)
	}
}

func TestFindingLocation(t *testing.T) {
	t.Parallel()

	for where, want := range map[string]struct {
		path string
		line int
		ok   bool
	}{
		"cli/x.go:123":   {"cli/x.go", 123, true},
		"`cli/x.go:7`":   {"cli/x.go", 7, true},
		"cli/x.go:12-20": {"cli/x.go", 12, true},
		"cli/x.go":       {"", 0, false},
		"cli/x.go:none":  {"cli/x.go", 0, false},
	} {
		path, line, ok := Finding{Where: where}.Location()
		if ok != want.ok || (ok && (path != want.path || line != want.line)) {
			t.Errorf("%q: got %q %d %v, want %+v", where, path, line, ok, want)
		}
	}
}

// A file both halves wrote tags each block with its source; an untagged
// block in it is the local reviewer's.
func TestParseBothHalves(t *testing.T) {
	t.Parallel()

	f, err := Parse("task: GH-13\nround: 1\nreviewer: local, claude[bot]\nreview: https://x/1\nverdict: findings\n\n" +
		"## Findings\n\n### 1.1 Local one\nwhere: a.go:1\ncategory: tests and docs\nsource: local\n\n" +
		"### 1.2 Remote one\nwhere: b.go:2\ncategory: tests and docs\nsource: Remote\n\n" +
		"### 1.3 Untagged\nwhere: c.go:3\ncategory: tests and docs\n")
	if err != nil {
		t.Fatal(err)
	}

	if local, remote := f.Halves(); !local || !remote {
		t.Errorf("halves = %v, %v", local, remote)
	}

	for i, want := range []bool{false, true, false} {
		if got := f.Remote(f.Findings[i]); got != want {
			t.Errorf("%s remote = %v, want %v", f.Findings[i].ID, got, want)
		}
	}

	remoteOnly := &File{Reviewer: "claude[bot]"}
	if !remoteOnly.Remote(Finding{}) {
		t.Error("an untagged block in a remote reviewer's file is remote")
	}

	if local, remote := (&File{}).Halves(); local || remote {
		t.Error("no reviewer names no half")
	}
}

func TestParseWithoutHeader(t *testing.T) {
	t.Parallel()

	if _, err := Parse("# findings\n"); !errors.Is(err, ErrNoHeader) {
		t.Errorf("err = %v", err)
	}
}

// pr: names the PR a round reviewed, as gh or glab writes it; none and a
// file older than the line have none.
func TestParsePR(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]int{
		"task: GH-13\nround: 1\npr: #204\n": 204,
		"task: GH-13\nround: 1\npr: !204\n": 204,
		"task: GH-13\nround: 1\npr: none\n": 0,
		"task: GH-13\nround: 1\n":           0,
	} {
		f, err := Parse(text)
		if err != nil || f.PR != want {
			t.Errorf("Parse(%q).PR = %d, %v; want %d", text, f.PR, err, want)
		}
	}
}
