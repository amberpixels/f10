package agents_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// In the daemon, no registered session means Herdr is unreachable, never
// reached through the environment the daemon was spawned with.
func TestNoRegisteredSessionRefusesHerdr(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	seam.Swap(t, &agents.SessionEnv, func() []string { return nil })

	b := agents.Agents("")
	if err := b.Available(); !agents.IsOutside(err) {
		t.Errorf("Available with no session = %v, want the outside-Herdr refusal", err)
	}

	// a call that skips Available refuses the same way instead of running herdr
	if err := b.Prompt(t.Context(), "gh-1", "hi"); !errors.Is(err, agents.ErrNoSession) || !agents.IsOutside(err) {
		t.Errorf("Prompt with no session = %v, want ErrNoSession", err)
	}
}

// The daemon's refusal with no session keeps the host's name and install
// url, which it finds through the host's own refusal it wraps.
func TestNoRegisteredSessionKeepsTheOutsideText(t *testing.T) {
	seam.Swap(t, &agents.SessionEnv, func() []string { return nil })

	const want = "f10 start, resume, forward and finish run inside a Herdr session: " +
		"open a pane there, or install it from https://herdr.dev"
	if err := agents.RequireAgents(); err == nil || err.Error() != want {
		t.Errorf("RequireAgents with no session = %v, want %q", err, want)
	}

	const noSession = "no Herdr session has registered with the daemon: run an f10 command inside Herdr"
	if err := agents.Agents("").Available(); err.Error() != noSession {
		t.Errorf("Available with no session = %q, want %q", err, noSession)
	}
}

// The daemon's refusing backend offers every optional interface the host's
// does, so a type assertion on it refuses instead of finding nothing.
func TestUnreachableRefusesEveryOptionalInterface(t *testing.T) {
	host := agenthost.New("", nil)
	seam.Swap(t, &agents.SessionEnv, func() []string { return nil })
	refusing := agents.Agents("")

	for name, has := range map[string]func(agentctl.Backend) bool{
		"Lister":         func(b agentctl.Backend) bool { _, ok := b.(agentctl.Lister); return ok },
		"Renamer":        func(b agentctl.Backend) bool { _, ok := b.(agentctl.Renamer); return ok },
		"StatusReporter": func(b agentctl.Backend) bool { _, ok := b.(agentctl.StatusReporter); return ok },
		"SidePanes":      func(b agentctl.Backend) bool { _, ok := b.(agentctl.SidePanes); return ok },
	} {
		if has(host) && !has(refusing) {
			t.Errorf("the host's backend is a %s and the no-session one is not", name)
		}
	}
}

// Leaving a workspace moves the user only when they are looking at it. A
// listing that fails moves nobody, because a wrong jump is worse than none.
func TestLeaveWorkspaceFocusesOnlyFromTheFocusedWorkspace(t *testing.T) {
	for name, tc := range map[string]struct {
		focused   string
		land      string
		spacesErr error
		want      []string
	}{
		"watching the closing workspace": {focused: "ws:9", land: "ws:1", want: []string{"focus ws:1"}},
		"looking elsewhere":              {focused: "ws:4", land: "ws:1"},
		"already on the landing one":     {focused: "ws:1", land: "ws:1"},
		"nowhere to land":                {focused: "ws:9"},
		"the listing fails":              {focused: "ws:9", land: "ws:1", spacesErr: errors.New("no host")},
	} {
		t.Run(name, func(t *testing.T) {
			m := &testkit.MemAgents{SpacesErr: tc.spacesErr}
			for _, id := range []string{"ws:1", "ws:4", "ws:9"} {
				m.Spaces = append(m.Spaces, agentctl.Workspace{ID: id, Focused: id == tc.focused})
			}

			if err := agents.LeaveWorkspace(t.Context(), m, "ws:9", tc.land); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(m.Moves, tc.want) {
				t.Errorf("moves = %v, want %v", m.Moves, tc.want)
			}
		})
	}
}
