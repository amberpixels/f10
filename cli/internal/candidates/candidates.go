// Package candidates builds the pool of tasks that could join Now. They are
// the tasks the person put off, the reader's open requests and started work, the tracker's
// backlog, and the deeper backlog's tasks tied to open work. Every rule
// lives here, and the package reads nothing itself.
package candidates

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// The rules, strongest first. A task keeps the reason of the first rule
// that admits it.
const (
	RulePutOff      = "put off"
	RuleOpenRequest = "open request"
	RuleStarted     = "started"
	RuleBacklog     = "backlog"
	RuleRelated     = "related"
	RuleRemoved     = "removed"
)

// How a deeper task is tied to open work.
const (
	RelationWaits    = "waits for"
	RelationSubtask  = "subtask of"
	RelationFollowUp = "follow-up of"
)

// A Row is one board row as the rules read it.
type Row struct {
	ID string
	// Mine is the reader's own row, and Taken a teammate's the reader
	// started on this machine
	Mine  bool
	Taken bool
	// Started is a row past the idea step and not done, and Request one
	// whose request is open
	Started  bool
	Request  bool
	Priority string
	Status   string
}

// A Task is one tracker task of the pool.
type Task struct {
	ID       string
	Status   string
	Priority string
	// Mine is a task the tracker assigns to the reader, and Unassigned one
	// it assigns to nobody
	Mine       bool
	Unassigned bool
	After      string
	Parent     string
	Mentions   []string
}

// A Mark is the person's word that a task is, or is no longer, hidden from
// the pool, with what was true of the task when they said it.
type Mark struct {
	Task     string
	Hidden   bool
	Priority string
	Status   string
	Rule     string
	At       time.Time
}

// A PutOff is a task the person put off, with their reason and when.
type PutOff struct {
	ID     string
	Reason string
	At     time.Time
	// BackOn is the date it is back by itself, "" with none, and DayNamed
	// says the person named it
	BackOn   string
	DayNamed bool
}

// Input is everything the rules read.
type Input struct {
	Rows   []Row
	Pool   []Task
	Config Config
	// Planned are Now's open tasks, which count as open work. Out are the
	// tasks the pool leaves out: every task in Now and every one that ended
	Planned []string
	Out     []string
	// Riders are the members of open bundles: unfinished, and no candidates,
	// because their lead stands for them
	Riders []string
	// PutOff are the tasks the person put off, newest first. They lead the
	// pool in that order
	PutOff []PutOff
	// Removed are the tasks the person sent back, by id, with their reason
	Removed map[string]string
	// Marks are the person's hides and bring-backs, oldest first
	Marks []Mark
	// Order puts ids closest to done first, and is stable. Nil keeps them
	Order func(ids []string) []string
	// Title names a task in a reason. With nil, or "", its id names it
	Title func(id string) string
}

// A Candidate is one task of the pool and why it is there.
type Candidate struct {
	ID   string
	Rule string
	// Why is the reason as a person reads it, and Related the task it names
	Why      string
	Related  string
	Priority string
	Status   string
	// Hidden marks a task the person said is not a candidate. Removed marks
	// one they sent back and PutOff one they put off, with their Reason
	Hidden   bool
	Removed  bool
	PutOff   bool
	PutOffAt time.Time
	BackOn   string
	DayNamed bool
	Reason   string
	// Waits says the task is to land after one that is not finished
	Waits bool
}

// A Pool is the candidates for Now.
type Pool struct {
	// Listed are the first Config.Limit candidates, closest to done first,
	// and More counts the rest
	Listed []Candidate
	More   int
	// Hidden are the tasks the person hid that would otherwise be in it
	Hidden []Candidate
	// All is every candidate, listed or not, in the pool's order
	All []Candidate
}

// A rule admits tasks to the pool, each with its reason.
type rule struct {
	name  string
	admit func(b *build) []Candidate
}

// rules is every source of candidates, strongest first. A new source is
// one entry here.
var rules = []rule{
	{RulePutOff, putOff},
	{RuleOpenRequest, openRequests},
	{RuleStarted, started},
	{RuleBacklog, backlog},
	{RuleRelated, related},
	{RuleRemoved, removed},
}

// build is the input with what several rules share.
type build struct {
	in Input
	// open is the open work a deeper task can be tied to, by id in upper case
	open map[string]bool
	// theirs are the teammates' tasks, which no rule admits
	theirs map[string]bool
}

func upper(id string) string { return strings.ToUpper(strings.TrimSpace(id)) }

func (b *build) title(id string) string {
	if b.in.Title != nil {
		if t := b.in.Title(id); t != "" {
			return t
		}
	}

	return id
}

// putOff admits what the person put off, which no other rule may leave out.
func putOff(b *build) []Candidate {
	var out []Candidate

	for _, p := range b.in.PutOff {
		c := Candidate{
			ID:       p.ID,
			Why:      "put off",
			PutOff:   true,
			PutOffAt: p.At,
			Reason:   p.Reason,
			BackOn:   p.BackOn,
			DayNamed: p.DayNamed,
		}

		for _, t := range b.in.Pool {
			if upper(t.ID) == upper(p.ID) {
				c.Priority, c.Status = t.Priority, t.Status
			}
		}

		for _, r := range b.in.Rows {
			if upper(r.ID) == upper(p.ID) {
				c.Priority, c.Status = r.Priority, r.Status
			}
		}

		out = append(out, c)
	}

	return out
}

func openRequests(b *build) []Candidate {
	var out []Candidate

	for _, r := range b.in.Rows {
		if !r.Request || !r.Mine && !r.Taken {
			continue
		}

		why := "open PR"
		if r.Taken {
			why = "open PR, taken over"
		}

		out = append(out, Candidate{ID: r.ID, Why: why, Priority: r.Priority, Status: r.Status})
	}

	return out
}

func started(b *build) []Candidate {
	var out []Candidate

	for _, r := range b.in.Rows {
		if r.Started && !r.Request && (r.Mine || r.Taken) {
			out = append(out, Candidate{ID: r.ID, Why: "in progress", Priority: r.Priority, Status: r.Status})
		}
	}

	return out
}

// reachable reports a pool task the reader may take: their own, or one
// nobody holds.
func (b *build) reachable(t Task) bool {
	return (t.Mine || t.Unassigned) && !b.theirs[upper(t.ID)] && !trackerClosed(t.Status)
}

func backlog(b *build) []Candidate {
	c := b.in.Config

	var out []Candidate

	for _, t := range b.in.Pool {
		if !b.reachable(t) {
			continue
		}

		if c.BacklogMine && t.Mine || has(c.Backlog, t.Status) {
			out = append(out, Candidate{ID: t.ID, Why: "backlog", Priority: t.Priority, Status: t.Status})
		}
	}

	return out
}

// relation is how t is tied to open work, and the task it is tied to.
func (b *build) relation(t Task) (string, string) {
	if b.open[upper(t.After)] {
		return RelationWaits, t.After
	}

	if b.open[upper(t.Parent)] {
		return RelationSubtask, t.Parent
	}

	for _, m := range t.Mentions {
		if b.open[upper(m)] {
			return RelationFollowUp, m
		}
	}

	return "", ""
}

func related(b *build) []Candidate {
	c := b.in.Config

	var out []Candidate

	for _, t := range b.in.Pool {
		if !b.reachable(t) {
			continue
		}

		if (!c.DeeperUnassigned || !t.Unassigned) && !has(c.Deeper, t.Status) {
			continue
		}

		if how, to := b.relation(t); how != "" {
			out = append(out, Candidate{
				ID: t.ID, Why: how + " " + b.title(to), Related: to, Priority: t.Priority, Status: t.Status,
			})
		}
	}

	return out
}

// removed admits what the person sent back and no other rule
// holds, so a task sent back is always found.
func removed(b *build) []Candidate {
	var out []Candidate

	for _, id := range slices.Sorted(maps.Keys(b.in.Removed)) {
		out = append(out, Candidate{ID: id, Why: "sent back"})
	}

	return out
}

func trackerClosed(status string) bool { return forge.ClosedWord(status) }

// strength is a rule's place among the rules, the strongest lowest.
func strength(name string) int {
	at := slices.IndexFunc(rules, func(r rule) bool { return r.name == name })
	if at < 0 {
		return len(rules)
	}

	return at
}

// hidden reports whether the newest mark still hides c. It stops hiding it
// once the task's priority or status differs from what the mark recorded,
// or a stronger rule admits it, such as a request opened for it.
func hidden(m Mark, c Candidate) bool {
	if !m.Hidden {
		return false
	}

	same := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

	return same(m.Priority, c.Priority) && same(m.Status, c.Status) && strength(c.Rule) >= strength(m.Rule)
}

// waiting is the pool's tasks that are to land after an unfinished one. out
// holds what is finished or on the table. An id nobody knows counts as
// finished, since a task that landed long ago is in neither list.
func (b *build) waiting(out map[string]bool) map[string]bool {
	known := map[string]bool{}

	for _, id := range slices.Concat(b.in.Planned, b.in.Riders) {
		known[upper(id)] = true
	}

	for _, r := range b.in.Rows {
		if k := upper(r.ID); !out[k] {
			known[k] = true
		}
	}

	for _, t := range b.in.Pool {
		if k := upper(t.ID); !out[k] && !trackerClosed(t.Status) {
			known[k] = true
		}
	}

	waits := map[string]bool{}

	for _, t := range b.in.Pool {
		if k := upper(t.After); k != "" && k != upper(t.ID) && known[k] {
			waits[upper(t.ID)] = true
		}
	}

	return waits
}

// Startable is the first n candidates a person can start now.
func (p Pool) Startable(n int) []Candidate {
	var out []Candidate

	for _, c := range p.All {
		if len(out) == n {
			break
		}

		if (c.Rule == RuleBacklog || c.Rule == RuleRelated) && !c.Removed && !c.Waits {
			out = append(out, c)
		}
	}

	return out
}

// Build is the pool the input's rules give.
func Build(in Input) Pool {
	b := &build{in: in, open: map[string]bool{}, theirs: map[string]bool{}}

	out := map[string]bool{}
	for _, id := range in.Out {
		out[upper(id)] = true
	}

	for _, r := range in.Rows {
		switch {
		case !r.Mine && !r.Taken:
			b.theirs[upper(r.ID)] = true
		case r.Started || r.Request:
			b.open[upper(r.ID)] = true
		}
	}

	for _, id := range in.Planned {
		b.open[upper(id)] = true
	}

	waits := b.waiting(out)

	marks := map[string]Mark{}
	for _, m := range in.Marks {
		marks[upper(m.Task)] = m
	}

	var (
		all  []Candidate
		seen = map[string]bool{}
	)

	for _, r := range rules {
		for _, c := range r.admit(b) {
			k := upper(c.ID)
			if k == "" || seen[k] || out[k] {
				continue
			}

			seen[k] = true
			c.Rule = r.name

			if reason, ok := removedReason(in.Removed, c.ID); ok {
				c.Removed, c.Reason = true, reason
			}

			c.Hidden = hidden(marks[k], c)
			c.Waits = waits[k]
			all = append(all, c)
		}
	}

	// what was put off leads, however far it is from done
	at := len(slices.DeleteFunc(slices.Clone(all), func(c Candidate) bool { return !c.PutOff }))
	all = slices.Concat(all[:at], ordered(all[at:], in.Order))

	p := Pool{}

	for _, c := range all {
		if c.Hidden {
			p.Hidden = append(p.Hidden, c)
		} else {
			p.All = append(p.All, c)
		}
	}

	limit := in.Config.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}

	p.Listed = p.All
	if len(p.All) > limit {
		p.Listed, p.More = p.All[:limit], len(p.All)-limit
	}

	return p
}

func removedReason(removed map[string]string, id string) (string, bool) {
	for k, reason := range removed {
		if upper(k) == upper(id) {
			return reason, true
		}
	}

	return "", false
}

// ordered puts the candidates by priority, the tracker's order kept among
// equals, then closest to done first. Both sorts are stable, so among
// equal steps the higher priority leads.
func ordered(all []Candidate, order func(ids []string) []string) []Candidate {
	rank := func(c Candidate) int {
		if at, ok := trackerdriver.PriorityRank(c.Priority); ok {
			return at
		}

		return len(trackerdriver.Priorities)
	}

	slices.SortStableFunc(all, func(a, b Candidate) int { return rank(a) - rank(b) })

	if order == nil {
		return all
	}

	ids := make([]string, len(all))
	by := make(map[string]Candidate, len(all))

	for i, c := range all {
		ids[i] = c.ID
		by[c.ID] = c
	}

	out := make([]Candidate, 0, len(all))
	for _, id := range order(ids) {
		out = append(out, by[id])
	}

	return out
}

// Find is every candidate query matches, hidden ones included, in the
// pool's order. A candidate matches by its id, title, status, priority or
// reason. An empty query matches none.
func (p Pool) Find(query string, title func(id string) string) []Candidate {
	if strings.TrimSpace(query) == "" {
		return nil
	}

	var out []Candidate

	for _, c := range slices.Concat(p.All, p.Hidden) {
		hay := []string{c.ID, c.Status, c.Priority, c.Why}
		if title != nil {
			hay = append(hay, title(c.ID))
		}

		if textx.HasWords(strings.Join(hay, "\n"), query) {
			out = append(out, c)
		}
	}

	return out
}

// Holds reports whether the pool has the task, hidden or not.
func (p Pool) Holds(id string) (Candidate, bool) {
	for _, c := range slices.Concat(p.All, p.Hidden) {
		if upper(c.ID) == upper(id) {
			return c, true
		}
	}

	return Candidate{}, false
}
