package hook

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/lore"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The profile is the one the cwd's branch records, read in two git calls;
// a branch with none, or no repo, gives the zero profile.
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

	// The hook's budget is two git calls, counted at the seam. A time limit
	// here would measure the machine and fail on a loaded one.
	var calls []string

	run := gitx.Exec
	seam.Swap(t, &gitx.Exec, func(ctx context.Context, dir string, args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))

		return run(ctx, dir, args...)
	})

	got := hookProfile(t.Context(), dir)

	if len(calls) != 2 {
		t.Errorf("profile read ran %d git calls, want the branch and its record: %q", len(calls), calls)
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

// The note names the branch's task and its change once that change has an
// intent, and is empty wherever one of them is missing.
func TestAdditionNoteNeedsATaskWithAnIntent(t *testing.T) {
	if got := AdditionNote(t.Context(), t.TempDir()); got != "" {
		t.Errorf("outside a repo: %q", got)
	}

	dir := t.TempDir()
	testkit.InitRepo(t, dir, "FT-12/thing").Git("commit", "-q", "--allow-empty", "-m", "init")

	// the id format is what lets a branch name its task
	instructions := filepath.Join(dir, ".f10", "instructions")
	if err := os.MkdirAll(instructions, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		filepath.Join(instructions, "project.md"),
		[]byte("---\ntracker:\n  kind: github\n  id: FT-###\n---\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	if got := AdditionNote(t.Context(), dir); got != "" {
		t.Errorf("a task with no intent: %q", got)
	}

	tg, err := target.At(t.Context(), dir, true, "hook")
	if err != nil {
		t.Fatal(err)
	}

	store := &lore.Store{Root: tg.LoreRoot()}
	add := func(e lore.Entry) {
		t.Helper()

		e.Change, e.Human, e.Body = "FT-12", "dev@example.com", "why"
		if _, err := store.Add(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}

	// entries with no intent among them are not a recorded intent
	add(lore.Entry{Kind: lore.KindAddition, Origin: "user"})

	if got := AdditionNote(t.Context(), dir); got != "" {
		t.Errorf("a change with no intent: %q", got)
	}

	add(lore.Entry{Kind: lore.KindIntent})

	got := AdditionNote(t.Context(), dir)
	for _, want := range []string{"FT-12 has a recorded intent", "lore add addition --change FT-12 --origin user"} {
		if !strings.Contains(got, want) {
			t.Errorf("the note lacks %q: %q", want, got)
		}
	}

	if strings.Contains(got, "\n") {
		t.Errorf("the note is more than one line: %q", got)
	}

	// a branch that names no task has no note
	testkit.Git(t, dir, "checkout", "-q", "-b", "scratch")

	if got := AdditionNote(t.Context(), dir); got != "" {
		t.Errorf("a branch with no task: %q", got)
	}
}
