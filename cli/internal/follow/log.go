package follow

import (
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// Kinds are the ledger kinds this package writes and reads.
var Kinds = []string{ledger.RequestChanged, ledger.TaskStatusChanged}

// Known is how far back a row still says where a request or a task stands.
// A read never walks the project's whole history, and a request quiet for
// longer takes a new baseline.
const Known = 30 * 24 * time.Hour

// A Seen is a standing with the time its row was recorded.
type Seen struct {
	Standing

	At time.Time
	// NoChecks and NoDecision say a row recorded the fact as cleared and
	// none since gave it a value, so an empty value is laid over a board's
	NoChecks, NoDecision bool
}

// A TaskStatus is a task's status as the tracker gave it.
type TaskStatus struct {
	ID     string
	Status string
	Title  string
	URL    string
	Size   string    // the size the tracker shows, "" for none or not said
	At     time.Time // when its row was recorded, zero for a read
}

// A Log is the newest standing of each request, and the newest status of
// each task, among a project's rows.
type Log struct {
	Requests map[int]Seen
	Tasks    map[string]TaskStatus // by id, upper case
}

// Read folds a project's rows, oldest first, into what each last said. A
// row that does not decode is skipped.
func Read(events []ledger.Event) Log {
	l := Log{Requests: map[int]Seen{}, Tasks: map[string]TaskStatus{}}

	for _, e := range events {
		switch e.Kind {
		case ledger.RequestChanged:
			p, err := ledger.Decode[*ledger.RequestChangedPayload](e)
			if err != nil || p.GetPr() == 0 {
				continue
			}

			seen := Seen{Standing: standingOf(e.Task, p), At: e.At}
			was := l.Requests[seen.PR]
			named := func(fact string) bool { return slices.Contains(p.GetChanged(), fact) }
			seen.NoChecks = seen.Checks == "" && (was.NoChecks || named(FactChecks))
			seen.NoDecision = seen.Decision == "" && (was.NoDecision || named(FactReview))
			l.Requests[seen.PR] = seen
		case ledger.TaskStatusChanged:
			p, err := ledger.Decode[*ledger.TaskStatusChangedPayload](e)
			if err != nil || p.GetTask() == "" {
				continue
			}

			l.Tasks[strings.ToUpper(p.GetTask())] = TaskStatus{
				ID: p.GetTask(), Status: p.GetStatus(), Title: p.GetTitle(), URL: p.GetUrl(), At: e.At,
			}
		}
	}

	return l
}

// Overlay lays over a board's facts each row recorded after its source was
// read. It returns the time of the newest row applied, which the board is
// then as of. A request or a task the facts do not hold is left out.
func (l Log) Overlay(f *lookaround.Facts, hostAt, trackerAt time.Time) time.Time {
	var newest time.Time

	applied := func(at time.Time) {
		if at.After(newest) {
			newest = at
		}
	}

	prs := make([]lookaround.PR, len(f.PRs))
	copy(prs, f.PRs)

	for i := range prs {
		seen, ok := l.Requests[prs[i].Number]
		if !ok || !seen.At.After(hostAt) {
			continue
		}

		seen.apply(&prs[i].PR)
		applied(seen.At)
		// the host's clock can run ahead of this machine's, and its merge
		// time must not be ahead of the board's
		applied(prs[i].UpdatedAt)
	}

	tasks := make([]lookaround.Task, len(f.Tasks))
	copy(tasks, f.Tasks)

	for i := range tasks {
		st, ok := l.Tasks[strings.ToUpper(tasks[i].ID)]
		if !ok || !st.At.After(trackerAt) || st.Status == "" {
			continue
		}

		tasks[i].Status = st.Status
		applied(st.At)
	}

	pool := slices.Clone(f.Pool)

	held := map[string]bool{}

	for i := range pool {
		held[strings.ToUpper(pool[i].ID)] = true

		st, ok := l.Tasks[strings.ToUpper(pool[i].ID)]
		if !ok || !st.At.After(trackerAt) || st.Status == "" {
			continue
		}

		pool[i].Status = st.Status
		applied(st.At)
	}

	// a listed task whose status changed since the read joins the pool as the
	// list holds it, so a move into the backlog shows with no reload. A task
	// the list does not hold waits for the next read, because a status row
	// does not say whose it is
	if f.PoolRead {
		for _, t := range tasks {
			k := strings.ToUpper(t.ID)

			st, ok := l.Tasks[k]
			if !ok || held[k] || !st.At.After(trackerAt) || st.Status == "" || lookaround.ClosedStatus(st.Status) {
				continue
			}

			pool = append(pool, lookaround.PoolTask{Task: t})
		}
	}

	// copies, because the facts are shared with every reader of the file
	f.PRs, f.Tasks, f.Pool = prs, tasks, pool

	return newest
}

// apply sets the facts the row knows on a request, and leaves the rest.
func (s Seen) apply(p *forge.PR) {
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}

	set(&p.Status, s.State)
	set(&p.HeadSHA, s.Head)
	set(&p.Checks, s.Checks)
	set(&p.Mergeable, s.Mergeable)
	set(&p.Decision, s.Decision)
	set(&p.Title, s.Title)

	if s.NoChecks {
		p.Checks = ""
	}

	if s.NoDecision {
		p.Decision = ""
	}

	if s.Draft != "" {
		p.Draft = s.Draft == Yes
	}

	if s.State != "" {
		p.MergedAt, p.ClosedAt = s.MergedAt, s.ClosedAt
	}

	// the row is the request's newest activity the board knows of
	for _, t := range []time.Time{s.MergedAt, s.ClosedAt, s.ReviewAt} {
		if t.After(p.UpdatedAt) {
			p.UpdatedAt = t
		}
	}
}
