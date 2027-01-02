package agentwait

import (
	"cmp"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
)

// How long a listing is shared, and how long the host has to give one. A
// page reads the saved board several times at once, and a host that hangs
// must not hang the page. Variables so tests need not wait.
var (
	Fresh    = time.Second
	Deadline = 3 * time.Second
)

// ErrNoListing is no host to ask, or one that does not list its agents.
var ErrNoListing = errors.New("the agent host does not list its agents")

// A Listing is the host's workspaces and agents as read once. AgentsErr is
// why there are no agents in it, nil once they were read.
type Listing struct {
	Workspaces []agentctl.Workspace
	Agents     []agentctl.AgentInfo
	AgentsErr  error

	host agentctl.Backend

	mu    sync.Mutex
	boxes map[string]boxRead
}

type boxRead struct {
	box bool
	err error
}

// slot is one session's last listing. Its lock is held while the host is
// read, so callers at once share one read.
type slot struct {
	mu   sync.Mutex
	at   time.Time
	list *Listing
	err  error
}

var (
	slotsMu sync.Mutex
	slots   = map[string]*slot{}
)

// Forget drops every shared listing, so one test's host is not another's.
func Forget() {
	slotsMu.Lock()
	defer slotsMu.Unlock()

	clear(slots)
}

// List is the host's listing, at most Fresh old, a failed read included. A
// host that names no session of its own is read each time.
func List(ctx context.Context, b agentctl.Backend) (*Listing, error) {
	if b == nil {
		return nil, ErrNoListing
	}

	s, ok := b.(agentctl.Sessioned)
	if !ok {
		return read(ctx, b)
	}

	slotsMu.Lock()

	key := s.SessionKey(ctx)
	if slots[key] == nil {
		slots[key] = &slot{}
	}

	at := slots[key]
	slotsMu.Unlock()

	at.mu.Lock()
	defer at.mu.Unlock()

	if at.at.IsZero() || time.Since(at.at) >= Fresh {
		at.list, at.err = read(ctx, b)
		at.at = time.Now()
	}

	return at.list, at.err
}

// read asks the host. A caller that goes away does not end the read, since
// others may share it.
func read(ctx context.Context, b agentctl.Backend) (*Listing, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), Deadline)
	defer cancel()

	wss, err := b.Workspaces(ctx)
	if err != nil {
		return nil, err
	}

	l := &Listing{Workspaces: wss, AgentsErr: ErrNoListing, host: b, boxes: map[string]boxRead{}}
	if lister, ok := b.(agentctl.Lister); ok {
		l.Agents, l.AgentsErr = lister.Agents(ctx)
	}

	return l, nil
}

// box reports whether a's pane shows Claude's input box, its screen read
// once for a listing.
func (l *Listing) box(ctx context.Context, a agentctl.AgentInfo) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if r, ok := l.boxes[a.Slot]; ok {
		return r.box, r.err
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), Deadline)
	defer cancel()

	screen, err := l.host.Screen(ctx, cmp.Or(a.Name, a.Slot))

	r := boxRead{err: err}
	if err == nil {
		_, r.box = InputBox(screen)
	}

	l.boxes[a.Slot] = r

	return r.box, r.err
}
