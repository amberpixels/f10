package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
)

// A host can drop an agent's name when its blocked state is released. Its
// slot then hosts no agent until the host detects the process again, and
// these bound the wait for that.
var (
	NameWait = 5 * time.Second
	NamePoll = 200 * time.Millisecond
)

// Listed polls l's agents until seen accepts a listing or NameWait runs
// out, and returns the last listing with whether seen accepted it.
func Listed(
	ctx context.Context, l agentctl.Lister, seen func([]agentctl.AgentInfo) bool,
) ([]agentctl.AgentInfo, bool, error) {
	deadline := time.Now().Add(NameWait)

	for {
		list, err := l.Agents(ctx)
		if err != nil {
			return nil, false, err
		}

		if seen(list) {
			return list, true, nil
		}

		if !time.Now().Before(deadline) {
			return list, false, nil
		}

		timer := time.NewTimer(NamePoll)

		select {
		case <-ctx.Done():
			timer.Stop()

			return list, false, ctx.Err()
		case <-timer.C:
		}
	}
}

// Unnamed reports an agent the host lists by its slot, for want of a name.
func Unnamed(a agentctl.AgentInfo) bool { return a.Slot != "" && a.Name == a.Slot }

// RestoreName names the agent in slot again when the host lists it with no
// name, waiting for the slot to host an agent first. A backend that cannot
// list or rename its agents is left alone.
func RestoreName(ctx context.Context, b agentctl.Backend, slot, name string) error {
	l, lists := b.(agentctl.Lister)
	r, renames := b.(agentctl.Renamer)

	if !lists || !renames {
		return nil
	}

	var found agentctl.AgentInfo

	_, ok, err := Listed(ctx, l, func(list []agentctl.AgentInfo) bool {
		for _, a := range list {
			if a.Slot == slot {
				found = a

				return true
			}
		}

		return false
	})
	if err != nil {
		return err
	}

	if !ok {
		return fmt.Errorf("%s hosts no agent %s after its release", slot, NameWait)
	}

	if !Unnamed(found) {
		return nil
	}

	return r.RenameAgent(ctx, slot, name)
}
