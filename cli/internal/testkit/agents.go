package testkit

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/seam"
)

// MemAgents is an agent backend held in memory: what a backend other than
// Herdr sees of start and forward.
type MemAgents struct {
	Spaces  []agentctl.Workspace
	Started []string // agent names
	Args    map[string][]string
	Prompts map[string][]string
	Screens []string          // what Screen answers, in turn, the last one repeated
	Reads   int               // Screen calls
	Enters  []string          // agents SendEnter pressed Enter in
	Homes   map[string]string // each started agent's workspace id
	// Moves are the Focus and Close calls in order, as "focus <id>" and
	// "close <id>". SpacesErr fails Workspaces
	Moves     []string
	SpacesErr error
	// ANSI is what ScreenANSI answers under UseDraftAgents, in turn like
	// Screens. ANSIErr is its failure
	ANSI    []string
	ANSIErr error
}

func (m *MemAgents) Screen(context.Context, string) (string, error) {
	m.Reads++

	if len(m.Screens) == 0 {
		return "", nil
	}

	s := m.Screens[0]
	if len(m.Screens) > 1 {
		m.Screens = m.Screens[1:]
	}

	return s, nil
}

func (m *MemAgents) SendEnter(_ context.Context, name string) error {
	m.Enters = append(m.Enters, name)

	return nil
}

func (m *MemAgents) Name() string          { return "memory" }
func (m *MemAgents) Available() error      { return nil }
func (m *MemAgents) Here() agentctl.Place  { return agentctl.Place{Inside: true} }
func (m *MemAgents) EnvPrefixes() []string { return nil }

func (m *MemAgents) Focus(_ context.Context, id string) error {
	m.Moves = append(m.Moves, "focus "+id)

	return nil
}

func (m *MemAgents) Close(_ context.Context, id string) error {
	m.Moves = append(m.Moves, "close "+id)

	return nil
}

func (m *MemAgents) Workspaces(context.Context) ([]agentctl.Workspace, error) {
	if m.SpacesErr != nil {
		return nil, m.SpacesErr
	}

	return slices.Clone(m.Spaces), nil
}

func (m *MemAgents) Open(_ context.Context, path, label string) (agentctl.Opened, []string, error) {
	m.Spaces = append(m.Spaces, agentctl.Workspace{ID: "mem:" + label, Label: label, Path: path})

	return agentctl.Opened{ID: "mem:" + label, Slot: "slot"}, nil, nil
}

func (m *MemAgents) Occupancy(context.Context, agentctl.Opened) (agentctl.Occupancy, error) {
	return agentctl.Free, nil
}

func (m *MemAgents) StartAgent(
	_ context.Context,
	ws agentctl.Opened,
	name, _ string,
	args []string,
	_ func(waited, limit time.Duration),
) error {
	m.Started = append(m.Started, name)

	if m.Homes == nil {
		m.Homes = map[string]string{}
	}

	m.Homes[name] = ws.ID

	if m.Args == nil {
		m.Args = map[string][]string{}
	}

	m.Args[name] = args

	return nil
}

// MemListing is MemAgents with a listing of its agents, which a backend may
// lack: a discussion's hand-over finds the agent to rename through it.
type MemListing struct{ *MemAgents }

var _ agentctl.Lister = MemListing{}

func (m MemListing) Agents(context.Context) ([]agentctl.AgentInfo, error) {
	out := make([]agentctl.AgentInfo, 0, len(m.Started))
	for _, name := range m.Started {
		out = append(out, agentctl.AgentInfo{Name: name, Workspace: m.Homes[name]})
	}

	return out, nil
}

// UseListingAgents is UseAgents with a backend that lists its agents.
func UseListingAgents(t *testing.T) *MemAgents {
	t.Helper()

	m := &MemAgents{Prompts: map[string][]string{}}
	seam.Swap(t, &agents.Agents, func(string) agentctl.Backend { return MemListing{m} })

	return m
}

var _ agentctl.Renamer = (*MemAgents)(nil)

// RenameAgent renames a started agent, keeping its prompts under the new name.
func (m *MemAgents) RenameAgent(_ context.Context, name, to string) error {
	i := slices.Index(m.Started, name)
	if i < 0 {
		return agentctl.ErrAgentNotFound
	}

	m.Started[i] = to
	if home, ok := m.Homes[name]; ok {
		m.Homes[to] = home
		delete(m.Homes, name)
	}

	if p, ok := m.Prompts[name]; ok {
		m.Prompts[to] = p
		delete(m.Prompts, name)
	}

	return nil
}

func (m *MemAgents) RenameWorkspace(_ context.Context, id, label string) error {
	for i := range m.Spaces {
		if m.Spaces[i].ID == id {
			m.Spaces[i].Label = label

			return nil
		}
	}

	return fmt.Errorf("no workspace %s", id)
}

func (m *MemAgents) Prompt(_ context.Context, name, text string) error {
	if !slices.Contains(m.Started, name) {
		return agentctl.ErrAgentNotFound
	}

	m.Prompts[name] = append(m.Prompts[name], text)

	return nil
}

func UseAgents(t *testing.T) *MemAgents {
	t.Helper()

	m := &MemAgents{Prompts: map[string][]string{}}
	seam.Swap(t, &agents.Agents, func(string) agentctl.Backend { return m })

	return m
}

// MemDraftAgents is MemAgents that also reads its screen with styling,
// from ANSI in turn, the last one repeated: what the draft check reads.
type MemDraftAgents struct{ *MemAgents }

var _ agentctl.DraftReader = MemDraftAgents{}

func (m MemDraftAgents) ScreenANSI(context.Context, string) (string, error) {
	if m.ANSIErr != nil {
		return "", m.ANSIErr
	}

	if len(m.ANSI) == 0 {
		return "", nil
	}

	s := m.ANSI[0]
	if len(m.ANSI) > 1 {
		m.ANSI = m.ANSI[1:]
	}

	return s, nil
}

// UseDraftAgents is UseAgents with a backend the draft check can read.
func UseDraftAgents(t *testing.T) *MemAgents {
	t.Helper()

	m := &MemAgents{Prompts: map[string][]string{}}
	seam.Swap(t, &agents.Agents, func(string) agentctl.Backend { return MemDraftAgents{m} })

	return m
}

// MemHost is MemAgents whose agents sit in slots, as Herdr's do in panes.
// An agent with no name is listed under its slot. A release drops the
// slot's name when DropName is set, and the slot then hosts no agent for
// the next Gone listings, as Herdr's does until it detects the process.
type MemHost struct {
	*MemAgents

	Slots    map[string]string // slot to agent name, "" for none
	Homes    map[string]string // slot to workspace id
	DropName bool
	Gone     int
	Statuses []string // ReportStatus calls, as "<slot> blocked" and "<slot> released"
	// States and Sessions are what a listing says of each slot's agent
	States   map[string]agentctl.Status
	Sessions map[string]string

	gone int
}

var (
	_ agentctl.Lister         = (*MemHost)(nil)
	_ agentctl.StatusReporter = (*MemHost)(nil)
)

func (m *MemHost) Agents(context.Context) ([]agentctl.AgentInfo, error) {
	if m.gone > 0 {
		m.gone--

		return nil, nil
	}

	out := make([]agentctl.AgentInfo, 0, len(m.Slots))
	for _, slot := range slices.Sorted(maps.Keys(m.Slots)) {
		out = append(out, agentctl.AgentInfo{
			Name: cmp.Or(m.Slots[slot], slot), Slot: slot, Workspace: m.Homes[slot],
			Status: m.States[slot], Session: m.Sessions[slot],
		})
	}

	return out, nil
}

func (m *MemHost) ReportStatus(_ context.Context, slot string, s agentctl.SlotStatus, _ string) error {
	if s != agentctl.SlotReleased {
		m.Statuses = append(m.Statuses, slot+" blocked")

		return nil
	}

	m.Statuses = append(m.Statuses, slot+" released")

	if m.DropName {
		m.Slots[slot] = ""
		m.gone = m.Gone
	}

	return nil
}

func (m *MemHost) RenameAgent(_ context.Context, name, to string) error {
	slot := m.slotOf(name)
	if slot == "" {
		return agentctl.ErrAgentNotFound
	}

	m.Slots[slot] = to

	return nil
}

// Screen answers only for a name or a slot the host lists.
func (m *MemHost) Screen(ctx context.Context, name string) (string, error) {
	if m.slotOf(name) == "" {
		return "", agentctl.ErrAgentNotFound
	}

	return m.MemAgents.Screen(ctx, name)
}

func (m *MemHost) Prompt(_ context.Context, name, text string) error {
	if m.slotOf(name) == "" {
		return agentctl.ErrAgentNotFound
	}

	m.Prompts[name] = append(m.Prompts[name], text)

	return nil
}

// slotOf is the slot target names, by its agent's name or by itself, ""
// while the host lists no agent.
func (m *MemHost) slotOf(target string) string {
	if m.gone > 0 || target == "" {
		return ""
	}

	for slot, name := range m.Slots {
		if target == slot || target == name {
			return slot
		}
	}

	return ""
}

// UseHost is UseAgents with a backend that hosts its agents in slots.
func UseHost(t *testing.T) *MemHost {
	t.Helper()

	m := &MemHost{
		MemAgents: &MemAgents{Prompts: map[string][]string{}},
		Slots:     map[string]string{},
		Homes:     map[string]string{},
	}
	seam.Swap(t, &agents.Agents, func(string) agentctl.Backend { return m })

	return m
}
