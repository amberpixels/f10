package asknotify_test

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/skillrun"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func TestAskFromAStartedSkill(t *testing.T) {
	testkit.IsolateEnv(t)

	repo := t.TempDir()
	testkit.Git(t, repo, "init", "-q")

	lay := layout.Locate(t.Context(), repo)
	run := &state.Run{Session: "s", Step: "partition", Ask: "1. Go? [go | stop]", AskAt: time.Unix(9, 0)}

	// a session with neither a task nor a started skill asks nobody
	if a, ok := asknotify.AskFromRun(t.Context(), run, repo); ok {
		t.Fatalf("ask = %+v, want none", a)
	}

	if err := skillrun.In(lay.StorageRoot).Save(
		skillrun.Run{ID: "r", Skill: skillrun.Audit, Worktree: lay.CheckoutRoot},
	); err != nil {
		t.Fatal(err)
	}

	// the capture put a task on the session's run: the ask is still the audit's
	run.Task, run.URL = "FT-9", "https://example.com/9"

	a, ok := asknotify.AskFromRun(t.Context(), run, repo)
	if !ok || a.Task != "" || a.Run != skillrun.Audit || a.URL != "" || a.Skill != "partition" {
		t.Fatalf("ask = %+v, %v; want the audit's", a, ok)
	}

	if a.Subject() != "audit" || a.Key() != asks.Key(a.Root, "audit") {
		t.Errorf("subject %q, key %q", a.Subject(), a.Key())
	}

	if ev := asknotify.EventOf(a); ev.Task != "audit" {
		t.Errorf("the notification names %q", ev.Task)
	}
}
