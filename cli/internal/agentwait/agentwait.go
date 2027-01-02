// Package agentwait tells which agents wait for a person in their own pane,
// such as at a permission prompt. It reads the agent host's word and the
// dialogs the hooks recorded, by one rule for the agents list and the board.
package agentwait

import (
	"context"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/state"
)

// A Wait is what an agent waits for in its pane. Kind is a state.Wait
// reason, "" where only the host knows that it waits, and Tool is the one a
// permission is for.
type Wait struct {
	Kind string
	Tool string
}

// Recorded is the dialog the hooks hold open for a session. Esc closes a
// dialog with no hook, so a record alone is no proof that one is open.
func Recorded(stateDir, session string) (Wait, bool) {
	if stateDir == "" || session == "" {
		return Wait{}, false
	}

	w, open := state.OpenWait(stateDir, session)
	if !open || w.TurnEnded() {
		return Wait{}, false
	}

	return Wait{Kind: w.Reason, Tool: w.Tool}, true
}

// Waits is what each listed agent waits for, by its slot. An agent that
// waits for nothing is left out. One whose question is in the inbox is
// here too, because f10 shows it blocked in its pane: the caller that knows
// the inbox reads that first.
func (l *Listing) Waits(ctx context.Context, stateDir string) map[string]Wait {
	out := map[string]Wait{}

	for _, a := range l.Agents {
		if w, ok := l.waitOf(ctx, stateDir, a); ok {
			out[a.Slot] = w
		}
	}

	return out
}

func (l *Listing) waitOf(ctx context.Context, stateDir string, a agentctl.AgentInfo) (Wait, bool) {
	// an approved command keeps its record until it ends
	if a.Status == agentctl.StatusWorking {
		return Wait{}, false
	}

	w, recorded := l.recorded(stateDir, a)
	if a.Status == agentctl.StatusBlocked || !recorded {
		return w, a.Status == agentctl.StatusBlocked
	}

	box, err := l.box(ctx, a)

	// an input box is where a dialog closed with Esc leaves the agent
	return w, err != nil || !box
}

// recorded is the dialog on record for a. An agent the host names no session
// of is found by its checkout, and only where no other agent could be meant.
func (l *Listing) recorded(stateDir string, a agentctl.AgentInfo) (Wait, bool) {
	if a.Session != "" {
		return Recorded(stateDir, a.Session)
	}

	path := l.pathOf(a.Workspace)
	if path == "" || stateDir == "" {
		return Wait{}, false
	}

	for _, b := range l.Agents {
		if b.Slot != a.Slot && gitx.SamePath(l.pathOf(b.Workspace), path) {
			return Wait{}, false
		}
	}

	runs, err := state.List(stateDir, time.Now(), state.TTL())
	if err != nil {
		return Wait{}, false
	}

	for _, r := range runs {
		if r.Root == "" || !gitx.SamePath(r.Root, path) {
			continue
		}

		if w, ok := Recorded(stateDir, r.Session); ok {
			return w, true
		}
	}

	return Wait{}, false
}

func (l *Listing) pathOf(workspace string) string {
	for _, w := range l.Workspaces {
		if w.ID == workspace {
			return w.Path
		}
	}

	return ""
}

// InputBox is the text in the input box on a Claude screen: what stands
// between its last two horizontal rules. A dialog or a menu replaces the box
// while it is open.
func InputBox(screen string) (string, bool) {
	lines := strings.Split(screen, "\n")

	var rules []int

	for i, l := range lines {
		if IsRule(l) {
			rules = append(rules, i)
		}
	}

	if len(rules) < 2 {
		return "", false
	}

	top, bottom := rules[len(rules)-2], rules[len(rules)-1]

	return strings.Join(lines[top+1:bottom], "\n"), true
}

// IsRule reports a horizontal rule, as Claude draws it around its input box.
func IsRule(line string) bool {
	l := strings.TrimSpace(line)

	return len([]rune(l)) >= 10 && strings.Trim(l, "─") == ""
}
