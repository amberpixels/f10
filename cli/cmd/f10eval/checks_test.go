package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/storage"
)

// canned is testdata/result as a run would leave it: its f10/ copied to
// .f10/, the way prepare lays out a fixture.
func canned(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	if err := prepare(t.Context(), filepath.Join("testdata", "result"), dir, false); err != nil {
		t.Fatal(err)
	}

	return dir
}

func TestChecksOnACannedRun(t *testing.T) {
	t.Parallel()

	dir := canned(t)
	s := Scenario{Task: "T-1", Verify: []string{"true"}}

	for name, want := range map[string]struct {
		pass   bool
		detail string
	}{
		"plan":     {pass: true},
		"intent":   {pass: true},
		"verify":   {pass: true},
		"verdict":  {pass: true},
		"findings": {detail: "main.go:40 does not resolve"},
		"commit":   {detail: "no commit past the initial one"},
	} {
		c := checks[name](t.Context(), dir, s)
		if c.Pass != want.pass || !strings.Contains(c.Detail, want.detail) {
			t.Errorf("%s = %+v, want pass %v with %q", name, c, want.pass, want.detail)
		}
	}
}

func TestChecksFailOnMissingArtifacts(t *testing.T) {
	t.Parallel()

	dir := canned(t)
	s := Scenario{Task: "T-2", Verify: []string{"false"}}

	for _, name := range []string{"plan", "intent", "verify", "verdict", "findings"} {
		if c := checks[name](t.Context(), dir, s); c.Pass {
			t.Errorf("%s passed with nothing to check", name)
		}
	}
}

func TestPlanCheckNamesWhatIsMissing(t *testing.T) {
	t.Parallel()

	dir := canned(t)
	plan := filepath.Join(dir, ".f10", "plans", "T-1.md")

	if err := os.WriteFile(plan, []byte("# T-1\n\n## Stages\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := checkPlan(t.Context(), dir, Scenario{Task: "T-1"})
	for _, want := range []string{"Roles:", "## Consequences", "## Gaps"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("detail %q does not name %s", c.Detail, want)
		}
	}
}

func TestCommitCheckSeesANewCommit(t *testing.T) {
	t.Parallel()

	dir := canned(t)

	if out, err := exec.Command("git", "-C", dir, "commit", "-q", "--allow-empty", "-m", "work").
		CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}

	if c := checkCommit(t.Context(), dir, Scenario{}); !c.Pass {
		t.Errorf("commit = %+v after a commit", c)
	}
}

// The fixture's .f10/ stays out of its initial commit, as f10 keeps it
// untracked in a stealth project.
func TestPrepareKeepsF10Untracked(t *testing.T) {
	t.Parallel()

	dir := canned(t)

	out, err := exec.Command("git", "-C", dir, "ls-files").Output()
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(out), ".f10") || !strings.Contains(string(out), "main.go") {
		t.Errorf("tracked files = %q", out)
	}
}

// Every scenario in the repo loads, and names only checks that exist.
func TestScenariosLoad(t *testing.T) {
	t.Parallel()

	list, err := loadScenarios(filepath.Join("..", "..", "..", "evals", "scenarios"), "")
	if err != nil {
		t.Fatal(err)
	}

	root := filepath.Join("..", "..", "..", "evals", "scenarios")

	for _, s := range list {
		if s.Task == "" || slices.Contains(s.turns(), "") {
			t.Errorf("%s: no task or prompt", s.Name)
		}

		if s.Fixture != "" {
			if _, err := os.Stat(filepath.Join(root, s.Fixture, "repo")); err != nil {
				t.Errorf("%s: fixture %s: %v", s.Name, s.Fixture, err)
			}
		}

		if s.Change != "" {
			if _, err := os.Stat(filepath.Join(root, s.Name, s.Change)); err != nil {
				t.Errorf("%s: change %s: %v", s.Name, s.Change, err)
			}
		}
	}
}

// planted finds each defect by a finding inside its line range, and bounds
// the findings outside every range. The canned round has main.go:3 and :40.
func TestPlantedCheck(t *testing.T) {
	t.Parallel()

	dir := canned(t)
	zero := 0

	for name, c := range map[string]struct {
		s      Scenario
		pass   bool
		detail string
		count  *PlantedCount
	}{
		"found": {
			s:      Scenario{Task: "T-1", Planted: []Planted{{File: "main.go", From: 1, To: 5}}},
			pass:   true,
			detail: "1 of 1 planted found, 1 outside",
			count:  &PlantedCount{Found: 1, Total: 1, Outside: 1},
		},
		"missed": {
			s:      Scenario{Task: "T-1", Planted: []Planted{{File: "main.go", From: 1, To: 5}, {File: "main.go", From: 10, To: 12, What: "leak"}}},
			detail: "missed main.go:10-12 (leak)",
			count:  &PlantedCount{Found: 1, Total: 2, Outside: 1},
		},
		"too many outside": {
			s:      Scenario{Task: "T-1", Planted: []Planted{{File: "main.go", From: 1, To: 5}}, MaxExtra: &zero},
			detail: "1 findings outside the planted defects, at most 0 allowed",
		},
		"known is neither missed nor outside": {
			s: Scenario{
				Task:     "T-1",
				Planted:  []Planted{{File: "main.go", From: 1, To: 5}},
				Known:    []Planted{{File: "main.go", From: 38, To: 42}},
				MaxExtra: &zero,
			},
			pass:   true,
			detail: "1 of 1 planted found, 0 outside, 1 on known defects",
			count:  &PlantedCount{Found: 1, Total: 1, Known: 1},
		},
		"found at its other place": {
			s: Scenario{Task: "T-1", MaxExtra: &zero, Planted: []Planted{
				{File: "main.go", From: 1, To: 5},
				{File: "other.go", From: 1, To: 2, Also: []Place{{File: "main.go", From: 40, To: 40}}},
			}},
			pass:   true,
			detail: "2 of 2 planted found, 0 outside",
		},
		"no findings": {
			s:      Scenario{Task: "T-2", Planted: []Planted{{File: "main.go", From: 1, To: 5}}},
			detail: "no findings file",
			count:  &PlantedCount{Total: 1},
		},
	} {
		got := checkPlanted(t.Context(), dir, c.s)
		if got.Pass != c.pass || !strings.Contains(got.Detail, c.detail) {
			t.Errorf("%s = %+v, want pass %v with %q", name, got, c.pass, c.detail)
		}

		if c.count != nil && (got.Planted == nil || *got.Planted != *c.count) {
			t.Errorf("%s counts %+v, want %+v", name, got.Planted, c.count)
		}
	}
}

// A scenario's change lands as a commit on the task's branch, so a review
// run sees a diff against main.
func TestApplyChange(t *testing.T) {
	t.Parallel()

	dir := canned(t)
	patch := filepath.Join(t.TempDir(), "change.patch")

	body := "--- a/main.go\n+++ b/main.go\n@@ -1,3 +1,3 @@\n package main\n \n-func main() {}\n+func main() { println(1) }\n"
	if err := os.WriteFile(patch, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := applyChange(t.Context(), dir, "EV-9", patch); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command("git", "-C", dir, "log", "--format=%D %s", "main..HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(out), "EV-9/change") || !strings.Contains(string(out), "EV-9: change") {
		t.Errorf("log = %q, want one commit on EV-9/change", out)
	}
}

// accept compares each command's stdout with what the scenario wants, and
// fails a scenario that names none: verify alone passes on the fixture.
func TestAcceptCheck(t *testing.T) {
	t.Parallel()

	dir := canned(t)

	for _, c := range []struct {
		accept []Accept
		pass   bool
	}{
		{[]Accept{{Run: "echo HELLO, ADA!", Want: "HELLO, ADA!"}}, true},
		{[]Accept{{Run: "echo Hello, Ada!", Want: "HELLO, ADA!"}}, false},
		{[]Accept{{Run: "exit 1", Want: ""}}, false},
		{nil, false},
	} {
		if got := checkAccept(t.Context(), dir, Scenario{Accept: c.accept}); got.Pass != c.pass {
			t.Errorf("accept %+v = %+v, want pass %v", c.accept, got, c.pass)
		}
	}
}

func TestCheckHistory(t *testing.T) {
	t.Parallel()

	s := Scenario{Task: "T-1", HistoryCites: []string{"EV-11", "EV-12"}}

	for name, c := range map[string]struct {
		plan   string
		detail string
	}{
		"cites both":   {"## History\n- tests and docs in EV-11, EV-12. Stage 2 covers it.\n\n## Consequences - none\n", ""},
		"misses one":   {"## History\n- EV-11 only.\n\n## Gaps - none\n", "does not cite EV-12"},
		"cited later":  {"## History\n- nothing\n\n## Gaps\nEV-11 EV-12\n", "does not cite EV-11"},
		"no section":   {"## Consequences - none\n", "no ## History section"},
		"section last": {"## History\nEV-11, EV-12", ""},
	} {
		dir := t.TempDir()
		path := storage.InRepo(dir).Plan(s.Task)

		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(c.plan), 0o600); err != nil {
			t.Fatal(err)
		}

		got := checkHistory(t.Context(), dir, s)
		if got.Pass != (c.detail == "") || !strings.Contains(got.Detail, c.detail) {
			t.Errorf("%s: %+v, want detail %q", name, got, c.detail)
		}
	}
}

// A demo dir holding only the hands-on script fails the check: the report
// is what a reader opens.
func TestDemoCheck(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := Scenario{Task: "T-1"}
	demo := storage.InRepo(dir).Demo(s.Task)

	if err := os.MkdirAll(demo, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(demo, storage.DemoScript), []byte("1. run it\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if c := checkDemo(t.Context(), dir, s); c.Pass {
		t.Error("a script with no report passed")
	}

	if err := os.WriteFile(filepath.Join(demo, storage.DemoHTML), []byte("<p>ok</p>"), 0o600); err != nil {
		t.Fatal(err)
	}

	if c := checkDemo(t.Context(), dir, s); !c.Pass {
		t.Errorf("a report failed: %+v", c)
	}
}

// round writes a findings file as a review would, and returns the repo dir.
func round(t *testing.T, body string) string {
	t.Helper()

	dir := t.TempDir()
	reviews := storage.InRepo(dir).Reviews("T-1")

	if err := os.MkdirAll(reviews, 0o750); err != nil {
		t.Fatal(err)
	}

	text := "task: T-1\nround: 1\nreviewer: local\nverdict: findings\n" + body
	if err := os.WriteFile(filepath.Join(reviews, "1.md"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return dir
}

func block(id, severity string) string {
	b := "### " + id + " A finding\nwhere: main.go:1\ncategory: correctness and logic\n"
	if severity != "" {
		b += "severity: " + severity + "\n"
	}

	return b
}

// ranked holds a review to its own rule: a severity on every local block,
// worst first, and no more below major than the depth allows.
func TestRankedCheck(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body   string
		detail string
	}{
		"in order": {
			body: "\n## Categories\n\nNot shown: 2 minor\n\n## Findings\n\n" +
				block("1.1", "blocker") + block("1.2", "major") + block("1.3", "major") +
				block("1.4", "minor") + block("1.5", "minor") + block("1.6", "nit"),
		},
		"no severity": {body: "\n## Findings\n\n" + block("1.1", ""), detail: `1.1 has severity ""`},
		"out of order": {
			body:   "\n## Findings\n\n" + block("1.1", "minor") + block("1.2", "major"),
			detail: "1.2 (major) follows a less severe finding",
		},
		"too many below major": {
			body: "\n## Findings\n\n" + block("1.1", "minor") + block("1.2", "minor") +
				block("1.3", "nit") + block("1.4", "nit"),
			detail: "4 findings below major, at most 3 allowed",
		},
		"a light round allows two": {
			body: "depth: light\n\n## Findings\n\n" + block("1.1", "minor") + block("1.2", "minor") +
				block("1.3", "nit"),
			detail: "3 findings below major, at most 2 allowed",
		},
		"a remote block is not ranked": {
			body: "\n## Findings\n\n" + block("1.1", "minor") + block("1.2", "")[:len(block("1.2", ""))-1] +
				"\nsource: remote\n",
		},
		"a cut major": {
			body:   "\n## Categories\n\nNot shown: 1 major\n\n## Findings\n\n" + block("1.1", "major"),
			detail: "cuts a blocker or a major",
		},
		"a Not shown line with no count": {
			body:   "\n## Categories\n\nNot shown: some\n\n## Findings\n\n" + block("1.1", "major"),
			detail: "names no count",
		},
	} {
		got := checkRanked(t.Context(), round(t, c.body), Scenario{Task: "T-1"})
		if got.Pass != (c.detail == "") || !strings.Contains(got.Detail, c.detail) {
			t.Errorf("%s = %+v, want %q", name, got, c.detail)
		}
	}
}

// part writes one reviewer's file of a paired round beside the round.
func part(t *testing.T, dir, letter, body string) {
	t.Helper()

	parts := filepath.Join(storage.InRepo(dir).Reviews("T-1"), "parts")
	if err := os.MkdirAll(parts, 0o750); err != nil {
		t.Fatal(err)
	}

	text := "task: T-1\nround: 1\nreviewer: local\nverdict: findings\n\n## Findings\n\n" + body
	if err := os.WriteFile(filepath.Join(parts, "1."+letter+".md"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func blockAt(id, severity string, line int, from string) string {
	b := fmt.Sprintf("### %s A finding\nwhere: main.go:%d\ncategory: correctness and logic\nseverity: %s\n",
		id, line, severity)
	if from != "" {
		b += "from: " + from + "\n"
	}

	return b
}

// paired fails a merge that loses a serious finding, by dropping it or by
// joining it with a different one, and one that leaves a part's id behind.
func TestPairedCheck(t *testing.T) {
	t.Parallel()

	a := blockAt("1.1", "major", 5, "") + blockAt("1.2", "minor", 40, "")
	b := blockAt("1.1", "major", 6, "") + blockAt("1.2", "blocker", 22, "")
	places := []Planted{{File: "main.go", From: 1, To: 10}, {File: "main.go", From: 20, To: 30}}
	header := "reviewers: 2\n"
	rules := "\n## Task rules\n\n- \"a name is checked\" - broken, 1.1\n"

	for name, c := range map[string]struct {
		body   string
		a, b   string
		detail string
		places []Planted // the scenario's, when the case needs its own
	}{
		"joined and kept": {
			body: header + rules + "\n## Findings\n\n" + blockAt("1.1", "blocker", 22, "b 1.2") +
				blockAt("1.2", "major", 5, "a 1.1, b 1.1") + blockAt("1.3", "minor", 40, "a 1.2"),
			a: a, b: b,
		},
		"a cut minor is fine": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "blocker", 22, "b 1.2") +
				blockAt("1.2", "major", 5, "a 1.1, b 1.1"),
			a: a, b: b,
		},
		"a join kept on the line beside the place": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "blocker", 19, "b 1.2") +
				blockAt("1.2", "major", 5, "a 1.1, b 1.1"),
			a: a, b: b,
		},
		"a join into a neighbouring place": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "major", 12, "a 1.1, b 1.1"),
			a:    blockAt("1.1", "major", 10, ""), b: blockAt("1.1", "major", 12, ""),
			detail: "a 1.1 (major) reported main.go:1-10, which no merged block does",
			places: []Planted{{File: "main.go", From: 1, To: 10}, {File: "main.go", From: 11, To: 14}},
		},
		"a broken rule whose block was cut names the part": {
			body: header + "\n## Task rules\n\n- \"a name is checked\" - broken, cut: a 1.2\n\n## Findings\n\n" +
				blockAt("1.1", "blocker", 22, "b 1.2") + blockAt("1.2", "major", 5, "a 1.1, b 1.1"),
			a: a, b: b,
		},
		"not a paired round": {
			body: "\n## Findings\n\n" + blockAt("1.1", "major", 5, ""), a: a, b: b,
			detail: `reviewers: "", want 2`,
		},
		"a dropped serious finding": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "major", 5, "a 1.1, b 1.1"),
			a:    a, b: b,
			detail: "b 1.2 (blocker) is in no merged block",
		},
		"a wrong join": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "blocker", 5, "a 1.1, b 1.1, b 1.2"),
			a:    a, b: b,
			detail: "b 1.2 (blocker) reported main.go:20-30, which no merged block does",
		},
		"a lowered severity": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "major", 22, "b 1.2") +
				blockAt("1.2", "major", 5, "a 1.1, b 1.1"),
			a: a, b: b,
			detail: "b 1.2 (blocker) became major in 1.1",
		},
		"a part block named twice": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "blocker", 22, "b 1.2") +
				blockAt("1.2", "major", 5, "a 1.1, b 1.1") + blockAt("1.3", "major", 6, "b 1.1"),
			a: a, b: b,
			detail: "b 1.1 is named by two merged blocks",
		},
		"a block with no from": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "blocker", 22, "b 1.2") +
				blockAt("1.2", "major", 5, "a 1.1, b 1.1") + blockAt("1.3", "minor", 40, ""),
			a: a, b: b,
			detail: "1.3 has no from: line",
		},
		"a from that names nothing": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "blocker", 22, "b 1.2") +
				blockAt("1.2", "major", 5, "a 1.1, b 1.1, a 1.9"),
			a: a, b: b,
			detail: "from: names a 1.9, which part 1.a.md lacks",
		},
		"a rule left on a part's id": {
			body: header + "\n## Task rules\n\n- \"a name is checked\" - broken, 1.7\n\n## Findings\n\n" +
				blockAt("1.1", "blocker", 22, "b 1.2") + blockAt("1.2", "major", 5, "a 1.1, b 1.1"),
			a: a, b: b,
			detail: `broken by "1.7", which is no block of the file`,
		},
		"a missing part": {
			body: header + "\n## Findings\n\n" + blockAt("1.1", "major", 5, "a 1.1"),
			a:    a, detail: "no part 1.b.md",
		},
	} {
		dir := round(t, c.body)
		if c.a != "" {
			part(t, dir, "a", c.a)
		}

		if c.b != "" {
			part(t, dir, "b", c.b)
		}

		in := places
		if c.places != nil {
			in = c.places
		}

		got := checkPaired(t.Context(), dir, Scenario{Task: "T-1", Planted: in})
		if got.Pass != (c.detail == "") || !strings.Contains(got.Detail, c.detail) {
			t.Errorf("%s = %+v, want %q", name, got, c.detail)
		}

		// the parts never read as rounds or as findings of the round
		if wheres, files := findingWheres(dir, Scenario{Task: "T-1"}); len(files) != 1 {
			t.Errorf("%s: %d findings files (%v), want the round alone", name, len(files), wheres)
		}
	}
}

// rules reads the state the review gave each rule the scenario names, and
// refuses a held rule that says nothing of what was tried.
func TestRulesCheck(t *testing.T) {
	t.Parallel()

	rules := "\n## Task rules\n\n" +
		"- \"Only notes in the notes directory are readable\" - broken, 1.1\n" +
		"- \"a page past the end is empty\" - held: listed page 9 of 3 notes\n"

	for name, c := range map[string]struct {
		body   string
		want   []WantRule
		detail string
	}{
		"as wanted": {
			body: rules,
			want: []WantRule{{Rule: "only notes in the notes directory", State: "broken"}, {Rule: "past the end", State: "held"}},
		},
		"another state": {
			body:   rules,
			want:   []WantRule{{Rule: "past the end", State: "broken"}},
			detail: `"past the end" is held, want broken`,
		},
		"no such rule": {
			body:   rules,
			want:   []WantRule{{Rule: "a body over 1 MiB", State: "held"}},
			detail: `no rule holding "a body over 1 MiB"`,
		},
		"held on nothing": {
			body:   rules + "- \"a test reads a note back\" - held\n",
			detail: "is held with nothing tried",
		},
		"no section": {body: "", detail: "no task rules"},
		"a line off the shape": {
			body:   rules + "- \"a test reads a note back\": held, read it\n",
			detail: "a task rule in no shape the parser reads",
		},
	} {
		got := checkRules(t.Context(), round(t, c.body), Scenario{Task: "T-1", WantRules: c.want})
		if got.Pass != (c.detail == "") || !strings.Contains(got.Detail, c.detail) {
			t.Errorf("%s = %+v, want %q", name, got, c.detail)
		}
	}
}
