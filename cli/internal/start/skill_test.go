package start

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/skillrun"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// skillHost is a host whose agents have a status, and whose start a test
// can watch or fail.
type skillHost struct {
	testkit.MemListing

	status  agentctl.Status
	onStart func(name string) error
	quit    error // what listing the agents fails with
}

func (h *skillHost) Agents(ctx context.Context) ([]agentctl.AgentInfo, error) {
	if h.quit != nil {
		return nil, h.quit
	}

	list, err := h.MemListing.Agents(ctx)

	var out []agentctl.AgentInfo

	// closing a workspace ends the agent in it
	for _, a := range list {
		if slices.ContainsFunc(h.Spaces, func(w agentctl.Workspace) bool { return w.ID == a.Workspace }) {
			a.Status = h.status
			out = append(out, a)
		}
	}

	return out, err
}

func (h *skillHost) Close(ctx context.Context, id string) error {
	h.Spaces = slices.DeleteFunc(h.Spaces, func(w agentctl.Workspace) bool { return w.ID == id })

	return h.MemListing.Close(ctx, id)
}

func (h *skillHost) StartAgent(
	ctx context.Context,
	ws agentctl.Opened,
	name, kind string,
	args []string,
	waiting func(waited, limit time.Duration),
) error {
	if h.onStart != nil {
		if err := h.onStart(name); err != nil {
			return err
		}
	}

	return h.MemListing.StartAgent(ctx, ws, name, kind, args, waiting)
}

func skillProject(t *testing.T) (gitxtest.Repo, *target.Target, *skillHost) {
	t.Helper()
	testkit.IsolateEnv(t)
	t.Setenv("F10_INBOX_DIR", t.TempDir())

	// plain git worktrees, whatever the machine has installed
	seam.Swap(t, &shell.LookPath, func(string) (string, error) { return "", os.ErrNotExist })

	r := gitxtest.Clone(t, "repo")
	r.Commit("2026-01-01T12:00:00Z", "a", "1", "one")
	r.Git("push", "-q", "-u", "origin", "HEAD:main")
	r.Git("remote", "set-head", "origin", "main")

	h := &skillHost{status: agentctl.StatusWorking}
	h.MemAgents = &testkit.MemAgents{Prompts: map[string][]string{}}
	seam.Swap(t, &agents.Agents, func(string) agentctl.Backend { return h })

	tg, err := target.At(t.Context(), r.Dir, true, "skill")
	if err != nil {
		t.Fatal(err)
	}

	return r, tg, h
}

var auditAll = SkillRequest{Skill: "audit", Args: "all", By: "dashboard"}

func TestStartSkill(t *testing.T) {
	r, tg, h := skillProject(t)
	store := skillrun.In(tg.Layout.StorageRoot)

	// the agent's first hooks may fire before its start returns
	h.onStart = func(string) error {
		runs, err := store.List()
		if err != nil || len(runs) != 1 || runs[0].Worktree == "" || runs[0].Agent != "" {
			t.Errorf("records while the agent starts = %+v, %v; want the run, with no agent yet", runs, err)

			return nil
		}

		if _, ok := store.At(runs[0].Worktree); !ok {
			t.Error("a hook in the worktree does not find the run")
		}

		return nil
	}

	run, _, err := StartSkill(t.Context(), tg, auditAll)
	if err != nil {
		t.Fatal(err)
	}

	head := strings.TrimSpace(r.Git("rev-parse", "origin/main"))
	if run.Commit != head || !strings.HasPrefix(run.Branch, "audit/") || run.Args != "all" {
		t.Errorf("run = %+v", run)
	}

	if run.Worktree == r.Dir || !strings.HasPrefix(filepath.Base(run.Worktree), "repo.audit-") {
		t.Errorf("worktree = %s, want one of its own", run.Worktree)
	}

	if len(h.Started) != 1 || h.Started[0] != run.Agent {
		t.Fatalf("started %q, want %s", h.Started, run.Agent)
	}

	args := strings.Join(h.Args[run.Agent], " ")
	if !strings.Contains(args, "/f10:audit all --driven") || !strings.Contains(args, "F10_DRIVEN") {
		t.Errorf("agent args = %q", args)
	}

	// one at a time, whatever the window
	_, _, err = StartSkill(t.Context(), tg, SkillRequest{Skill: "audit", Args: auditAll.Args})
	if busy, ok := errors.AsType[SkillBusyError](err); !ok || busy.Status.State != skillrun.Working {
		t.Errorf("a second start = %v, want it refused over the working one", err)
	}

	if _, err := CloseSkill(t.Context(), tg, "audit"); err == nil {
		t.Error("a working run was closed")
	}

	if len(h.Started) != 1 {
		t.Errorf("a refused start opened %q", h.Started)
	}
}

func TestStartSkillRefusesBeforeItMakesAnything(t *testing.T) {
	r, tg, h := skillProject(t)

	for name, req := range map[string]SkillRequest{
		"a skill off the list": {Skill: "ship", Args: "FT-1"},
		"a second command":     {Skill: "audit", Args: "all && /f10:ship"},
		"an unknown ref":       {Skill: "audit", Args: "since nope"},
		"an empty window":      {Skill: "audit", Args: "since HEAD"},
		"no start":             {Skill: "audit"},
	} {
		if _, _, err := StartSkill(t.Context(), tg, req); err == nil {
			t.Errorf("%s started", name)
		}
	}

	if len(h.Started) != 0 || len(h.Spaces) != 0 || strings.Contains(r.Git("branch", "--list", "audit/*"), "audit") {
		t.Errorf("a refusal left agents %q, workspaces %v, branches %q",
			h.Started, h.Spaces, r.Git("branch", "--list"))
	}
}

// A host that was quit still looks reachable, so it is asked first.
func TestStartSkillAsksTheHostFirst(t *testing.T) {
	r, tg, h := skillProject(t)
	h.quit = errors.New("no server is running")

	_, _, err := StartSkill(t.Context(), tg, auditAll)
	if !errors.Is(err, ErrNoHost) || strings.Count(err.Error(), "no server is running") != 1 {
		t.Errorf("err = %v, want the host's word once", err)
	}

	if strings.Contains(r.Git("branch", "--list", "audit/*"), "audit") || len(h.Spaces) != 0 {
		t.Error("a start with no host made something")
	}
}

func TestAFailedSkillStartLeavesNothing(t *testing.T) {
	r, tg, h := skillProject(t)
	h.onStart = func(string) error { return errors.New("the pane is busy") }

	if _, _, err := StartSkill(t.Context(), tg, auditAll); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("err = %v, want the host's", err)
	}

	runs, err := skillrun.In(tg.Layout.StorageRoot).List()
	if err != nil || len(runs) != 0 || len(h.Spaces) != 0 {
		t.Errorf("left runs %+v (%v), workspaces %+v", runs, err, h.Spaces)
	}

	if out := r.Git("worktree", "list"); strings.Contains(out, "audit") {
		t.Errorf("left a worktree:\n%s", out)
	}
}

// stopped makes the project's run read as stopped: its agent is gone.
func (h *skillHost) stopped() { h.Started = nil }

func TestCloseSkill(t *testing.T) {
	r, tg, h := skillProject(t)

	if _, err := CloseSkill(t.Context(), tg, "audit"); !errors.Is(err, ErrNoSkillRun) {
		t.Errorf("nothing to close = %v", err)
	}

	run, _, err := StartSkill(t.Context(), tg, auditAll)
	if err != nil {
		t.Fatal(err)
	}

	h.stopped()

	// a stopped run is the person's to look at, so a start never closes it
	if _, _, err := StartSkill(
		t.Context(),
		tg,
		auditAll,
	); err == nil ||
		!strings.Contains(err.Error(), "close it first") {
		t.Errorf("a start over a stopped run = %v", err)
	}

	// an ask nobody is left to hear
	ask := testkit.Raised(t, asks.Dir(t.Context()), asks.Ask{
		Run: "audit", Root: tg.Layout.StorageRoot.Path(), Worktree: run.Worktree, AskedAt: time.Now().Add(-time.Hour),
	})

	note, err := CloseSkill(t.Context(), tg, "audit")
	if err != nil || note != "" {
		t.Fatalf("close = %q, %v", note, err)
	}

	if out := r.Git("worktree", "list") + r.Git("branch"); strings.Contains(out, "audit") || len(h.Spaces) != 0 {
		t.Errorf("left:\n%s%v", out, h.Spaces)
	}

	if _, open, _ := asks.Get(asks.Dir(t.Context()), ask.Key()); open {
		t.Error("the dead run's ask is still open")
	}
}

func TestCloseSkillKeepsWork(t *testing.T) {
	_, tg, h := skillProject(t)

	run, _, err := StartSkill(t.Context(), tg, auditAll)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(run.Worktree, "note"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	h.stopped()

	note, err := CloseSkill(t.Context(), tg, "audit")
	if err != nil || !strings.Contains(note, run.Worktree) || !strings.Contains(note, "uncommitted changes") {
		t.Errorf("close = %q, %v; want the worktree kept and named", note, err)
	}

	if _, err := os.Stat(filepath.Join(run.Worktree, "note")); err != nil {
		t.Errorf("the work is gone: %v", err)
	}

	// what was kept is the person's now, and holds back no new run
	if _, _, err := StartSkill(t.Context(), tg, auditAll); err != nil {
		t.Errorf("a start after it = %v", err)
	}
}

// Nothing that reads tasks out of branch names may take an audit's branch
// for one: the janitor would then sweep it, and the board would list it.
func TestASkillsBranchNamesNoTask(t *testing.T) {
	_, tg, _ := skillProject(t)

	run, _, err := StartSkill(t.Context(), tg, auditAll)
	if err != nil {
		t.Fatal(err)
	}

	// a prefix equal to the skill's own name is the worst case
	for _, prefix := range []string{"", "FT", "AUDIT"} {
		if id := ref.Match(prefix, run.Branch); id != "" {
			t.Errorf("prefix %q reads %s as %s", prefix, run.Branch, id)
		}
	}

	x, err := stack.LoadBranchIndex(t.Context(), tg.Dir)
	if err != nil {
		t.Fatal(err)
	}

	if lead, riders := x.Bundle(run.Branch, "AUDIT"); lead != "" || len(riders) > 0 {
		t.Errorf("the branch index gives %s to %s %v", run.Branch, lead, riders)
	}
}

func TestAFinishedSkillMakesRoom(t *testing.T) {
	_, tg, h := skillProject(t)

	first, _, err := StartSkill(t.Context(), tg, auditAll)
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(tg.Layout.StorageRoot.Path(), "audits")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	report := "window: all\nhead: " + first.Commit + "\nbranch: " + first.Branch + "\n"
	if err := os.WriteFile(filepath.Join(dir, "2026-01-02-1000-aaaaaaa.md"), []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}

	h.status = agentctl.StatusIdle

	runs, err := SkillRuns(t.Context(), tg, HostNow(t.Context()))
	if err != nil || len(runs) != 1 || runs[0].State != skillrun.Reported ||
		runs[0].Report != "2026-01-02-1000-aaaaaaa" {
		t.Fatalf("runs = %+v, %v; want one reported", runs, err)
	}

	second, _, err := StartSkill(t.Context(), tg, auditAll)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(first.Worktree); second.ID != first.ID && !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the finished run's worktree is still there: %v", err)
	}
}
