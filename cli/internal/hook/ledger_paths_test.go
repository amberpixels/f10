package hook

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/state"
)

// runningSession starts a ship run for s1 on a real clock, so files written
// by the test come after the run's start.
func runningSession(t *testing.T, storage string) (*Env, string) {
	t.Helper()

	db := filepath.Join(t.TempDir(), "f10.db")
	t.Setenv(ledger.PathEnv, db)

	env := testEnv(t)
	env.Now = time.Now
	env.StorageRoot = func(context.Context, string) string { return storage }

	dispatchRecorded(t, env, payload(t, "ue-ship-id"))

	return env, db
}

func bashCall(t *testing.T, cwd, command, stdout string) []byte {
	t.Helper()

	return toolPayload(t, "s1", cwd, "Bash", map[string]any{"command": command}, map[string]any{"stdout": stdout})
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func kinds(t *testing.T, db, kind string) []ledger.Event {
	t.Helper()

	return recorded(t, db, ledger.Filter{Kind: kind})
}

const verdictGreen = "task: FT-12\nsubject: pr 3\nverdict: proceed\nreason: holds\nrun: ship after pr\n"

// Agents write verdicts, findings and plans with shell commands as often as
// with Write. A file the command names counts once if the run wrote it.
func TestArtifactsWrittenByBash(t *testing.T) {
	work := t.TempDir()
	storage := filepath.Join(work, ".f10")
	env, db := runningSession(t, storage)

	old := filepath.Join(storage, "verdicts", "FT-11", "1.md")
	writeFile(t, old, strings.Replace(verdictGreen, "FT-12", "FT-11", 1))

	past := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}

	verdict := filepath.Join(storage, "verdicts", "FT-12", "2.md")
	findings := filepath.Join(storage, "reviews", "FT-12", "1.md")
	plan := filepath.Join(storage, "plans", "FT-12.md")

	writeFile(t, verdict, verdictGreen)
	dispatchRecorded(t, env, bashCall(t, work, "cat > "+verdict+" <<'EOF'\n"+verdictGreen+"EOF", ""))

	writeFile(t, findings, findingsOpen)
	dispatchRecorded(t, env, bashCall(t, work,
		"mkdir -p "+filepath.Dir(findings)+" && cat > "+findings+" <<'EOF'\n"+findingsOpen+"EOF", ""))

	// a path relative to the storage root, named only inside a heredoc body
	writeFile(t, plan, "# FT-12\n")
	dispatchRecorded(t, env, bashCall(t, work,
		"cd .f10 && python3 - <<'EOF'\np='plans/FT-12.md'; s=open(p).read()\nopen(p,'w').write(s)\nEOF", ""))

	// reading an old verdict writes nothing
	dispatchRecorded(t, env, bashCall(t, work, "cat "+old, verdictGreen))

	if got := kinds(t, db, ledger.JudgeVerdict); len(got) != 1 {
		t.Errorf("judge_verdict rows: %d, want 1", len(got))
	} else if p, _ := ledger.Decode[*ledger.JudgeVerdictPayload](got[0]); p.GetPath() != verdict {
		t.Errorf("judge_verdict path %q", p.GetPath())
	}

	if got := kinds(t, db, ledger.ReviewRoundOpened); len(got) != 1 {
		t.Errorf("review_round_opened rows: %d, want 1", len(got))
	}

	if got := kinds(t, db, ledger.PlanSaved); len(got) != 1 {
		t.Errorf("plan_saved rows: %d, want 1", len(got))
	}
}

// A command that only reads another task's live plan leaves the session's
// run alone: an audit that cats a plan must not adopt its task.
func TestReadOnlyPlanMentionKeepsBadgeTask(t *testing.T) {
	work := t.TempDir()
	storage := filepath.Join(work, ".f10")
	plan := filepath.Join(storage, "plans", "FT-12.md")
	writeFile(t, plan, "# FT-12\n")

	past := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(plan, past, past); err != nil {
		t.Fatal(err)
	}

	db := filepath.Join(t.TempDir(), "f10.db")
	t.Setenv(ledger.PathEnv, db)

	env := testEnv(t)
	env.Now = time.Now
	env.StorageRoot = func(context.Context, string) string { return storage }

	dispatchRecorded(t, env, []byte(`{"session_id":"s1","cwd":"`+work+`","hook_event_name":"UserPromptExpansion",`+
		`"expansion_type":"slash_command","command_name":"f10:audit","command_args":"","command_source":"plugin","prompt":"/f10:audit"}`))
	dispatchRecorded(t, env, bashCall(t, work, "cat "+plan, "# FT-12\n"))

	// an audit keeps no run of its own, so no state at all is the pass
	r, err := state.Load(state.Path(env.StateDir, "s1"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}

	if err == nil && (r.Task != "" || r.Plan == "done") {
		t.Errorf("the run took the read plan: task %q plan %q ship %q", r.Task, r.Plan, r.Ship)
	}

	if got := kinds(t, db, ledger.PlanSaved); len(got) != 0 {
		t.Errorf("plan_saved rows: %d, want 0", len(got))
	}
}

// A plan the run writes with a shell command still closes its plan phase.
func TestBashWrittenPlanMarksBadge(t *testing.T) {
	work := t.TempDir()
	storage := filepath.Join(work, ".f10")
	env, _ := runningSession(t, storage)

	plan := filepath.Join(storage, "plans", "FT-12.md")
	writeFile(t, plan, "# FT-12\n")
	dispatchRecorded(t, env, bashCall(t, work, "cat > "+plan+" <<'EOF'\n# FT-12\nEOF", ""))

	r, err := state.Load(state.Path(env.StateDir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if r.Task != "FT-12" || r.Plan != "done" {
		t.Errorf("the run missed its plan: task %q plan %q", r.Task, r.Plan)
	}
}

// A run with a task keeps it when a command reads another task's plan, old
// or edited by that task's agent since this run started.
func TestOtherPlanMentionKeepsRunTask(t *testing.T) {
	work := t.TempDir()
	storage := filepath.Join(work, ".f10")
	env, _ := runningSession(t, storage)

	old := filepath.Join(storage, "plans", "FT-11.md")
	writeFile(t, old, "# FT-11\n")

	past := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}

	fresh := filepath.Join(storage, "plans", "FT-13.md")
	writeFile(t, fresh, "# FT-13\n")

	for _, plan := range []string{old, fresh} {
		dispatchRecorded(t, env, bashCall(t, work, "cat "+plan, ""))

		r, err := state.Load(state.Path(env.StateDir, "s1"))
		if err != nil {
			t.Fatal(err)
		}

		if r.Task != "FT-12" || r.Plan == "done" {
			t.Errorf("reading %s: task %q plan %q, want FT-12 with plan not done", filepath.Base(plan), r.Task, r.Plan)
		}
	}
}

// A plan written, then edited, then edited by a script is one save. A plan
// archived and written again is a second.
func TestPlanSavedOncePerPlan(t *testing.T) {
	work := t.TempDir()
	storage := filepath.Join(work, ".f10")
	env, db := runningSession(t, storage)

	plan := filepath.Join(storage, "plans", "FT-12.md")
	archived := filepath.Join(storage, "plans", "archive", "FT-12.1.md")
	tool := func(name string) []byte {
		return toolPayload(t, "s1", work, name, map[string]any{"file_path": plan}, map[string]any{})
	}

	writeFile(t, plan, "# FT-12\n")
	dispatchRecorded(t, env, tool("Write"))
	writeFile(t, plan, "# FT-12\n\nmore\n")
	dispatchRecorded(t, env, tool("Edit"))
	dispatchRecorded(t, env, bashCall(t, work, "sed -i '' 's/more/less/' "+plan, ""))

	if got := kinds(t, db, ledger.PlanSaved); len(got) != 1 {
		t.Fatalf("plan_saved rows after one plan: %d, want 1", len(got))
	}

	writeFile(t, archived, "# FT-12\n")

	if err := os.Remove(plan); err != nil {
		t.Fatal(err)
	}

	dispatchRecorded(t, env, bashCall(t, work, "mv "+plan+" "+archived, ""))
	writeFile(t, plan, "# FT-12 again\n")
	dispatchRecorded(t, env, tool("Write"))

	if got := kinds(t, db, ledger.PlanSaved); len(got) != 2 {
		t.Errorf("plan_saved rows after a replan: %d, want 2", len(got))
	}

	// a follow-up PR's plan, after finish archived the last one with no row,
	// comes from another session
	writeFile(t, plan, "# FT-12 follow-up\n")
	dispatchRecorded(t, env, toolPayload(t, "s2", work, "Write", map[string]any{"file_path": plan}, map[string]any{}))

	if got := kinds(t, db, ledger.PlanSaved); len(got) != 3 {
		t.Errorf("plan_saved rows after a follow-up plan: %d, want 3", len(got))
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()

	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")

	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

// repo is a clone of a bare origin with one pushed commit on main.
func repo(t *testing.T) string {
	t.Helper()

	origin := filepath.Join(t.TempDir(), "origin.git")
	git(t, t.TempDir(), "init", "-q", "--bare", "-b", "main", origin)

	dir := filepath.Join(t.TempDir(), "work")
	git(t, filepath.Dir(dir), "clone", "-q", origin, dir)
	git(t, dir, "checkout", "-q", "-b", "main")
	writeFile(t, filepath.Join(dir, "a"), "a\n")
	git(t, dir, "add", "a")
	git(t, dir, "commit", "-q", "-m", "first")
	git(t, dir, "push", "-q", "-u", "origin", "main")

	return dir
}

// A commit or push whose output the agent trimmed or silenced still counts,
// read from the repo the command acted on, and counts once.
func TestQuietCommitsAndPushes(t *testing.T) {
	dir := repo(t)
	elsewhere := t.TempDir()
	env, db := runningSession(t, filepath.Join(elsewhere, ".f10"))

	writeFile(t, filepath.Join(dir, "b"), "b\n")
	git(t, dir, "add", "b")
	git(t, dir, "commit", "-q", "-m", "second")
	second := git(t, dir, "rev-parse", "HEAD")
	dispatchRecorded(t, env, bashCall(t, dir, "git add b && git commit -q -m second", ""))

	// trimmed to the diffstat, from another cwd
	writeFile(t, filepath.Join(dir, "c"), "c\n")
	git(t, dir, "add", "c")
	git(t, dir, "commit", "-q", "-m", "third")
	third := git(t, dir, "rev-parse", "HEAD")
	dispatchRecorded(t, env, bashCall(t, elsewhere,
		"cd "+dir+" && git commit -m third 2>&1 | tail -1", " 1 file changed, 1 insertion(+)\n"))

	git(t, dir, "push", "-q", "origin", "main")
	push := bashCall(t, elsewhere, "git -C "+dir+" push -q origin main", "")
	dispatchRecorded(t, env, push)
	dispatchRecorded(t, env, push) // read twice: one push

	// a commit that failed leaves HEAD where it was: no new row
	dispatchRecorded(t, env, bashCall(t, dir, "git commit -q -m nothing", ""))

	// a pull moves the tracking ref too, and the push after it moved nothing
	other := filepath.Join(t.TempDir(), "other")
	git(t, filepath.Dir(other), "clone", "-q", git(t, dir, "remote", "get-url", "origin"), other)
	writeFile(t, filepath.Join(other, "e"), "e\n")
	git(t, other, "add", "e")
	git(t, other, "commit", "-q", "-m", "elsewhere")
	git(t, other, "push", "-q", "origin", "main")
	git(t, dir, "pull", "-q", "--ff-only", "origin", "main")
	git(t, dir, "push", "-q", "origin", "main")
	dispatchRecorded(t, env, bashCall(t, dir, "git pull -q && git push -q origin main", ""))

	var shas []string

	for _, e := range kinds(t, db, ledger.Committed) {
		p, _ := ledger.Decode[*ledger.CommittedPayload](e)
		shas = append(shas, p.GetSha())
	}

	if len(shas) != 2 || !strings.HasPrefix(second, shas[0]) || !strings.HasPrefix(third, shas[1]) {
		t.Errorf("committed shas %q, want %s and %s", shas, second, third)
	}

	pushed := kinds(t, db, ledger.Pushed)
	if len(pushed) != 1 {
		t.Fatalf("pushed rows: %d, want 1", len(pushed))
	}

	if p, _ := ledger.Decode[*ledger.PushedPayload](pushed[0]); !strings.HasPrefix(third, p.GetSha()) ||
		p.GetSha() == "" || len(p.GetRefs()) != 1 || p.GetRefs()[0] != "main -> main" {
		t.Errorf("pushed payload %+v, want main -> main at %s", p, third)
	}
}

// A first push prints `[new branch]` with no sha. The sha comes from the
// remote-tracking ref, so a later quiet push of the same commit adds nothing.
func TestNewBranchPushCarriesItsSha(t *testing.T) {
	dir := repo(t)
	env, db := runningSession(t, filepath.Join(dir, ".f10"))

	git(t, dir, "checkout", "-q", "-b", "FT-12/x")
	writeFile(t, filepath.Join(dir, "d"), "d\n")
	git(t, dir, "add", "d")
	git(t, dir, "commit", "-q", "-m", "d")
	git(t, dir, "push", "-q", "-u", "origin", "FT-12/x")
	head := git(t, dir, "rev-parse", "HEAD")

	dispatchRecorded(t, env, toolPayload(t, "s1", dir, "Bash",
		map[string]any{"command": "git push -u origin FT-12/x"},
		map[string]any{"stdout": "", "stderr": "To " + dir + "\n * [new branch]      FT-12/x -> FT-12/x\n"}))
	dispatchRecorded(t, env, bashCall(t, dir, "git push -q", ""))

	pushed := kinds(t, db, ledger.Pushed)
	if len(pushed) != 1 {
		t.Fatalf("pushed rows: %d, want 1", len(pushed))
	}

	if p, _ := ledger.Decode[*ledger.PushedPayload](
		pushed[0],
	); p.GetSha() == "" ||
		!strings.HasPrefix(head, p.GetSha()) {
		t.Errorf("pushed sha %q, want %s", p.GetSha(), head)
	}
}
