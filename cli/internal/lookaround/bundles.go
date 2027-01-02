package lookaround

import (
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// ownOpen reports a member whose own request is still open: one other than
// its bundle's, so work the bundle does not hold yet.
func (r *row) ownOpen(lead *row) bool {
	return r != lead && r.open() && (lead.PR == nil || r.PR.Number != lead.PR.Number)
}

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

	// only a task's branch ships what merged into it, so a release branch
	// with an open request of its own absorbs nothing
	for _, p := range f.PRs {
		if p.Status == forge.Open && p.Head != "" && len(bundle.Delivers(f.Prefix, p.PR)) > 0 {
			b.Open[p.Head] = true
		}
	}

	if f.Local != nil {
		for name, br := range f.Local.Branches {
			lead := branchLead(f.Prefix, name, br)

			// a branch left behind by a finished task landed long ago, though
			// the request that landed it is older than the window
			if name != f.Default && lead != "" && !finishedNow(f.Local, lead) {
				b.Live[name] = true
			}
		}

		// an open request on a branch the record links to a task counts too
		for _, p := range f.PRs {
			if br, ok := f.Local.Branches[p.Head]; ok && p.Status == forge.Open &&
				branchLead(f.Prefix, p.Head, br) != "" {
				b.Open[p.Head] = true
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

// requestsOf is the facts as bundle.Requests reads them, for either view:
// every request read, and the task each branch belongs to.
func requestsOf(f Facts) bundle.Requests {
	r := bundle.Requests{Default: f.Default, Unread: f.BasesUnread}

	for _, p := range f.PRs {
		r.All = append(r.All, p.PR)
	}

	if f.Activity != nil {
		for _, t := range f.Activity.Requests {
			r.All = append(r.All, t.PR)
		}
	}

	r.All = append(r.All, f.Bases...)

	r.Owner = func(branch string) string {
		if f.Local != nil {
			if br, ok := f.Local.Branches[branch]; ok {
				if lead := branchLead(f.Prefix, branch, br); lead != "" {
					return lead
				}
			}
		}

		for _, p := range r.All {
			if p.Head == branch {
				if tasks := bundle.Delivers(f.Prefix, p); len(tasks) > 0 {
					return tasks[0]
				}
			}
		}

		return branchLead(f.Prefix, branch, Branch{})
	}

	return r
}

// absorb gives each task of an absorbed request the lead of its base
// branch's bundle. The open request on that branch names it, else the
// bundle that absorbed the branch itself, else the branch's own record.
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

		for _, key := range bundle.Delivers(f.Prefix, p.PR) {
			r := find(key)
			r.absorbed = p

			if lead != "" && !strings.EqualFold(lead, key) {
				r.Lead = lead
			}
		}
	}
}

// isViewer reports who naming the board's reader. It takes their name in the
// people map, their login, their tracker name and any identity the map
// joins to them.
func isViewer(f Facts, me Reader, who string) bool {
	if who == "" {
		return false
	}

	viewer := viewerName(f)

	switch {
	case viewer != "" && strings.EqualFold(who, viewer):
		return true
	case forge.SameLogin(who, f.Viewer), me.Is(who):
		return true
	}

	return viewer != "" && strings.EqualFold(personOf(f.People, who, who, []string{who}), viewer)
}

// link joins each bundle's rows under its lead: the branch record's riders,
// then the state block's, then the tasks merged into the branch. It also
// reads each row's sign-off, and what its bar waits for.
func link(f Facts, me Reader, rows []*row) {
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
			r.signOff = &SignOff{Who: s.Who, Given: s.Given, By: s.By, At: s.At, Viewer: isViewer(f, me, s.Who)}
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

		// a member whose own request is still open holds the bundle too: the
		// bundle is as far as its least advanced member
		for _, m := range lead.members {
			if m.ownOpen(lead) {
				m.followUp = true
				lead.waitsOn = append(lead.waitsOn, m)
			}
		}

		for _, m := range lead.members {
			m.bundleOwed = len(all) > 0 || len(lead.waitsOn) > 0
		}
	}
}

// memberWait writes the move of a bundle that waits for a member's own
// request, naming up to two members and then a count.
func (r *row) memberWait(p *Progress) bool {
	if len(r.waitsOn) == 0 {
		return false
	}

	names := make([]string, 0, 2)
	for _, m := range r.waitsOn[:min(2, len(r.waitsOn))] {
		names = append(names, m.Key)
	}

	list := strings.Join(names, ", ")
	if more := len(r.waitsOn) - len(names); more > 0 {
		list += " and " + strconv.Itoa(more) + " more"
	}

	word := "request"
	if len(r.waitsOn) > 1 {
		word = "requests"
	}

	p.Mover, p.Who, p.Viewer = MoverBlocked, "", false
	p.say(About{What: "waiting for the open " + word + " of " + list})

	return true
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
			all, waits := r.owed, r.waitsOn
			r.owed, r.waitsOn = r.ownOwed(), nil
			member.Progress = r.progress()
			r.owed, r.waitsOn = all, waits
		default:
			member.Progress = m.Progress
		}

		if p := m.absorbed; p != nil {
			member.PR = &PRRef{
				Number:   p.Number,
				Title:    p.Title,
				URL:      p.URL,
				State:    p.Status,
				Head:     p.Head,
				Base:     p.Base,
				HeldBy:   p.Standing.HeldBy,
				LandedOn: p.Standing.LandedOn,
			}
		}

		b.Members = append(b.Members, member)
	}

	r.Bundle = b
	r.Size = trackerdriver.SizeVeryLarge
}

// ownSignOffs reports sign-offs owed, every one of them the reader's to give.
func (r *row) ownSignOffs() bool {
	return len(r.owed) > 0 && !slices.ContainsFunc(r.owed, func(o owedSign) bool { return !o.viewer })
}

// signMove writes the move a sign-off owed asks for, naming each task and
// its person, up to two and then a count. It is the reader's own move when
// every one of them is theirs to give.
func (r *row) signMove(p *Progress) bool {
	if len(r.owed) == 0 {
		return false
	}

	mine := r.ownSignOffs()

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
		p.say(About{What: "sign off " + one.key})
	case mine:
		p.say(About{What: "sign off " + Plural(len(r.owed), "task"), Why: list})
	case len(r.owed) == 1:
		p.say(About{What: "waiting for " + one.who + " to sign off " + one.key})
	default:
		p.say(About{What: "waiting for " + Plural(len(r.owed), "sign-off"), Why: list})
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
	p.Mover, p.Who, p.Viewer = "", "", false
	p.say(About{})

	if r.memberWait(p) || r.signMove(p) {
		return
	}

	if r.In != "" {
		p.say(About{What: "ships with " + r.In, ShipsWith: r.In})
	}
}
