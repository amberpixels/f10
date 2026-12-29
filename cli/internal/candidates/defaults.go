package candidates

import (
	"maps"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/facts"
)

// DefaultLimit is how many candidates the pool lists when the project
// names no limit.
const DefaultLimit = 50

// The status words a tracker with named statuses is read by for a list the
// project does not name.
var (
	DefaultBacklog = facts.DefaultBacklog
	DefaultDeeper  = facts.DefaultDeeper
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
	// BacklogMine and DeeperUnassigned are the defaults of a tracker whose
	// tasks are only open or closed: the backlog is then the reader's open
	// tasks, and the deeper backlog the open ones nobody holds
	BacklogMine      bool
	DeeperUnassigned bool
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
// other tracker. What the project declared wins, each list by itself: one
// it does not name keeps the tracker's default, and an empty one is off.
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

	switch {
	case len(byCategory) > 0:
		var planned, later []string

		for _, name := range slices.Sorted(maps.Keys(byCategory)) {
			switch byCategory[name] {
			case CategoryPlanned:
				planned = append(planned, name)
			case CategoryBacklog:
				later = append(later, name)
			}
		}

		c.Backlog, c.Deeper = filled(declared, planned, later)
	case named:
		c.Backlog, c.Deeper = Words(declared)
	default:
		c.BacklogMine, c.DeeperUnassigned = declared.Backlog == nil, declared.Deeper == nil
	}

	return c
}

// Words is the statuses a tracker with named statuses is read by: the
// project's own, and the default words for a list it does not name. The
// backlog's come first, then the deeper backlog's.
func Words(declared Declared) ([]string, []string) {
	return filled(declared, DefaultBacklog, DefaultDeeper)
}

// filled gives each list the project does not name its default, without the
// statuses the project put in the other list.
func filled(declared Declared, backlog, deeper []string) ([]string, []string) {
	without := func(list, taken []string) []string {
		return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return has(taken, s) })
	}

	if declared.Backlog != nil {
		backlog = declared.Backlog
	} else {
		backlog = without(backlog, declared.Deeper)
	}

	if declared.Deeper != nil {
		deeper = declared.Deeper
	} else {
		deeper = without(deeper, declared.Backlog)
	}

	return backlog, deeper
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
