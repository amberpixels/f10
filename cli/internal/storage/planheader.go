package storage

import (
	"os"
	"strings"
)

// A PlanHeader is what a saved plan's header lines say.
type PlanHeader struct {
	Kind  string   // the Kind line's word in lower case, "" for a plan with none
	Areas []string // the Areas: line's entries
	Small bool     // Design: small, or Size: small in a plan from before that line
}

// ReadPlanHeader reads the plan at path. The header lines come before the
// first `## ` section, so a `Kind:` a stage or a quote writes in the body is
// never read as the plan's own.
func ReadPlanHeader(path string) (PlanHeader, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return PlanHeader{}, err
	}

	var h PlanHeader

	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}

		if v, ok := strings.CutPrefix(line, "Kind:"); ok {
			if words := strings.Fields(v); len(words) > 0 {
				h.Kind = strings.ToLower(words[0])
			}
		}

		for _, key := range []string{"Design:", "Size:"} {
			if v, ok := strings.CutPrefix(line, key); ok {
				h.Small = strings.HasPrefix(strings.TrimSpace(v), "small")
			}
		}

		if v, ok := strings.CutPrefix(line, "Areas:"); ok {
			for area := range strings.SplitSeq(v, ",") {
				if area = strings.TrimSpace(area); area != "" {
					h.Areas = append(h.Areas, area)
				}
			}
		}
	}

	return h, nil
}
