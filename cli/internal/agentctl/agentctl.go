// Package agentctl is what start, drive, finish and forward ask of whatever
// hosts a task's agent. Herdr is the first backend; a backend owns its own
// layout (panes, sessions), so none of it shows here.
package agentctl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// ErrAgentNotFound matches, under errors.Is, a backend's answer that no live
// agent goes by that name.
var ErrAgentNotFound = errors.New("agent not found")

// ErrAgentNotReady matches a backend's answer that the agent cannot take a
// prompt yet: one just started, or one no longer running.
var ErrAgentNotReady = errors.New("agent not ready")

// A Status is a workspace's agent as the backend reports it; the constants
// are the values f10 acts on, and any other word passes through for a
// reader to show.
type Status string

const (
	StatusWorking Status = "working"
	StatusIdle    Status = "idle"
	StatusDone    Status = "done" // idle since a turn nobody has looked at yet
	// StatusBlocked waits for a person in its pane: at a dialog the host
	// sees, or on an ask f10 reported there
	StatusBlocked Status = "blocked"
)

// A Workspace is one as a listing reports it; Path is "" with no checkout.
type Workspace struct {
	ID      string
	Label   string
	Path    string
	Focused bool
	Status  Status
}

// AgentInfo is one running agent as a listing reports it. Name addresses
// it in every other call; a backend without names gives its slot instead.
type AgentInfo struct {
	Name      string
	Workspace string
	Slot      string
	Kind      string
	Status    Status
	// Session is the agent program's own session id, "" where the host names none
	Session string
}

// A Lister is a backend that lists its running agents.
type Lister interface {
	Agents(ctx context.Context) ([]AgentInfo, error)
}

// Sessioned is a backend whose listings can be shared: SessionKey names the
// host session ctx's calls reach.
type Sessioned interface {
	SessionKey(ctx context.Context) string
}

// Opened is the workspace a checkout was opened or adopted in, and the
// slot its agent runs in: an id only the backend reads (Herdr: a pane).
type Opened struct {
	ID          string
	Slot        string
	AlreadyOpen bool // the backend was showing this checkout before the call
}

// An Occupancy is what holds a workspace's agent slot.
type Occupancy int

const (
	AgentPresent Occupancy = iota // an agent runs there, whatever its name
	Free                          // nothing runs there: an agent can start
	Busy                          // something other than an agent runs there
)

// A Backend hosts task agents. Every method answers from the directory the
// backend was made for.
type Backend interface {
	// Name names the backend in messages.
	Name() string
	// Available is nil when this process can reach the backend, else the
	// refusal to print.
	Available() error
	// Here is where the backend's environment runs inside the host.
	Here() Place
	// EnvPrefixes are the variable prefixes the host's CLI reads to find
	// its session, which a drive passes through.
	EnvPrefixes() []string
	// Workspaces lists every workspace the backend shows.
	Workspaces(ctx context.Context) ([]Workspace, error)
	// Open opens a workspace labelled label on the checkout at path, or
	// adopts one already showing it; notes name what it left alone.
	Open(ctx context.Context, path, label string) (Opened, []string, error)
	// Occupancy says what holds ws's agent slot.
	Occupancy(ctx context.Context, ws Opened) (Occupancy, error)
	// StartAgent launches an agent of kind under name in ws's slot, with
	// args on its command line. While it waits for the slot, waiting (when
	// not nil) hears how long it has waited and the most it will.
	StartAgent(
		ctx context.Context,
		ws Opened,
		name, kind string,
		args []string,
		waiting func(waited, limit time.Duration),
	) error
	// Prompt submits text to the named agent and returns once submitted.
	Prompt(ctx context.Context, name, text string) error
	// Screen is the named agent's visible screen as text.
	Screen(ctx context.Context, name string) (string, error)
	// SendEnter presses Enter alone in the named agent's terminal.
	SendEnter(ctx context.Context, name string) error
	// Focus brings the workspace to the front.
	Focus(ctx context.Context, id string) error
	// Close closes the workspace and whatever agent ran in it.
	Close(ctx context.Context, id string) error
}

// A DraftReader reads the named agent's screen with its styling, which is
// what tells a user's draft from a dimmed suggestion in the input box.
type DraftReader interface {
	ScreenANSI(ctx context.Context, name string) (string, error)
}

// A Notifier shows the user a notification of the host's own, outside every
// agent's conversation.
type Notifier interface {
	Notify(ctx context.Context, title, body string) error
}

// A Renamer renames a live agent and a workspace's label, so a discussion's
// agent can take the name of the task it hands over to.
type Renamer interface {
	RenameAgent(ctx context.Context, name, to string) error
	RenameWorkspace(ctx context.Context, id, label string) error
}

// AgentName cuts the bare name to leave room for a short hash of the
// worktree path: Herdr's live agent names share one namespace across every
// project, capped at 32 characters, and the same id in two checkouts must
// not collide.
func AgentName(id, suffix, path string) string {
	sum := sha256.Sum256([]byte(path))
	base := BareAgentName(id, suffix)

	return base[:min(len(base), 25)] + "-" + hex.EncodeToString(sum[:3])
}

// BareAgentName takes the suffix so two attempts on one task can both run;
// an agent started before names carried the path hash still answers to it.
func BareAgentName(id, suffix string) string {
	name := strings.ToLower(id)
	if suffix != "" {
		name += "-" + strings.ToLower(suffix)
	}

	return name
}
