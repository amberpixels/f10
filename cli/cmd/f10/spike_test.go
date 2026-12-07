package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// spike save creates spikes/ on first use, writes the report under the
// bundle's lead, prints its path and records one spike_saved; an empty
// report writes nothing.
func TestSpikeSave(t *testing.T) {
	repo := testkit.TracedRepo(t, "DM-1/question", "")
	testkit.Git(t, repo, "config", "branch.DM-1/question.f10-tasks", "DM-2")
	t.Chdir(repo)
	t.Setenv(ledger.PathEnv, filepath.Join(t.TempDir(), "f10.db"))

	spikes := filepath.Join(repo, ".f10", "spikes")

	if r := runAppStdin(t, strings.NewReader(" \n"), "spike", "save", "DM-1"); r.err == nil {
		t.Error("an empty report was accepted")
	}

	if _, err := os.Stat(spikes); err == nil {
		t.Fatal("an empty report created spikes/")
	}

	want := filepath.Join(spikes, "DM-1.md")

	got := runAppStdin(t, strings.NewReader("# Answer\n\nyes\n"), "spike", "save", "DM-2").must(t)
	if strings.TrimSpace(got) != want {
		t.Errorf("printed %q, want %q", got, want)
	}

	if b, err := os.ReadFile(want); err != nil || string(b) != "# Answer\n\nyes\n" {
		t.Errorf("report = %q, %v", b, err)
	}

	var saved int

	for line := range strings.SplitSeq(strings.TrimSpace(runApp(t, "ledger", "dump", "--json").must(t)), "\n") {
		var e ledger.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("%v: %s", err, line)
		}

		if e.Kind == ledger.SpikeSaved {
			saved++

			if e.Task != "DM-1" || e.Source != ledger.Artifact {
				t.Errorf("spike_saved task %q source %q", e.Task, e.Source)
			}
		}
	}

	if saved != 1 {
		t.Errorf("spike_saved recorded %d times, want once", saved)
	}
}
