package deliver

import (
	"context"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/launch"
)

// PaneSink prompts the batch's starting pane under reports: pane, and no
// other pane ever. It never prompts a pane mid-turn or one with a draft in
// its input box.
type PaneSink struct {
	// Host is the agent host as the daemon reaches it now. An error means it
	// cannot be reached this pass.
	Host func() (Host, error)
}

// Route waits for the starting pane while it is listed and busy, up to
// PaneWait past the event. A pane that is gone has no target.
func (p PaneSink) Route(ctx context.Context, d *Delivery, now time.Time) (Route, error) {
	expired := now.Sub(d.At) >= PaneWait

	h, err := p.Host()
	if err == nil {
		var list []agentctl.AgentInfo
		if list, err = h.Agents(ctx); err == nil {
			return p.route(ctx, h, d, list, expired), nil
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

func (p PaneSink) route(ctx context.Context, h Host, d *Delivery, list []agentctl.AgentInfo, expired bool) Route {
	// read again here, so a delivery kept from before the setting changed,
	// or from a release that always prompted, types nothing
	rec, err := drivestore.Read(d.Root, d.Batch)
	if err != nil || rec.Pane == "" || rec.Reports != facts.ReportsPane {
		return Route{}
	}

	for _, a := range list {
		if a.Slot != rec.Pane || d.Failed[a.Name] >= maxFails {
			continue
		}

		if free(ctx, h, a) {
			return Route{Target: a.Name}
		}

		if !expired {
			return Route{Wait: true}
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
