package storage

import (
	"os"
	"strings"
)

// BundlePlans is the plans a bundle ships, lead first, and the riders that
// have none. Members planned one by one keep a plan each, so the lead's file
// covers the riders only when its header carries a Bundle: line.
type BundlePlans struct {
	Plans     []string // member ids whose plan ships
	Unplanned []string // member ids still to plan
}

// Planned reports a bundle with every member's work in some plan.
func (b BundlePlans) Planned() bool { return len(b.Plans) > 0 && len(b.Unplanned) == 0 }

// Several reports a bundle whose plans are more than the lead's, or that has
// a rider left to plan beside a lead's own plan.
func (b BundlePlans) Several() bool {
	return len(b.Plans) > 1 || len(b.Plans) > 0 && len(b.Unplanned) > 0
}

// BundlePlans reads the members' live plans. With no lead plan the bundle is
// unplanned as a whole, as a task alone is.
func (r Root) BundlePlans(members []string) BundlePlans {
	if len(members) == 0 {
		return BundlePlans{}
	}

	lead := members[0]
	if !r.PlanLive(lead) {
		return BundlePlans{Unplanned: members}
	}

	out := BundlePlans{Plans: []string{lead}}
	if len(members) == 1 || coversRiders(r.Plan(lead)) {
		return out
	}

	for _, id := range members[1:] {
		if r.PlanLive(id) {
			out.Plans = append(out.Plans, id)
		} else {
			out.Unplanned = append(out.Unplanned, id)
		}
	}

	return out
}

// coversRiders reports a Bundle: line among the header lines, which come
// before the plan's first section. An unreadable plan covers nothing.
func coversRiders(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}

	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "## ") {
			return false
		}

		if strings.HasPrefix(line, "Bundle:") {
			return true
		}
	}

	return false
}
