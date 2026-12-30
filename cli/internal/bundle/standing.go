package bundle

import (
	"slices"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
)

// landingSlack is how much earlier than a request its base may be stamped as
// merged and still have taken it along. A host that sees the request's commits
// arrive with the base marks it merged a moment later.
const landingSlack = time.Minute

// A Standing is where a merged request's work is. HeldBy is the task, else
// the branch, whose own request has to land first. LandedOn is the branch
// it was delivered to. Both are "" where that is not known.
type Standing struct {
	HeldBy, LandedOn string
}

// Requests is what is read of the requests around a merged one. Owner is the
// task a branch belongs to, "" for a branch no task owns. Unread marks the
// branches whose requests could not be read.
type Requests struct {
	Default string
	All     []forge.PR
	Owner   func(branch string) string
	Unread  map[string]bool
}

// Standing says where merged request p is. Bases.Absorbed decides when a task
// is done, and differs in two cases. Here a base closed without a merge still
// holds what merged into it. A branch that landed and then opened another
// request takes nothing back.
func (r Requests) Standing(p forge.PR) Standing {
	s, _ := r.standing(p, map[int]bool{})

	return s
}

// standing is Standing, false when a branch on the way was not read.
func (r Requests) standing(p forge.PR, seen map[int]bool) (Standing, bool) {
	if p.Status != forge.Merged || r.Default == "" || p.Base == "" || seen[p.Number] {
		return Standing{}, true
	}

	if p.Base == r.Default {
		return Standing{LandedOn: r.Default}, true
	}

	seen[p.Number] = true
	known := !r.Unread[p.Base]

	for _, next := range r.All {
		// a branch can merge more than once, and only a later merge took p along
		if next.Head != p.Base || next.Status != forge.Merged || next.MergedAt.Before(p.MergedAt.Add(-landingSlack)) {
			continue
		}

		s, read := r.standing(next, seen)
		if s.LandedOn != "" {
			return s, true
		}

		known = known && read
	}

	if !known {
		return Standing{}, false
	}

	if r.Owner != nil {
		if id := r.Owner(p.Base); id != "" {
			return Standing{HeldBy: id}, true
		}
	}

	if slices.ContainsFunc(r.All, func(o forge.PR) bool { return o.Head == p.Base && o.Status == forge.Open }) {
		return Standing{HeldBy: p.Base}, true
	}

	// a branch no task owns, such as a release branch, delivers what merged into it
	return Standing{LandedOn: p.Base}, true
}
