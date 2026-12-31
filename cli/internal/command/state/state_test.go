package state

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// Every verb is recorded as state_<verb>: a kind the ledger has no payload
// for would drop the call's row.
func TestEveryVerbsKindIsRegistered(t *testing.T) {
	verbs := 0

	for _, c := range Command().Commands {
		if !c.SkipFlagParsing { // show, clear and prune record nothing
			continue
		}

		verbs++

		if _, err := ledger.NewEvent("state_"+c.Name, &ledger.ClaimPayload{}); err != nil {
			t.Errorf("verb %s: %v", c.Name, err)
		}
	}

	if verbs < 7 {
		t.Errorf("found %d verbs", verbs)
	}
}

// A catchup's turn may not write ship's phase or stop kind, which the drive
// reads to decide what to send next; the state it found stays as it was.
func TestACatchupTurnWritesNoPhase(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("F10_STATE_DIR", dir)
	t.Setenv("F10_SESSION_ID", "s1")

	start := state.Fresh("s1")
	start.Root, start.Skill, start.Plan, start.Ship, start.Leaf, start.At = "/work/acme", "ship", "done", "partial", "pr", 4
	start.Pipeline, start.Stop, start.Turn = []string{"implement", "pr"}, state.StopGuard, state.TurnCatchup

	if err := start.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"set", "ship", "running", "pr"}, {"stop", "guard"}} {
		err := Command().Run(t.Context(), append([]string{"state"}, args...))
		if !errors.Is(err, state.ErrPhaselessTurn) {
			t.Errorf("%v: err = %v, want the phaseless-turn refusal", args, err)
		}
	}

	r, err := state.Load(state.Path(dir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if r.Ship != "partial" || r.Stop != state.StopGuard || r.Leaf != "pr" {
		t.Errorf("ship %s stop %q leaf %q, want the guard's partial stop at pr untouched", r.Ship, r.Stop, r.Leaf)
	}
}

// An ask prints as the banner the model shows verbatim and raises nothing:
// the inbox, the notification and the blocked pane wait for the turn's Stop,
// so they never show before the banner does.
func TestAskPrintsTheBannerAndRaisesNothing(t *testing.T) {
	home, inbox := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("F10_STATE_DIR", t.TempDir())
	t.Setenv("F10_INBOX_DIR", inbox)
	t.Setenv("F10_SESSION_ID", "s1")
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

	t.Chdir(testkit.ScopeRepo(t, t.TempDir(), "app"))

	var out bytes.Buffer

	for _, args := range [][]string{{"task", "FT-12"}, {"set", "ship", "running", "resolve"}, {"ask", "1. Deploy? [yes | no]"}} {
		cmd := Command()
		cmd.Writer = &out

		if err := cmd.Run(t.Context(), append([]string{"state"}, args...)); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}

	if open, err := asks.Open(inbox); err != nil || len(open) != 0 {
		t.Fatalf("inbox = %+v, %v; want nothing raised before the turn ends", open, err)
	}

	r, err := state.Load(state.Path(os.Getenv("F10_STATE_DIR"), "s1"))
	if err != nil {
		t.Fatal(err)
	}

	cwd, _ := os.Getwd()

	a, ok := asknotify.AskFromRun(t.Context(), r, cwd)
	if !ok {
		t.Fatal("the run holds no ask")
	}

	a.ParseText()

	if want := asks.Banner(a, ""); out.String() != want {
		t.Errorf("printed:\n%s\nwant the banner:\n%s", out.String(), want)
	}
}

// An ask that lists its choices in prose still exits 0 and prints its
// banner, context included, and warns on stderr.
func TestAskWarnsOnChoicesInProse(t *testing.T) {
	home, inbox := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("F10_STATE_DIR", t.TempDir())
	t.Setenv("F10_INBOX_DIR", inbox)
	t.Setenv("F10_SESSION_ID", "s1")
	t.Setenv("HERDR_PANE_ID", "")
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

	t.Chdir(testkit.ScopeRepo(t, t.TempDir(), "app"))

	var out, errOut bytes.Buffer

	for _, args := range [][]string{
		{"task", "FT-12"},
		{"ask", "1. What next? Options: 1) leave it red, 2) fix it, 3) rerun", "Lint failed on run 42."},
	} {
		cmd := Command()
		cmd.Writer, cmd.ErrWriter = &out, &errOut

		if err := cmd.Run(t.Context(), append([]string{"state"}, args...)); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}

	if !bytes.Contains(errOut.Bytes(), []byte("f10-state: question 1 lists choices in its text")) {
		t.Errorf("stderr = %q, want the choices warning", errOut.String())
	}

	banner := out.Bytes()
	if !bytes.Contains(banner, []byte(asks.AskIcon+" FT-12")) ||
		!bytes.Contains(banner, []byte("Lint failed on run 42.")) {
		t.Errorf("stdout = %q, want the banner with its context", out.String())
	}
}

// The writes a drive or a pass acts on before the turn ends nudge the
// daemon. The bookkeeping writes, and a phase still running, do not.
func TestWhichWritesNudge(t *testing.T) {
	for _, tc := range []struct {
		kind string
		args []string
		want bool
	}{
		{"state_ask", []string{"1. Go? [yes | no]"}, false},
		{"state_wait", []string{"FT-1"}, true},
		{"state_stop", []string{"guard"}, true},
		{"state_done", []string{"catchup"}, true},
		{"state_set", []string{"ship", "blocked", "judge"}, true},
		{"state_set", []string{"plan", "done"}, true},
		{"state_set", []string{"ship", "running", "implement"}, false},
		{"state_set", []string{"ship"}, false},
		{"state_task", []string{"FT-1"}, false},
		{"state_note", []string{"why"}, false},
		{"state_pipeline", []string{"implement", "pr"}, false},
	} {
		if got := nudges(tc.kind, tc.args); got != tc.want {
			t.Errorf("nudges(%s %v) = %t, want %t", tc.kind, tc.args, got, tc.want)
		}
	}
}

// The reproduction end to end: a claim carrying another task's url, then one
// with none, leave the run on the url f10 recorded for the id, and status
// prints that url.
func TestTaskClaimKeepsTheRecordedURL(t *testing.T) {
	// the machine's own plugin-root record must not reach the facts read
	testkit.IsolateEnv(t)

	t.Setenv("F10_STATE_DIR", t.TempDir())
	t.Setenv("F10_SESSION_ID", "s1")
	testkit.WithLinks(t, false)

	repo := testkit.InitRepo(t, filepath.Join(t.TempDir(), "app"), "main")
	repo.Git("commit", "-q", "--allow-empty", "-m", "init")
	repo.Git("checkout", "-q", "-b", "FT-2/rate-limits")
	t.Chdir(repo.Dir)

	own, other := testkit.IssueURL("FT-2"), testkit.IssueURL("FT-1")

	var errOut bytes.Buffer

	for _, args := range [][]string{{"task", "FT-2", other}, {"task", "FT-2"}} {
		cmd := Command()
		cmd.Writer, cmd.ErrWriter = io.Discard, &errOut

		if err := cmd.Run(t.Context(), append([]string{"state"}, args...)); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}

	if want := "f10-state: " + other + " is not FT-2's url; kept " + own; !strings.Contains(errOut.String(), want) {
		t.Errorf("stderr = %q, want %q", errOut.String(), want)
	}

	r, err := state.Load(state.Path(state.Dir(t.Context()), "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if r.URL != own {
		t.Errorf("run url = %q, want %q", r.URL, own)
	}

	// a run an older binary wrote with the wrong url still shows the task's own
	r.URL = other
	if err := r.Save(t.Context(), state.Dir(t.Context()), time.Now()); err != nil {
		t.Fatal(err)
	}

	cwd, _ := os.Getwd()

	tg, err := target.At(t.Context(), cwd, true, "status")
	if err != nil {
		t.Fatal(err)
	}

	rd, err := statusview.NewStatusReader(t.Context(), tg, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer

	v := statusview.StatusView{Out: &out, Warn: io.Discard, Plain: true}
	if _, err := rd.Task(t.Context(), v, "FT-2", false); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), own) || strings.Contains(out.String(), other) {
		t.Errorf("status:\n%s\nwant %s, never %s", out.String(), own, other)
	}
}

// FT-932: the verbs skip flag parsing, so a lone --help printed nothing and
// was stored as the question, the note or the step.
func TestHelpOnAVerbPrintsItsUsageAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("F10_STATE_DIR", dir)
	t.Setenv("F10_SESSION_ID", "s1")

	start := state.Fresh("s1")
	start.Root, start.Skill, start.Plan, start.Ship = "/work/acme", "ship", "done", "done"

	if err := start.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"ask", "--help"}, {"note", "-h"}, {"done", "--help"}} {
		var out bytes.Buffer

		cmd := Command()
		cmd.Writer = &out

		if err := cmd.Run(t.Context(), append([]string{"state"}, args...)); err != nil {
			t.Fatalf("%v: %v", args, err)
		}

		if !strings.Contains(out.String(), "USAGE") {
			t.Errorf("%v printed no usage:\n%s", args, out.String())
		}
	}

	r, err := state.Load(state.Path(dir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if r.Ask != "" || r.Note != "" || r.Done != "" {
		t.Errorf("ask %q note %q done %q, want the run untouched", r.Ask, r.Note, r.Done)
	}
}

// A phase written as running takes the task's halts off the status line, in
// every batch of its project. A stop and a catchup's report leave them.
func TestRunningClearsTheTasksHalts(t *testing.T) {
	inbox := t.TempDir()
	t.Setenv("F10_STATE_DIR", t.TempDir())
	t.Setenv("F10_INBOX_DIR", inbox)
	t.Setenv("F10_SESSION_ID", "s1")
	t.Chdir(t.TempDir())

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	root := layout.Locate(t.Context(), cwd).StorageRoot.Path()

	for _, n := range []struct {
		root, task string
		batch      int
	}{{root, "FT-1", 1}, {root, "FT-1", 2}, {root, "FT-2", 1}, {"/other", "FT-1", 1}} {
		if err := asks.NoticeHalt(inbox, n.root, n.batch, n.task, n.task+" halted"); err != nil {
			t.Fatal(err)
		}
	}

	left := func() int {
		entries, err := os.ReadDir(asks.NoticesDir(inbox))
		if err != nil {
			t.Fatal(err)
		}

		return len(entries)
	}

	for _, c := range []struct {
		args string
		want int
	}{
		{"task FT-1", 4},
		{"set ship blocked implement", 4},
		{"done catchup", 4},
		{"set ship running implement", 2},
	} {
		if err := Command().Run(t.Context(), append([]string{"state"}, strings.Fields(c.args)...)); err != nil {
			t.Fatal(err)
		}

		if got := left(); got != c.want {
			t.Errorf("after %q, %d notices, want %d", c.args, got, c.want)
		}
	}
}
