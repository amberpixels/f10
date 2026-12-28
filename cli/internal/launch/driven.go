package launch

import "github.com/amberpixels/f10/cli/internal/skillargs"

// DrivenMarker tells a skill the run is driven from another session.
const DrivenMarker = skillargs.DrivenMarker

// Driven marks a skill command of any edition as sent from outside. Plain
// text, such as an answer or a steering note, goes as it is, because the
// agent it reaches already knows.
func Driven(text string) string {
	if !skillargs.SkillCommand(text) || skillargs.DrivenCommand(text) {
		return text
	}

	return text + " " + DrivenMarker
}
