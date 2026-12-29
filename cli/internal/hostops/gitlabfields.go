package hostops

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
)

// GitLab reports the host whose issues take a milestone, a link and the
// --set keys below.
func (h Host) GitLab() bool { return h.Name == "glab" }

// estimateForm is GitLab's duration, such as 3h30m or 1w 2d: glab creates
// the issue before GitLab refuses any other shape.
var estimateForm = regexp.MustCompile(`^(\d+(\.\d+)?(mo|w|d|h|m|s)\s*)+$`)

// GitLabFields maps the milestone and the --set pairs a GitLab issue has a
// flag for, and rest is the pairs it has none for. A value no flag would
// take is refused here, before anything is written. On GitHub every pair is
// rest, which ResolveFields reads as the repository's issue fields, and the
// milestone stays the caller's to drop.
func (h Host) GitLabFields(p Props) (forge.GitLabFields, []string, error) {
	if !h.GitLab() {
		return forge.GitLabFields{}, p.Set, nil
	}

	f := forge.GitLabFields{Milestone: p.Milestone}

	var rest []string

	for _, kv := range p.Set {
		key, value, _ := strings.Cut(kv, "=")

		bad := func(want string) error {
			return fmt.Errorf("--set %s: %s on a GitLab issue is %s; nothing was written", kv, key, want)
		}

		switch key {
		case "weight":
			if n, err := strconv.Atoi(value); err != nil || n < 0 {
				return f, nil, bad("a whole number, 0 or more")
			}

			f.Weight = value
		case "due_date":
			if _, err := time.Parse(time.DateOnly, value); err != nil {
				return f, nil, bad("a date as YYYY-MM-DD")
			}

			f.DueDate = value
		case "estimate":
			if !estimateForm.MatchString(value) {
				return f, nil, bad("a duration such as 3h30m or 1w 2d")
			}

			f.Estimate = value
		case "epic":
			if n, err := strconv.Atoi(value); err != nil || n < 1 {
				return f, nil, bad("the epic's id, a whole number")
			}

			f.Epic = value
		case "confidential":
			if value != "true" && value != "false" {
				return f, nil, bad("true or false")
			}

			on := value == "true"
			f.Confidential = &on
		default:
			rest = append(rest, kv)
		}
	}

	return f, rest, nil
}

// tierTracker names what dropped a property the project's plan lacks.
const tierTracker = "this GitLab project's tier"

// WarnUntaken reads the issue back after a write that set a weight or an
// epic: GitLab accepts both on a tier without them and stores neither. A
// weight of 0 reads the same either way, so it is never warned about. A
// read that fails is warned about too: the drop would otherwise go unseen.
func (h Host) WarnUntaken(ctx context.Context, warn io.Writer, number string, f forge.GitLabFields, still string) {
	weighed := f.Weight != "" && f.Weight != "0"
	if !weighed && f.Epic == "" {
		return
	}

	iss, err := h.Issue(ctx, number)
	if err != nil {
		if weighed {
			warnUnconfirmed(warn, "weight="+f.Weight, err)
		}

		if f.Epic != "" {
			warnUnconfirmed(warn, "epic="+f.Epic, err)
		}

		return
	}

	if weighed && iss.Weight == 0 {
		WarnDropped(warn, tierTracker, "--set", "weight="+f.Weight, still)
	}

	if f.Epic != "" && !iss.Epic {
		WarnDropped(warn, tierTracker, "--set", "epic="+f.Epic, still)
	}
}

// Linkable reports a task id's number that names an issue of this project:
// a transient task's does not, and neither does a hand-typed word.
func Linkable(number string) bool {
	n, err := strconv.Atoi(number)

	return err == nil && n > 0 && !strings.HasPrefix(number, "+")
}
