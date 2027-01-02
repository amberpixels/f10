package lookaround

import (
	"context"
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agentwait"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
)

const waitRoot = "/c/r.FT-1-x"

// waitFacts is one task whose run is at implement in its own worktree.
func waitFacts() Facts {
	return Facts{
		Prefix: "FT",
		Tasks:  []Task{{ID: "FT-1", Status: "OPEN"}},
		Local: &Local{
			HostRead:  true,
			Worktrees: []Worktree{{Path: waitRoot, Branch: "FT-1/x"}},
			Branches:  map[string]Branch{"FT-1/x": {Task: "FT-1"}},
			Runs: []state.Run{
				{
					Session: "s1",
					Task:    "FT-1",
					Root:    waitRoot,
					Plan:    "done",
					Ship:    "running",
					Leaf:    "implement",
					Updated: fixedNow,
				},
			},
			Workspaces: map[string]Workspace{
				waitRoot: {ID: "w1", Label: "FT-1", AgentStatus: "idle", Agents: []PaneAgent{
					{
						Name:      "ft-1",
						Status:    "idle",
						Workspace: "FT-1",
						Wait:      &agentwait.Wait{Kind: observe.WaitPermission, Tool: "Bash"},
					},
				}},
			},
		},
	}
}

func rowOf(t *testing.T, f Facts) Row {
	t.Helper()

	for _, r := range Derive(f, fixedNow, fixedSince).Rows {
		if r.Key == "FT-1" {
			return r
		}
	}

	t.Fatal("no row")

	return Row{}
}

func TestAWaitingAgentIsTheReadersMove(t *testing.T) {
	t.Parallel()

	const move = "answer its agent in the terminal: a permission for Bash, in workspace FT-1"

	doing := func(by, step string) func(*Facts) {
		return func(f *Facts) {
			on := drivestore.DoingOn{Row: "FT-1"}
			on.By, on.Step, on.Since, on.Text = by, step, fixedNow, "a step on record"
			f.Local.Doing = []drivestore.DoingOn{on}
		}
	}
	asked := func(a Asked) func(*Facts) {
		return func(f *Facts) {
			a.At, a.Text = fixedNow, "1. Go on?"
			f.Local.Asks = map[string]Asked{"FT-1": a}
			f.Local.Runs[0].Ask, f.Local.Runs[0].AskAt = a.Text, a.At
		}
	}

	for name, c := range map[string]struct {
		with func(*Facts)
		move string
		by   string
	}{
		"over a running run":             {func(*Facts) {}, move, MoverPerson},
		"over the agent's own step":      {doing(drivestore.ByAgent, drivestore.StepTurn), move, MoverPerson},
		"over the wait for its turn":     {doing(drivestore.ByWait, drivestore.StepTurn), move, MoverPerson},
		"under a step f10 takes":         {doing(drivestore.ByDrive, drivestore.StepTurn), "a step on record", MoverDrive},
		"under an open question":         {asked(Asked{Open: true}), moveAnswer, MoverPerson},
		"under a question just answered": {asked(Asked{}), moveTakes, MoverAgent},
		"from the record, with no host": {func(f *Facts) {
			f.Local.HostRead = false
			f.Local.Workspaces[waitRoot] = Workspace{Label: "FT-1"}
			f.Local.Dialogs = map[string]agentwait.Wait{"s1": {Kind: observe.WaitPermission, Tool: "Bash"}}
		}, move, MoverPerson},
		"not for another agent there": {func(f *Facts) {
			ws := f.Local.Workspaces[waitRoot]
			ws.Agents = append(ws.Agents, PaneAgent{Name: AgentFor("FT-1", "FT-1/x", waitRoot), Status: "working"})
			f.Local.Workspaces[waitRoot] = ws
		}, "at implement", MoverAgent},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := waitFacts()
			c.with(&f)

			r := rowOf(t, f)
			if r.Progress.Move != c.move || r.Progress.Mover != c.by {
				t.Errorf("move = %s %q, want %s %q", r.Progress.Mover, r.Progress.Move, c.by, c.move)
			}

			waits := c.move == move
			if (r.Progress.AgentWait != nil) != waits {
				t.Errorf("agent wait = %+v", r.Progress.AgentWait)
			}

			if waits &&
				(!r.Progress.Viewer || r.Next.Command != "" || r.Next.Text != move || r.Who.AgentStatus != "blocked") {
				t.Errorf("viewer %v, next %+v, agent %q", r.Progress.Viewer, r.Next, r.Who.AgentStatus)
			}
		})
	}
}

// A task planned in the main checkout has no worktree, and its agent is the
// one of its run's session.
func TestAnAgentInTheMainCheckoutWaitsToo(t *testing.T) {
	t.Parallel()

	const main = "/c/r"

	wait := &agentwait.Wait{Kind: observe.WaitPermission, Tool: "Bash"}
	facts := func(plan string, agents ...PaneAgent) Facts {
		return Facts{
			Prefix: "FT",
			Tasks:  []Task{{ID: "FT-1", Status: "OPEN"}},
			Local: &Local{
				HostRead:   true,
				Worktrees:  []Worktree{{Path: main, Branch: "main"}},
				Runs:       []state.Run{{Session: "s1", Task: "FT-1", Root: main, Plan: plan, Updated: fixedNow}},
				Workspaces: map[string]Workspace{main: {ID: "w1", Label: "r", Agents: agents}},
			},
		}
	}

	for name, c := range map[string]struct {
		f     Facts
		waits bool
	}{
		"its session's agent": {
			facts("running", PaneAgent{Session: "s2"}, PaneAgent{Session: "s1", Workspace: "r", Wait: wait}), true,
		},
		"the only one, its session not named": {facts("running", PaneAgent{Wait: wait}), true},
		"another session's":                   {facts("running", PaneAgent{Session: "s2", Wait: wait}), false},
		"a session gone on to other work":     {facts("done", PaneAgent{Session: "s1", Wait: wait}), false},
	} {
		if got := rowOf(t, c.f).Progress.AgentWait != nil; got != c.waits {
			t.Errorf("%s: waits %v, want %v", name, got, c.waits)
		}
	}
}

func TestWaitMoveSaysWhatIsKnown(t *testing.T) {
	t.Parallel()

	for want, w := range map[string]AgentWait{
		moveTerminal:                                     {},
		moveTerminal + ": in workspace FT-1":             {Workspace: "FT-1"},
		moveTerminal + ": a question, in workspace FT-1": {Kind: observe.WaitQuestion, Tool: "AskUserQuestion", Workspace: "FT-1"},
		moveTerminal + ": a permission":                  {Kind: observe.WaitPermission},
	} {
		if got := (&row{wait: &w}).waitMove().line(); got != want {
			t.Errorf("move = %q, want %q", got, want)
		}
	}
}

func TestAgentHere(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		with func(*Local)
		want string
	}{
		"an agent in its workspace": {func(*Local) {}, "true"},
		"a workspace with none":     {func(l *Local) { l.Workspaces[waitRoot] = Workspace{ID: "w1"} }, "false"},
		"no workspace":              {func(l *Local) { clear(l.Workspaces) }, "false"},
		"no worktree":               {func(l *Local) { l.Worktrees, l.Branches, l.Runs = nil, nil, nil }, "false"},
		"a host not read":           {func(l *Local) { l.HostRead = false }, "unset"},
	} {
		f := waitFacts()
		c.with(f.Local)

		got := "unset"
		if here := rowOf(t, f).AgentHere; here != nil {
			got = map[bool]string{true: "true", false: "false"}[*here]
		}

		if got != c.want {
			t.Errorf("%s = %s, want %s", name, got, c.want)
		}
	}
}

// paneHost is an agent host with one agent, whose status a test moves.
type paneHost struct {
	agentctl.Backend

	status agentctl.Status
}

func (h *paneHost) Workspaces(context.Context) ([]agentctl.Workspace, error) {
	return []agentctl.Workspace{{ID: "w1", Label: "FT-1", Path: waitRoot, Status: h.status}}, nil
}

func (h *paneHost) Agents(context.Context) ([]agentctl.AgentInfo, error) {
	return []agentctl.AgentInfo{{Name: "ft-1", Slot: "p1", Workspace: "w1", Status: h.status}}, nil
}

// A saved board says who waits now, and not who did when it was saved. With
// no host the old status is no longer claimed.
func TestASavedBoardReadsTheHostAgain(t *testing.T) {
	t.Parallel()

	f := waitFacts()
	f.Local.Workspaces = map[string]Workspace{waitRoot: {ID: "w1", Label: "FT-1", AgentStatus: "working"}}
	runs := f.Local.Runs

	refresh := func(b agentctl.Backend) Row {
		f.Local = RefreshLocal(t.Context(), LocalInputs{
			StateDir: t.TempDir(), SharedRoot: storage.Root(t.TempDir()), Agents: b,
		}, "FT", *f.Local, fixedNow, fixedNow)
		f.Local.Runs = runs

		return rowOf(t, f)
	}

	r := refresh(&paneHost{status: agentctl.StatusBlocked})
	if r.Progress.AgentWait == nil || r.AgentHere == nil || !*r.AgentHere {
		t.Errorf("progress = %+v, agent here = %v", r.Progress, r.AgentHere)
	}

	if r = refresh(
		&paneHost{status: agentctl.StatusWorking},
	); r.Progress.AgentWait != nil ||
		r.Who.AgentStatus != "working" {
		t.Errorf("after the answer: %+v, agent %q", r.Progress, r.Who.AgentStatus)
	}

	r = refresh(nil)
	if r.Progress.AgentWait != nil || r.Who.AgentStatus != "" || r.AgentHere != nil || r.Where.Workspace != "FT-1" {
		t.Errorf("with no host: %+v, who %+v, where %+v", r.Progress, r.Who, r.Where)
	}
}
