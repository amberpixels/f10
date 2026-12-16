package hook

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/state"
)

// dispatchRecorded runs one hook process: a fresh observer, closed after.
func dispatchRecorded(t *testing.T, env *Env, raw []byte) {
	t.Helper()

	rec := &ledger.Observer{
		StateDir: env.StateDir,
		Busy:     ledger.BusyAsync,
		TaskID:   func(context.Context, string, string) string { return "FT-12" },
	}
	defer rec.Close()

	env.Observers = []observe.Observer{rec}
	env.WrittenThisRun = rec.WrittenThisRun
	Dispatch(context.Background(), raw, env)
}

func toolPayload(t *testing.T, session, cwd, tool string, input, response map[string]any) []byte {
	t.Helper()

	raw, err := json.Marshal(map[string]any{
		"session_id": session, "cwd": cwd, "hook_event_name": "PostToolUse",
		"tool_name": tool, "tool_input": input, "tool_response": response,
	})
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

const findingsOpen = `task: FT-12
round: 1
reviewed: b48b585
base: main 0000000
reviewer: local
verdict: findings

## Categories

- correctness and logic: 1
- tests and docs: none found

## Findings

### 1.1 Retry loops forever
where: client.go:10
category: correctness and logic
Fix: cap it.
`

// A capture, plan, ship and finish run leaves every observed and artifact
// kind, each with its source; the finish records itself, so its call adds none.
func TestARunLeavesEveryKindInTheLedger(t *testing.T) {
	db := filepath.Join(t.TempDir(), "f10.db")
	t.Setenv(ledger.PathEnv, db)

	env := testEnv(t)
	work := t.TempDir()
	plans := filepath.Join(work, ".f10", "plans")
	reviews := filepath.Join(work, ".f10", "reviews", "FT-12")

	for _, d := range []string{filepath.Join(plans, "archive"), reviews} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	bash := func(command, stdout string) []byte {
		return toolPayload(t, "s1", work, "Bash", map[string]any{"command": command}, map[string]any{"stdout": stdout})
	}
	write := func(path, content string) []byte {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		return toolPayload(t, "s1", work, "Write", map[string]any{"file_path": path}, map[string]any{})
	}

	findingsPath := filepath.Join(reviews, "1.md")
	resolved := strings.Replace(findingsOpen, "Fix: cap it.\n", "Fix: cap it.\nverdict: fix\nreason: capped at 3\n", 1)

	if err := os.WriteFile(filepath.Join(plans, "archive", "FT-12.1.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	steps := [][]byte{
		// a commit before any f10 skill started is out of scope
		toolPayload(t, "s9", "/work/other", "Bash", map[string]any{"command": "git commit -m x"},
			map[string]any{"stdout": "[main 1a2b3c4] x\n"}),
		payload(t, "ue-capture-desc"),
		payload(t, "bash-gh-issue"),
		payload(t, "stop"),
		payload(t, "ue-plan-id"),
		bash("mv "+filepath.Join(plans, "FT-12.md")+" "+filepath.Join(plans, "archive", "FT-12.1.md"), ""),
		write(filepath.Join(plans, "FT-12.md"), "# FT-12\n"),
		payload(t, "stop"),
		payload(t, "stop"), // the same stop again is no new row
		payload(t, "ue-ship-id"),
		nil, // flow next moves ship's badge in process, unseen by any hook
		payload(t, "bash-load-step"),
		payload(t, "bash-commit-push"),
		write(findingsPath, findingsOpen),
		write(findingsPath, resolved),
		write(findingsPath, resolved), // nothing changed: no new verdict
		payload(t, "bash-gh-pr"),
		payload(t, "stop"),
		payload(t, "ue-judge"),
		payload(t, "pre-skill-other"), // not an f10 skill
		payload(t, "bash-finish"),
	}

	for _, raw := range steps {
		if raw == nil {
			moveShip := func(r *state.Run, _ bool) (bool, error) { return true, r.Set("ship", "running", "implement") }
			if err := state.Update(t.Context(), env.StateDir, "s1", hookLockWait, env.now(), moveShip); err != nil {
				t.Fatal(err)
			}

			continue
		}

		dispatchRecorded(t, env, raw)
	}

	if err := ledger.SyncAt(context.Background(), db); err != nil {
		t.Fatal(err)
	}

	l, err := ledger.OpenRead(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	events, err := l.List(context.Background(), ledger.Filter{})
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, e := range events {
		got = append(got, e.Source+":"+e.Kind)

		if e.Session != "s1" {
			t.Errorf("%s recorded for session %q", e.Kind, e.Session)
		}
	}

	// every stop opens a turn wait, which the next prompt ends; a stop on an
	// open turn ends it and opens the next
	want := []string{
		"observed:run_started", "observed:task_captured",
		"observed:wait_started", "observed:session_stopped", "observed:wait_ended",
		"observed:run_started", "artifact:plan_superseded", "artifact:plan_saved",
		"observed:wait_started", "observed:session_stopped", "observed:wait_ended", "observed:wait_started",
		"observed:wait_ended",
		"observed:run_started", "observed:step_entered", "observed:committed", "observed:pushed",
		"artifact:review_round_opened", "artifact:finding_verdict",
		"observed:pr_opened", "observed:wait_started", "observed:session_stopped", "observed:wait_ended",
		"observed:run_started",
	}
	if !slices.Equal(got, want) {
		t.Errorf("kinds\n got %v\nwant %v", got, want)
	}

	stops := []string{}

	for _, e := range events {
		switch e.Kind {
		case ledger.SessionStopped:
			p, _ := ledger.Decode[*ledger.SessionStoppedPayload](e)
			stops = append(stops, p.GetPhase()+" "+p.GetStatus())
		case ledger.TaskCaptured:
			if p, _ := ledger.Decode[*ledger.TaskCapturedPayload](
				e,
			); e.Task != "FT-12" ||
				p.GetUrl() != "https://github.com/acme/app/issues/12" {
				t.Errorf("captured %+v", e)
			}
		case ledger.ReviewRoundOpened:
			if p, _ := ledger.Decode[*ledger.ReviewRoundOpenedPayload](
				e,
			); p.GetReviewed() != "b48b585" ||
				p.GetCategories()["correctness and logic"] != 1 {
				t.Errorf("round %+v", p)
			}
		case ledger.FindingVerdict:
			if p, _ := ledger.Decode[*ledger.FindingVerdictPayload](
				e,
			); p.GetFinding() != "1.1" || p.GetVerdict() != "fix" ||
				p.GetReason() != "capped at 3" {
				t.Errorf("verdict %+v", p)
			}
		case ledger.RunStarted:
			if e.Skill() == "" {
				t.Errorf("run started with no skill: %+v", e)
			}
		}

		if e.Project != work && e.Project != "/work/acme" || !e.ProjectLocal {
			t.Errorf("%s: project %q local=%v", e.Kind, e.Project, e.ProjectLocal)
		}
	}

	// each stop as the run stood when the turn ended, before the backstop;
	// the plan file written is plan done, observed rather than inferred
	if want := []string{"capture running", "plan done", "ship running"}; !slices.Equal(stops, want) {
		t.Errorf("stops %q, want %q", stops, want)
	}
}

func recorded(t *testing.T, db string, f ledger.Filter) []ledger.Event {
	t.Helper()

	if err := ledger.SyncAt(context.Background(), db); err != nil {
		t.Fatal(err)
	}

	l, err := ledger.OpenRead(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	events, err := l.List(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}

	return events
}

// The row keeps where the run stopped; the backstop's done is a flag on it,
// never its status.
func TestSessionStoppedRecordsTheStateBeforeTheBackstop(t *testing.T) {
	db := filepath.Join(t.TempDir(), "f10.db")
	t.Setenv(ledger.PathEnv, db)

	env := testEnv(t)
	start := "v 1\ntask FT-12\nroot /work/acme\nskill ship\ncapture prior\nplan prior\nship running\nleaf review\nfinal review\nupdated 1\n"

	if err := os.WriteFile(filepath.Join(env.StateDir, "s1.state"), []byte(start), 0o600); err != nil {
		t.Fatal(err)
	}

	dispatchRecorded(t, env, payload(t, "stop"))

	got := recorded(t, db, ledger.Filter{Kind: ledger.SessionStopped})
	if len(got) != 1 {
		t.Fatalf("got %d rows", len(got))
	}

	p, _ := ledger.Decode[*ledger.SessionStoppedPayload](got[0])
	if p.GetPhase() != "ship" || p.GetStatus() != "running" || p.GetLeaf() != "review" || !p.GetBackstop() ||
		got[0].Task != "FT-12" {
		t.Errorf("stop row %+v", p)
	}

	// the backstop still promoted the badge
	raw, err := os.ReadFile(filepath.Join(env.StateDir, "s1.state"))
	if err != nil || !strings.Contains(string(raw), "ship done") {
		t.Errorf("state after the backstop:\n%s", raw)
	}
}

// A round-two file reuses round-one ids under its prior section: each status
// is recorded against round two, a block with a status and no verdict too.
func TestRoundTwoRecordsPriorStatuses(t *testing.T) {
	db := filepath.Join(t.TempDir(), "f10.db")
	t.Setenv(ledger.PathEnv, db)

	env := testEnv(t)
	work := t.TempDir()
	reviews := filepath.Join(work, ".f10", "reviews", "FT-12")

	if err := os.MkdirAll(reviews, 0o750); err != nil {
		t.Fatal(err)
	}

	write := func(name, content string) {
		path := filepath.Join(reviews, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		dispatchRecorded(
			t,
			env,
			toolPayload(t, "s1", work, "Write", map[string]any{"file_path": path}, map[string]any{}),
		)
	}

	write("1.md", `task: FT-12
round: 1
reviewed: aaaaaaa
reviewer: local
verdict: findings

## Findings

### 1.1 Retry loops forever
where: client.go:10
category: correctness and logic
verdict: skip +reply
reason: bounded by the caller

### 1.2 No timeout
where: client.go:20
category: correctness and logic
verdict: fix
`)
	write("2.md", `task: FT-12
round: 2
reviewed: bbbbbbb
reviewer: local
verdict: clean

## Prior round

### 1.1 Retry loops forever - explanation accepted
The caller bounds it.
where: client.go:10
verdict: skip +reply
reason: bounded by the caller

### 1.2 No timeout - fixed
where: client.go:20

## Categories

- correctness and logic: none found
`)

	var got []string

	for _, e := range recorded(t, db, ledger.Filter{Kind: ledger.FindingVerdict}) {
		p, _ := ledger.Decode[*ledger.FindingVerdictPayload](e)
		got = append(got, strings.Join([]string{p.GetRound(), p.GetFinding(), p.GetVerdict(), p.GetStatus()}, " "))
	}

	want := []string{"1 1.1 skip +reply ", "1 1.2 fix ", "2 1.1 skip +reply explanation accepted", "2 1.2  fixed"}
	if !slices.Equal(got, want) {
		t.Errorf("verdict rows\n got %q\nwant %q", got, want)
	}
}

// A verdict file is one row; a rewrite with the same verdict and decision is
// none, a decision filled in after a driven ask is one more. An idea's row
// carries no task, though the session has one.
func TestVerdictFileRows(t *testing.T) {
	db := filepath.Join(t.TempDir(), "f10.db")
	t.Setenv(ledger.PathEnv, db)

	env := testEnv(t)
	work := t.TempDir()
	verdicts := filepath.Join(work, ".f10", "verdicts")

	for _, d := range []string{filepath.Join(verdicts, "FT-12"), filepath.Join(verdicts, "rate-limit")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	run := "v 1\ntask FT-12\nroot /work/acme\nskill ship\nship running\nleaf judge\nupdated 1\n"
	if err := os.WriteFile(filepath.Join(env.StateDir, "s1.state"), []byte(run), 0o600); err != nil {
		t.Fatal(err)
	}

	writeAs := func(session, path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		dispatchRecorded(
			t,
			env,
			toolPayload(t, session, work, "Write", map[string]any{"file_path": path}, map[string]any{}),
		)
	}
	write := func(path, content string) { writeAs("s1", path, content) }

	asked := `task: FT-12
subject: plan FT-12
verdict: rethink
reason: the cache belongs in the client
run: ship before pr
decision: asked

## Argument

The server should not cache.
`
	answered := strings.Replace(asked, "decision: asked", "decision: block", 1)
	taskFile := filepath.Join(verdicts, "FT-12", "1.md")

	write(taskFile, asked)
	write(taskFile, asked) // nothing changed: no new row
	write(taskFile, answered)
	write(filepath.Join(verdicts, "rate-limit", "1.md"),
		"task:\nsubject: idea rate limit the public API\nverdict: stop\nreason: the gateway does it\nrun: standalone\n")
	write(filepath.Join(verdicts, "FT-12", "2.md"), "task: FT-12\nverdict: green\n")
	// a malformed idea stays taskless too
	write(filepath.Join(verdicts, "rate-limit", "2.md"), "task:\nsubject: idea rate limit\nverdict: PROCEED\n")
	// a recreated checkout restarts numbering: same path, same content, new run
	writeAs("s2", taskFile, answered)

	var got []string

	for _, e := range recorded(t, db, ledger.Filter{Kind: ledger.JudgeVerdict}) {
		p, _ := ledger.Decode[*ledger.JudgeVerdictPayload](e)
		got = append(got, strings.Join([]string{e.Task, p.GetKey(), p.GetVerdict(), p.GetDecision()}, " "))

		if e.Source != ledger.Artifact {
			t.Errorf("source %q", e.Source)
		}
	}

	want := []string{
		"FT-12 FT-12 rethink asked",
		"FT-12 FT-12 rethink block",
		" rate-limit stop ",
		"FT-12 FT-12  ",
		" rate-limit  ",
		"FT-12 FT-12 rethink block",
	}
	if !slices.Equal(got, want) {
		t.Errorf("verdict rows\n got %q\nwant %q", got, want)
	}

	rows := recorded(t, db, ledger.Filter{Kind: ledger.JudgeVerdict})
	for _, i := range []int{3, 4} {
		if p, _ := ledger.Decode[*ledger.JudgeVerdictPayload](rows[i]); p.GetParseError() == "" {
			t.Errorf("an unknown verdict recorded no parse error: %+v", p)
		}
	}
}
