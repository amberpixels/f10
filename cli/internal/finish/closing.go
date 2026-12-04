package finish

import (
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
)

// bodyCloses is the riders body closes on merge, in bundle order: a rider
// under `Part of`, or not named at all, stays open.
func bodyCloses(body string, riders []ref.Ref) []string {
	closing := []string{}

	for _, r := range riders {
		if forge.Closes(body, r.Number) {
			closing = append(closing, r.ID)
		}
	}

	return closing
}
