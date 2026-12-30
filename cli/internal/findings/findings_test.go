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
			Body:    "The reason cites the pipeline rule that a round with a fix holds its asks.",
		},
		{
			ID:       "2.1",
			Title:    "A second review on an unsettled round burns the last round",
			Category: "correctness and logic",
			Verdict:  "fix",
			Reason:   "the Rounds section now declines",
			Where:    "steps/review.md:128",
			Summary:  "the round number comes from the file count",
			Body:     "Round two exists so fixes get read.",
			Fix:      "decline.",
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

const ranked = `task: GH-14
round: 1
reviewed: e6af491
reviewer: local
depth: light
lens: coherence
verdict: findings

## Task rules

- "the round number never repeats" - broken, 1.1
- "round two never starts on an unsettled round" - held: two reviews in a row, and one after an archive
- "a body over 1 MiB is refused" - held for the status: a large body got 413
- "the file is written once" - Not settled: no run was possible
- a line in no shape

## Categories

- correctness and logic: 1
- tests and docs: none found

Not shown: 4 minor, 1 nit

## Dropped as deliberate

- something a sweep writes

## Findings

### 1.1 The round number repeats
where: steps/review.md:128
category: correctness and logic
severity: Major
tasks: GH-1, GH-2
`

// The lines a ranked review adds parse, and the keys and sections Parse
// does not know are still skipped, which a sweep's round file relies on.
func TestParseRanked(t *testing.T) {
	t.Parallel()

	f, err := Parse(ranked)
	if err != nil {
		t.Fatal(err)
	}

	wantRules := []Rule{
		{Text: "the round number never repeats", State: "broken", Note: "1.1"},
		{
			Text:  "round two never starts on an unsettled round",
			State: "held",
			Note:  "two reviews in a row, and one after an archive",
		},
		{Text: "a body over 1 MiB is refused", State: "held", Note: "for the status: a large body got 413"},
		{Text: "the file is written once", State: "not settled", Note: "no run was possible"},
	}
	if !reflect.DeepEqual(f.Rules, wantRules) {
		t.Errorf("rules\n got %+v\nwant %+v", f.Rules, wantRules)
	}

	if want := []string{"- a line in no shape"}; !reflect.DeepEqual(f.BadRules, want) {
		t.Errorf("bad rules %v, want %v", f.BadRules, want)
	}

	if want := map[string]int{"minor": 4, "nit": 1}; !reflect.DeepEqual(f.NotShown, want) {
		t.Errorf("not shown %v, want %v", f.NotShown, want)
	}

	if want := map[string]int{"correctness and logic": 1, "tests and docs": 0}; !reflect.DeepEqual(f.Categories, want) {
		t.Errorf("categories %v, want %v: the Not shown line is no category", f.Categories, want)
	}

	if f.Depth != "light" || len(f.Findings) != 1 || f.Findings[0].Severity != "major" {
		t.Errorf("depth %q, findings %+v", f.Depth, f.Findings)
	}
}

// An older file carries none of the new lines and parses as before.
func TestParseUnranked(t *testing.T) {
	t.Parallel()

	f, err := Parse(roundTwo)
	if err != nil {
		t.Fatal(err)
	}

	if f.Rules != nil || f.NotShown != nil || f.Depth != "" || f.Findings[1].Severity != "" {
		t.Errorf("an older file gained fields: %+v", f)
	}
}

const paired = `task: GH-13
round: 1
reviewed: e6af491
base: main e6af491
pr: none
reviewer: local
reviewers: 2
verdict: findings

## Findings

### 1.1 A page past the end panics
where: notes.go:44
category: correctness and logic
severity: major
from: a 1.2, b 1.1
failure: page 9 of 2 slices out of range
confidence: confirmed

### 1.2 The file is never closed
where: notes.go:50
category: security and performance
severity: minor
from: b 1.3
`

// A paired round's header and from: lines parse, and the reviewer line
// beside reviewers keeps its own value.
func TestParsePaired(t *testing.T) {
	t.Parallel()

	f, err := Parse(paired)
	if err != nil {
		t.Fatal(err)
	}

	if f.Reviewers != "2" || f.Reviewer != "local" {
		t.Errorf("reviewers %q, reviewer %q", f.Reviewers, f.Reviewer)
	}

	want := []Part{{Letter: "a", ID: "1.2"}, {Letter: "b", ID: "1.1"}}
	if !reflect.DeepEqual(f.Findings[0].From, want) {
		t.Errorf("from %+v, want %+v", f.Findings[0].From, want)
	}

	if want := []Part{{Letter: "b", ID: "1.3"}}; !reflect.DeepEqual(f.Findings[1].From, want) {
		t.Errorf("from %+v, want %+v", f.Findings[1].From, want)
	}

	if single, _ := Parse(roundTwo); single.Reviewers != "" || single.Findings[0].From != nil {
		t.Errorf("a single round gained pair fields: %+v", single)
	}
}
