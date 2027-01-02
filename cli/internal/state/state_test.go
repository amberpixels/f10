package state

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, dir, session, body string) string {
	t.Helper()

	path := Path(dir, session)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	return path
}

func TestLoad(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()
	stamp := strconv.FormatInt(now.Unix(), 10)

	cases := []struct {
		name string
		body string
		want Run
	}{
		{
			name: "full file",
			body: "v 1\ntask GH-26\nurl https://x/26\nroot /r\ncapture prior\nplan done\nship blocked\nleaf judge\nfinal pr\npipeline implement → review (local) → judge → pr\nnote stop: why\nnext do this\nask 1. which? [a | b]\nupdated " + stamp + "\n",
			want: Run{
				Task: "GH-26", URL: "https://x/26", Root: "/r",
				Capture: "prior", Plan: "done", Ship: "blocked",
				Leaf: "judge", Final: "pr", Pipeline: []string{"implement", "review (local)", "judge", "pr"},
				Note: "stop: why", Next: "do this", Ask: "1. which? [a | b]",
				Updated: time.Unix(now.Unix(), 0),
			},
		},
		{
			name: "old file without the new keys, its pending read as upcoming",
			body: "v 1\ntask GH-1\nurl \ncapture done\nplan running\nship pending\nleaf \nfinal \nupdated " + stamp + "\n",
			want: Run{
				Task:    "GH-1",
				Capture: "done",
				Plan:    "running",
				Ship:    "upcoming",
				Updated: time.Unix(now.Unix(), 0),
			},
		},
		{
			name: "garbage timestamp reads as stale, statuses default to upcoming",
			body: "v 1\ntask GH-2\nupdated soon\nunknown key ignored\n",
			want: Run{Task: "GH-2", Capture: "upcoming", Plan: "upcoming", Ship: "upcoming"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := write(t, dir, "s-"+strings.ReplaceAll(tc.name, " ", "_"), tc.body)

			got, err := Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}

			tc.want.Session = strings.TrimSuffix(filepath.Base(path), fileExt)
			if !reflect.DeepEqual(*got, tc.want) {
				t.Errorf("Load mismatch\n got %+v\nwant %+v", *got, tc.want)
			}
		})
	}
}

func TestLoadMissing(t *testing.T) {
	t.Parallel()

	_, err := Load(filepath.Join(t.TempDir(), "nope.state"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("want ErrNotExist, got %v", err)
	}
}

func TestPathSanitizes(t *testing.T) {
	t.Parallel()

	got := filepath.Base(Path("/d", "a b/c:d.e-f"))
	if got != "a_b_c_d.e-f.state" {
		t.Errorf("Path = %q", got)
	}
}

func TestList(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()

	at := func(d time.Duration) string { return strconv.FormatInt(now.Add(-d).Unix(), 10) }

	write(t, dir, "old", "task OLD\nupdated "+at(2*time.Hour)+"\n")
	write(t, dir, "new", "task NEW\nupdated "+at(time.Minute)+"\n")
	write(t, dir, "stale", "task STALE\nupdated "+at(48*time.Hour)+"\n")
	write(t, dir, "torn", "task TORN\nupdated nope\n")

	if err := os.WriteFile(filepath.Join(dir, "hooks.log"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	runs, err := List(dir, now, DefaultTTL)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	var got []string
	for _, r := range runs {
		got = append(got, r.Task)
	}

	if strings.Join(got, ",") != "NEW,OLD" {
		t.Errorf("List order = %v, want NEW,OLD", got)
	}

	if runs, err := List(filepath.Join(dir, "absent"), now, DefaultTTL); err != nil || runs != nil {
		t.Errorf("missing dir: runs=%v err=%v", runs, err)
	}
}

func TestPhaseText(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status, leaf, want string
	}{
		{"running", "implement", "running: building"},
		{"blocked", "judge", "blocked at Judge"},
		{"failed", "", "failed"},
		{"done", "pr", "done"},
		{"upcoming", "", "upcoming"},
	}

	for _, tc := range cases {
		r := &Run{Ship: tc.status, Leaf: tc.leaf}
		if got := r.PhaseText("ship"); got != tc.want {
			t.Errorf("PhaseText(%s,%s) = %q, want %q", tc.status, tc.leaf, got, tc.want)
		}
	}

	// the leaf is ship's: a running capture beside a recorded leaf stays bare
	r := &Run{Capture: "running", Ship: "upcoming", Leaf: "implement"}
	if got := r.PhaseText("capture"); got != "running" {
		t.Errorf("PhaseText(capture) = %q, want running", got)
	}

	// but plan carries the judge a stale task stops at
	r = &Run{Plan: "blocked", Ship: "upcoming", Leaf: "judge"}
	if got := r.PhaseText("plan"); got != "blocked at Judge the task" {
		t.Errorf("PhaseText(plan) = %q, want blocked at Judge the task", got)
	}
}

// A declared pipeline survives a save and load, sets the final step, and a
// new run forgets it.
func TestPipelineRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	r := Fresh("pipe")

	if err := r.SetPipeline([]string{"implement", "review (local)", "judge → pr"}); err != nil {
		t.Fatal(err)
	}

	want := []string{"implement", "review (local)", "judge", "pr"}
	if !reflect.DeepEqual(r.Pipeline, want) || r.Final != "pr" {
		t.Fatalf("pipeline %q final %q, want %q final pr", r.Pipeline, r.Final, want)
	}

	if err := r.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	got, err := Load(Path(dir, "pipe"))
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got.Pipeline, want) {
		t.Errorf("loaded pipeline %q, want %q", got.Pipeline, want)
	}

	got.Seed(t.Context(), "ship", "GH-9", "")

	if got.Pipeline != nil || got.Final != "" {
		t.Errorf("Seed kept pipeline %q final %q", got.Pipeline, got.Final)
	}

	if err := r.SetPipeline(nil); err == nil {
		t.Error("an empty pipeline was accepted")
	}
}

// A step the pipeline names twice is told apart by its place: a resumed judge
// stays put, the place survives a save, and an undeclared leaf keeps it.
func TestLeafPlace(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	r := Fresh("at")

	steps := []string{"judge", "implement", "cleanup", "pr", "review:local", "judge", "pr"}
	if err := r.SetPipeline(steps); err != nil {
		t.Fatal(err)
	}

	for i, step := range steps {
		if err := r.Set("ship", "running", step); err != nil {
			t.Fatal(err)
		}

		if r.At != i+1 {
			t.Errorf("at %s: place %d, want %d", step, r.At, i+1)
		}

		if i == 0 {
			// a judge that stops and resumes is the same judge
			for _, status := range []string{"blocked", "running"} {
				if err := r.Set("ship", status, step); err != nil {
					t.Fatal(err)
				}
			}

			if r.At != 1 {
				t.Errorf("resumed judge: place %d, want 1", r.At)
			}
		}

		if i == 5 {
			if err := r.Save(t.Context(), dir, time.Now()); err != nil {
				t.Fatal(err)
			}

			got, err := Load(Path(dir, "at"))
			if err != nil {
				t.Fatal(err)
			}

			if got.At != 6 {
				t.Errorf("loaded place %d, want 6", got.At)
			}
		}
	}

	// catchup's guard stopping before the change judge, then the judge
	// resuming: still the second judge
	r.At = 5
	for _, s := range [][2]string{{"blocked", "catchup"}, {"running", "judge"}} {
		if err := r.Set("ship", s[0], s[1]); err != nil {
			t.Fatal(err)
		}
	}

	if r.At != 6 {
		t.Errorf("judge after a catchup stop: place %d, want 6", r.At)
	}

	if err := r.Set("ship", "running", "deploy"); err != nil {
		t.Fatal(err)
	}

	if r.At != 6 {
		t.Errorf("undeclared leaf: place %d, want 6 kept", r.At)
	}

	if err := r.Set("ship", "done", ""); err != nil {
		t.Fatal(err)
	}

	if r.At != 0 {
		t.Errorf("done: place %d, want 0", r.At)
	}
}

// A ship run stopped by a judge verdict: the ask folds to one line and the
// ship phase names the step it stopped at.
func TestBlockedRunFacts(t *testing.T) {
	t.Parallel()

	r := Fresh("blocked")

	for _, err := range []error{
		r.SetTask("GH-26", "https://github.com/amberpixels/f10/issues/26", ""),
		r.SetPipeline([]string{"pr"}),
		r.Set("ship", "running", "judge"),
		r.Set("ship", "blocked", "judge"),
		r.SetNote("stop: the change patches the symptom", "move the retry into the client"),
		r.SetAsk("1. keep the retry? [no | yes]\n2. where? [client | server]", "", time.Now()),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	if want := "1. keep the retry? [no | yes] 2. where? [client | server]"; r.Ask != want {
		t.Errorf("ask = %q, want the newline folded: %q", r.Ask, want)
	}

	if want := "blocked at Judge"; r.PhaseText("ship") != want {
		t.Errorf("ship = %q, want %q", r.PhaseText("ship"), want)
	}
}

// bin/f10-state.sh render, the status line's bash reader, must draw the file
// this package writes exactly as it drew the bash writer's.
func TestRenderParity(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this source file")
	}

	script := filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh")
	dir := t.TempDir()

	render := func(r *Run) string {
		t.Helper()

		if err := r.Save(t.Context(), dir, time.Now()); err != nil {
			t.Fatal(err)
		}

		// an empty inbox: the user's open asks would add a count
		cmd := exec.Command(script, "render", r.Session)
		cmd.Env = append(os.Environ(), dirEnv+"="+dir, "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1",
			"F10_INBOX_DIR="+t.TempDir())

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("render: %v", err)
		}

		return string(out)
	}

	// no phase glyphs: a run draws the marker only where the session has a project record
	r := Run{Session: "render", Root: "/work/acme", Capture: "prior", Plan: "done", Ship: "blocked", Leaf: "judge"}
	if got := render(&r); got != "" {
		t.Errorf("a session with no project record renders %q, want nothing", got)
	}

	if err := os.WriteFile(ProjectPath(dir, "render"), []byte("0a0a0a0a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := render(&r); got != " 󱊴" {
		t.Errorf("a session with a project record renders %q, want the marker alone", got)
	}

	// another edition's plugin shows its name in place of the keycap
	plugin := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plugin, "bin"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(plugin, ".claude-plugin"), 0o750); err != nil {
		t.Fatal(err)
	}

	manifest := `{"name": "acme", "author": {"name": "Someone"}}`
	if err := os.WriteFile(
		filepath.Join(plugin, ".claude-plugin", "plugin.json"),
		[]byte(manifest),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	src, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}

	script = filepath.Join(plugin, "bin", "f10-state.sh")
	if err := os.WriteFile(script, src, 0o755); err != nil {
		t.Fatal(err)
	}

	if got := render(&r); got != " acme" {
		t.Errorf("an acme plugin renders %q, want its name", got)
	}
}

func TestSetRejectsTypos(t *testing.T) {
	t.Parallel()

	r := Fresh("s")

	for _, err := range []error{
		r.Set("shp", "running", ""),
		r.Set("ship", "runing", ""),
		r.SetTask("", "", ""),
		r.SetNote("", "x"),
		r.SetAsk("", "", time.Now()),
		r.SetPipeline(nil),
		r.SetDone("", time.Unix(1_800_000_000, 0)),
	} {
		if _, ok := errors.AsType[*UsageError](err); !ok {
			t.Errorf("got %v, want a UsageError", err)
		}
	}
}

func TestSetTakesPendingAsUpcoming(t *testing.T) {
	t.Parallel()

	r := Fresh("s")
	r.Plan = "running"

	if err := r.Set("plan", "pending", ""); err != nil {
		t.Fatal(err)
	}

	if r.Plan != Upcoming {
		t.Errorf("plan = %q, want %q", r.Plan, Upcoming)
	}
}

func TestSaveFlattensAndRoundTrips(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	r := Fresh("s")
	r.Root, r.Skill, r.Note = "/work/acme", "ship", "two\nlines"

	if err := r.Save(t.Context(), dir, time.Unix(1_800_000_000, 0)); err != nil {
		t.Fatal(err)
	}

	back, err := Load(Path(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}

	if back.Note != "two lines" || back.Skill != "ship" || back.Updated.Unix() != 1_800_000_000 {
		t.Errorf("read back %+v", back)
	}

	if back.Done != "" || !back.DoneAt.IsZero() {
		t.Errorf("a run that never reported a phaseless step read back done %q at %v", back.Done, back.DoneAt)
	}

	if matches, _ := filepath.Glob(filepath.Join(dir, "*.state.*")); len(matches) != 0 {
		t.Errorf("temp files left: %v", matches)
	}
}

// An ask's time round-trips beside the ask and goes with it when the run
// runs again, so a run file with no ask carries no ask_at line.
func TestAskTimeRoundTripsAndRetires(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	r := Fresh("s")
	r.Ship, r.Leaf = "blocked", "judge"

	if err := r.SetAsk("1. ok? [yes | no]", "", time.Unix(1_800_000_100, 500)); err != nil {
		t.Fatal(err)
	}

	if err := r.Save(t.Context(), dir, time.Unix(1_800_000_200, 0)); err != nil {
		t.Fatal(err)
	}

	back, err := Load(Path(dir, "s"))
	if err != nil || back.AskAt.Unix() != 1_800_000_100 {
		t.Fatalf("ask_at read back %v, %v", back.AskAt, err)
	}

	if err := back.Set("ship", "running", "judge"); err != nil || back.Ask != "" || !back.AskAt.IsZero() {
		t.Fatalf("running kept the ask: %q at %v, %v", back.Ask, back.AskAt, err)
	}

	if err := back.Save(t.Context(), dir, time.Unix(1_800_000_300, 0)); err != nil {
		t.Fatal(err)
	}

	if raw, _ := os.ReadFile(Path(dir, "s")); strings.Contains(string(raw), "ask_at") {
		t.Errorf("a run with no ask wrote ask_at:\n%s", raw)
	}
}

// A phaseless step's done signal round-trips with its own time, touches no
// phase, survives a stop, and is retired by a phase running again or a new
// skill's seed.
func TestDoneSignalRoundTripsAndRetires(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	r := Fresh("s")
	r.Ship, r.Leaf = "partial", "pr"

	if err := r.SetDone("catchup", time.Unix(1_800_000_100, 0)); err != nil {
		t.Fatal(err)
	}

	if err := r.Save(t.Context(), dir, time.Unix(1_800_000_200, 0)); err != nil {
		t.Fatal(err)
	}

	back, err := Load(Path(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}

	if back.Done != "catchup" || back.DoneAt.Unix() != 1_800_000_100 || back.Updated.Unix() != 1_800_000_200 {
		t.Errorf("read back done %q at %v, updated %v", back.Done, back.DoneAt, back.Updated)
	}

	if back.Ship != "partial" || back.Leaf != "pr" {
		t.Errorf("the signal touched the ship phase: %+v", back)
	}

	if err := back.Set("ship", "partial", "pr"); err != nil || back.Done != "catchup" {
		t.Errorf("a restored stop dropped the signal: %v, %+v", err, back)
	}

	if err := back.Set("ship", "running", "judge"); err != nil || back.Done != "" || !back.DoneAt.IsZero() {
		t.Errorf("a phase running again kept the signal: %v, %+v", err, back)
	}

	_ = back.SetDone("catchup", time.Unix(1_800_000_300, 0))
	back.Seed(t.Context(), "ship", "GH-1", "")

	if back.Done != "" || !back.DoneAt.IsZero() {
		t.Errorf("a new skill's seed kept the signal: %+v", back)
	}
}

// A step with no phase asks without stopping one, so its done signal
// settles the ask. An ask a stopped phase holds is that phase's, and stays.
func TestDoneSignalSettlesAnAskThatStoppedNoPhase(t *testing.T) {
	t.Parallel()

	r := Fresh("s")
	r.Ship = "done"
	_ = r.SetAsk("1. CI is red: [leave it red | fix it]", "the log", time.Unix(1_800_000_000, 0))

	if err := r.SetDone("ci", time.Unix(1_800_000_100, 0)); err != nil || r.Ask != "" || r.AskContext != "" {
		t.Errorf("done ci = %v, ask %q context %q; want the ask settled", err, r.Ask, r.AskContext)
	}

	r.Ship, r.Leaf = "blocked", "judge"
	_ = r.SetAsk("1. Rethink: [proceed | stop]", "", time.Unix(1_800_000_200, 0))

	if err := r.SetDone("catchup", time.Unix(1_800_000_300, 0)); err != nil || r.Ask == "" {
		t.Errorf("done catchup = %v, ask %q; want the blocked ship's ask kept", err, r.Ask)
	}
}

// The guard's stop kind round-trips whichever side of the failing set it is
// written on, survives a restored stop, and is retired by a phase running
// again; an unknown kind is refused.
func TestStopKindRoundTripsAndRetires(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	r := Fresh("s")

	if err := r.SetStop("conflict"); err == nil {
		t.Error("an unknown stop kind was taken")
	}

	if err := r.SetStop(StopGuard); err != nil {
		t.Fatal(err)
	}

	if err := r.Set("ship", "failed", "pr"); err != nil || r.Stop != StopGuard {
		t.Fatalf("the failing set dropped the kind written before it: %v, %+v", err, r)
	}

	if err := r.Save(t.Context(), dir, time.Unix(1_800_000_200, 0)); err != nil {
		t.Fatal(err)
	}

	back, err := Load(Path(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}

	if back.Stop != StopGuard || back.Ship != "failed" || back.Leaf != "pr" {
		t.Errorf("read back %+v", back)
	}

	if err := back.Set("ship", "running", "pr"); err != nil || back.Stop != "" {
		t.Errorf("a phase running again kept the kind: %v, %+v", err, back)
	}

	_ = back.SetStop(StopGuard)
	back.Seed(t.Context(), "ship", "GH-1", "")

	if back.Stop != "" {
		t.Errorf("a new skill's seed kept the kind: %+v", back)
	}
}

// A skill carries its own text, so f10-inject.sh speaks only after a
// compaction, and only in a session whose run names the skill to read again.
func TestInject(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this source file")
	}

	bin := filepath.Join(filepath.Dir(file), "..", "..", "..", "bin")
	script := filepath.Join(bin, "f10-inject.sh")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("f10-inject.sh not found: %v", err)
	}

	dir := t.TempDir()
	env := append(os.Environ(), dirEnv+"="+dir)

	inject := func(payload string) string {
		t.Helper()

		cmd := exec.Command(script)
		cmd.Env = env
		cmd.Stdin = strings.NewReader(payload)

		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("inject: %v\n%s", err, out)
		}

		if len(out) == 0 {
			return ""
		}

		var verdict struct {
			Out struct {
				Event   string `json:"hookEventName"`
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal(out, &verdict); err != nil {
			t.Fatalf("inject printed no JSON verdict: %v\n%s", err, out)
		}

		if verdict.Out.Event == "" || verdict.Out.Context == "" {
			t.Fatalf("inject: incomplete verdict\n%s", out)
		}

		return verdict.Out.Context
	}

	typed := func(sid, prompt, name, args string) string {
		return `{"session_id":"` + sid + `","prompt_id":"` + prompt + `","hook_event_name":"UserPromptExpansion","command_name":"` + name + `","command_args":"` + args + `"}`
	}
	called := func(sid, prompt, skill, args string) string {
		return `{"session_id":"` + sid + `","prompt_id":"` + prompt + `","hook_event_name":"PreToolUse","tool_name":"Skill","tool_input":{"skill":"` + skill + `","args":"` + args + `"}}`
	}
	started := func(sid, source string) string {
		return `{"session_id":"` + sid + `","hook_event_name":"SessionStart","source":"` + source + `"}`
	}

	// a skill carries its own text, so starting one injects nothing
	if got := inject(typed("s1", "p1", "f10:plan", "GH-1")); got != "" {
		t.Errorf("typed skill: injected %q", got)
	}

	if got := inject(called("s1", "p2", "f10:ship", "GH-1 --driven")); got != "" {
		t.Errorf("Skill tool: injected %q", got)
	}

	if got := inject(started("s1", "compact")); got != "" {
		t.Error("compact in a session with no run: injected")
	}

	r := Fresh("s1")
	r.Seed(t.Context(), "ship", "GH-2", dir)

	if err := r.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	// the latest skill counts, not the run's: resolve after ship, which seeds no phase
	for _, skill := range []string{"ship", "resolve"} {
		if err := WriteArgs(dir, "s1", skill, "GH-2", time.Now()); err != nil {
			t.Fatal(err)
		}

		want := filepath.Join("skills", skill, "SKILL.md")
		if got := inject(started("s1", "compact")); !strings.Contains(got, want) {
			t.Errorf("compact after %s: got %q, want a line naming %s", skill, got, want)
		}
	}

	// the line names the calls a live run needs to go on
	if err := WriteArgs(dir, "s1", "ship", "GH-2", time.Now()); err != nil {
		t.Fatal(err)
	}

	got := inject(started("s1", "compact"))
	for _, want := range []string{"f10 workbook ship", "f10 flow next --again"} {
		if !strings.Contains(got, want) {
			t.Errorf("compact during ship: %q does not name %s", got, want)
		}
	}

	// a skill that started hours ago is read again only while its run is live
	if err := r.Set("ship", "running", ""); err != nil {
		t.Fatal(err)
	}

	if err := r.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	old := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "s1"+argsExt), old, old); err != nil {
		t.Fatal(err)
	}

	if got := inject(started("s1", "compact")); got == "" {
		t.Error("compact hours into a running ship: no line")
	}

	if err := r.Set("ship", "done", ""); err != nil {
		t.Fatal(err)
	}

	if err := r.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	if got := inject(started("s1", "compact")); got != "" {
		t.Errorf("compact long after the skill ended: injected %q", got)
	}

	// a skill this plugin does not hold gets no line
	if err := WriteArgs(dir, "s1", "other-plugin:thing", "", time.Now()); err != nil {
		t.Fatal(err)
	}

	if got := inject(started("s1", "compact")); got != "" {
		t.Errorf("compact after another plugin's skill: injected %q", got)
	}

	if got := inject(started("s1", "startup")); got != "" {
		t.Error("startup: injected")
	}

	if got := inject(started("s9", "compact")); got != "" {
		t.Error("compact in another session: injected")
	}
}

// A run seeded from a full task id names its task before fetch reports it,
// so the board attaches the run to the task's row from the first moment.
func TestSeedRecordsTheTask(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		skill, args, want string
	}{
		{"plan", "FT-195", "FT-195"},
		{"ship", "ft-7 extra steering", "FT-7"},
		{"ship", "local: FT-3", "FT-3"},
		{"plan", "FT-1+FT-2", "FT-1"},
		{"ship", "FT-1+FT-2 focus on the retry", "FT-1"},
		{"plan", "FT-4 && /f10:ship FT-4 --driven", "FT-4"},
		{"ship", "plans/FT-5.md", "FT-5"},
		{"plan", "K8S-12", "K8S-12"},
		{"ship", "K8S-3 extra steering", "K8S-3"},
		{"plan", "x86-64 builds crash on start", ""},
		{"plan", "utf8-2 decoding drops a byte", ""},
		{"plan", "195", ""},
		{"plan", "https://github.com/acme/widgets/issues/9", ""},
		{"ship", "add a retry to the client", ""},
		{"capture", "FT-6 needs a retry", ""},
		{"debug", "HTTP-500 on /login after the upgrade", ""},
		{"ship", "--driven FT-1", "FT-1"},
		{"plan", "local: FT-1", "FT-1"},
		{"plan", "FT-1: keep the old flag", "FT-1"},
		{"plan", "retry", ""},
	} {
		t.Run(tc.skill+" "+tc.args, func(t *testing.T) {
			r := Fresh("s")
			r.Seed(t.Context(), tc.skill, tc.args, "")

			if r.Task != tc.want {
				t.Errorf("Task = %q, want %q", r.Task, tc.want)
			}

			if tc.want != "" && r.Capture == "running" {
				t.Errorf("Capture = running for a reference")
			}
		})
	}
}

// A single free word is a description, as the preamble reads it, so the
// run captures it first.
func TestSeedCapturesASingleWord(t *testing.T) {
	t.Parallel()

	for _, skill := range []string{"plan", "ship"} {
		r := Fresh("s")
		r.Seed(t.Context(), skill, "retry --driven", "")

		if r.Task != "" || r.Capture != "running" {
			t.Errorf("%s: task %q capture %q, want no task and capture running", skill, r.Task, r.Capture)
		}
	}
}

// Plan then ship on an id whose prefix holds a digit keeps the plan phase,
// as it does for a letter-only prefix.
func TestSeedChainsADigitPrefix(t *testing.T) {
	t.Parallel()

	r := Fresh("s")
	r.Seed(t.Context(), "plan", "K8S-12", "")
	r.Plan = "done"
	r.Seed(t.Context(), "ship", "K8S-12", "")

	if r.Task != "K8S-12" || r.Plan != "done" {
		t.Errorf("task %q plan %q, want K8S-12 and the plan kept done", r.Task, r.Plan)
	}
}

// The status line shows the first asking task's id and a count of the rest,
// with a run and without one. A session that recorded its project shows
// that project's asks alone.
func TestRenderShowsAsks(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, _ := runtime.Caller(0)
	script := filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh")
	dir, asks := t.TempDir(), t.TempDir()

	for _, name := range []string{"0a0a0a0a-FT-1.yaml", "0b0b0b0b-FT-2.yaml", "0b0b0b0b-FT-3.yaml"} {
		if err := os.WriteFile(filepath.Join(asks, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, session := range []string{"asks", "scoped"} {
		r := &Run{Session: session, Capture: "upcoming", Plan: "upcoming", Ship: "upcoming"}
		if err := r.Save(t.Context(), dir, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(ProjectPath(dir, "scoped"), []byte("0a0a0a0a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for session, want := range map[string]string{
		"asks":   " 󱊴 󰚇 FT-1 +2",
		"scoped": " 󱊴 󰚇 FT-1",
		"none":   " 󱊴 󰚇 FT-1 +2",
	} {
		cmd := exec.Command(script, "render", session)
		cmd.Env = append(os.Environ(), dirEnv+"="+dir, "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1", "F10_STATE_LINK=0",
			"F10_INBOX_DIR="+asks)

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("render: %v", err)
		}

		if string(out) != want {
			t.Errorf("render %s = %q, want %q", session, out, want)
		}
	}

	// the id links to its ask's file, and +N to the inbox directory
	cmd := exec.Command(script, "render", "none")
	cmd.Env = append(os.Environ(), dirEnv+"="+dir, "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1", "F10_INBOX_DIR="+asks)

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	link := func(url, text string) string { return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\" }
	want := " 󱊴 󰚇 " + link("file://"+filepath.Join(asks, "0a0a0a0a-FT-1.yaml"), "FT-1") + " " +
		link("file://"+asks+"/", "+2")

	if string(out) != want {
		t.Errorf("render with links = %q, want %q", out, want)
	}
}

// A batch's end and its halts show from the notice files under the inbox, a
// halt before an end, scoped to the session's project like the asks.
func TestRenderShowsBatchNotices(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, _ := runtime.Caller(0)
	script := filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh")
	dir, inbox := t.TempDir(), t.TempDir()
	notices := filepath.Join(inbox, "notices")

	if err := os.MkdirAll(notices, 0o700); err != nil {
		t.Fatal(err)
	}

	write := func(name, text string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(notices, name), []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	render := func(session string) string {
		t.Helper()

		cmd := exec.Command(script, "render", session)
		cmd.Env = append(os.Environ(), dirEnv+"="+dir, "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1", "F10_INBOX_DIR="+inbox)

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("render: %v", err)
		}

		return string(out)
	}

	for session, hash := range map[string]string{"ours": "0a0a0a0a", "theirs": "0b0b0b0b", "quiet": "0c0c0c0c"} {
		if err := os.WriteFile(ProjectPath(dir, session), []byte(hash+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("0a0a0a0a.3.done", "FT-12 planned")
	write("0b0b0b0b.1.done", "X-1 done +2")

	for session, want := range map[string]string{
		"ours":   " 󱊴 ✓ FT-12 planned",
		"theirs": " 󱊴 ✓ 3 tasks done",
		"quiet":  " 󱊴",
	} {
		if got := render(session); got != want {
			t.Errorf("render %s = %q, want %q", session, got, want)
		}
	}

	write("0a0a0a0a.2.halt.FT-9", "FT-9 halted")
	write("0a0a0a0a.4.halt", "FT-20 halted\x1b[31m")

	if got, want := render("ours"), " 󱊴 ✗ 2 tasks stopped ✓ FT-12 planned"; got != want {
		t.Errorf("render with halts = %q, want %q", got, want)
	}

	// a session with no project recorded shows every project's
	if got, want := render("none"), " 󱊴 ✗ 2 tasks stopped ✓ 3 tasks done, FT-12 planned"; got != want {
		t.Errorf("render with no project = %q, want %q", got, want)
	}
}

// The waiting notices read as one number of tasks per outcome, from the lines
// the daemon writes, an older one's included.
func TestRenderCountsNoticeTasks(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, _ := runtime.Caller(0)
	script := filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh")

	for name, c := range map[string]struct {
		notices map[string]string
		want    string
	}{
		"several batches":  {map[string]string{"1.done": "FT-965 done +2", "2.done": "FT-970 done"}, "✓ 4 tasks done"},
		"one task":         {map[string]string{"1.done": "FT-965 done"}, "✓ FT-965 done"},
		"one halt":         {map[string]string{"1.halt.FT-966": "FT-966 halted"}, "✗ FT-966 stopped"},
		"a batch's halts":  {map[string]string{"1.halt": "FT-966 halted +1"}, "✗ 2 tasks stopped"},
		"planned":          {map[string]string{"1.done": "FT-1 planned +2"}, "✓ 3 tasks planned"},
		"done and planned": {map[string]string{"1.done": "FT-1 done +2", "2.done": "FT-5 planned +1"}, "✓ 3 tasks done, 2 tasks planned"},
		"a halt and an end": {
			map[string]string{"1.halt.FT-966": "FT-966 halted", "2.done": "FT-1 done +2"},
			"✗ FT-966 stopped ✓ 3 tasks done",
		},
		"stopped by the user": {map[string]string{"1.done": "FT-12 stopped"}, "✓ FT-12 cancelled"},
		"two stopped batches": {
			map[string]string{"1.done": "FT-12 stopped +2", "2.done": "FT-20 stopped +2"}, "✓ 6 tasks cancelled",
		},
		"a bundle": {map[string]string{"1.done": "FT-1+FT-2 done"}, "✓ 2 tasks done"},
		"one task halted in two batches": {
			map[string]string{"1.halt.FT-9": "FT-9 halted", "2.halt": "FT-9 halted"}, "✗ FT-9 stopped",
		},
		"one task done in two batches": {
			map[string]string{"1.done": "FT-9 done +1", "2.done": "FT-9 done"}, "✓ 2 tasks done",
		},
		"the same tasks planned in two batches": {
			map[string]string{"1.done": "FT-1+FT-2+FT-3 planned", "2.done": "FT-1+FT-2+FT-3 planned"}, "✓ 3 tasks planned",
		},
		"a parent closed":        {map[string]string{"0.done.FT-90": "FT-90 closed"}, "✓ FT-90 closed"},
		"two parents closed":     {map[string]string{"0.done.FT-90": "FT-90 closed", "0.done.FT-91": "FT-91 closed"}, "✓ 2 tasks closed"},
		"an end and a parent":    {map[string]string{"4.done": "FT-1 done", "0.done.FT-90": "FT-90 closed"}, "✓ FT-1 done, FT-90 closed"},
		"a batch with no record": {map[string]string{"7.done": "batch 7 done"}, "✓ batch 7 done"},
		"an escape":              {map[string]string{"1.halt": "FT-20 halted\x1b[31m"}, "✗ FT-20 stopped"},
		"a malformed count":      {map[string]string{"1.done": "FT-1 done +08x"}, "✓ FT-1 done"},
		"an empty line":          {map[string]string{"1.done": ""}, "✓ 1 task done"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			inbox := t.TempDir()
			notices := filepath.Join(inbox, "notices")

			if err := os.MkdirAll(notices, 0o700); err != nil {
				t.Fatal(err)
			}

			for file, text := range c.notices {
				if err := os.WriteFile(filepath.Join(notices, "0a0a0a0a."+file), []byte(text+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			cmd := exec.Command(script, "render", "none")
			cmd.Env = append(os.Environ(), dirEnv+"="+t.TempDir(), "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1",
				"F10_INBOX_DIR="+inbox)

			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("render: %v", err)
			}

			if got, want := string(out), " 󱊴 "+c.want; got != want {
				t.Errorf("render = %q, want %q", got, want)
			}
		})
	}
}

// The status line sees a /model switch that no hook payload carries, so the
// renderer keeps <session>.model current for lore.
// A pending daemon refresh shows from the run dir's refresh file, with or
// without a project, and a hand-edited file shows nothing odd.
func TestRenderShowsAPendingRefresh(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this source file")
	}

	script := filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh")

	for body, want := range map[string]string{
		"0.82.0 2\n":  " 󰚰 0.82.0 after 2",
		"0.82.0 1":    " 󰚰 0.82.0 after 1",
		"0.8$(x) 1\n": "",
		"":            "",
	} {
		run := t.TempDir()
		if body != "" {
			if err := os.WriteFile(filepath.Join(run, "refresh"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		cmd := exec.Command(script, "render", "none")
		cmd.Env = append(os.Environ(), dirEnv+"="+t.TempDir(), "F10_RUN_DIR="+run, "NO_COLOR=1",
			"F10_INBOX_DIR="+t.TempDir())

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("render: %v", err)
		}

		if string(out) != want {
			t.Errorf("refresh file %q renders %q, want %q", body, out, want)
		}
	}
}

// A project's stale PR descriptions show from the list the watcher writes,
// as the first task and a count of the rest. Only the session's project
// shows, and a hand-edited line shows nothing odd.
func TestRenderShowsDescriptionsBehind(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this source file")
	}

	script := filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh")
	icon := "\U000F0718"

	for name, c := range map[string]struct {
		ids  []string
		raw  string
		want string
	}{
		"one":           {ids: []string{"FT-12"}, want: " 󱊴 " + icon + " FT-12"},
		"several":       {ids: []string{"FT-12", "FT-15", "FT-9"}, want: " 󱊴 " + icon + " FT-12 +2"},
		"stray content": {raw: "FT-12\n$(reboot)\n\nFT 13\n", want: " 󱊴 " + icon + " FT-12"},
		"none":          {want: " 󱊴"},
	} {
		dir := t.TempDir()

		if err := os.WriteFile(ProjectPath(dir, "s1"), []byte("0a0a0a0a\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		// another project's list never shows in this session
		if err := WriteBehind(dir, "0b0b0b0b", []string{"XX-1"}); err != nil {
			t.Fatal(err)
		}

		if err := WriteBehind(dir, "0a0a0a0a", c.ids); err != nil {
			t.Fatal(err)
		}

		if c.raw != "" {
			if err := os.WriteFile(BehindPath(dir, "0a0a0a0a"), []byte(c.raw), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		cmd := exec.Command(script, "render", "s1")
		cmd.Env = append(os.Environ(), dirEnv+"="+dir, "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1",
			"F10_INBOX_DIR="+t.TempDir())

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("render: %v", err)
		}

		if string(out) != c.want {
			t.Errorf("%s: renders %q, want %q", name, out, c.want)
		}
	}

	// a list a stopped watcher left goes with the state dir's pruning, and the segment with it
	dir := t.TempDir()
	if err := WriteBehind(dir, "0a0a0a0a", []string{"FT-12"}); err != nil {
		t.Fatal(err)
	}

	Prune(dir, time.Now().Add(time.Hour))

	cmd := exec.Command(script, "render", "none")
	cmd.Env = append(os.Environ(), dirEnv+"="+dir, "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1",
		"F10_INBOX_DIR="+t.TempDir())

	if out, err := cmd.Output(); err != nil || len(out) != 0 {
		t.Errorf("a list left behind renders %q, %v; want nothing", out, err)
	}
}

func TestRenderRecordsModel(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}

	_, file, _, _ := runtime.Caller(0)
	script := filepath.Join(filepath.Dir(file), "..", "..", "..", "bin", "f10-state.sh")
	dir := t.TempDir()

	r := &Run{Session: "s1", Capture: "upcoming", Plan: "upcoming", Ship: "upcoming"}
	if err := r.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	for _, model := range []string{"claude-opus-5-5", "claude-sonnet-5-5"} {
		cmd := exec.Command(script, "render")
		cmd.Env = append(os.Environ(), dirEnv+"="+dir, "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1",
			"F10_INBOX_DIR="+t.TempDir())
		cmd.Stdin = strings.NewReader(`{"session_id":"s1","model":{"id":"` + model + `","display_name":"x"}}`)

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("render: %v\n%s", err, out)
		}

		if got := SessionModel(dir, "s1"); got != model {
			t.Errorf("after rendering %s, recorded model %q", model, got)
		}
	}
}

// A labelled pipeline records its steps bare and its labels beside them: a
// label places a repeated entry, shows as the leaf, and survives a save.
func TestPipelineLabels(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	r := Fresh("labels")

	if err := r.SetPipeline([]string{"implement", "pr", "review:local", "pr[pr-polish]"}); err != nil {
		t.Fatal(err)
	}

	if want := []string{"implement", "pr", "review:local", "pr"}; !reflect.DeepEqual(r.Pipeline, want) {
		t.Fatalf("pipeline %q, want %q", r.Pipeline, want)
	}

	if want := []string{"", "", "", "pr-polish"}; !reflect.DeepEqual(r.Labels, want) || r.FinalShown() != "pr-polish" {
		t.Fatalf("labels %q final %q", r.Labels, r.FinalShown())
	}

	// the label picks the place even before the run reached it
	if err := r.Set("ship", "running", "pr[pr-polish]"); err != nil {
		t.Fatal(err)
	}

	if r.Leaf != "pr" || r.At != 4 || r.LeafShown() != "pr-polish" || r.PhaseText("ship") != "running: at pr-polish" {
		t.Errorf("leaf %q at %d shown %q text %q", r.Leaf, r.At, r.LeafShown(), r.PhaseText("ship"))
	}

	if err := r.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	got, err := Load(Path(dir, "labels"))
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got.Labels, r.Labels) || got.LeafShown() != "pr-polish" {
		t.Errorf("loaded labels %q shown %q", got.Labels, got.LeafShown())
	}

	// a bare pr on the first entry shows as itself
	if err := r.Set("ship", "running", "pr"); err != nil {
		t.Fatal(err)
	}

	if r.At != 4 || r.LeafShown() != "pr-polish" {
		t.Errorf("a resent pr moved: at %d shown %q", r.At, r.LeafShown())
	}

	// a catchup guarding the labelled entry stops as catchup
	if err := r.Set("ship", "failed", "catchup"); err != nil {
		t.Fatal(err)
	}

	if r.At != 4 || r.PhaseText("ship") != "failed at Catch up" {
		t.Errorf("catchup stop: at %d text %q", r.At, r.PhaseText("ship"))
	}

	plain := Fresh("plain")
	if err := plain.SetPipeline([]string{"implement", "pr"}); err != nil {
		t.Fatal(err)
	}

	if plain.Labels != nil {
		t.Errorf("an unlabelled pipeline has labels %q", plain.Labels)
	}

	if err := plain.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	if b, _ := os.ReadFile(Path(dir, "plain")); strings.Contains(string(b), "labels") {
		t.Errorf("an unlabelled run writes a labels line:\n%s", b)
	}
}

// flow next's place inside an entry survives a same-entry set running, which a
// driven answer makes, and starts over on another entry. The keys round-trip
// and a new ship run drops them.
func TestUnitKeepsItsPlaceWithinAnEntry(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	r := Fresh("unit")

	if err := r.SetPipeline([]string{"implement", "review:local", "pr"}); err != nil {
		t.Fatal(err)
	}

	r.Flow, r.Pace = "default", "medium"

	if err := r.Set("ship", "running", "review:local"); err != nil {
		t.Fatal(err)
	}

	r.Unit = "resolve"

	if err := r.Set("ship", "blocked", "review:local"); err != nil {
		t.Fatal(err)
	}

	if err := r.Set("ship", "running", "review:local"); err != nil || r.Unit != "resolve" {
		t.Fatalf("a same-entry set running left unit %q (%v), want resolve", r.Unit, err)
	}

	if err := r.Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	got, err := Load(Path(dir, "unit"))
	if err != nil {
		t.Fatal(err)
	}

	if got.Flow != "default" || got.Pace != "medium" || got.Unit != "resolve" {
		t.Errorf("loaded flow %q pace %q unit %q", got.Flow, got.Pace, got.Unit)
	}

	if err := got.Set("ship", "running", "pr"); err != nil || got.Unit != "" {
		t.Errorf("moving to pr kept unit %q (%v)", got.Unit, err)
	}

	got.Unit = "step"
	got.Seed(t.Context(), "ship", "GH-9", "")

	if got.Flow != "" || got.Pace != "" || got.Unit != "" {
		t.Errorf("Seed kept flow %q pace %q unit %q", got.Flow, got.Pace, got.Unit)
	}
}

// A run that never ran flow next writes none of its keys, so recorded run
// files stay line for line the same.
func TestFlowKeysWrittenOnlyWhenSet(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := Fresh("plain").Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(Path(dir, "plain"))
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"\nflow ", "\npace ", "\nunit "} {
		if strings.Contains(string(data), key) {
			t.Errorf("a plain run wrote %q:\n%s", strings.TrimSpace(key), data)
		}
	}
}

// A claim's url is checked against the one recorded for the id: the recorded
// one wins, a claim with no url keeps a url only for the same task, and ids
// compare case-insensitively.
func TestSetTaskTakesTheKnownURL(t *testing.T) {
	t.Parallel()

	const own, other = "https://tracker.example.com/ws-4728", "https://tracker.example.com/ws-4669"

	r := Fresh("s")
	if err := r.SetTask("WS-4728", other, own); err != nil {
		t.Fatal(err)
	}

	if r.URL != own {
		t.Errorf("url = %q, want the known %q over the claimed one", r.URL, own)
	}

	if err := r.SetTask("ws-4728", "", ""); err != nil {
		t.Fatal(err)
	}

	if r.Task != "WS-4728" || r.URL != own {
		t.Errorf("task, url = %q, %q; want the same task's url kept", r.Task, r.URL)
	}

	if err := r.SetTask("WS-1", "", ""); err != nil {
		t.Fatal(err)
	}

	if r.Task != "WS-1" || r.URL != "" {
		t.Errorf("task, url = %q, %q; want another task's url dropped", r.Task, r.URL)
	}

	if err := r.SetTask("WS-1", other, ""); err != nil {
		t.Fatal(err)
	}

	if r.URL != other {
		t.Errorf("url = %q, want an unchecked claim stored when nothing is known", r.URL)
	}
}

// While ship walks an entry, a stop or an answer whose leaf is empty or
// names no entry keeps the place and the unit. Outside a walk the leaf
// stands, so a standalone resolve keeps its own.
func TestSetKeepsThePlaceInsideAWalk(t *testing.T) {
	t.Parallel()

	walk := func(t *testing.T) *Run {
		t.Helper()

		r := Fresh("s")
		if err := r.SetPipeline([]string{"implement", "review:local", "pr"}); err != nil {
			t.Fatal(err)
		}

		if err := r.Set("ship", "running", "review:local"); err != nil {
			t.Fatal(err)
		}

		r.Unit = "resolve"

		return r
	}

	for _, c := range []struct{ name, status, leaf string }{
		{"a stopped non-entry leaf", "blocked", "resolve"},
		{"a failed non-entry leaf", "failed", "ci"},
		{"a running empty leaf", "running", ""},
		{"a running non-entry leaf", "running", "resolve"},
		{"the entry itself", "running", "review:local"},
	} {
		r := walk(t)

		if err := r.Set("ship", c.status, c.leaf); err != nil {
			t.Fatal(err)
		}

		if r.Leaf != "review:local" || r.At != 2 || r.Unit != "resolve" {
			t.Errorf("%s: leaf %q at %d, unit %q; want review:local at 2, unit resolve", c.name, r.Leaf, r.At, r.Unit)
		}
	}

	moved := walk(t)
	if err := moved.Set("ship", "running", "pr"); err != nil {
		t.Fatal(err)
	}

	if moved.Leaf != "pr" || moved.At != 3 || moved.Unit != "" {
		t.Errorf("another entry: leaf %q at %d, unit %q; want pr at 3 and no unit", moved.Leaf, moved.At, moved.Unit)
	}

	alone := Fresh("s")
	if err := alone.Set("ship", "blocked", "resolve"); err != nil {
		t.Fatal(err)
	}

	if alone.Leaf != "resolve" {
		t.Errorf("a standalone resolve: leaf %q, want resolve", alone.Leaf)
	}
}

// A plan judge in ship folds its changes into the plan file, and that write
// must not cost ship its place; before ship it still closes the plan leaf.
func TestPlanWrittenKeepsTheShipPlace(t *testing.T) {
	t.Parallel()

	r := Fresh("s")
	if err := r.SetPipeline([]string{"judge", "implement", "pr"}); err != nil {
		t.Fatal(err)
	}

	if err := r.Set("ship", "running", "judge"); err != nil {
		t.Fatal(err)
	}

	r.PlanWritten("FT-1")

	if r.Ship != "running" || r.Leaf != "judge" || r.At != 1 || r.Plan != "done" || r.Task != "FT-1" {
		t.Errorf("ship %q leaf %q at %d, plan %q task %q; want running at judge, place 1, plan done, task FT-1",
			r.Ship, r.Leaf, r.At, r.Plan, r.Task)
	}

	planning := Fresh("s")
	if err := planning.Set("plan", "running", "debug"); err != nil {
		t.Fatal(err)
	}

	planning.PlanWritten("FT-1")

	if planning.Leaf != "" || planning.At != 0 || planning.Plan != "done" {
		t.Errorf("before ship: leaf %q at %d, plan %q; want no leaf, place 0, plan done",
			planning.Leaf, planning.At, planning.Plan)
	}
}

// A command that only names the plan, such as the report a parked ship ends
// with, must not cost a stopped ship the place it resumes at.
func TestPlanWrittenKeepsAStoppedShipsPlace(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"blocked", "partial", "failed"} {
		r := Fresh("s")
		if err := r.SetPipeline([]string{"judge", "implement", "pr"}); err != nil {
			t.Fatal(err)
		}

		if err := r.Set("ship", "running", "implement"); err != nil {
			t.Fatal(err)
		}

		if err := r.Set("ship", status, "implement"); err != nil {
			t.Fatal(err)
		}

		r.PlanWritten("FT-1")

		if r.Ship != status || r.Leaf != "implement" || r.At != 2 {
			t.Errorf("ship %q leaf %q at %d; want %s at implement, place 2", r.Ship, r.Leaf, r.At, status)
		}
	}
}

// A stop is dated when it is written, a later write leaves the date, and
// running again drops it.
func TestStopIsDated(t *testing.T) {
	dir := t.TempDir()
	at := time.Unix(1_800_000_000, 0)

	for i, tc := range []struct {
		status string
		want   time.Time
	}{{"running", time.Time{}}, {"partial", at.Add(time.Minute)}, {"", at.Add(time.Minute)}, {"running", time.Time{}}} {
		err := Update(t.Context(), dir, "s1", time.Second, at.Add(time.Duration(i)*time.Minute),
			func(r *Run, _ bool) (bool, error) {
				if tc.status == "" {
					return true, r.SetNote("why", "")
				}

				return true, r.Set("ship", tc.status, "pr")
			})
		if err != nil {
			t.Fatal(err)
		}

		r, err := Load(Path(dir, "s1"))
		if err != nil {
			t.Fatal(err)
		}

		if !r.StoppedAt.Equal(tc.want) {
			t.Errorf("write %d: stopped at %v, want %v", i, r.StoppedAt, tc.want)
		}
	}
}

// The pane of the task the daemon works on says at what, by the file of its
// own checkout, and a file nobody stands behind says nothing.
func TestRenderShowsTheDaemonsWork(t *testing.T) {
	script := filepath.Join("..", "..", "..", "bin", "f10-state.sh")
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}

	now := time.Now()
	hash := CheckoutHash("/code/repo.FT-1")
	project := "0a0a0a0a\n" + hash + "\n"
	gone := exec.Command("true")

	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		project string
		line    WorkLine
		raw     string
		want    string
	}{
		"a step": {
			project: project,
			line: WorkLine{
				PID: os.Getpid(), Since: now.Add(-2*time.Minute - 5*time.Second), SlowAt: now.Add(time.Hour),
				Text: "testing before the push",
			},
			want: " 󱊴 󰥔 testing before the push, 2m",
		},
		"a slow one": {
			project: project,
			line: WorkLine{
				PID: os.Getpid(), Since: now.Add(-65 * time.Minute), SlowAt: now.Add(-time.Minute), Text: "waiting for CI",
			},
			want: " 󱊴 󰥔 waiting for CI, 1h, slow",
		},
		"a wait nobody timed": {
			project: project, line: WorkLine{PID: os.Getpid(), Text: "queued"}, want: " 󱊴 󰥔 queued",
		},
		"a daemon that died": {
			project: project, line: WorkLine{PID: gone.Process.Pid, Since: now, Text: "merging"}, want: " 󱊴",
		},
		"another checkout": {
			project: "0a0a0a0a\n0b0b0b0b\n", line: WorkLine{PID: os.Getpid(), Since: now, Text: "merging"}, want: " 󱊴",
		},
		"a session started before the file": {
			project: "0a0a0a0a\n", line: WorkLine{PID: os.Getpid(), Since: now, Text: "merging"}, want: " 󱊴",
		},
		"stray content": {project: project, raw: "merging $(reboot)\n", want: " 󱊴"},
		"half a line":   {project: project, raw: "12\n", want: " 󱊴"},
		"nothing":       {project: project, want: " 󱊴"},
	} {
		dir := t.TempDir()

		if err := os.WriteFile(ProjectPath(dir, "s1"), []byte(c.project), 0o600); err != nil {
			t.Fatal(err)
		}

		path := WorkPath(dir, "/code/repo.FT-1")
		if err := WriteWork(path, c.line); err != nil {
			t.Fatal(err)
		}

		if c.raw != "" {
			if err := os.WriteFile(path, []byte(c.raw), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		cmd := exec.Command(script, "render", "s1")
		cmd.Env = append(os.Environ(), dirEnv+"="+dir, "F10_RUN_DIR="+t.TempDir(), "NO_COLOR=1",
			"F10_INBOX_DIR="+t.TempDir())

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: render: %v", name, err)
		}

		if string(out) != c.want {
			t.Errorf("%s: renders %q, want %q", name, out, c.want)
		}
	}
}
