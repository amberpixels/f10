package bundle

import (
	"context"
	"strings"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// A SignOff is one person's acceptance of a task's work: who has to give
// it, and whether they did.
type SignOff struct {
	Who   string    `json:"who"`
	Given bool      `json:"given,omitempty"`
	By    string    `json:"by,omitempty"` // who recorded it
	At    time.Time `json:"at,omitzero"`
}

// Owed reports a sign-off somebody still has to give.
func (s *SignOff) Owed() bool { return s != nil && s.Who != "" && !s.Given }

// Key is a task id as the sign-offs are keyed.
func Key(task string) string { return strings.ToUpper(strings.TrimSpace(task)) }

// SignOffs folds task_signoff rows, oldest first, into each task's
// sign-off, by Key. The last row of each sort wins: naming nobody drops the
// sign-off, naming another person leaves it owed again, and a word on a
// task nobody has to accept is not kept.
func SignOffs(events []ledger.Event) map[string]SignOff {
	out := map[string]SignOff{}

	for _, e := range events {
		if e.Kind != ledger.TaskSignoff {
			continue
		}

		p, err := ledger.Decode[*ledger.TaskSignoffPayload](e)
		if err != nil || p.GetTask() == "" {
			continue
		}

		k := Key(p.GetTask())
		s, held := out[k]

		switch c := p.GetChange().(type) {
		case *f10v1.TaskSignoff_Needs:
			who := strings.TrimSpace(c.Needs)

			switch {
			case who == "":
				delete(out, k)
			case strings.EqualFold(s.Who, who):
			default:
				out[k] = SignOff{Who: who}
			}
		case *f10v1.TaskSignoff_Given:
			if !held {
				continue
			}

			s.Given, s.By, s.At = c.Given, p.GetBy(), e.At
			if !s.Given {
				s.By, s.At = "", time.Time{}
			}

			out[k] = s
		}
	}

	return out
}

// Needs is the row naming who has to accept task, "" for nobody.
func Needs(task, who, by string) (ledger.Event, error) {
	return signoff(&ledger.TaskSignoffPayload{
		Task: task, By: by, Change: &f10v1.TaskSignoff_Needs{Needs: strings.TrimSpace(who)},
	})
}

// Given is the row saying task was accepted, or that the acceptance is withdrawn.
func Given(task string, given bool, by string) (ledger.Event, error) {
	return signoff(&ledger.TaskSignoffPayload{Task: task, By: by, Change: &f10v1.TaskSignoff_Given{Given: given}})
}

func signoff(p *ledger.TaskSignoffPayload) (ledger.Event, error) {
	e, err := ledger.NewEvent(ledger.TaskSignoff, p)
	if err != nil {
		return ledger.Event{}, err
	}

	e.Task, e.Source = p.GetTask(), ledger.Observed

	return e, nil
}

// ReadSignOffs is the project's sign-offs as the ledger at path holds them.
func ReadSignOffs(ctx context.Context, path, project string) (map[string]SignOff, error) {
	events, err := ledger.ReadEvents(ctx, path, ledger.Filter{Project: project, Kind: ledger.TaskSignoff})
	if err != nil {
		return nil, err
	}

	return SignOffs(events), nil
}
