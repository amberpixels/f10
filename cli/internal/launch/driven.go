package launch

import (
	"regexp"
	"slices"
	"strings"
)

// DrivenMarker tells a skill the run is driven from another session: no
// interactive question, every ask through run state (modes/driven.md).
const DrivenMarker = "--driven"

// skillCommand is a typed skill of any edition: `/f10:ship`, `/acme:ship`.
var skillCommand = regexp.MustCompile(`^/[a-z][a-z0-9-]*:[a-z]`)

// Driven marks a skill command of any edition as sent from outside. Plain
// text, such as an answer or a steering note, goes as it is, because the
// agent it reaches already knows.
func Driven(text string) string {
	if !skillCommand.MatchString(text) || slices.Contains(strings.Fields(text), DrivenMarker) {
		return text
	}

	return text + " " + DrivenMarker
}
