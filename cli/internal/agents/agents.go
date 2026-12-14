// Package agents is the generic agents core: the backend that hosts task
// agents, and the asks they wait on. It reaches the host only through
// agentctl, built by agenthost, so the rest of f10 stays separable from it.
package agents

import (
	"context"
	"errors"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/edition"
)

// SessionEnv is the environment host calls run under, nil for this
// process's own. The daemon sets it to the newest local session's, because
// it outlives the client that spawned it. With none registered, the host is
// unreachable rather than reached through a session that may be gone.
var SessionEnv func() []string

// Agents is the backend hosting task agents, answering from dir. A
// variable so a test can host agents in memory.
var Agents = func(dir string) agentctl.Backend {
	if SessionEnv == nil {
		return agenthost.New(dir, nil)
	}

	env := SessionEnv()
	if len(env) == 0 {
		return unreachable{agenthost.New(dir, nil)}
	}

	return agenthost.New(dir, env)
}

// LeaveWorkspace focuses land when id, about to close, is the workspace in
// focus. A user looking elsewhere keeps their focus, since the host leaves
// it alone on a close. It lists afresh because a finish can run for minutes,
// and a failed listing focuses nothing: a wrong jump is worse than none.
func LeaveWorkspace(ctx context.Context, b agentctl.Backend, id, land string) error {
	if land == "" || land == id {
		return nil
	}

	wss, err := b.Workspaces(ctx)
	if err != nil {
		return nil //nolint:nilerr // the close still runs, and it reports a host that is gone
	}

	for _, w := range wss {
		if w.ID == id && w.Focused {
			return b.Focus(ctx, land)
		}
	}

	return nil
}

// ErrNoSession is the daemon's refusal of every agent call while no local
// client has registered the host session it runs in.
var ErrNoSession = errors.New(noSessionError{agenthost.NotInside()}.Error())

// unreachable is a backend with no session: every call refuses, so none
// runs the host's CLI with an environment that cannot reach it. It refuses
// every optional interface too, so a type assertion still finds them.
type unreachable struct{ agentctl.Backend }

func (u unreachable) Available() error { return u.refuse() }

func (u unreachable) RenameAgent(context.Context, string, string) error { return u.refuse() }

func (u unreachable) RenameWorkspace(context.Context, string, string) error { return u.refuse() }

func (u unreachable) Workspaces(context.Context) ([]agentctl.Workspace, error) {
	return nil, u.refuse()
}

func (u unreachable) Open(context.Context, string, string) (agentctl.Opened, []string, error) {
	return agentctl.Opened{}, nil, u.refuse()
}

func (u unreachable) Occupancy(context.Context, agentctl.Opened) (agentctl.Occupancy, error) {
	return agentctl.Busy, u.refuse()
}

func (u unreachable) StartAgent(
	context.Context, agentctl.Opened, string, string, []string, func(waited, limit time.Duration),
) error {
	return u.refuse()
}

func (u unreachable) Prompt(context.Context, string, string) error { return u.refuse() }

func (u unreachable) Screen(context.Context, string) (string, error) { return "", u.refuse() }

func (u unreachable) ScreenANSI(context.Context, string) (string, error) { return "", u.refuse() }

func (u unreachable) SendEnter(context.Context, string) error { return u.refuse() }

func (u unreachable) Focus(context.Context, string) error { return u.refuse() }

func (u unreachable) Close(context.Context, string) error { return u.refuse() }

func (u unreachable) Agents(context.Context) ([]agentctl.AgentInfo, error) {
	return nil, u.refuse()
}

func (u unreachable) ReportStatus(context.Context, string, agentctl.SlotStatus, string) error {
	return u.refuse()
}

func (u unreachable) OpenSidePane(context.Context, agentctl.SidePane) (string, error) {
	return "", u.refuse()
}

func (u unreachable) ResizePane(context.Context, string, string, float64) error { return u.refuse() }

func (u unreachable) PaneExists(context.Context, string) (bool, error) { return false, u.refuse() }

func (u unreachable) refuse() error { return noSessionError{agenthost.NotInside()} }

// noSessionError words ErrNoSession with the host's name. It unwraps to the
// host's own refusal, so every check for a process outside the host reads
// it, and the start/finish refusal still finds the install url.
type noSessionError struct{ host error }

func (e noSessionError) Error() string {
	host := hostOf(e.host)

	return "no " + host.Host + " session has registered with the daemon: run an " + edition.CLI() + " command inside " + host.Host
}

func (noSessionError) Is(target error) bool { return target == ErrNoSession }

func (e noSessionError) Unwrap() error { return e.host }

// hostOf is the NotInsideError in err's chain, else the host's own.
func hostOf(err error) *agentctl.NotInsideError {
	var host *agentctl.NotInsideError
	if errors.As(err, &host) || errors.As(agenthost.NotInside(), &host) {
		return host
	}

	return &agentctl.NotInsideError{}
}

// ReachableAgents is the backend answering from dir, or nil when this
// process cannot reach it.
func ReachableAgents(dir string) agentctl.Backend {
	b := Agents(dir)
	if b.Available() != nil {
		return nil
	}

	return b
}

// RequireAgents is the check start, forward, drive and finish make before
// anything else. They run inside the host and nowhere else, with no
// fallback by design.
func RequireAgents() error {
	err := Agents("").Available()
	if IsOutside(err) {
		return outsideError{err}
	}

	return err
}

// RequireAgentsIn is RequireAgents for a client whose environment is env,
// which the daemon checks for it; a nil env checks this process's own.
func RequireAgentsIn(env []string) error {
	if env == nil {
		return RequireAgents()
	}

	err := agenthost.New("", env).Available()
	if IsOutside(err) {
		return outsideError{err}
	}

	return err
}

// WithSession runs the agent calls made under ctx in env's session, for a
// daemon calling for one client of several.
func WithSession(ctx context.Context, env []string) context.Context {
	return agentctl.WithSession(ctx, env)
}

// ErrNotInside is the refusal of a process outside the host, which
// IsOutside reports.
var ErrNotInside = agentctl.ErrNotInside

// IsOutside reports err as the refusal of a process outside the host.
func IsOutside(err error) bool { return errors.Is(err, agentctl.ErrNotInside) }

// outsideError words the host's refusal for the commands that need it, and
// still unwraps to it.
type outsideError struct{ err error }

func (e outsideError) Error() string {
	host := hostOf(e.err)

	return edition.CLI() + " start, resume, forward and finish run inside a " + host.Host + " session: " +
		"open a pane there, or install it from " + host.Install
}

func (e outsideError) Unwrap() error { return e.err }
