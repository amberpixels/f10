package agentctl

import (
	"context"
	"errors"
)

// A Place is where a process runs inside the host. Each field is read on
// its own: an ask records its slot even from a process not marked inside.
type Place struct {
	Inside    bool
	Workspace string
	Slot      string
}

// ErrNotInside matches, under errors.Is, every host's refusal of a process
// that does not run inside it.
var ErrNotInside = errors.New("not inside an agent host")

// NotInsideError is a host's refusal of a process outside it, naming the
// host and where to install it, so callers can word it for their users.
type NotInsideError struct {
	Host    string
	Install string // a url
}

func (e *NotInsideError) Error() string { return "not inside a " + e.Host + " session" }

func (*NotInsideError) Is(target error) bool { return target == ErrNotInside }

// A SlotStatus is what a host shows on an agent's slot for f10.
type SlotStatus int

const (
	SlotBlocked  SlotStatus = iota // waiting on an ask
	SlotReleased                   // back to the host's own detection
)

// A StatusReporter is a backend that can show a slot's agent blocked on an
// ask. A host without it loses only that badge.
type StatusReporter interface {
	ReportStatus(ctx context.Context, slot string, s SlotStatus, message string) error
}

// A SidePane says where a plugin pane opens. With Target set it opens as a
// split beside that slot, on Direction's side ("right" or "down"),
// otherwise where the plugin's manifest places it. An empty Target is how a
// caller asks for the manifest's popup.
type SidePane struct {
	Plugin, Entrypoint string
	Target, Direction  string
	Env                []string // KEY=VALUE for the pane's command
}

// A PaneChecker is a backend that can tell whether a pane it opened is
// still there.
type PaneChecker interface {
	// PaneExists reports whether the host still has the pane.
	PaneExists(ctx context.Context, pane string) (bool, error)
}

// SidePanes is a backend that opens plugin panes beside an agent.
type SidePanes interface {
	PaneChecker
	// OpenSidePane opens p in the backend's directory and returns its id.
	OpenSidePane(ctx context.Context, p SidePane) (string, error)
	// ResizePane moves the border of the split nearest pane toward direction.
	ResizePane(ctx context.Context, pane, direction string, amount float64) error
}

// A CommandPane is a shell pane split beside Target on Direction's side
// ("right" or "down"), in Dir, named Label, with Line typed into its shell.
// A line, not an argv, so the pane stays a usable shell once it ends.
type CommandPane struct {
	Label, Target, Direction, Dir, Line string
}

// A PaneRef names a pane and the terminal it held when f10 opened it. Pane
// ids are reused once a pane closes; the terminal id never is.
type PaneRef struct {
	ID       string `json:"id"`
	Terminal string `json:"terminal"`
}

// CommandPanes is a backend that runs commands in plain panes beside an
// agent. A host without it leaves callers to run the command in place.
type CommandPanes interface {
	// RunPane opens p without taking focus, types its line once the shell
	// is ready, and returns the pane.
	RunPane(ctx context.Context, p CommandPane) (PaneRef, error)
	// PaneTerminal is the terminal pane holds now, "" once it is gone.
	PaneTerminal(ctx context.Context, pane string) (string, error)
	// ReadPane is the pane's last lines of output, as plain unwrapped text.
	ReadPane(ctx context.Context, pane string, lines int) (string, error)
	// ClosePane closes the pane and whatever runs in it.
	ClosePane(ctx context.Context, pane string) error
}

// sessionKey carries the session WithSession gives a context.
type sessionKey struct{}

// WithSession runs the host calls made under ctx in env's session, and no
// other command: git and the forge CLIs keep the process's environment.
func WithSession(ctx context.Context, env []string) context.Context {
	if len(env) == 0 {
		return ctx
	}

	return context.WithValue(ctx, sessionKey{}, env)
}

// SessionOf is the session WithSession put on ctx, or nil.
func SessionOf(ctx context.Context) []string {
	env, _ := ctx.Value(sessionKey{}).([]string)

	return env
}
