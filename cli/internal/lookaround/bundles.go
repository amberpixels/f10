package lookaround

import (
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
)

// An owedSign is one sign-off somebody still has to give.
type owedSign struct {
	key, who string
	viewer   bool
}

// branchLead is the lead of the bundle a local branch holds, "" for a
// branch naming no task.
func branchLead(prefix, name string, br Branch) string {
	if br.Task != "" {
		return ref.TypedLead(br.Task)
	}

	if members := ref.Members(prefix, name); members != nil {
		return members[0]
	}

	return ref.Match(prefix, name)
}

// basesOf reads what the facts know of the branches a request can merge
// into, for bundle.Bases.Absorbed.
func basesOf(f Facts) bundle.Bases {
	b := bundle.Bases{Default: f.Default, Open: map[string]bool{}, Live: map[string]bool{}, Landed: map[string]bool{}}

	for _, p := range f.PRs {
		if p.Status == forge.Open && p.Head != "" {
			b.Open[p.Head] = true
		}
	}

	if f.Local != nil {
		for name, br := range f.Local.Branches {
			if name != f.Default && branchLead(f.Prefix, name, br) != "" {
				b.Live[name] = true
			}
		}
	}

	// a head landed once its request merged into the default branch, into
	// a head that landed, or into a branch no task owns
	for changed := true; changed; {
		changed = false

		for _, p := range f.PRs {
			if p.Status != forge.Merged || p.Head == "" || b.Landed[p.Head] {
				continue
			}

			if p.Base == "" || p.Base == f.Default || b.Landed[p.Base] || !b.Open[p.Base] && !b.Live[p.Base] {
				b.Landed[p.Head], changed = true, true
			}
		}
	}

	return b
}

// absorb gives each task of an absorbed request the lead of the bundle its
// base branch belongs to: the open request on that branch, else the bundle
// that absorbed the branch itself, else the branch's own record.
func absorb(f Facts, absorbed []PR, find func(string) *row) {
	var leadOf func(branch string, depth int) string

	leadOf = func(branch string, depth int) string {
		if branch == "" || depth > len(absorbed) {
			return ""
		}

		for _, p := range f.PRs {
			if p.Status == forge.Open && p.Head == branch {
				if members := membersOf(f.Prefix, p); len(members) > 0 {
					return members[0]
				}
			}
		}

		for _, p := range absorbed {
			if p.Head == branch {
				return leadOf(p.Base, depth+1)
			}
		}

		if f.Local != nil {
			if br, ok := f.Local.Branches[branch]; ok {
				return branchLead(f.Prefix, branch, br)
			}
		}

		return ""
	}

	for i := range absorbed {
		p := &absorbed[i]
		lead := leadOf(p.Base, 0)

		// the branch's owner may itself ride in another task's bundle
		if lead != "" {
			if outer := find(lead).Lead; outer != "" {
				lead = outer
			}
		}

		for _, key := range membersOf(f.Prefix, *p) {
			r := find(key)
			r.absorbed = p

			if lead != "" && !strings.EqualFold(lead, key) {
				r.Lead = lead
			}
		}
	}
}

// isViewer reports who naming the board's reader, by the name the people
// map gives them, their host login, or an identity the map joins to them.
func isViewer(f Facts, who string) bool {
	if who == "" {
		return false
	}

	viewer := viewerName(f)

	switch {
	case viewer != "" && strings.EqualFold(who, viewer):
		return true
	case forge.SameLogin(who, f.Viewer):
		return true
	}

	return viewer != "" && strings.EqualFold(personOf(f.People, who, who, []string{who}), viewer)
}

// link joins each bundle's rows under its lead, in the order the task
// lists the sources: the branch record's riders, the state block's, then
// the tasks of the requests merged into the branch. It also reads each row's
// sign-off, and what its bar waits for.
func link(f Facts, rows []*row) {
	index := map[string]*row{}
	for _, r := range rows {
		index[strings.ToUpper(r.Key)] = r
	}

	viewer, login := viewerName(f), f.Viewer

	for _, r := range rows {
		r.viewer, r.viewerLogin = viewer, login

		if f.Local == nil {
			continue
		}

		if s, ok := f.Local.SignOffs[bundle.Key(r.Key)]; ok {
			r.signOff = &SignOff{Who: s.Who, Given: s.Given, By: s.By, At: s.At, Viewer: isViewer(f, s.Who)}
			r.SignOff = r.signOff
		}
	}

	for _, r := range rows {
		lead, ok := index[strings.ToUpper(r.Lead)]
		if r.Lead == "" || !ok || lead == r {
			continue
		}

		// a rider its merged request left open is a task of its own again
		if lead.PR != nil && lead.PR.Status == forge.Merged && r.declared() && r.tracked() {
			continue
		}

		r.In = lead.Key

		if lead.members == nil {
			lead.members = []*row{lead}
		}
	}

	for _, lead := range rows {
		if lead.members == nil {
			continue
		}

		var order []string

		if lead.Branch != nil {
			order = bundle.Join(order, lead.Branch.Riders...)
		}

		if b := lead.PR; b != nil && b.Block != nil {
			order = bundle.Join(order, b.Block.Riders...)
		}

		for _, r := range rows {
			if r.In == lead.Key {
				order = bundle.Join(order, r.Key)
			}
		}

		for _, key := range order {
			if m, ok := index[strings.ToUpper(key)]; ok && m.In == lead.Key {
				lead.members = append(lead.members, m)
			}
		}
	}

	for _, r := range rows {
		r.owed = r.ownOwed()
		r.bundleOwed = len(r.owed) > 0
	}

	// a lead's bar waits for every member's, and the whole bundle with it
	for _, lead := range rows {
		if lead.members == nil {
			continue
		}

		var all []owedSign
		for _, m := range lead.members {
			all = append(all, m.ownOwed()...)
		}

		lead.owed = all

		for _, m := range lead.members {
			m.bundleOwed = len(all) > 0
		}
	}
}

// ownOwed is the row's own sign-off where somebody still has to give it.
func (r *row) ownOwed() []owedSign {
	if s := r.signOff; s != nil && s.Who != "" && !s.Given {
		return []owedSign{{key: r.Key, who: s.Who, viewer: s.Viewer}}
	}

	return nil
}

// setBundle lists a lead's members, each with its own bar. The lead's own
// is read with only its own sign-off owed, since its row carries the bundle's.
func (r *row) setBundle() {
	if len(r.members) < 2 {
		return
	}

	b := &Bundle{}

	for _, m := range r.members {
		member := Member{Key: m.Key, Task: m.Task, SignOff: m.signOff}

		switch {
		case m.dropped:
		case m == r:
			all := r.owed
			r.owed = r.ownOwed()
			member.Progress = r.progress()
			r.owed = all
		default:
			member.Progress = m.Progress
		}

		if p := m.absorbed; p != nil {
			member.PR = &PRRef{
				Number: p.Number,
				Title:  p.Title,
				URL:    p.URL,
				State:  p.Status,
				Head:   p.Head,
				Base:   p.Base,
			}
		}

		b.Members = append(b.Members, member)
	}

	r.Bundle = b
}

// signMove writes the move a sign-off owed asks for, naming each task and
// its person, up to two and then a count. It is the reader's own move when
// every one of them is theirs to give.
func (r *row) signMove(p *Progress) bool {
	if len(r.owed) == 0 {
		return false
	}

	mine := !slices.ContainsFunc(r.owed, func(o owedSign) bool { return !o.viewer })

	names := make([]string, 0, 2)

	for _, o := range r.owed[:min(2, len(r.owed))] {
		if mine {
			names = append(names, o.key)
		} else {
			names = append(names, o.key+" ("+o.who+")")
		}
	}

	list := strings.Join(names, ", ")
	if more := len(r.owed) - len(names); more > 0 {
		list += " and " + strconv.Itoa(more) + " more"
	}

	switch one := r.owed[0]; {
	case mine && len(r.owed) == 1:
		p.Move = "sign off " + one.key
	case mine:
		p.Move = "sign off " + Plural(len(r.owed), "task") + ": " + list
	case len(r.owed) == 1:
		p.Move = "waiting for " + one.who + " to sign off " + one.key
	default:
		p.Move = "waiting for " + Plural(len(r.owed), "sign-off") + ": " + list
	}

	if mine {
		p.Mover, p.Who, p.Viewer = MoverPerson, r.viewer, true
		if p.Who == "" {
			p.Who = r.viewerLogin
		}
	} else {
		p.Mover, p.Who, p.Viewer = MoverBlocked, "", false
	}

	return true
}

// memberMove is the move of a task its bundle's merge lands: its own
// sign-off where one is owed, else nothing of its own.
func (r *row) memberMove(p *Progress) {
	p.Mover, p.Who, p.Viewer, p.Move = "", "", false, ""

	if r.signMove(p) {
		return
	}

	if r.In != "" {
		p.Move = "ships with " + r.In
	}
}
