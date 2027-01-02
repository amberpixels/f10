package findings

import (
	"reflect"
	"strings"
	"testing"
)

const settledRound = `task: GH-13
round: 1
reviewed: e6af491
reviewer: local
verdict: findings

## Task rules

- "one rule" - held: a run

## Categories

- tests and docs: none found

Not shown: 1 nit

## Dropped as deliberate

- something a sweep writes

## Findings

### 1.1 A page past the end panics
summary: the bound is never checked
where: notes.go:44-50, web/notes.ts:3
category: correctness and logic
severity: major
failure: page 9 of 2 slices out of range
confidence: confirmed
lore: 01ABC
The handler trusts the page.

question: is what a client would ask here.
Fix: clamp the page,
and test it.
verdict: fix +note
reason: a client sends it
after a delete
changed: the page is clamped
to the last one

### 1.2 Which order?
where: notes.go:60
category: correctness and logic
verdict: skip
question: Newest first?
answer: no, leave it
reason: the user keeps the order

### 1.3 Open
where: notes.go:70
category: tests and docs
`

func TestParseAWholeFinding(t *testing.T) {
	t.Parallel()

	f, err := Parse(settledRound)
	if err != nil {
		t.Fatal(err)
	}

	want := Finding{
		ID: "1.1", Title: "A page past the end panics", Category: "correctness and logic", Severity: "major",
		Verdict: "fix +note", Reason: "a client sends it\nafter a delete", Where: "notes.go:44-50, web/notes.ts:3",
		Summary: "the bound is never checked", Failure: "page 9 of 2 slices out of range", Confidence: "confirmed",
		Lore: "01ABC", Body: "The handler trusts the page.\n\nquestion: is what a client would ask here.",
		Fix: "clamp the page,\nand test it.", Changed: "the page is clamped\nto the last one",
	}
	if got := f.Findings[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("finding\n got %+v\nwant %+v", got, want)
	}

	if got := f.Findings[1]; got.Question != "Newest first?" || got.Answer != "no, leave it" ||
		got.Reason != "the user keeps the order" {
		t.Errorf("answered ask = %+v", got)
	}

	sections := []Section{
		{Title: "Categories", Text: "- tests and docs: none found\n\nNot shown: 1 nit"},
		{Title: "Dropped as deliberate", Text: "- something a sweep writes"},
	}
	if !reflect.DeepEqual(f.Sections, sections) {
		t.Errorf("sections = %+v", f.Sections)
	}
}

func TestProposedFix(t *testing.T) {
	t.Parallel()

	for body, want := range map[string][2]string{
		"It panics. Fix: clamp.":         {"It panics.", "clamp."},
		"It panics.\nFix: clamp.\nTest.": {"It panics.", "clamp.\nTest."},
		"Fix: clamp.":                    {"", "clamp."},
		"The Fix: line is wrong":         {"The Fix: line is wrong", ""},
		"No proposal":                    {"No proposal", ""},
	} {
		var fd Finding

		setBody(&fd, body)

		if fd.Body != want[0] || fd.Fix != want[1] {
			t.Errorf("%q = %q, %q", body, fd.Body, fd.Fix)
		}
	}
}

func TestFindingPaths(t *testing.T) {
	t.Parallel()

	for where, want := range map[string][]string{
		"a/b.go:71-76, c.ts:158-160":      {"a/b.go", "c.ts"},
		"a.go:71-76,90":                   {"a.go"},
		"`justfile:7` and a.go":           {"justfile", "a.go"},
		"a.go:1 (b.go:9)":                 {"a.go", "b.go"},
		"a.go:1 (see b.go:9)":             {"a.go", "b.go"},
		"app/(auth)/page.tsx:12":          {"app/(auth)/page.tsx"},
		"(auth)/page.tsx, (b/(c)/d.ts:1)": {"(auth)/page.tsx", "b/(c)/d.ts"},
		"the whole design":                nil,
		"":                                nil,
	} {
		if got := (Finding{Where: where}).Paths(); !reflect.DeepEqual(got, want) {
			t.Errorf("%q = %q, want %q", where, got, want)
		}
	}
}

func TestWithCommit(t *testing.T) {
	t.Parallel()

	f, err := Parse(settledRound)
	if err != nil {
		t.Fatal(err)
	}

	if got := f.Unrecorded(); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("unrecorded = %v, want the fix alone", got)
	}

	text := WithCommit(settledRound, []int{0, 2}, "abc1234")

	want := strings.Replace(
		settledRound,
		"to the last one\n",
		"to the last one\ncommit: abc1234\n",
		1,
	) + "commit: abc1234\n"
	if text != want {
		t.Errorf("text =\n%s", text)
	}

	again, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}

	if again.Findings[0].Commit != "abc1234" || again.Findings[1].Commit != "" || again.Unrecorded() != nil {
		t.Errorf("read back = %+v", again.Findings)
	}
}

// A fix left in the tree is marked, and its commit takes the mark's place.
func TestWithCommitReplacesTheMark(t *testing.T) {
	t.Parallel()

	marked := strings.Replace(settledRound, "to the last one\n", "to the last one\ncommit: working tree\n", 1)

	f, err := Parse(marked)
	if err != nil {
		t.Fatal(err)
	}

	if fd := f.Findings[0]; !fd.Waiting || fd.Commit != "" || !reflect.DeepEqual(f.Unrecorded(), []int{0}) {
		t.Errorf("marked = %+v", fd)
	}

	want := strings.Replace(settledRound, "to the last one\n", "to the last one\ncommit: abc1234\n", 1)
	if got := WithCommit(marked, []int{0}, "abc1234"); got != want {
		t.Errorf("text =\n%s", got)
	}

	if got := WithCommit(marked, nil, "abc1234"); got != marked {
		t.Errorf("a block not named changed:\n%s", got)
	}
}

func TestSettled(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ verdict, status, want string }{
		{"", "", "open"},
		{"fix", "", "fix"},
		{"Fixed, in abc1234", "", "fix"},
		{"skip +reply", "", "skip"},
		{"skipped", "", "skip"},
		{"ask", "still open", "ask"},
		{"later", "", ""},
		{"", "fixed", "fix"},
		{"", "explanation accepted", "skip"},
		{"", "still open", "open"},
	} {
		if got := (Finding{Verdict: c.verdict, Status: c.status}).Settled(); got != c.want {
			t.Errorf("%q, %q: %q, want %q", c.verdict, c.status, got, c.want)
		}
	}
}
