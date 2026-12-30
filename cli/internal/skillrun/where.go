package skillrun

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A State is where a run stands.
type State string

// The states.
const (
	Starting State = "starting"
	Working  State = "working"
	Asking   State = "asking"
	// Reported is a run that saved its report and ended
	Reported State = "reported"
	// Stopped is a run that ended before that, or waits in its terminal
	Stopped State = "stopped"
	// Unknown is a run whose agent host cannot be reached
	Unknown State = "unknown"
)

// A Status is a run and where it stands.
type Status struct {
	Run

	State State
	Step  string // the part it is at, or stopped at
	Why   string // why it stopped, or cannot be told
	Ask   string // the open ask's key
	// Report is the saved report's name. A stopped run may have one, since
	// the capture comes after it
	Report string
	// Declined is a stopped run the person ended at its first question, so
	// nothing is left to look at and the next start may close it
	Declined bool
}

// seen is all that where decides from.
type seen struct {
	now     time.Time
	hostErr error
	agents  []agentctl.AgentInfo
	open    *asks.Ask // the run's open ask
	last    *asks.Ask // else the one answered last
	step    string
	asked   time.Time     // when the session's own ask was made, zero for none
	wait    *state.Wait   // what the session waits on, nil while a turn runs
	prompt  *state.Prompt // the last prompt the session took
	left    time.Time     // when it last launched work that may still run
	report  string
}

const (
	// startLimit is how long a record may name no agent before the start is
	// taken as dead: a start waits on a shell and an agent, never this long
	startLimit = 3 * time.Minute
	// settle is how long the agent and its hooks have to show that a prompt
	// or an answer was taken up
	settle = time.Minute
	// leftLimit bounds work left running that no list names, so a job whose
	// notice never comes still reads as stopped
	leftLimit = 2 * time.Hour
	// sessionAge is how old a session's files may be: they are pruned after a
	// week, and a finished run may stand for days
	sessionAge = 8 * 24 * time.Hour
)

// where is the run's state. The first case that holds wins. A failed turn
// comes before the report, because the capture follows it and a run stopped
// there is not done.
func where(r Run, s *seen) Status {
	st := Status{Run: r, Step: s.step, Report: s.report}

	is := func(state State, why string) Status {
		st.State, st.Why = state, why

		return st
	}

	agent, there := agentOf(r, s.agents)

	if s.open != nil {
		st.Ask = s.open.Key()

		// nobody is left to hear an answer
		if s.hostErr == nil && !there && r.Agent != "" && s.now.Sub(s.open.AskedAt) >= settle {
			return is(Stopped, "its agent is gone")
		}

		return is(Asking, "")
	}

	if r.Agent == "" {
		if s.now.Sub(r.Started) < startLimit {
			return is(Starting, "")
		}

		return is(Stopped, "its agent never started")
	}

	if s.hostErr != nil {
		return is(Unknown, s.hostErr.Error())
	}

	working := there && agent.Status == agentctl.StatusWorking

	// An answer the agent has not taken up. The host loses sight of an agent
	// for a moment after one. A prompt typed in the pane is the answer itself,
	// and it is marked before the ask is claimed, so it is left out.
	if s.last != nil && s.last.By != asks.ByPane &&
		(s.prompt == nil || s.prompt.At.Before(s.last.AnsweredAt.Truncate(time.Second))) &&
		!working {
		if s.now.Sub(s.last.AnsweredAt) < settle {
			return is(Working, "")
		}

		return is(Stopped, "its agent did not take up the answer")
	}

	if s.wait != nil && !working {
		switch s.wait.Reason {
		case observe.WaitFailed:
			return is(Stopped, failed(s.wait.Tool))
		case observe.WaitPermission:
			return is(Stopped, "it waits in its terminal for a permission")
		case observe.WaitQuestion:
			return is(Stopped, "it asks something in its terminal")
		}
	}

	ended := s.wait != nil && s.wait.Reason == observe.WaitTurn

	switch {
	case working, s.raising():
		return is(Working, "")
	case ended && there && s.awaitsLeft():
		return is(Working, "")
	// hooks' files go after a week, and the report is proof without them
	case s.report != "" && (ended || s.wait == nil && s.prompt == nil):
		return is(Reported, "")
	case !there:
		return is(Stopped, "its agent is gone")
	case ended && s.declined():
		st.Declined = true

		return is(Stopped, "you chose to stop it")
	case ended:
		return is(Stopped, "it ended its turn with no report")
	case s.prompt == nil && s.now.Sub(r.Started) < startLimit,
		s.prompt != nil && s.now.Sub(s.prompt.At) < settle:
		// between a prompt and the host's first word on it, or a turn's end
		// and the hook that records it
		return is(Working, "")
	case agent.Status == agentctl.StatusIdle || agent.Status == agentctl.StatusDone:
		return is(Stopped, "its turn was interrupted")
	}

	return is(Stopped, "it may wait in its terminal")
}

// raising reports a question on its way to the inbox: the hook records the
// turn's end just before it raises the ask.
func (s *seen) raising() bool {
	return !s.asked.IsZero() && s.now.Sub(s.asked) < settle && (s.last == nil || !s.last.AskedAt.Equal(s.asked))
}

// declined reports a last question answered with its stop option, which the
// audit's question on its scale has.
func (s *seen) declined() bool {
	return s.last != nil && strings.HasPrefix(strings.ToLower(strings.TrimPrefix(s.last.Answer, "1. ")), "stop")
}

func (s *seen) awaitsLeft() bool {
	if s.wait.Left == nil {
		return !s.left.IsZero() && s.now.Sub(s.left) < leftLimit
	}

	return state.AwaitsLeft(s.wait.Left)
}

// failed is a failed turn in words, by the API error's kind.
func failed(kind string) string {
	switch kind {
	case "":
		return "its turn failed"
	case "rate_limit", "billing_error":
		return "it reached a usage limit"
	}

	return fmt.Sprintf("its turn failed (%s)", kind)
}

// agentOf is the run's agent. The host can drop an agent's name, so its
// workspace, which is the run's own, finds it too.
func agentOf(r Run, list []agentctl.AgentInfo) (agentctl.AgentInfo, bool) {
	i := slices.IndexFunc(list, func(a agentctl.AgentInfo) bool { return a.Name == r.Agent })
	if i < 0 {
		i = slices.IndexFunc(list, func(a agentctl.AgentInfo) bool {
			return r.Workspace != "" && a.Workspace == r.Workspace
		})
	}

	if i < 0 {
		return agentctl.AgentInfo{}, false
	}

	return list[i], true
}

// A Host is what the agent host answered: its agents, or why it did not. It
// is the caller's to ask, since the agents core reads runs through this package.
type Host struct {
	Agents []agentctl.AgentInfo
	Err    error
}

// All is every recorded run of the project with where it stands, newest first.
func All(ctx context.Context, root storage.Root, host Host, now time.Time) ([]Status, error) {
	runs, err := In(root).List()
	if err != nil || len(runs) == 0 {
		return nil, err
	}

	common := seen{now: now, agents: host.Agents, hostErr: host.Err}

	dir := asks.Dir(ctx)
	open, _ := asks.OpenIn(dir, root.Path())
	answered, _ := asks.AnsweredIn(dir, root.Path(), time.Time{})
	reports, _ := records.List(root, records.Filter{Kind: records.Audit})

	stateDir := state.Dir(ctx)
	sessions, _ := state.List(stateDir, now, sessionAge)

	out := make([]Status, 0, len(runs))

	for _, r := range runs {
		s := common
		s.open = askOf(open, r)
		s.last = askOf(answered, r)
		s.report = reportOf(reports, r)
		s.session(stateDir, sessions, r)

		out = append(out, where(r, &s))
	}

	return out, nil
}

// askOf is the last of list, oldest first, that r raised.
func askOf(list []asks.Ask, r Run) *asks.Ask {
	for _, a := range slices.Backward(list) {
		if a.Run == r.Skill && gitx.SamePath(a.Worktree, r.Worktree) {
			return &a
		}
	}

	return nil
}

// reportOf is the report r wrote: the one that names its branch, which no
// other run has.
func reportOf(reports []records.Record, r Run) string {
	for _, rec := range reports {
		if rec.Branch == r.Branch {
			return rec.Name
		}
	}

	return ""
}

// session reads what the hooks recorded of the run's session.
func (s *seen) session(dir string, sessions []*state.Run, r Run) {
	i := slices.IndexFunc(sessions, func(x *state.Run) bool { return gitx.SamePath(x.Root, r.Worktree) })
	if i < 0 {
		return
	}

	id := sessions[i].Session
	s.step = sessions[i].Step

	if sessions[i].Ask != "" {
		s.asked = sessions[i].AskAt
	}

	if w, ok := state.OpenWait(dir, id); ok {
		s.wait = &w
	}

	if p, ok := state.SessionPrompt(dir, id); ok {
		s.prompt = &p
	}

	if b, ok := state.PendingBackground(dir, id); ok {
		s.left = b.At
	}
}
