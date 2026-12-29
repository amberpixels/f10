// Package skillargs reads a skill's argument as typed: the run's flags, a
// leading flow word and the subject. The subject is a task, a plan file or a
// description. The preamble and the hook's seed read it here, so they agree
// on each word.
package skillargs

import (
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

// Args is a skill's argument as read.
type Args struct {
	Raw     string
	Driven  bool
	Help    bool
	DryRun  bool
	Flow    string // a leading `name:` word
	Pace    string
	Subject string   // the first word left, the task id or the description's first word
	Words   []string // what is left, the subject first
	// Colon is a task subject typed with a colon after it, as in `FT-1: a note`.
	// It marks even a bare number as an id.
	Colon bool
	// AnyEdition is the user's go-ahead to run in a repo another edition
	// claims. Like --driven, it holds for the whole chain.
	AnyEdition bool
}

// Parse reads the argument up to a chained `&&`. --driven and --any-edition
// count anywhere, because each holds for the whole chain.
func Parse(raw string) Args {
	a := Args{Raw: strings.TrimSpace(raw)}
	head, _, _ := strings.Cut(a.Raw, "&&")
	a.Driven = slices.Contains(strings.Fields(a.Raw), "--driven")
	a.AnyEdition = slices.Contains(strings.Fields(a.Raw), edition.AnyEditionFlag)

	fields := strings.Fields(head)
	for i := 0; i < len(fields); i++ {
		switch w := fields[i]; {
		// explain reads --paced itself (modes/paced.md), and skipping it here
		// keeps it from ever being the subject
		case w == "--driven", w == edition.AnyEditionFlag, w == "--paced":
		case w == "--help":
			a.Help = true
		case w == "--dry-run":
			a.DryRun = true
		case w == "--pace" && i+1 < len(fields):
			i++
			a.Pace = fields[i]
		// before the flow word: an id with a colon is still the task
		case len(a.Words) == 0 && strings.HasSuffix(w, ":") && idsIn(strings.TrimSuffix(w, ":")) != nil:
			a.Words, a.Colon = append(a.Words, strings.TrimSuffix(w, ":")), true
		case len(a.Words) == 0 && a.Flow == "" && strings.HasSuffix(w, ":") && len(w) > 1 && !strings.Contains(w, "/"):
			a.Flow = strings.TrimSuffix(w, ":")
		default:
			a.Words = append(a.Words, w)
		}
	}

	if len(a.Words) > 0 {
		a.Subject = a.Words[0]
	}

	return a
}

// TaskIDs are the subject's task ids when it names a task or a bundle, else
// nil. A first word with an id's shape is one (taskid.IsWord), so
// `x86-64 builds crash` stays a description.
func (a Args) TaskIDs() []string {
	if a.PlanFile() {
		return nil
	}

	return idsIn(a.Subject)
}

// idsIn are the ids one word names, joined by `+`, or nil when any part is none.
func idsIn(word string) []string {
	var ids []string

	for part := range strings.SplitSeq(word, "+") {
		number := strings.TrimPrefix(part, "#")
		if !taskid.IsWord(part) && !taskid.IsNumber(number) && !strings.HasPrefix(part, "https://") {
			return nil
		}

		ids = append(ids, part)
	}

	return ids
}

// PlanFile is a subject that names a saved plan, which ship runs with no fetch.
func (a Args) PlanFile() bool { return strings.HasSuffix(a.Subject, ".md") }

// FreeText is an argument that is a description, a single word included,
// which capture makes a task.
func (a Args) FreeText() bool { return len(a.Words) > 0 && !a.PlanFile() && a.TaskIDs() == nil }

// skillCommand is a typed skill of any edition: `/f10:ship`, `/acme:ship`.
var skillCommand = regexp.MustCompile(`^/[a-z][a-z0-9-]*:[a-z]`)

// DrivenMarker tells a skill the run is driven from another session: no
// interactive question, every ask through run state (modes/driven.md).
const DrivenMarker = "--driven"

// SkillCommand reports text as a skill command of any edition.
func SkillCommand(text string) bool { return skillCommand.MatchString(text) }

// DrivenCommand reports a skill command sent from outside its session. The
// marker is read as a word anywhere, since a sender may add a clause after it.
func DrivenCommand(text string) bool {
	text = strings.TrimSpace(text)

	return SkillCommand(text) && slices.Contains(strings.Fields(text), DrivenMarker)
}
