package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/storage"
)

func TestProfilesFor(t *testing.T) {
	t.Parallel()

	s := Scenario{Name: "s", Agents: []string{"opus:high", "opus:medium"}}

	got, err := profilesFor(s, "")
	if err != nil || len(got) != 2 || got[0].String() != "claude:opus:high" || got[1].String() != "claude:opus:medium" {
		t.Errorf("listed profiles: %v %v", got, err)
	}

	got, err = profilesFor(s, "sonnet:low")
	if err != nil || len(got) != 1 || got[0].String() != "claude:sonnet:low" {
		t.Errorf("the flag alone: %v %v", got, err)
	}

	got, err = profilesFor(Scenario{Name: "s"}, "")
	if err != nil || len(got) != 1 || !got[0].IsDefault() {
		t.Errorf("none listed is one default run: %v %v", got, err)
	}

	if _, err := profilesFor(s, "xyz:low"); err == nil || !strings.Contains(err.Error(), "names no model") {
		t.Errorf("an unknown family is refused before the spend: %v", err)
	}

	if _, err := profilesFor(s, "opus:huge"); err == nil {
		t.Error("an unknown effort is refused")
	}
}

func TestReportNameAndArgs(t *testing.T) {
	t.Parallel()

	def, _, _ := agentctl.Profile{}.Resolve()
	high, _, _ := agentctl.Profile{Model: "opus", Effort: "high"}.Resolve()

	for _, c := range []struct {
		p      agentctl.Profile
		repeat int
		want   string
	}{
		{def, 0, "feature-small.json"},
		{high, 0, "feature-small.opus-high.json"},
		{def, 3, "feature-small.3.json"},
		{high, 2, "feature-small.opus-high.2.json"},
	} {
		if n := reportName("feature-small", "", c.p, c.repeat); n != c.want {
			t.Errorf("report %q, want %q", n, c.want)
		}
	}

	if d := resolveDir("/root", "evals/reports/base"); d != "/root/evals/reports/base" {
		t.Errorf("relative out %q", d)
	}

	if d := resolveDir("/root", "/tmp/base"); d != "/tmp/base" {
		t.Errorf("absolute out %q", d)
	}

	o := options{permission: "acceptEdits", budget: "5"}
	args := claudeArgs("/root", o, high, turnCall{prompt: "/f10:plan T-1"})
	want := []string{
		"-p",
		"--plugin-dir",
		"/root",
		"--output-format",
		"stream-json",
		"--verbose",
		"--permission-mode",
		"acceptEdits",
		"--max-budget-usd",
		"5",
		"--setting-sources",
		"project,local",
		"--strict-mcp-config",
		"--model",
		"opus",
		"--effort",
		"high",
		"/f10:plan T-1",
	}

	if !slices.Equal(args, want) {
		t.Errorf("args %q, want %q", args, want)
	}

	args = claudeArgs("/root", o, def, turnCall{prompt: "p"})
	if slices.Contains(args, "--model") || slices.Contains(args, "--effort") {
		t.Errorf("the default passes no flag: %q", args)
	}
}

func TestRunEnv(t *testing.T) {
	t.Parallel()

	env := runEnv([]string{
		"HOME=/h", "CLAUDECODE=1", "ANTHROPIC_API_KEY=sk-x", "PATH=/bin",
		"F10_PLUGIN_ROOT=/installed", "CLAUDE_PLUGIN_ROOT=/installed",
		"HERDR_ENV=1", "HERDR_WORKSPACE_ID=w1", "HERDR_PANE_ID=p1",
	}, "/tmp/x", "/cache/f10-1.0.0-42")

	for _, dropped := range []string{
		"CLAUDECODE=", "ANTHROPIC_API_KEY=", "F10_PLUGIN_ROOT=", "CLAUDE_PLUGIN_ROOT=", "HERDR_",
	} {
		if slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, dropped) }) {
			t.Errorf("%s kept: %q", dropped, env)
		}
	}

	for _, want := range []string{
		"HOME=/h", "PATH=/bin", "F10_USER_DIR=/tmp/x/user", "F10_LEDGER=/tmp/x/f10.db",
		"F10_SHIM_BIN=/cache/f10-1.0.0-42", "F10_STATUSLINE_LINK=off",
	} {
		if !slices.Contains(env, want) {
			t.Errorf("env lacks %q: %q", want, env)
		}
	}
}

// An exported ANTHROPIC_API_KEY never reaches claude, so a run bills the API
// only when F10_EVAL_API_KEY opts in, and the report says which it did.
func TestAPIKeyIsOptIn(t *testing.T) {
	t.Parallel()

	sub := []string{"HOME=/h", "ANTHROPIC_API_KEY=sk-exported"}
	if env := claudeEnv(sub); slices.ContainsFunc(env, func(kv string) bool {
		return strings.HasPrefix(kv, "ANTHROPIC_API_KEY=")
	}) {
		t.Errorf("an exported key reached claude: %q", env)
	}

	if got := authOf(sub); got != "" {
		t.Errorf("auth on the subscription = %q, want empty", got)
	}

	api := append(slices.Clone(sub), apiKeyEnv+"=sk-eval")
	env := runEnv(api, "/tmp/x", "")

	keys := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		return !strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") && !strings.HasPrefix(kv, apiKeyEnv+"=")
	})
	if !slices.Equal(keys, []string{"ANTHROPIC_API_KEY=sk-eval"}) {
		t.Errorf("keys in the run's env = %q, want the opted-in key alone", keys)
	}

	if got := authOf(api); got != authAPI {
		t.Errorf("auth with %s = %q, want %q", apiKeyEnv, got, authAPI)
	}
}

// A scenario's ask stays in its own inbox: read the way the notifier reads
// it, under the user dir the run's env names, the desktop notification is off.
func TestSandboxSilencesTheNotifier(t *testing.T) {
	tmp := t.TempDir()

	env, err := sandbox([]string{"HOME=/h"}, tmp, "")
	if err != nil {
		t.Fatal(err)
	}

	i := slices.IndexFunc(env, func(kv string) bool { return strings.HasPrefix(kv, storage.UserDirEnv+"=") })
	if i < 0 {
		t.Fatalf("env names no user dir: %q", env)
	}

	t.Setenv(storage.UserDirEnv, strings.TrimPrefix(env[i], storage.UserDirEnv+"="))

	setting, err := asknotify.NotifySetting()
	if err != nil {
		t.Fatal(err)
	}

	ev := asknotify.EventOf(asks.Ask{Task: "EV-3", Text: "q"})
	if argv, _ := asknotify.NotifyArgv(setting, ev, "darwin", nil); argv != nil {
		t.Errorf("notify %q runs %q", setting, argv)
	}
}

// A scenario's ask records the pane the host reads from the env, and that
// pane is the one marked blocked. Read through the host's own reader, so a
// backend reading a variable outside its prefixes still fails here.
func TestSandboxedAskReportsNoPane(t *testing.T) {
	t.Parallel()

	inside := []string{"HOME=/h", "HERDR_ENV=1", "HERDR_WORKSPACE_ID=w1", "HERDR_PANE_ID=p1"}

	if p := agenthost.HereIn(inside); !p.Inside || p.Slot != "p1" {
		t.Fatalf("the unsandboxed env names no pane: %+v", p)
	}

	env, err := sandbox(inside, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}

	if p := agenthost.HereIn(env); p.Inside || p.Slot != "" {
		t.Errorf("a sandboxed ask would mark pane %q blocked: %+v", p.Slot, p)
	}
}

// The seeded history and review rounds are what f10 history reads back.
func TestHistoryAndReviewsSeedTheRun(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "repo")

	if err := prepare(
		ctx,
		filepath.Join("..", "..", "..", "evals", "scenarios", "feature-small", "repo"),
		dir,
		false,
	); err != nil {
		t.Fatal(err)
	}

	commits := []HistoryCommit{
		{Message: "one\n\nTask: EV-11", File: "main.go", Append: "// one\n"},
		{Message: "two\n\nTask: EV-12", File: "main.go", Append: "// two\n"},
	}
	if err := applyHistory(ctx, dir, commits); err != nil {
		t.Fatal(err)
	}

	if log := gitOut(ctx, dir, "log", "--format=%(trailers:key=Task,valueonly)"); !strings.Contains(log, "EV-11") ||
		!strings.Contains(log, "EV-12") {
		t.Errorf("log carries no seeded tasks:\n%s", log)
	}

	path := filepath.Join(t.TempDir(), "f10.db")
	if err := seedReviews(
		ctx,
		dir,
		path,
		[]SeedReview{{Task: "EV-11", Rounds: 2, Categories: map[string]int32{"tests and docs": 1}}},
	); err != nil {
		t.Fatal(err)
	}

	events, err := ledger.ReadEvents(ctx, path, ledger.Filter{Task: "EV-11", Kind: ledger.ReviewRoundOpened})
	if err != nil || len(events) != 2 || events[0].Project != ledger.Where(ctx, dir).Project {
		t.Fatalf("seeded %d rows (%v), want two under the run's project", len(events), err)
	}
}

// A set that mixes with reports already in its dir would count stale runs,
// so a run refuses it before any spend.
func TestCheckOutRefusesAMixedSet(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := []Scenario{{Name: "review"}}

	if err := checkOut(filepath.Join(dir, "x"), options{repeat: 3}, s); err == nil {
		t.Error("-repeat 3 without -out accepted")
	}

	if err := checkOut(dir, options{out: dir, repeat: 3}, s); err != nil {
		t.Errorf("an empty -out refused: %v", err)
	}

	if err := writeReport(filepath.Join(dir, "review.2.json"), Report{Scenario: "review"}); err != nil {
		t.Fatal(err)
	}

	if err := writeReport(filepath.Join(dir, "review-host.json"), Report{Scenario: "review-host"}); err != nil {
		t.Fatal(err)
	}

	if err := checkOut(dir, options{out: dir, repeat: 3}, s); err == nil {
		t.Error("an -out holding reports of the scenario accepted")
	}

	if err := checkOut(dir, options{out: dir}, []Scenario{{Name: "feature"}}); err != nil {
		t.Errorf("another scenario's reports refused: %v", err)
	}

	if err := checkOut(dir, options{repeat: 1}, s); err != nil {
		t.Errorf("the release dir refused: %v", err)
	}
}

// -open starts lab on a set written whole, failed runs included, and keeps
// the set's error. An interrupted set, one that failed to write, or no -open
// starts nothing.
func TestOpenSet(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	f10 := filepath.Join(dir, "f10")

	script := "#!/bin/sh\necho \"$@\" >> " + calls + "\n"
	if err := os.WriteFile(f10, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	failed := runsFailedError{1, 2}
	written := errors.New("report: disk full")

	for _, c := range []struct {
		name   string
		ctx    context.Context
		open   bool
		setErr error
		opens  bool
	}{
		{"clean set", t.Context(), true, nil, true},
		{"set with a failed run", t.Context(), true, failed, true},
		{"no -open", t.Context(), false, nil, false},
		{"interrupted", cancelled, true, nil, false},
		{"not written", t.Context(), true, written, false},
	} {
		_ = os.Remove(calls)

		err := openSet(c.ctx, c.open, f10, "/sets/0.1", c.setErr)
		if !errors.Is(err, c.setErr) || (c.setErr == nil && err != nil) {
			t.Errorf("%s: err = %v, want the set's own %v", c.name, err, c.setErr)
		}

		got, _ := os.ReadFile(calls)
		if want := map[bool]string{true: "lab /sets/0.1\n", false: ""}[c.opens]; string(got) != want {
			t.Errorf("%s: f10 ran %q, want %q", c.name, got, want)
		}
	}
}
