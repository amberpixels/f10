package atlas

import "slices"

// Outline is the edges between the checkouts in scope, from their manifests
// and declared links alone. It reads no git history, and names every
// project by its real id, so it is for the owner's own pages and never for
// a document that is published.
func Outline(entries map[string]Entry, scope []Checkout) ([]Edge, []string) {
	reads := make([]read, len(scope))

	var warnings []string

	for i, c := range scope {
		m, err := readManifests(c.Main)

		r := read{
			checkout: c,
			node:     Node{ID: c.NodeID(), Kind: kindPublic, Name: c.Name},
			m:        m,
			links:    entries[c.Main].Links,
		}
		if err != nil {
			// as for an anonymous node: its names stay, so edges into it still match
			r.m = manifests{names: m.names}

			warnings = append(warnings, c.Name+": a manifest did not read, so its depends edges are left out")
		}

		reads[i] = r
	}

	slices.Sort(warnings)

	return deriveEdges(reads), warnings
}
