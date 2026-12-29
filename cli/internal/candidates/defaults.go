package candidates

import (
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/facts"
)

// DefaultLimit is how many candidates the pool lists when the project
// names no limit.
const DefaultLimit = 50

// The status words a tracker with named statuses is read by when the
// project names none.
var (
	DefaultBacklog = []string{"Todo", "To do", "Ready", "Up next", "Next"}
	DefaultDeeper  = []string{"Backlog", "Later", "Icebox"}
)

// The GitHub issue status categories the defaults read there, so a renamed
// status keeps its place.
const (
	CategoryPlanned = "planned"
	CategoryBacklog = "backlog"
)

// Declared is the project's candidates key, as its config settled it.
type Declared = facts.Candidates

// A Config is the statuses the pool reads, settled for one tracker.
type Config struct {
	Backlog []string
	Deeper  []string
	Limit   int
	// ByAssignee is a tracker whose tasks are only open or closed: the
	// backlog is then the reader's open tasks, and the deeper backlog the
	// open ones nobody holds
	ByAssignee bool
	// Notes say, a line each, what the config names that the tracker's
	// tasks never carry
	Notes []string
}

// OpenWord reports a status that says only that the task is open.
func OpenWord(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "open", "opened", "reopened":
		return true
	default:
		return false
	}
}

// Named reports whether any of statuses says more than open: a tracker
// with statuses of its own.
func Named(statuses []string) bool {
	return slices.ContainsFunc(statuses, func(s string) bool { return !OpenWord(s) })
}

// Settle is the config for a tracker whose tasks carry statuses. byCategory
// maps a GitHub issue status's name to its category's key, nil for any
// other tracker. What the project declared wins, each list by itself.
func Settle(declared Declared, statuses []string, byCategory map[string]string) Config {
	c := Config{Backlog: declared.Backlog, Deeper: declared.Deeper, Limit: declared.Limit}
	if c.Limit <= 0 {
		c.Limit = DefaultLimit
	}

	named := Named(statuses)

	for _, s := range slices.Concat(c.Backlog, c.Deeper) {
		if named && !has(statuses, s) && byCategory[s] == "" && !hasKey(byCategory, s) {
			c.Notes = append(c.Notes, "no open task is in the status "+strings.TrimSpace(s))
		}
	}

	if len(c.Backlog) > 0 || len(c.Deeper) > 0 {
		return c
	}

	switch {
	case len(byCategory) > 0:
		for _, name := range slices.Sorted(keysOf(byCategory)) {
			switch byCategory[name] {
			case CategoryPlanned:
				c.Backlog = append(c.Backlog, name)
			case CategoryBacklog:
				c.Deeper = append(c.Deeper, name)
			}
		}
	case named:
		c.Backlog, c.Deeper = DefaultBacklog, DefaultDeeper
	default:
		c.ByAssignee = true
	}

	return c
}

func has(list []string, word string) bool {
	return slices.ContainsFunc(list, func(s string) bool {
		return strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(word))
	})
}

func hasKey(m map[string]string, word string) bool {
	for k := range m {
		if strings.EqualFold(k, strings.TrimSpace(word)) {
			return true
		}
	}

	return false
}

func keysOf(m map[string]string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
