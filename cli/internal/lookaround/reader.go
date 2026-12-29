package lookaround

import (
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/forge"
)

// A Reader is what the board could settle about who reads it.
type Reader struct {
	// Name is the tracker's name for the reader, from the people map or
	// learned from the rows. It is "" where neither gives one
	Name string
	// Settled says an assignee can be told to be the reader or not: the name
	// is known, or the tracker is the host's issues, which name a login
	Settled bool
}

// reader settles who reads the board and marks each row that is theirs, and
// each that is known to be somebody else's.
func reader(f Facts, rows []*row) Reader {
	names := authoredUnder(f, rows)
	me := mapped(f.People, f.Email, f.Viewer)
	out := Reader{Name: TrackerName(f.People, f.Email, f.Viewer)}

	if out.Name == "" && f.Assignees != AssigneeLogins {
		out.Name = learned(f, rows, names)
	}

	out.Settled = out.Name != "" || f.Viewer != "" && f.Assignees == AssigneeLogins

	for _, r := range rows {
		assignee := ""
		if r.Task != nil {
			assignee = r.Task.Assignee
		}

		claimant := claimedBy(f.People, assignee)
		author, claimed := r.Who.Author, claimant != nil && claimant != me
		wrote := f.Viewer != "" && forge.SameLogin(f.Viewer, author)

		r.Own = Own(f.People, r.Who.Person, f.Email, f.Viewer) || out.Is(assignee) || wrote && !claimed

		if r.Own || r.Who.Person == "" {
			continue
		}

		// a name the reader authored under too may be their own
		shared := slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, assignee) })
		r.Theirs = out.Settled || claimed || author != "" && f.Viewer != "" && !shared
	}

	return out
}

// Is reports the tracker name of the reader.
func (r Reader) Is(name string) bool { return r.Name != "" && strings.EqualFold(r.Name, name) }

// TrackerName is the tracker name the people map gives whoever commits as
// email and is signed in as login, "" with none.
func TrackerName(people []Person, email, login string) string {
	if p := mapped(people, email, login); p != nil {
		return p.Tracker
	}

	return ""
}

// MappedName is the name the people map gives them, "" with no entry.
func MappedName(people []Person, email, login string) string {
	if p := mapped(people, email, login); p != nil {
		return p.Name
	}

	return ""
}

func mapped(people []Person, email, login string) *Person {
	for i, p := range people {
		if login != "" && forge.SameLogin(p.Host, login) {
			return &people[i]
		}
	}

	for i, p := range people {
		if email != "" && slices.ContainsFunc(p.Emails, func(e string) bool { return strings.EqualFold(e, email) }) {
			return &people[i]
		}
	}

	return nil
}

// claimedBy is the person of the map who goes by assignee, nil with none.
func claimedBy(people []Person, assignee string) *Person {
	for i, p := range people {
		if assignee != "" && (strings.EqualFold(p.Tracker, assignee) || forge.SameLogin(p.Host, assignee)) {
			return &people[i]
		}
	}

	return nil
}

// authoredUnder is the assignees of the tasks whose own request the reader
// authored. A bundle's member has its lead's request, which says nothing of
// who the member is assigned to.
func authoredUnder(f Facts, rows []*row) []string {
	var out []string

	for _, r := range rows {
		if f.Viewer == "" || r.Lead != "" || r.Task == nil || r.Task.Assignee == "" ||
			!forge.SameLogin(f.Viewer, r.Who.Author) {
			continue
		}

		if !slices.ContainsFunc(out, func(n string) bool { return strings.EqualFold(n, r.Task.Assignee) }) {
			out = append(out, r.Task.Assignee)
		}
	}

	return out
}

// learned is the one name of names that is the reader's beyond doubt. A name
// the map claims, or one another login authored under too, is left out, and
// with several left none is chosen: a wrong one would hand the reader a
// teammate's whole backlog. With none learned now, the one an earlier read
// learned holds while nothing speaks against it.
func learned(f Facts, rows []*row, names []string) string {
	doubtful := func(name string) bool {
		return claimedBy(f.People, name) != nil || slices.ContainsFunc(rows, func(r *row) bool {
			// a name that is some author's login is no tracker name
			if r.Who.Author != "" && forge.SameLogin(r.Who.Author, name) {
				return true
			}

			return r.Lead == "" && r.Task != nil && strings.EqualFold(r.Task.Assignee, name) &&
				r.Who.Author != "" && !forge.SameLogin(f.Viewer, r.Who.Author)
		})
	}

	left := slices.DeleteFunc(slices.Clone(names), doubtful)

	switch {
	case len(left) == 1:
		return left[0]
	case f.KnownAs != "" && !doubtful(f.KnownAs):
		return f.KnownAs
	default:
		return ""
	}
}
