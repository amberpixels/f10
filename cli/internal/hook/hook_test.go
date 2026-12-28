package hook

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/state"
)

// Payloads under testdata/payloads keep the shape Claude Code sends, recorded
// with F10_STATE_DEBUG and renamed to a made-up project. The Bash ones carry
// real git output.
func payload(t *testing.T, name string) []byte {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("testdata", "payloads", name+".json"))
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

var fixedNow = time.Unix(1_800_000_000, 0)

func testEnv(t *testing.T) *Env {
	t.Helper()
	t.Setenv("F10_SESSION_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")

	return &Env{
		StateDir: t.TempDir(),
		Home:     t.TempDir(),
		Now:      func() time.Time { return fixedNow },
	}
}

// normalized is a state file as the goldens hold it: the time masked, and the
// skill key, which the bash dispatcher that recorded them did not write,
// dropped.
func normalized(t *testing.T, path string) string {
	t.Helper()

	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "<none>"
	}

	if err != nil {
		t.Fatal(err)
	}

	var keep []string

	for line := range strings.SplitSeq(strings.TrimRight(string(raw), "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "skill "):
		case strings.HasPrefix(line, "updated "):
			keep = append(keep, "updated *")
		default:
			keep = append(keep, line)
		}
	}

	return strings.Join(keep, "\n")
}

// Every scenario under testdata/scenarios is a starting state file, payloads
// in order, and the state file the retired bash dispatcher left for them,
// which this port must leave too.
func TestScenariosMatchTheBashDispatcher(t *testing.T) {
	dirs, err := filepath.Glob(filepath.Join("testdata", "scenarios", "*"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no scenarios: %v", err)
	}

	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			env := testEnv(t)
			path := state.Path(env.StateDir, "s1")

			if start, err := os.ReadFile(filepath.Join(dir, "start.state")); err == nil {
				if err := os.WriteFile(path, start, 0o644); err != nil {
					t.Fatal(err)
				}
			}

			steps, err := os.ReadFile(filepath.Join(dir, "steps"))
			if err != nil {
				t.Fatal(err)
			}

			for name := range strings.FieldsSeq(string(steps)) {
				if out := Dispatch(context.Background(), payload(t, name), env); out != nil {
					t.Errorf("%s printed %s", name, out)
				}
			}

			if got, want := normalized(t, path), normalized(t, filepath.Join(dir, "want.state")); got != want {
				t.Errorf("state file\n got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestSeedRecordsTheSkill(t *testing.T) {
	env := testEnv(t)
	Dispatch(context.Background(), payload(t, "ue-ship-id"), env)

	r, err := state.Load(state.Path(env.StateDir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if r.Skill != "ship" {
		t.Errorf("skill = %q, want ship", r.Skill)
	}
}

// debug runs before any task exists: it seeds capture, and an id-shaped
// token in the error text names no task.
func TestSeedDebugOpensCapture(t *testing.T) {
	env := testEnv(t)
	Dispatch(context.Background(), payload(t, "ue-debug-error"), env)

	r, err := state.Load(state.Path(env.StateDir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if r.Skill != "debug" || r.Capture != "running" || r.Task != "" {
		t.Errorf("skill, capture, task = %q, %q, %q; want debug, running, empty", r.Skill, r.Capture, r.Task)
	}
}

// A bare `debug` may be another plugin's skill, so it never reseeds the run.
func TestSkillOfDebugNeedsThePrefix(t *testing.T) {
	for name, want := range map[string]string{"f10:debug": "debug", "debug": "", "plan": "plan"} {
		if got := skillOf(name); got != want {
			t.Errorf("skillOf(%q) = %q, want %q", name, got, want)
		}
	}
}

type recorder struct{ got []observe.Observation }

func (r *recorder) Observe(_ context.Context, o observe.Observation) error {
	r.got = append(r.got, o)

	return nil
}

func TestObservationsFromRecordedPayloads(t *testing.T) {
	commit := &observe.Committed{Branch: "main", SHA: "b48b585", Subject: "FT-12: add a retry to the client"}

	for _, tc := range []struct {
		payload string
		want    []observe.Observation
	}{
		{"bash-commit-heredoc", []observe.Observation{commit}},
		{"bash-commit-push", []observe.Observation{
			commit,
			&observe.Pushed{Remote: "github.com:acme/app.git", Refs: []string{"main -> main"}},
		}},
		{"bash-push-ff", []observe.Observation{
			&observe.Pushed{Remote: "github.com:acme/app.git", Refs: []string{"main -> main"}, SHA: "b714944"},
		}},
		{"bash-push-uptodate", nil},
		{"bash-push-rejected", nil},
		{"bash-commit-dry-run", nil},
		{"bash-gh-issue", []observe.Observation{
			&observe.IssueCreated{Host: "gh", URL: "https://github.com/acme/app/issues/12"},
		}},
		{"bash-gh-issue-two", []observe.Observation{
			&observe.IssueCreated{Host: "gh", URL: "https://github.com/acme/app/issues/12"},
			&observe.IssueCreated{Host: "gh", URL: "https://github.com/acme/app/issues/13"},
		}},
		{"bash-gh-pr", []observe.Observation{
			&observe.PRCreated{Host: "gh", URL: "https://github.com/acme/app/pull/34"},
		}},
		{"bash-gh-pr-exists", nil},
		{"bash-glab-mr", []observe.Observation{
			&observe.PRCreated{Host: "glab", URL: "https://gitlab.com/acme/app/-/merge_requests/34"},
		}},
		{"bash-load-step", []observe.Observation{&observe.StepStarted{Steps: []string{"implement"}}}},
		{"bash-load-planning", []observe.Observation{&observe.StepStarted{Steps: []string{"fetch", "plan"}}}},
		{"bash-load-failed", nil},
		{"bash-finish", nil}, // finish records itself: a killed call must not lose it
		{"bash-other", nil},
		{"post-write-other", nil},
		{"write-findings", []observe.Observation{
			&observe.FindingsWritten{Path: "/work/acme/.f10/reviews/FT-12/1.md", Task: "FT-12", Round: "1"},
		}},
		{"write-plan-archive", nil},
		{"post-write-plan", []observe.Observation{
			&observe.PlanWritten{Path: "/work/acme/.f10/plans/FT-12.md", Task: "FT-12"},
		}},
		{"post-write-spike", []observe.Observation{
			&observe.SpikeWritten{Path: "/work/acme/.f10/spikes/FT-12.md", Task: "FT-12"},
		}},
	} {
		t.Run(tc.payload, func(t *testing.T) {
			env := testEnv(t)
			rec := &recorder{}
			env.Observers = []observe.Observer{rec}

			Dispatch(context.Background(), payload(t, tc.payload), env)

			for _, o := range rec.got {
				if m := observe.MetaOf(o); m.Session != "s1" || m.Cwd != "/work/acme" || !m.At.Equal(fixedNow) {
					t.Errorf("%s: meta not stamped: %+v", o.Kind(), m)
				}

				observe.Stamp(o, "", "", time.Time{})
			}

			if !reflect.DeepEqual(rec.got, tc.want) {
				t.Errorf("observations\n got: %s\nwant: %s", dump(rec.got), dump(tc.want))
			}
		})
	}
}

func dump(obs []observe.Observation) string {
	var parts []string

	for _, o := range obs {
		b, _ := json.Marshal(o)
		parts = append(parts, o.Kind()+string(b))
	}

	return strings.Join(parts, " ")
}

// The storage root comes from the project, so a plan or findings file in
// out-of-tree storage counts the same as one in-repo.
func TestOutOfTreeStorage(t *testing.T) {
	env := testEnv(t)
	rec := &recorder{}
	env.Observers = []observe.Observer{rec}
	env.StorageRoot = func(context.Context, string) string { return "/home/dev/.f10/acme" }

	Dispatch(context.Background(), payload(t, "write-plan-out-of-tree"), env)
	Dispatch(context.Background(), payload(t, "edit-findings-out-of-tree"), env)

	if got := dump(rec.got); !strings.Contains(got, `plan_written{"session":"s1"`) ||
		!strings.Contains(got, `"round":"2"`) {
		t.Errorf("observations: %s", got)
	}

	r, err := state.Load(state.Path(env.StateDir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	if r.Plan != "done" || r.Task != "FT-12" {
		t.Errorf("plan %s task %s, want done FT-12", r.Plan, r.Task)
	}
}

func startState(t *testing.T, env *Env, r *state.Run) {
	t.Helper()

	r.Session, r.Root = "s1", "/work/acme"
	if err := r.Save(t.Context(), env.StateDir, fixedNow); err != nil {
		t.Fatal(err)
	}
}

func loadS1(t *testing.T, env *Env) *state.Run {
	t.Helper()

	r, err := state.Load(state.Path(env.StateDir, "s1"))
	if err != nil {
		t.Fatal(err)
	}

	return r
}

func TestAJudgeSubagentLoadLeavesTheShipRunAsItWas(t *testing.T) {
	env := testEnv(t)
	start := state.Run{
		Skill: "ship", Capture: "prior", Plan: "done", Ship: "running", Leaf: "judge",
		Note: "judge is out", Next: "read the verdict", Ask: "1. go? [no | yes]",
	}
	startState(t, env, &start)

	// the blind judge runs in a subagent, whose tool calls carry the ship's session
	Dispatch(context.Background(), toolPayload(t, "s1", "/work/acme", "Bash",
		map[string]any{"command": "f10 project load judge"},
		map[string]any{"stdout": "=== f10 project @ /work/acme ===\nsteps requested: judge\n"}), env)

	r := loadS1(t, env)
	if r.Ship != start.Ship || r.Leaf != start.Leaf ||
		r.Note != start.Note || r.Next != start.Next || r.Ask != start.Ask {
		t.Errorf("ship %s leaf %q note %q next %q ask %q, want the run as it was",
			r.Ship, r.Leaf, r.Note, r.Next, r.Ask)
	}
}

func TestIssueCreatedNamesTheCapturedTask(t *testing.T) {
	idOf := func(_ context.Context, _, url string) string {
		return "FT-" + url[strings.LastIndex(url, "/")+1:]
	}
	urlOf := func(_ context.Context, _, id string) string {
		return "https://github.com/acme/app/issues/" + strings.TrimPrefix(id, "FT-")
	}

	for _, tc := range []struct {
		name          string
		start         state.Run
		payload       string
		task, url     string
		capture, plan string
	}{
		{"capture running", state.Run{Skill: "capture", Capture: "running", Plan: "upcoming", Ship: "upcoming"}, "bash-gh-issue", "FT-12", "https://github.com/acme/app/issues/12", "done", "upcoming"},
		{"parent wins over subtask", state.Run{Skill: "capture", Capture: "running", Plan: "upcoming", Ship: "upcoming"}, "bash-gh-issue-two", "FT-12", "https://github.com/acme/app/issues/12", "done", "upcoming"},
		{"f10 task create names its url", state.Run{Skill: "capture", Capture: "running", Plan: "upcoming", Ship: "upcoming"}, "bash-f10-task-create", "FT-12", "https://github.com/acme/app/issues/12", "done", "upcoming"},
		{"plan from a description goes on to plan", state.Run{Skill: "plan", Capture: "running", Plan: "upcoming", Ship: "upcoming"}, "bash-f10-task-create", "FT-12", "https://github.com/acme/app/issues/12", "done", "running"},
		{"ship from a description goes on to plan", state.Run{Skill: "ship", Capture: "running", Plan: "upcoming", Ship: "upcoming"}, "bash-gh-issue", "FT-12", "https://github.com/acme/app/issues/12", "done", "running"},
		{"task already named", state.Run{Skill: "capture", Task: "FT-9", Capture: "running", Plan: "upcoming", Ship: "upcoming"}, "bash-gh-issue", "FT-9", "", "running", "upcoming"},
		{"capture over", state.Run{Skill: "ship", Capture: "done", Plan: "done", Ship: "running"}, "bash-gh-issue", "", "", "done", "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testEnv(t)
			env.TaskID, env.TaskURL = idOf, urlOf
			startState(t, env, &tc.start)

			Dispatch(context.Background(), payload(t, tc.payload), env)

			r := loadS1(t, env)
			if r.Task != tc.task || r.URL != tc.url {
				t.Errorf("task %q %q, want %q %q", r.Task, r.URL, tc.task, tc.url)
			}

			if r.Capture != tc.capture || r.Plan != tc.plan {
				t.Errorf("capture %s plan %s, want %s %s", r.Capture, r.Plan, tc.capture, tc.plan)
			}
		})
	}
}

func TestTaskReadOpensThePlan(t *testing.T) {
	urlOf := func(_ context.Context, _, id string) string {
		return "https://github.com/acme/app/issues/" + strings.TrimPrefix(id, "FT-")
	}

	for _, tc := range []struct {
		name      string
		start     state.Run
		task, url string
		plan      string
	}{
		{"ship fetching its task", state.Run{Skill: "ship", Task: "FT-12", Capture: "prior", Plan: "upcoming", Ship: "upcoming"}, "FT-12", "https://github.com/acme/app/issues/12", "running"},
		{"a bare plan names the task", state.Run{Skill: "plan", Capture: "done", Plan: "upcoming", Ship: "upcoming"}, "FT-12", "https://github.com/acme/app/issues/12", "running"},
		{"a reused plan stays prior", state.Run{Skill: "ship", Task: "FT-12", Capture: "prior", Plan: "prior", Ship: "running"}, "FT-12", "https://github.com/acme/app/issues/12", "prior"},
		{"another task's read changes nothing", state.Run{Skill: "ship", Task: "FT-9", Capture: "prior", Plan: "done", Ship: "running"}, "FT-9", "", "done"},
		{"the recorded url corrects a claimed one", state.Run{Skill: "plan", Task: "FT-12", URL: "https://github.com/acme/app/issues/9", Capture: "prior", Plan: "running", Ship: "upcoming"}, "FT-12", "https://github.com/acme/app/issues/12", "running"},
		{"not a planning skill", state.Run{Skill: "judge", Capture: "upcoming", Plan: "upcoming", Ship: "upcoming"}, "", "", "upcoming"},
		{"a read while capture runs names nothing", state.Run{Skill: "debug", Capture: "running", Plan: "upcoming", Ship: "upcoming"}, "", "", "upcoming"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testEnv(t)
			env.TaskURL = urlOf
			startState(t, env, &tc.start)

			Dispatch(context.Background(), payload(t, "bash-f10-task-read"), env)

			r := loadS1(t, env)
			if r.Task != tc.task || r.URL != tc.url || r.Plan != tc.plan {
				t.Errorf("task %q %q plan %s, want %q %q %s", r.Task, r.URL, r.Plan, tc.task, tc.url, tc.plan)
			}
		})
	}
}

func TestBareStatusIsAnsweredWithoutAModelTurn(t *testing.T) {
	env := testEnv(t)
	asked := ""
	env.StatusText = func(_ context.Context, session, _ string) (string, bool) {
		asked = session

		return "task     FT-12\nship     ◎ running: implement\n", false
	}

	out := Dispatch(context.Background(), payload(t, "ue-status-bare"), env)

	var verdict struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
		Specific struct {
			Event    string `json:"hookEventName"`
			Suppress bool   `json:"suppressOriginalPrompt"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out, &verdict); err != nil {
		t.Fatalf("not a JSON verdict: %v\n%s", err, out)
	}

	if verdict.Decision != "block" || !verdict.Specific.Suppress || verdict.Specific.Event != "UserPromptExpansion" {
		t.Errorf("verdict %+v", verdict)
	}

	if asked != "s1" {
		t.Errorf("status asked for session %q", asked)
	}

	lines := strings.Split(verdict.Reason, "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "f10 · status") ||
		!strings.HasSuffix(lines[0], "no model turn") ||
		lines[1] != strings.Repeat("─", 44) ||
		lines[3] != "ship     ◎ running: implement" {
		t.Errorf("reason:\n%s", verdict.Reason)
	}

	if _, err := os.Stat(state.Path(env.StateDir, "s1")); !os.IsNotExist(err) {
		t.Error("a status answer seeded a run")
	}
}

// A status for one task id is answered too, the id passed through; one whose
// output asks, one the token names no task for, and any other argument reach
// the model.
func TestStatusForATaskIsAnsweredWithoutAModelTurn(t *testing.T) {
	env := testEnv(t)
	token := ""
	env.StatusText = func(_ context.Context, _, tok string) (string, bool) {
		token = tok

		return "task:    FT-12\npr state: merged", false
	}

	out := Dispatch(context.Background(), payload(t, "ue-status-args"), env)
	if !strings.Contains(string(out), `"decision":"block"`) || !strings.Contains(string(out), "task:    FT-12") {
		t.Errorf("verdict: %s", out)
	}

	if token != "FT-12" {
		t.Errorf("status asked for %q, want FT-12", token)
	}

	if _, err := os.Stat(state.Path(env.StateDir, "s1")); !os.IsNotExist(err) {
		t.Error("a status answer seeded a run")
	}

	env.StatusText = func(context.Context, string, string) (string, bool) { return "ask:  1. Proceed? [yes | no]", true }
	if out := Dispatch(context.Background(), payload(t, "ue-status-args"), env); out != nil {
		t.Errorf("a task status with an ask was answered: %s", out)
	}

	for _, args := range []string{"--help", "where is FT-12"} {
		called := false
		env.StatusText = func(context.Context, string, string) (string, bool) {
			called = true

			return "x", false
		}

		var p map[string]any
		if err := json.Unmarshal(payload(t, "ue-status-args"), &p); err != nil {
			t.Fatal(err)
		}

		p["command_args"] = args

		raw, _ := json.Marshal(p)
		if out := Dispatch(context.Background(), raw, env); out != nil || called {
			t.Errorf("%q: answered %s (status read: %v)", args, out, called)
		}
	}
}

func TestStatusWithNothingToSay(t *testing.T) {
	env := testEnv(t)
	env.StatusText = func(context.Context, string, string) (string, bool) { return "", false }

	out := Dispatch(context.Background(), payload(t, "ue-status-bare"), env)
	if !strings.Contains(string(out), "no f10 run in this session") {
		t.Errorf("verdict: %s", out)
	}
}

// A bare status holding a question to relay goes to the model, as one with
// a task id does.
func TestBareStatusWithAnAskTakesAModelTurn(t *testing.T) {
	env := testEnv(t)
	env.StatusText = func(context.Context, string, string) (string, bool) { return "launched here  1 asking", true }

	if out := Dispatch(context.Background(), payload(t, "ue-status-bare"), env); out != nil {
		t.Errorf("a status with an ask was answered: %s", out)
	}
}

// A sandboxed session, such as an eval's agent, leaves the user's status
// line on the renderer it already runs.
func TestSandboxedSessionStartKeepsTheStatusline(t *testing.T) {
	env := testEnv(t)
	env.PluginRoot = t.TempDir()
	env.KeepStatusline = true

	renderer := filepath.Join(env.PluginRoot, "bin", "f10-state.sh")
	if err := os.MkdirAll(filepath.Dir(renderer), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(renderer, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(env.Home, ".claude", "f10", "statusline")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("/installed/bin/f10-state.sh", link); err != nil {
		t.Fatal(err)
	}

	Dispatch(context.Background(), payload(t, "ss-startup"), env)

	if dest, err := os.Readlink(link); err != nil || dest != "/installed/bin/f10-state.sh" {
		t.Errorf("statusline -> %q (%v), want the user's own", dest, err)
	}
}

func TestSessionStart(t *testing.T) {
	env := testEnv(t)
	env.PluginRoot = t.TempDir()

	// prune compares with real file times, so the clock is the real one
	now := time.Now()
	env.Now = func() time.Time { return now }

	renderer := filepath.Join(env.PluginRoot, "bin", "f10-state.sh")
	if err := os.MkdirAll(filepath.Dir(renderer), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(renderer, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(env.Home, ".claude", "f10", "statusline")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("/old/plugin/bin/f10-state.sh", link); err != nil {
		t.Fatal(err)
	}

	old := filepath.Join(env.StateDir, "dead.state")
	fresh := filepath.Join(env.StateDir, "live.state")
	other := filepath.Join(env.StateDir, "notes.txt")

	for _, f := range []string{old, fresh, other, filepath.Join(env.StateDir, "dead.conventions")} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	week := now.Add(-8 * 24 * time.Hour)
	for _, f := range []string{old, other, filepath.Join(env.StateDir, "dead.conventions")} {
		if err := os.Chtimes(f, week, week); err != nil {
			t.Fatal(err)
		}
	}

	Dispatch(context.Background(), payload(t, "ss-compact"), env)

	if _, err := os.Stat(state.StartedPath(env.StateDir, "s1")); !os.IsNotExist(err) {
		t.Error("compact marked a start: the loaded plugin did not change")
	}

	Dispatch(context.Background(), payload(t, "ss-startup"), env)

	if got := state.SessionModel(env.StateDir, "s1"); got != "claude-opus-5-5" {
		t.Errorf("startup recorded model %q, want claude-opus-5-5", got)
	}

	// compact carries no model, so the one startup recorded stands, touched
	// so a session older than the prune age keeps it
	if err := os.Chtimes(state.ModelPath(env.StateDir, "s1"), week, week); err != nil {
		t.Fatal(err)
	}

	Dispatch(context.Background(), payload(t, "ss-compact"), env)

	if got := state.SessionModel(env.StateDir, "s1"); got != "claude-opus-5-5" {
		t.Errorf("compact left model %q, want claude-opus-5-5", got)
	}

	if dest, err := os.Readlink(link); err != nil || dest != renderer {
		t.Errorf("statusline -> %q (%v), want %s", dest, err, renderer)
	}

	if _, err := os.Stat(state.StartedPath(env.StateDir, "s1")); err != nil {
		t.Errorf("startup left no start mark: %v", err)
	}

	for f, kept := range map[string]bool{
		old: false, filepath.Join(env.StateDir, "dead.conventions"): false, fresh: true, other: true,
	} {
		if _, err := os.Stat(f); (err == nil) != kept {
			t.Errorf("%s: kept = %v, want %v", filepath.Base(f), err == nil, kept)
		}
	}
}

func TestDebugLogAndGarbage(t *testing.T) {
	env := testEnv(t)
	env.Debug = true

	if out := Dispatch(context.Background(), []byte("not json"), env); out != nil {
		t.Errorf("garbage printed %s", out)
	}

	Dispatch(context.Background(), payload(t, "stop"), env)

	raw, err := os.ReadFile(filepath.Join(env.StateDir, "hooks.log"))
	if err != nil {
		t.Fatal(err)
	}

	if lines := strings.Count(string(raw), "\n"); lines < 2 || !strings.Contains(string(raw), `"Stop"`) {
		t.Errorf("hooks.log:\n%s", raw)
	}
}

// A prompt leaves a mark naming the checkout it was typed in, and no run:
// a session f10 does not run gets no state file.
func TestPromptSubmitMarksThePrompt(t *testing.T) {
	env := testEnv(t)
	cwd := t.TempDir()

	raw := []byte(`{"hook_event_name":"UserPromptSubmit","session_id":"s9","cwd":"` + cwd + `","prompt":"hi"}`)
	Dispatch(context.Background(), raw, env)

	p, ok := state.LastPrompt(env.StateDir, cwd)
	if !ok || p.Session != "s9" || !p.At.Equal(fixedNow) {
		t.Fatalf("mark = %+v, %v", p, ok)
	}

	if _, err := os.Stat(state.Path(env.StateDir, "s9")); !os.IsNotExist(err) {
		t.Errorf("a prompt created a run file: %v", err)
	}
}

// A typed prompt is passed on with its cwd, for the inbox to read as
// an answer in an asking agent's pane.
func TestPromptSubmitTellsPromptTyped(t *testing.T) {
	env := testEnv(t)
	cwd := t.TempDir()

	var got []string
	env.PromptTyped = func(_ context.Context, dir, prompt string) (string, func()) {
		got = append(got, dir, prompt)

		return "", nil
	}

	raw := []byte(`{"hook_event_name":"UserPromptSubmit","session_id":"s9","cwd":"` + cwd + `","prompt":"1. yes"}`)
	if out := Dispatch(context.Background(), raw, env); out != nil {
		t.Errorf("a prompt that answers nothing printed %s", out)
	}

	if len(got) != 2 || got[0] != cwd || got[1] != "1. yes" {
		t.Errorf("PromptTyped got %q", got)
	}

	// what it returns reaches the model as context on that prompt
	env.PromptTyped = func(context.Context, string, string) (string, func()) {
		return "f10: this reply answers your ask: 1. yes", nil
	}

	var out struct {
		Specific struct {
			Event   string `json:"hookEventName"`
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}

	if err := json.Unmarshal(Dispatch(context.Background(), raw, env), &out); err != nil ||
		out.Specific.Event != "UserPromptSubmit" || !strings.Contains(out.Specific.Context, "1. yes") {
		t.Errorf("hook printed %+v, %v", out, err)
	}
}

// A prompt that answers the run's ask moves the run off it before the pane
// is released, because a drive wakes on the release. A prompt that answers
// nothing leaves the run alone (FT-685).
func TestPromptAnswerMovesTheRunOffItsAsk(t *testing.T) {
	env := testEnv(t)
	asking := func() {
		r := &state.Run{Skill: "ship", Capture: "prior", Plan: "prior", Ship: "blocked", Leaf: "judge"}
		if err := r.SetAsk("1. Take it? [reshape | keep]", "", fixedNow); err != nil {
			t.Fatal(err)
		}

		startState(t, env, r)
	}

	raw := []byte(`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/work/acme","prompt":"reshape"}`)

	asking()

	env.PromptTyped = func(context.Context, string, string) (string, func()) { return "", nil }
	Dispatch(t.Context(), raw, env)

	if r := loadS1(t, env); r.Ship != "blocked" || r.Ask == "" {
		t.Fatalf("a prompt that answered nothing moved the run: %+v", r)
	}

	var atRelease *state.Run

	env.PromptTyped = func(context.Context, string, string) (string, func()) {
		return "", func() { atRelease = loadS1(t, env) }
	}
	Dispatch(t.Context(), raw, env)

	if atRelease == nil {
		t.Fatal("the pane was never released")
	}

	if atRelease.Ship != "running" || atRelease.Leaf != "judge" || atRelease.Ask != "" || !atRelease.AskAt.IsZero() {
		t.Errorf("run at the release = %+v", atRelease)
	}

	// a catchup's turn writes no phase, an answer included
	asking()

	r := loadS1(t, env)
	r.Turn = "catchup"

	if err := r.Save(t.Context(), env.StateDir, fixedNow); err != nil {
		t.Fatal(err)
	}

	Dispatch(t.Context(), raw, env)

	if r := loadS1(t, env); r.Ship != "blocked" {
		t.Errorf("an answer in a catchup turn wrote ship: %+v", r)
	}
}

// A catchup's turn runs between a ship's entries, or after a plan: the hook
// records it so f10 state refuses its phase writes, the step it loads is no
// ship entry, and its Stop promotes no running ship to done (FT-533).
func TestACatchupTurnLeavesTheShipAlone(t *testing.T) {
	expand := func(t *testing.T, name string) []byte {
		t.Helper()

		raw, err := json.Marshal(map[string]any{
			"session_id": "s1", "cwd": "/work/acme", "hook_event_name": "UserPromptExpansion",
			"command_name": name, "command_args": "settle it --driven",
		})
		if err != nil {
			t.Fatal(err)
		}

		return raw
	}

	env := testEnv(t)
	startState(t, env, &state.Run{Skill: "ship", Capture: "prior", Plan: "done", Ship: "running", Leaf: "catchup"})

	Dispatch(t.Context(), expand(t, "f10:catchup"), env)

	if r := loadS1(t, env); r.Turn != state.TurnCatchup || r.Skill != "ship" {
		t.Fatalf("turn %q skill %q, want the catchup's turn on the ship's run", r.Turn, r.Skill)
	}

	Dispatch(t.Context(), payload(t, "bash-load-step"), env)
	Dispatch(t.Context(), event(t, "s1", "Stop", ""), env)

	r := loadS1(t, env)
	if r.Ship != "running" || r.Leaf != "catchup" {
		t.Errorf("ship %s leaf %q, want the run as the catchup found it", r.Ship, r.Leaf)
	}

	if r.Turn != "" {
		t.Errorf("turn %q outlived its Stop", r.Turn)
	}

	// a phase skill's own turn is not phaseless
	Dispatch(t.Context(), expand(t, "f10:ship"), env)

	if r := loadS1(t, env); r.Turn != "" {
		t.Errorf("ship's turn recorded as %q", r.Turn)
	}
}

// A plain prompt typed while no step runs gets the note on recording work
// beyond the task; a step's own text carries the rule while one runs.
func TestPromptNoteReachesAPlainPromptOutsideAStep(t *testing.T) {
	cwd := t.TempDir()
	prompt := func(text string) []byte {
		raw, err := json.Marshal(map[string]string{
			"hook_event_name": "UserPromptSubmit", "session_id": "s1", "cwd": cwd, "prompt": text,
		})
		if err != nil {
			t.Fatal(err)
		}

		return raw
	}

	cases := []struct {
		name   string
		run    *state.Run // the session's run, nil for none
		prompt string
		typed  func(context.Context, string, string) (string, func())
		want   string
	}{
		{name: "no run", prompt: "also print the limit", want: "the note"},
		{
			name:   "a finished run",
			run:    &state.Run{Skill: "ship", Plan: "done", Ship: "done"},
			prompt: "one more thing",
			want:   "the note",
		},
		{
			name:   "a stopped run",
			run:    &state.Run{Skill: "ship", Plan: "done", Ship: "failed", Leaf: "pr"},
			prompt: "try again",
			want:   "the note",
		},
		{
			name:   "a running step",
			run:    &state.Run{Skill: "ship", Plan: "done", Ship: "running", Leaf: "implement"},
			prompt: "also print it",
		},
		{name: "a running plan", run: &state.Run{Skill: "plan", Plan: "running"}, prompt: "also print it"},
		{
			name:   "a running resolve",
			run:    &state.Run{Skill: "ship", Plan: "done", Ship: "running", Leaf: "review:local"},
			prompt: "also print it",
		},
		{
			name:   "a running judge",
			run:    &state.Run{Skill: "ship", Plan: "done", Ship: "running", Leaf: "judge"},
			prompt: "also print it",
		},
		// cleanup, pr and the other steps carry no rule on additions
		{
			name:   "a running cleanup",
			run:    &state.Run{Skill: "ship", Plan: "done", Ship: "running", Leaf: "cleanup"},
			prompt: "also print it",
			want:   "the note",
		},
		{
			name:   "a running pr",
			run:    &state.Run{Skill: "ship", Plan: "done", Ship: "running", Leaf: "pr"},
			prompt: "also print it",
			want:   "the note",
		},
		{name: "a slash command", prompt: " /f10:ship FT-1"},
		{
			name: "an answered ask", prompt: "1. yes",
			typed: func(context.Context, string, string) (string, func()) { return "", func() {} },
		},
		{
			name: "an answer's own line wins", prompt: "1. yes", want: "this reply answers",
			typed: func(context.Context, string, string) (string, func()) { return "this reply answers", func() {} },
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := testEnv(t)
			env.PromptTyped = c.typed
			env.PromptNote = func(_ context.Context, dir string) string {
				if dir != cwd {
					t.Errorf("the note was asked for %q, want the prompt's cwd", dir)
				}

				return "the note"
			}

			if c.run != nil {
				startState(t, env, c.run)
			}

			var out struct {
				Specific struct {
					Context string `json:"additionalContext"`
				} `json:"hookSpecificOutput"`
			}

			if raw := Dispatch(t.Context(), prompt(c.prompt), env); raw != nil {
				if err := json.Unmarshal(raw, &out); err != nil {
					t.Fatal(err)
				}
			}

			if out.Specific.Context != c.want {
				t.Errorf("context %q, want %q", out.Specific.Context, c.want)
			}
		})
	}

	// a cwd with no task has no note, and the hook then prints nothing
	env := testEnv(t)
	env.PromptNote = func(context.Context, string) string { return "" }

	if raw := Dispatch(t.Context(), prompt("hello"), env); raw != nil {
		t.Errorf("an empty note printed %s", raw)
	}
}
