package hook

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The profile is the one the cwd's branch records, read within the hook's
// time budget; a branch with none, or no repo, gives the zero profile.
func TestHookProfileReadsTheBranchRecord(t *testing.T) {
	dir := t.TempDir()
	testkit.InitRepo(t, dir, "FT-12/thing")

	if got := hookProfile(t.Context(), dir); got != (agentctl.Profile{}) {
		t.Errorf("no record read %+v", got)
	}

	want := agentctl.Profile{Kind: "claude", Model: "opus", Effort: "high"}
	if err := branchmeta.Set(t.Context(), dir, "FT-12/thing", branchmeta.Agent, want.String()); err != nil {
		t.Fatal(err)
	}

	// the fastest of several reads is held to the budget: one read can lose
	// its slice on a loaded machine, which says nothing about the read's cost
	var got agentctl.Profile

	fastest := time.Hour

	for range 10 {
		start := time.Now()
		got = hookProfile(t.Context(), dir)
		fastest = min(fastest, time.Since(start))
	}

	if fastest > 50*time.Millisecond {
		t.Errorf("profile read took %v at its fastest", fastest)
	}

	if got.Kind != "claude" || got.Effort != "high" || got.Model == "" {
		t.Errorf("profile %+v, recorded %q", got, want.String())
	}

	if got := hookProfile(t.Context(), t.TempDir()); got != (agentctl.Profile{}) {
		t.Errorf("outside a repo %+v", got)
	}
}

// A raise puts the run's ask in the inbox with the pane that asked, and a
// second raise of the same ask, quiet or told, keeps the one entry.
func TestRaiseRunAskKeepsThePane(t *testing.T) {
	home, inbox := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("F10_INBOX_DIR", inbox)
	t.Setenv("HERDR_PANE_ID", "w1:p2")
	t.Setenv("HERDR_ENV", "")

	if err := os.MkdirAll(filepath.Join(home, ".f10"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		filepath.Join(home, ".f10", "inbox.md"),
		[]byte("---\nnotify: off\n---\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	cwd := testkit.ScopeRepo(t, t.TempDir(), "app")
	r := state.Run{
		Session: "s1",
		Task:    "FT-12",
		Leaf:    "resolve",
		Ask:     "1. Deploy? [yes | no]",
		AskAt:   time.Unix(1_765_000_000, 0),
	}

	raiseRunAsk(t.Context(), cwd, r, false)
	raiseRunAsk(t.Context(), cwd, r, true)

	open, err := asks.Open(inbox)
	if err != nil || len(open) != 1 || open[0].Pane != "w1:p2" || open[0].Task != "FT-12" {
		t.Fatalf("inbox = %+v, %v; want one ask for FT-12 from pane w1:p2", open, err)
	}
}
