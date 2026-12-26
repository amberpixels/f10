package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	if err := os.WriteFile(filepath.Join(repo, "calc.go"), []byte("package calc\n\nvar n = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	testkit.Git(t, repo, "add", "calc.go")
	testkit.Git(t, repo, "commit", "-q", "-m", "set n\n\nTask: DM-4")
	sha := strings.TrimSpace(testkit.Git(t, repo, "rev-parse", "HEAD"))

	reason := func(extra ...string) (string, string) {
		t.Helper()

		runApp(t, append([]string{
			"task",
			"regression",
			"--commit",
			sha,
			"--lines",
			"calc.go:3",
			"--confidence",
			"likely",
			"--repro",
			"obvious",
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

	seed := func(id, task, kind string, p *ledger.ClaimPayload) {
		t.Helper()

		e := ledger.MustEvent(kind, p)
		e.ID, e.At, e.Task = id, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), task
		e.Project = ledger.Where(t.Context(), repo).Project
		ledger.Record(t.Context(), e)
	}

	// an empty ledger cannot tell a task run by hand from one older than it
	if got, note := reason(
		"--unreviewed",
		"no-flow",
	); got != "no-flow" ||
		!strings.Contains(note, "stated by the debug step") {
		t.Errorf("stated reason %q, note %q", got, note)
	}

	// a ledger older than the commit, with no flow row for the origin
	seed("01DXF6DT000000000000000000", "DM-1", ledger.StateSet, &ledger.ClaimPayload{Leaf: "implement"})

	if got, note := reason(); got != "no-flow" || note != "" {
		t.Errorf("no flow: reason %q, note %q", got, note)
	}

	seed("01DXF6DT000000000000000001", "DM-4", ledger.StatePipeline,
		&ledger.ClaimPayload{Pipeline: []string{"implement", "pr"}})

	if got, _ := reason("--unreviewed", "no-flow"); got != "no-review-step" {
		t.Errorf("a flow with no review: reason %q", got)
	}

	if r := runApp(t, "task", "regression", "--repro", "traced", "--unreviewed", "nobody-looked"); r.err == nil {
		t.Error("an unknown --unreviewed was accepted")
	}
}
