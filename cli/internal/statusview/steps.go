package statusview

import (
	"slices"

	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/state"
)

// A flowStep is one entry of the run's whole flow: the plan and the finish
// too, and each entry once every time the flow names it. The gates fold
// those, so a list with a count is read here.
type flowStep struct {
	Step  string `json:"step"`
	Name  string `json:"name"`
	State string `json:"state"`
	Doing string `json:"doing,omitempty"` // what goes on, on a running step
}

// flowSteps is where each entry of the road stands.
func flowSteps(in gateInput, gates []gate) []flowStep {
	road := in.Road

	switch {
	case in.Run == nil || len(in.Run.Pipeline) == 0 && len(in.Run.Road) == 0:
	case len(in.Run.Road) > 0:
		road = in.Run.RoadFlow()
	default:
		road = around(in.Run.Entries(), road)
	}

	if len(road) == 0 {
		return nil
	}

	out := make([]flowStep, len(road))
	for i, e := range road {
		out[i] = flowStep{Step: e.String(), Name: road.WordsAt(i).Name, State: gateUpcoming}
	}

	first, last := 0, len(road)

	if road.Plans() {
		first, out[0].State = 1, in.planState()
	}

	if road.Finishes() {
		last--
		out[last].State = in.finishState()
	}

	// the road's own entries, since a run with no record of them has the same
	own := in
	own.Finishes, own.Pipeline = false, road.Ship()

	states := own.stepStates(road.Ship())
	for i, s := range states {
		out[first+i].State = s
	}

	refine(out[first:last], road, first, states, gates)

	for i := range out {
		if out[i].State != gateRunning {
			continue
		}

		out[i].Doing = road.WordsAt(i).Doing
		// a part of an entry, such as the fixes of a review, has words of its own
		if in.Run != nil && i < last && in.Run.Running() && in.Run.Words().Doing != "" && in.current(i, road) {
			out[i].Doing = in.Run.Words().Doing
		}
	}

	return out
}

// around is ship's own entries with the plan and the finish road has, for a
// run that recorded no road.
func around(ship, road flow.Flow) flow.Flow {
	out := slices.Clone(ship)
	if road.Plans() {
		out = append(flow.Flow{road[0]}, out...)
	}

	if road.Finishes() {
		out = append(out, road[len(road)-1])
	}

	return out
}

// current reports the entry the run itself stands at.
func (in gateInput) current(i int, road flow.Flow) bool {
	if at, _ := in.Run.Place(); at > 0 {
		return at == i+1
	}

	return road[i].String() == in.Run.Leaf || road[i].Step == "plan" && in.Run.Plan == gateRunning
}

// planState is the plan phase as a step: a plan an earlier run wrote is done.
func (in gateInput) planState() string {
	r := in.Run
	if r == nil {
		return gateUpcoming
	}

	switch r.Plan {
	case "prior":
		return gateDone
	case "", state.Upcoming:
		if r.Ship != "" && r.Ship != state.Upcoming {
			return gateDone
		}

		return gateUpcoming
	}

	return r.Plan
}

// finishState is the batch's finish, which no claim of ship's tells.
func (in gateInput) finishState() string {
	if in.Driven == "finish" {
		return gateDone
	}

	return in.finishGate(gateUpcoming).State
}

// refine lays what only the gates know on the entries: findings left open,
// and a review or a judge somebody ran by hand. It never touches the entry
// ship is at, whose state is the run's own.
func refine(out []flowStep, road flow.Flow, first int, states []string, gates []gate) {
	at := slices.IndexFunc(states, func(s string) bool {
		return s == gateRunning || s == gateWaiting || state.Stopped(s)
	})

	for _, g := range gates {
		if g.Step != "review" && g.Step != "judge" || g.State == GateOff {
			continue
		}

		// the last one passed, else the first to come
		target := -1

		for i := range out {
			e := road[first+i]
			if e.Step != g.Step || g.Step == "judge" && road.JudgeKind(first+i) != g.Judged {
				continue
			}

			if target < 0 || states[i] == gateDone {
				target = i
			}
		}

		if target < 0 || target == at {
			continue
		}

		switch s := g.joined(); s {
		case gateDone, gateSettled:
			// a file from an earlier round passes no entry ship still comes to
			if at < 0 && states[target] == gateUpcoming {
				out[target].State = gateDone
			}
		case gateRunning:
			// ship is at one place, so a gate's running is somebody's own run
			if at < 0 {
				out[target].State = s
			}
		case gateUpcoming:
		default:
			out[target].State = s
		}
	}
}

// joined is a gate's state, a review's from its two halves, the most telling
// first.
func (g gate) joined() string {
	if g.Local == nil && g.Remote == nil {
		return g.State
	}

	var halves []string

	for _, h := range []*reviewHalf{g.Local, g.Remote} {
		if h != nil {
			halves = append(halves, h.State)
		}
	}

	for _, s := range []string{
		gateRunning, "failed", "partial", "blocked", gateOpen, gateQueued, gateWaiting, gateUnknown, gateUpcoming,
	} {
		if slices.Contains(halves, s) {
			return s
		}
	}

	return gateDone
}
