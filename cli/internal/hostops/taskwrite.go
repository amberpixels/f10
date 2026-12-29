package hostops

import (
	"io"
	"slices"

	"github.com/amberpixels/f10/cli/internal/ui"
)

type Props struct {
	Status, Priority, Assignee, Milestone string
	Labels, Set                           []string
	// Kind is the kind's word where tracker.kinds leaves its filing to the
	// tracker, for one with a field for it. KindLabels are the built-in
	// labels the kind added to Labels, which such a tracker takes back out.
	// Neither is a write of its own, so Empty and Args leave them out.
	Kind       string
	KindLabels []string
}

func (p Props) Empty() bool {
	return p.Status == "" && p.Priority == "" && p.Assignee == "" && p.Milestone == "" &&
		p.Labels == nil && p.Set == nil
}

// WarnDropped words a property the tracker has no field for alike on every
// tracker. The still argument says what became of the task.
func WarnDropped(w io.Writer, tracker, flag, value, still string) {
	ui.Warnf(w, "%s has no field for %s %s, so it was dropped; %s", tracker, flag, value, still)
}

// warnUnconfirmed says a property was sent but could not be read back, since
// GitLab reports no error for one its tier does not store.
func warnUnconfirmed(w io.Writer, value string, err error) {
	ui.Warnf(w, "--set %s was sent, but reading the issue back failed, so it is not confirmed: %v", value, err)
}

// Args is the props as the tracker driver's flags.
func (p Props) Args() []string {
	var args []string

	if p.Status != "" {
		args = append(args, "--status", p.Status)
	}

	if p.Priority != "" {
		args = append(args, "--priority", p.Priority)
	}

	for _, l := range p.Labels {
		args = append(args, "--label", l)
	}

	if p.Assignee != "" {
		args = append(args, "--assignee", p.Assignee)
	}

	if p.Milestone != "" {
		args = append(args, "--milestone", p.Milestone)
	}

	for _, kv := range p.Set {
		args = append(args, "--set", kv)
	}

	return args
}

// PriorityLabel takes the first label in name order when several carry the
// level; the index is lower-cased, and the hosts match case-insensitively.
func PriorityLabel(level string, priorities map[string]string) string {
	var names []string

	for name, l := range priorities {
		if l == level {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	if len(names) == 0 {
		return ""
	}

	return names[0]
}

type titleChange struct{ ID, Number, From, To string }
