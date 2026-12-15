package transient

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/taskid"
)

// stateBlock is the hidden block f10 keeps in a PR body, which is its own
// metadata and may name a transient task.
var stateBlock = regexp.MustCompile(`<!--[ \t]*state[ \t]+\{.*?\}[ \t]*-->`)

// Mentions are the project's transient ids that text names. Only the
// project's own prefix counts, so `GPT-T5` in prose is not one.
func Mentions(prefix, text string) []string {
	if prefix == "" {
		return nil
	}

	re := regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9-])(` + regexp.QuoteMeta(prefix) + `-` + taskid.Transient +
		`)(?:$|[^A-Za-z0-9-])`)

	var hits []string

	for _, m := range re.FindAllStringSubmatch(stateBlock.ReplaceAllString(text, " "), -1) {
		if id := strings.ToUpper(m[1]); !slices.Contains(hits, id) {
			hits = append(hits, id)
		}
	}

	return hits
}

// Refuse refuses text written for people that names one of the project's
// transient tasks, with the line that names it: such an id means nothing
// off this machine. what names the text, as "the PR title".
func Refuse(prefix, what string, texts ...string) error {
	for _, text := range texts {
		hits := Mentions(prefix, text)
		if len(hits) == 0 {
			continue
		}

		line := ""

		for l := range strings.SplitSeq(text, "\n") {
			if len(Mentions(prefix, l)) > 0 {
				line = strings.TrimSpace(l)

				break
			}
		}

		return fmt.Errorf("%s names %s, a task kept only on this machine: write its title instead, in the line %q",
			what, strings.Join(hits, ", "), line)
	}

	return nil
}
