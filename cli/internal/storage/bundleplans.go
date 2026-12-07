package storage

import (
	"os"
	"strings"
)

// BundlePlans is the plans a bundle ships and the members that have none,
// each in member order. Members planned one by one keep a plan each, so the
// lead's file covers the riders only when its header carries a Bundle: line.
type BundlePlans struct {
	Plans     []string // member ids whose plan ships
	Unplanned []string // member ids still to plan
}

// Planned reports a bundle with every member's work in some plan.
func (b BundlePlans) Planned() bool { return len(b.Plans) > 0 && len(b.Unplanned) == 0 }

// Several reports a bundle planned member by member: more than one plan, or
// a member left to plan beside another member's own plan.
func (b BundlePlans) Several() bool {
	return len(b.Plans) > 1 || len(b.Plans) > 0 && len(b.Unplanned) > 0
}

// BundlePlans reads the members' live plans. A lead plan with Bundle: is the
// bundle's one plan; otherwise each member's own plan counts, the riders'
// too when the lead has none, so no member's planning is dropped.
func (r Root) BundlePlans(members []string) BundlePlans {
	if len(members) == 0 {
		return BundlePlans{}
	}

	if lead := members[0]; r.PlanLive(lead) && coversRiders(r.Plan(lead)) {
		return BundlePlans{Plans: []string{lead}}
	}

	var out BundlePlans

	for _, id := range members {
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
