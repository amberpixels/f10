package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// task regression records what it found as the agent's claim on the bug
// task, prints the plan header's line, and records a claimed origin apart.
func TestTaskRegressionCommand(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-9/fix", "")
	t.Chdir(repo)
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	if err := os.WriteFile(filepath.Join(repo, "calc.go"), []byte("package calc\n\nvar n = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	testkit.Git(t, repo, "add", "calc.go")
	testkit.Git(t, repo, "commit", "-q", "-m", "set n\n\nTask: DM-4")
	sha := strings.TrimSpace(testkit.Git(t, repo, "rev-parse", "HEAD"))

	got := runApp(t, "task", "regression", "--commit", sha, "--lines", "calc.go:3",
		"--found-by", "blame", "--confidence", "likely", "--repro", "obvious",
		"--type", "assignment", "--qualifier", "incorrect", "--trigger", "simple-path",
		"--question", "Is n ever read before it is set?").must(t)
	if strings.TrimSpace(got) != "DM-4 (unreviewed, likely)" {
		t.Errorf("printed %q", got)
	}

	runApp(t, "task", "regression", "--claimed", "DM-4", "--text", "regression of DM-4").must(t)

	// a bug with no cause records its outcome alone, with no confidence to give
	if got := runApp(t, "task", "regression", "--repro", "unconfirmed").must(t); !strings.HasPrefix(got, "none (") {
		t.Errorf("outcome alone printed %q", got)
	}

	if r := runApp(t, "task", "regression", "--repro", "maybe", "--confidence", "likely"); r.err == nil {
		t.Error("an unknown --repro was accepted")
	}

	// a pattern word outside its list refuses, and records nothing
	for _, bad := range [][]string{
		{"--type", "typo"},
		{"--qualifier", "wrong"},
		{"--trigger", "load"},
		{"--class", "out-of-reach", "--trigger", "logic-flow"},
	} {
		if r := runApp(t, append([]string{"task", "regression", "--repro", "traced"}, bad...)...); r.err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}

	// an out-of-reach fault with a test trigger is the pairing the trigger exists for
	runApp(t, "task", "regression", "--repro", "traced",
		"--class", "out-of-reach", "--trigger", "test-interaction").must(t)

	var kinds []string

	for line := range strings.SplitSeq(strings.TrimSpace(runApp(t, "ledger", "dump", "--json").must(t)), "\n") {
		var e ledger.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("%v: %s", err, line)
		}

		if e.Task != "DM-9" || e.Source != ledger.Claimed {
			t.Errorf("%s: task %q source %q", e.Kind, e.Task, e.Source)
		}

		kinds = append(kinds, e.Kind)

		if e.Kind == ledger.RegressionFound && len(kinds) == 1 {
			p, err := ledger.Decode[*ledger.RegressionFoundPayload](e)
			if err != nil || p.GetOriginTask() != "DM-4" || p.GetRepro() != "obvious" ||
				p.GetLines()[0] != "calc.go:3-3" {
				t.Errorf("found %+v %v", p, err)
			}

			if p.GetFaultType() != "assignment" || p.GetFaultQualifier() != "incorrect" ||
				p.GetFaultTrigger() != "simple-path" || p.GetReviewerQuestion() != "Is n ever read before it is set?" {
				t.Errorf("fault pattern %+v", p)
			}
		}
	}

	if got := strings.Join(kinds, " "); got != "regression_found regression_claimed regression_found regression_found" {
		t.Errorf("kinds %q", got)
	}
}

// task regression reads why an unreviewed fault was unreviewed off the
// origin task's flow rows, and takes --unreviewed only where they say nothing.
func TestTaskRegressionSaysWhyUnreviewed(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-9/fix", "")
	t.Chdir(repo)
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	// landed is a commit of task that set line 3, which no round reviewed
	landed := func(task string) string {
		t.Helper()

		body := "package calc\n\nvar n = \"" + task + "\"\n"
		if err := os.WriteFile(filepath.Join(repo, "calc.go"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}

		testkit.Git(t, repo, "add", "calc.go")
		testkit.Git(t, repo, "commit", "-q", "-m", "set n\n\nTask: "+task)

		return strings.TrimSpace(testkit.Git(t, repo, "rev-parse", "HEAD"))
	}

	reason := func(sha string, extra ...string) (string, string) {
		t.Helper()

		runApp(t, append([]string{
			"task", "regression", "--commit", sha, "--lines", "calc.go:3",
			"--confidence", "likely", "--repro", "obvious",
		}, extra...)...).must(t)

		rows := strings.Split(strings.TrimSpace(runApp(t, "ledger", "dump", "--json").must(t)), "\n")

		var e ledger.Event
		if err := json.Unmarshal([]byte(rows[len(rows)-1]), &e); err != nil {
			t.Fatal(err)
		}

		p, err := ledger.Decode[*ledger.RegressionFoundPayload](e)
		if err != nil || p.GetClass() != "unreviewed" {
			t.Fatalf("row %+v %v", p, err)
		}

		return p.GetUnreviewedReason(), p.GetNote()
	}

	past, n := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 0

	// seed records a row about task at the given time, before every commit
	// here unless the test says otherwise
	seed := func(at time.Time, task, kind string, p proto.Message) {
		t.Helper()

		e := ledger.MustEvent(kind, p)
		e.ID, e.At, e.Task = fmt.Sprintf("01DXF6DT0000000000000000%02d", n), at, task
		e.Project = ledger.Where(t.Context(), repo).Project
		n++

		ledger.Record(t.Context(), e)
	}

	pipeline := func(entries ...string) *ledger.ClaimPayload { return &ledger.ClaimPayload{Pipeline: entries} }

	// an empty ledger cannot tell a task run by hand from one older than it
	sha := landed("DM-4")
	if got, note := reason(sha, "--unreviewed", "no-flow"); got != "no-flow" ||
		!strings.Contains(note, "stated by the debug step") {
		t.Errorf("stated reason %q, note %q", got, note)
	}

	// a ledger older than the commit, with no flow row for the origin
	seed(past, "DM-1", ledger.StateSet, &ledger.ClaimPayload{Leaf: "implement"})

	if got, note := reason(sha); got != "no-flow" || note != "" {
		t.Errorf("no flow: reason %q, note %q", got, note)
	}

	// a flow that ran the task after the commit says nothing about it
	seed(time.Now().Add(time.Hour), "DM-4", ledger.StatePipeline, pipeline("implement", "pr"))

	if got, _ := reason(sha); got != "no-flow" {
		t.Errorf("a later run: reason %q", got)
	}

	seed(past, "DM-4", ledger.StatePipeline, pipeline("implement", "pr"))

	if got, _ := reason(sha, "--unreviewed", "no-flow"); got != "no-review-step" {
		t.Errorf("a flow with no review: reason %q", got)
	}

	// the same task also ran a flow with a review: the rows cannot say which landed it
	seed(past, "DM-4", ledger.StatePipeline, pipeline("implement", "pr", "review:local"))

	if got, note := reason(sha); got != "" || !strings.Contains(note, "with a review and without one") {
		t.Errorf("mixed flows: reason %q, note %q", got, note)
	}

	sha = landed("DM-5")
	seed(past, "DM-5", ledger.StatePipeline, pipeline("implement", "pr", "review:local"))

	if got, _ := reason(sha); got != "review-not-run" {
		t.Errorf("a review entry and no round: reason %q", got)
	}

	seed(past, "DM-5", ledger.ReviewRoundOpened, &ledger.ReviewRoundOpenedPayload{Round: "1"})

	if got, note := reason(sha); got != "" || !strings.Contains(note, "a round was opened") {
		t.Errorf("a round on the ledger: reason %q, note %q", got, note)
	}

	// rows older than the pipeline hold only the leaves the run reached
	sha = landed("DM-6")
	seed(past, "DM-6", ledger.StateSet, &ledger.ClaimPayload{Leaf: "implement"})

	if got, note := reason(sha); got != "" || !strings.Contains(note, "entries were not recorded") {
		t.Errorf("leaves alone: reason %q, note %q", got, note)
	}

	seed(past, "DM-6", ledger.StateSet, &ledger.ClaimPayload{Leaf: "review (local)"})

	if got, _ := reason(sha); got != "review-not-run" {
		t.Errorf("a review leaf: reason %q", got)
	}

	if r := runApp(t, "task", "regression", "--repro", "traced", "--unreviewed", "nobody-looked"); r.err == nil {
		t.Error("an unknown --unreviewed was accepted")
	}
}

// --backfill lists the bug tasks with a brief, and writes one new row that
// copies the old one's place and facts and adds the pattern.
func TestTaskRegressionBackfill(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-9/fix", "")
	t.Chdir(repo)
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	if err := os.WriteFile(filepath.Join(repo, "calc.go"), []byte("package calc\n\nvar n = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	testkit.Git(t, repo, "add", "calc.go")
	testkit.Git(t, repo, "commit", "-q", "-m", "set n\n\nTask: DM-4")
	sha := strings.TrimSpace(testkit.Git(t, repo, "rev-parse", "HEAD"))

	runApp(t, "task", "regression", "--commit", sha, "--lines", "calc.go:3",
		"--confidence", "likely", "--repro", "obvious").must(t)

	pattern := []string{
		"task", "regression", "DM-9", "--backfill", "--type", "assignment",
		"--qualifier", "incorrect", "--trigger", "simple-path", "--unreviewed", "no-flow",
	}

	// with no brief the task is unclassified, and nothing is written
	if got := runApp(t, "task", "regression", "--backfill").must(t); !strings.Contains(got,
		"to backfill: 0, with a pattern: 0, unclassified (no debug brief): 1") {
		t.Errorf("list with no brief:\n%s", got)
	}

	if r := runApp(t, pattern...); r.err == nil {
		t.Error("a task with no brief was backfilled")
	}

	brief := filepath.Join(repo, ".f10", "debug", "archive", "DM-9.md")
	if err := os.MkdirAll(filepath.Dir(brief), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(brief, []byte("task: DM-9\nreproduction: obvious\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	list := runApp(t, "task", "regression", "--backfill").must(t)
	for _, want := range []string{"DM-9 (DM-4 (unreviewed, likely))", brief, "--unreviewed <reason>", "to backfill: 1"} {
		if !strings.Contains(list, want) {
			t.Errorf("list lacks %q:\n%s", want, list)
		}
	}

	for _, bad := range [][]string{
		{"task", "regression", "DM-9", "--backfill"},
		{"task", "regression", "DM-9", "--backfill", "--type", "typo"},
		append(slices.Clone(pattern), "--commit", sha),
		append(slices.Clone(pattern), "--repro", "obvious"),
		append(slices.Clone(pattern), "--found-by", "blame"),
	} {
		if r := runApp(t, bad...); r.err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}

	// the row is written as if from another checkout, to show its place is the old row's
	other := t.TempDir()
	testkit.Git(t, repo, "worktree", "add", "-q", "-b", "DM-10/other", other)
	t.Chdir(other)

	if got := runApp(t, pattern...).must(t); !strings.Contains(got, "assignment incorrect simple-path") {
		t.Errorf("printed %q", got)
	}

	if r := runApp(t, pattern...); r.err == nil {
		t.Error("a second backfill was accepted")
	}

	var rows []ledger.Event

	dump := strings.Split(strings.TrimSpace(runApp(t, "ledger", "dump", "--json").must(t)), "\n")
	for _, line := range dump {
		var e ledger.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("%v: %s", err, line)
		}

		rows = append(rows, e)
	}

	if len(rows) != 2 {
		t.Fatalf("%d rows, want the old one and the backfilled one", len(rows))
	}

	old, got := rows[0], rows[1]

	p, err := ledger.Decode[*ledger.RegressionFoundPayload](got)
	if err != nil {
		t.Fatal(err)
	}

	if got.Task != "DM-9" || got.Checkout != old.Checkout || got.Branch != old.Branch || got.Project != old.Project {
		t.Errorf("place: task %q checkout %q branch %q, want the old row's %q %q",
			got.Task, got.Checkout, got.Branch, old.Checkout, old.Branch)
	}

	if p.GetOriginTask() != "DM-4" || p.GetCommit() != sha || p.GetRepro() != "obvious" ||
		p.GetFaultType() != "assignment" || p.GetClass() != "unreviewed" ||
		!strings.Contains(p.GetNote(), "pattern read from the debug brief") {
		t.Errorf("row %+v", p)
	}

	if !strings.Contains(dump[len(dump)-1], `"v":3`) {
		t.Errorf("row %s, want v 3", dump[len(dump)-1])
	}

	if done := runApp(t, "task", "regression", "--backfill").must(t); !strings.Contains(done,
		"to backfill: 0, with a pattern: 1, unclassified (no debug brief): 0") {
		t.Errorf("list after:\n%s", done)
	}
}
