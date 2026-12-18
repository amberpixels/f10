package deliver

import (
	"context"
	"path/filepath"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/launch"
)

// PaneSink prompts an idle agent pane: the batch's starting pane first, then
// the first free agent on the project's main worktree. It never prompts a
// pane mid-turn or one with a draft in its input box.
type PaneSink struct {
	// Host is the agent host as the daemon reaches it now. An error means it
	// cannot be reached this pass.
	Host func() (Host, error)
}

// Route waits for the starting pane while it is listed and busy, up to
// PaneWait past the event, then falls back to the main worktree's agents.
func (p PaneSink) Route(ctx context.Context, d *Delivery, now time.Time) (Route, error) {
	expired := now.Sub(d.At) >= PaneWait

	h, err := p.Host()
	if err == nil {
		var list []agentctl.AgentInfo
		if list, err = h.Agents(ctx); err == nil {
			var wss []agentctl.Workspace
			if wss, err = h.Workspaces(ctx); err == nil {
				return p.route(ctx, h, d, list, wss, expired), nil
			}
		}
	}

	// a host out of reach for the whole wait drops it: the daemon must not
	// stay up for a session that is gone
	if expired {
		return Route{}, nil
	}

	return Route{}, err
}

// Send prompts target with the delivery's framed text.
func (p PaneSink) Send(ctx context.Context, target string, d Delivery) error {
	h, err := p.Host()
	if err != nil {
		return err
	}

	return h.Prompt(ctx, target, d.Text)
}

func (p PaneSink) route(
	ctx context.Context, h Host, d *Delivery, list []agentctl.AgentInfo, wss []agentctl.Workspace, expired bool,
) Route {
	// a batch with no starting pane was followed in its own shell, or
	// recorded before panes were: nobody asked for it to be reported
	rec, err := drivestore.Read(d.Root, d.Batch)
	if err != nil || rec.Pane == "" {
		return Route{}
	}

	pane := rec.Pane

	usable := func(a agentctl.AgentInfo) bool { return d.Failed[a.Name] < maxFails }

	for _, a := range list {
		if a.Slot != pane || !usable(a) {
			continue
		}

		if free(ctx, h, a) {
			return Route{Target: a.Name}
		}

		if !expired {
			return Route{Wait: true}
		}
	}

	// the main worktree's agents, in the host's workspace order
	for _, ws := range wss {
		if !samePath(ws.Path, d.Main) {
			continue
		}

		for _, a := range list {
			if a.Workspace == ws.ID && a.Slot != pane && usable(a) && free(ctx, h, a) {
				return Route{Target: a.Name}
			}
		}
	}

	return Route{}
}

// free is an agent between turns with an empty input box. Any other status
// is busy, such as one blocked on a questionnaire or a permission dialog. So
// is a screen with no box, or one it cannot read, because a blind prompt
// would land in the dialog or the draft.
func free(ctx context.Context, h Host, a agentctl.AgentInfo) bool {
	if a.Status != agentctl.StatusIdle && a.Status != agentctl.StatusDone {
		return false
	}

	r, ok := h.(agentctl.DraftReader)
	if !ok {
		return true
	}

	screen, err := r.ScreenANSI(ctx, a.Name)
	if err != nil {
		return false
	}

	draft, box := launch.InputDraft(screen)

	return box && draft == ""
}

// samePath compares two checkouts as the host and f10 may each spell them.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}

	return clean(a) == clean(b)
}

func clean(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}

	return filepath.Clean(p)
}
