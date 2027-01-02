package lookaround

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agentwait"
	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/trace"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// Derive is the board from facts: one row per task or taskless request,
// staged by the first matching rule in docs/board.md, each naming its
// evidence. No clock and no I/O: now and since are the board's.
func Derive(f Facts, now, since time.Time) Board {
	b := Board{
		Version:     Version,
		GeneratedAt: now,
		View:        ViewState,
		Project:     f.Project,
		Window:      Window{Since: since},
		Sources:     f.Sources,
		Rows:        []Row{},
		People:      f.People,
		Viewer:      f.Viewer,
	}

	if b.Sources == nil {
		b.Sources = []Source{}
	}

	rows := gather(f, since)
	b.Reader = reader(f, rows)
	link(f, b.Reader, rows)

	for _, r := range rows {
		r.stage(f.Local != nil, since)
	}

	settleBases(rows)

	for _, r := range rows {
		if r.dropped {
			continue
		}

		r.next(f.Edition)
		r.Progress = r.progress()
		r.AgentHere = agentHere(f.Local, r)
	}

	// after every bar is read, since a lead lists its members' own
	for _, r := range rows {
		r.setBundle()
	}

	for _, r := range rows {
		if !r.dropped {
			b.Rows = append(b.Rows, r.Row)
		}
	}

	slices.SortStableFunc(b.Rows, func(a, c Row) int {
		if d := StateRank(a) - StateRank(c); d != 0 {
			return d
		}

		if a.Stage == StageNext {
			return priorityRank(a.Task) - priorityRank(c.Task)
		}

		return c.LastActivity.Compare(a.LastActivity)
	})

	return b
}

// A row is one Row under construction, with the facts it was built from.
type row struct {
	Row
	TaskFacts

	dropped bool
	// absorbed is the row's own request merged into another task's branch,
	// which ships it. members are a lead's bundle, itself first. signOff is
	// the row's own, owed the sign-offs its bar waits for (a lead's: its
	// whole bundle's) and bundleOwed says its bundle waits for one
	absorbed   *PR
	members    []*row
	signOff    *SignOff
	owed       []owedSign
	bundleOwed bool
	// waitsOn are a lead's members whose own request is still open, and
	// followUp marks such a member: its bar reads that request
	waitsOn  []*row
	followUp bool
	// place is the stage the row's own work reached, under any ask or block
	// laid over it: the step is read from it. viewer is the board's reader
	// as the people map names them
	place string
	// Asked is what the inbox holds of the task's question, nil for none
	Asked *Asked
	// wait is what its agent waits for in its own pane, nil for nothing
	wait        *AgentWait
	viewer      string
	viewerLogin string
}

func gather(f Facts, since time.Time) []*row {
	var rows []*row

	index := map[string]*row{}

	find := func(key string) *row {
		if r, ok := index[strings.ToUpper(key)]; ok {
			return r
		}

		r := &row{}
		r.Key = key
		index[strings.ToUpper(key)] = r
		rows = append(rows, r)

		return r
	}

	for _, t := range f.Tasks {
		r := find(t.ID)
		task := t
		r.Task = &task
		r.Size = task.Size
	}

	bases := basesOf(f)
	requests := requestsOf(f)

	var absorbed []PR

	for _, p := range f.PRs {
		p.Absorbed = bases.Absorbed(p.PR)
		p.Standing = requests.Standing(p.PR)
		p.Nested = p.Absorbed ||
			p.Status == forge.Merged && bases.Default != "" && p.Base != bases.Default && bases.Landed[p.Base]

		// a request closed unmerged is no request, and its number is kept
		// so an archived series of it is never counted as a merged part
		if p.Status == forge.Closed {
			for _, key := range membersOf(f.Prefix, p) {
				r := find(key)
				r.Replaced = append(r.Replaced, p.Number)
			}

			continue
		}

		// an absorbed request has not landed, whatever its age
		if p.Status == forge.Merged && p.MergedAt.Before(since) && !p.Absorbed {
			continue
		}

		members := membersOf(f.Prefix, p)

		// a request merged into a task's branch names its task where one is
		// declared, never by an id its title mentions
		if p.Absorbed {
			members = bundle.Delivers(f.Prefix, p.PR)
			absorbed = append(absorbed, p)
		}

		if len(members) == 0 {
			members = []string{f.Project.Ref(p.Number)}
		}

		// a bundle's request is every member's
		for i, key := range members {
			r := find(key)
			r.PRs = append(r.PRs, p)

			if i > 0 {
				r.Lead = members[0]
			}
		}
	}

	for _, r := range rows {
		r.SetPRs(r.PRs)
	}

	if f.Local != nil {
		// rows grows under local's own find calls, so it reads them through
		// the closure, never a copy of the slice
		local(f, find, func() []*row { return rows })
	}

	absorb(f, absorbed, find)

	// a member built in the bundle's branch has no request of its own, so
	// its bar reads the bundle's. find may add a lead's row, which is no
	// member, so the rows there now are the ones to visit
	for _, r := range rows {
		if r.Lead != "" && len(r.PRs) == 0 {
			r.SetPRs(slices.Clone(find(r.Lead).PRs))
		}
	}

	for _, r := range rows {
		r.fill()
		r.person(f.People)
	}

	return rows
}

// membersOf is the tasks a request names, lead first, from its most
// explicit source: the head branch, the title, the state block, a trailer.
// The block's riders join a lead the branch or the title spells alone.
func membersOf(prefix string, p PR) []string {
	if members := bundle.Named(prefix, p.Head, p.Title, p.Block); members != nil {
		return members
	}

	for _, t := range p.Trailers {
		if len(t.Tasks) > 0 {
			return t.Tasks
		}
	}

	return nil
}

// local attaches this machine's facts to the rows they name.
func local(f Facts, find func(string) *row, all func() []*row) {
	l := f.Local

	// one branch per task, picked by rank so every run picks the same one
	type candidate struct {
		name     string
		branch   Branch
		worktree *Worktree
		lead     string
	}

	best := map[string]candidate{}

	for _, name := range slices.Sorted(maps.Keys(l.Branches)) {
		br := l.Branches[name]

		members := append([]string{br.Task}, br.Riders...)
		if br.Task == "" {
			if members = ref.Members(f.Prefix, name); members == nil {
				members = []string{ref.Match(f.Prefix, name)}
			}
		}

		c := candidate{name: name, branch: br, lead: members[0]}

		for i := range l.Worktrees {
			if l.Worktrees[i].Branch == name {
				c.worktree = &l.Worktrees[i]
			}
		}

		for _, id := range members {
			if id == "" {
				continue
			}

			have, seen := best[strings.ToUpper(id)]
			if !seen ||
				rank(c.worktree != nil, c.branch.Task != "") >= rank(have.worktree != nil, have.branch.Task != "") {
				best[strings.ToUpper(id)] = c
			}
		}
	}

	for id, c := range best {
		r := find(id)
		b := c.branch
		r.Branch = &b
		r.Worktree = c.worktree
		r.Where.Branch = c.name

		if !strings.EqualFold(c.lead, id) {
			r.Lead = c.lead
		}
	}

	for i := range l.Runs {
		run := &l.Runs[i]
		if run.Task == "" {
			continue
		}

		for _, r := range append([]*row{find(run.Task)}, ridersOf(all(), run.Task)...) {
			if r.Run == nil || run.Updated.After(r.Run.Updated) {
				r.Run = run
			}
		}
	}

	// a rider has its lead's question and may have one of its own: the open
	// one counts, else the later, whatever order they are read in
	for _, id := range slices.Sorted(maps.Keys(l.Asks)) {
		asked := l.Asks[id]

		for _, r := range append([]*row{find(id)}, ridersOf(all(), id)...) {
			if r.Asked == nil || asked.over(*r.Asked) {
				r.Asked = &asked
			}
		}
	}

	for _, r := range all() {
		if d, ok := drivestore.DoingFor(l.Doing, r.Key, r.Where.Branch); ok {
			r.Doing = &d
		}
	}

	// a plan counts for a task in the project's id format or a transient
	// one, and an older slug's plan names no task
	for id := range l.Plans {
		if !l.Archived[id] && (strings.EqualFold(ref.Match(f.Prefix, id), id) || taskid.IsTransient(id)) {
			find(id).Plan = true
		}
	}

	for id, fd := range l.Findings {
		r := find(id)
		found := fd
		r.Findings = &found
	}

	for id, v := range l.Verdicts {
		find(id).Verdict = v
	}

	for id := range l.Finished {
		if finishedNow(l, id) {
			r := find(id)
			r.Finished, r.FinishedFrom = true, FinishedByLedger
		}
	}

	// only a parent the tracker still lists open gets a row: one closed since
	// drops off with no tracker read
	for _, r := range all() {
		for id := range l.Delivered {
			if strings.EqualFold(r.Key, id) {
				r.Delivered = true
			}
		}
	}

	for _, r := range all() {
		for id, at := range l.FinishedAt {
			if strings.EqualFold(r.Key, id) {
				r.FinishedAt = at
			}
		}

		for id, series := range l.Series {
			if strings.EqualFold(r.Key, id) {
				r.Series = slices.DeleteFunc(slices.Clone(series), func(s SeriesPart) bool {
					return slices.Contains(r.Replaced, s.PR)
				})
			}
		}
	}

	for _, r := range all() {
		if r.Worktree != nil {
			r.Where.Worktree = r.Worktree.Path

			if ws, ok := l.Workspaces[r.Worktree.Path]; ok {
				r.Where.Workspace = cmp.Or(ws.Label, ws.ID)
				r.Who.AgentStatus = ws.AgentStatus
			}

			// the one agent in a bundle's worktree is named after the lead
			if !requestKey(r.Key) {
				r.Who.Agent = AgentFor(cmp.Or(r.Lead, r.Key), r.Where.Branch, r.Worktree.Path)
			}
		}

		r.readAgent(l)

		if r.Branch != nil {
			r.Who.Model = r.Branch.Model
		}
	}
}

func (r *row) fill() {
	if p := r.PR; p != nil {
		r.Where.PR = &PRRef{
			Number: p.Number, Title: p.Title, URL: p.URL, State: p.Status, Draft: p.Draft, Head: p.Head, Base: p.Base,
			Mergeable: p.Mergeable, Checks: p.Checks, Text: p.Text,
			HeldBy: p.Standing.HeldBy, LandedOn: p.Standing.LandedOn,
		}
		r.Who.Author = p.Author
		r.Who.Assignees = p.Assignees
		r.Who.Reviewers = p.Reviewers

		if r.Where.Branch == "" {
			r.Where.Branch = p.Head
		}

		rf := &ReviewFacts{RemoteOpen: p.RemoteOpen}
		if p.Block != nil {
			rf.Step, rf.Round, rf.Open, rf.Asks = p.Block.Step, p.Block.Round, p.Block.Open, p.Block.Asks
		}

		for _, rv := range p.Reviews {
			switch rv.State {
			case forge.Approved:
				rf.Approvals++
			case forge.ChangesRequested:
				rf.ChangesRequested++
			}
		}

		if *rf != (ReviewFacts{}) {
			r.Review = rf
		}

		r.touch(p.UpdatedAt, p.MergedAt)
	}

	if r.Findings != nil {
		if r.Review == nil {
			r.Review = &ReviewFacts{}
		}

		if r.Findings.Round >= r.Review.Round {
			r.Review.Round, r.Review.Open = r.Findings.Round, r.Findings.Open
		}

		r.touch(r.Findings.At)
	}

	if r.Run != nil {
		r.touch(r.Run.Updated)
	}

	if r.Task != nil && r.Task.Assignee != "" {
		r.Who.Assignees = append([]string{r.Task.Assignee}, r.Who.Assignees...)
	}

	if r.PR != nil {
		for _, c := range r.PR.Commits {
			r.commit(c.Email)
		}
	}

	if r.Worktree != nil {
		for _, e := range r.Worktree.Emails {
			r.commit(e)
		}
	}

	var branchAfter, taskAfter string
	if r.Branch != nil {
		branchAfter = r.Branch.After
	}

	if r.Task != nil {
		taskAfter = r.Task.After
	}

	r.Base, r.BaseFrom = BaseOf(branchAfter, r.PR, taskAfter)
}

// BaseOf settles a task's base for status and the board alike: the base the
// branch records, else the request's state block, else the task's After line.
func BaseOf(branchAfter string, pr *PR, taskAfter string) (string, string) {
	var block *trace.State
	if pr != nil {
		block = pr.Block
	}

	switch {
	case branchAfter != "":
		return branchAfter, FromLocal
	case block != nil && block.After != "":
		return block.After, FromTrace
	case taskAfter != "":
		return taskAfter, FromGuessed
	}

	return "", ""
}

func (r *row) commit(email string) {
	if email == "" ||
		slices.ContainsFunc(r.Who.Committers, func(e string) bool { return strings.EqualFold(e, email) }) {
		return
	}

	r.Who.Committers = append(r.Who.Committers, email)
}

// person fills Who.Person. A host login claims the assignee too, since a
// tracker that is the host's issues names its assignees by login.
func (r *row) person(people []Person) {
	assignee := ""
	if r.Task != nil {
		assignee = r.Task.Assignee
	}

	r.Who.Person = personOf(people, assignee, r.Who.Author, r.Who.Committers)
}

func personOf(people []Person, assignee, author string, committers []string) string {
	committer := ""
	if len(committers) > 0 {
		committer = committers[0]
	}

	// a person claiming the assignee wins over one claiming the author,
	// whatever order the map lists them in
	byTracker := func(p Person) bool { return assignee != "" && strings.EqualFold(p.Tracker, assignee) }
	byHost := func(p Person) bool {
		return assignee != "" && forge.SameLogin(p.Host, assignee) ||
			author != "" && forge.SameLogin(p.Host, author)
	}
	byEmail := func(p Person) bool {
		return slices.ContainsFunc(committers, func(e string) bool {
			return slices.ContainsFunc(p.Emails, func(known string) bool { return strings.EqualFold(known, e) })
		})
	}

	for _, pick := range []func(Person) bool{byTracker, byHost, byEmail} {
		if i := slices.IndexFunc(people, pick); i >= 0 {
			return people[i].Name
		}
	}

	return cmp.Or(assignee, author, committer)
}

// Own reports whether a row grouped under person is the user's, who commits
// as email and is signed in to the host as login. The user is resolved
// through personOf, as the row was, so the two never disagree. With no
// people map a row groups under a login or an email, so both are tried.
func Own(people []Person, person, email, login string) bool {
	if person == "" {
		return false
	}

	var committers []string
	if email != "" {
		committers = []string{email}
	}

	for _, me := range []string{personOf(people, login, login, committers), personOf(people, "", "", committers)} {
		if me != "" && strings.EqualFold(me, person) {
			return true
		}
	}

	return false
}

// OwnAssignee reports whether a tracker task assigned to assignee is the
// user's, resolved as Own resolves a row's person.
func OwnAssignee(people []Person, assignee, email, login string) bool {
	return Own(people, personOf(people, assignee, "", nil), email, login)
}

// rank orders a task's candidate branches: a worktree first, then a
// config link, so the one being worked on wins.
func rank(worktree, linked bool) int {
	n := 0
	if worktree {
		n += 2
	}

	if linked {
		n++
	}

	return n
}

func ridersOf(rows []*row, lead string) []*row {
	var out []*row

	for _, r := range rows {
		if strings.EqualFold(r.Lead, lead) {
			out = append(out, r)
		}
	}

	return out
}

// touch keeps LastActivity in UTC so a board reads the same in every zone.
func (r *row) touch(times ...time.Time) {
	for _, t := range times {
		if t.After(r.LastActivity) {
			r.LastActivity = t.UTC()
		}
	}
}

func (r *row) live() bool { return r.Run != nil }

func (r *row) running() bool {
	return r.live() && (r.Run.Ship == "running" || r.Run.Plan == "running" || r.Run.Capture == "running")
}

func (r *row) stopped() bool {
	return r.live() && (state.Stopped(r.Run.Ship) || state.Stopped(r.Run.Plan) || state.Stopped(r.Run.Capture))
}

// asks reports a question the inbox holds open for the task. The run's own
// copy says less: it stays after the answer, and after the run is gone.
func (r *row) asks() bool { return r.Asked != nil && r.Asked.Open }

// answered reports the task's question answered and its agent not on yet:
// the run still stands at that question, or finish still waits for the word.
func (r *row) answered() bool {
	switch {
	case r.Asked == nil || r.Asked.Open:
		return false
	case r.Asked.Finish:
		return r.Asked.Waiting
	}

	return r.live() && r.Run.Ask != "" && (r.Run.AskAt.Equal(r.Asked.At) || r.Run.Ask == r.Asked.Text)
}

// under reports a step on record for the task: somebody works on it, or it
// waits for something the batch names. An open question comes before it, and
// so does a sign-off only the reader can give: that one is their move.
func (r *row) under() bool {
	if r.Doing == nil || r.asks() {
		return false
	}

	return r.Doing.Step != drivestore.StepSignOff || !r.ownSignOffs()
}

// readAgent reads what the row's agent waits for. With no agents listed, the
// run's own recorded dialog says it.
func (r *row) readAgent(l *Local) {
	// with no worktree, only a run under way ties the row to a session
	if r.Worktree == nil && !r.running() {
		return
	}

	if !l.HostRead {
		if r.Run == nil {
			return
		}

		if w, ok := l.Dialogs[r.Run.Session]; ok {
			r.waitFor(w, r.Where.Workspace)
		}

		return
	}

	for _, a := range r.agentsOf(l) {
		if a.Wait != nil {
			r.waitFor(*a.Wait, a.Workspace)

			return
		}
	}
}

// agentsOf is the agents that can be the row's: the one named for the task,
// else any in its worktree, since the host can drop a name for a while. A
// task worked on in another checkout, such as one planned in the main one,
// has the agent of its run's session, or the only one there.
func (r *row) agentsOf(l *Local) []PaneAgent {
	if r.Worktree != nil {
		agents := l.Workspaces[r.Worktree.Path].Agents
		if i := slices.IndexFunc(agents, func(a PaneAgent) bool { return a.Name == r.Who.Agent }); i >= 0 {
			return agents[i : i+1]
		}

		return agents
	}

	agents := l.Workspaces[r.Run.Root].Agents
	if i := slices.IndexFunc(agents, func(a PaneAgent) bool { return a.Session == r.Run.Session }); i >= 0 {
		return agents[i : i+1]
	}

	if len(agents) == 1 && agents[0].Session == "" {
		return agents
	}

	return nil
}

func (r *row) waitFor(w agentwait.Wait, workspace string) {
	r.wait = &AgentWait{Kind: w.Kind, Tool: w.Tool, Workspace: workspace}
	r.Who.AgentStatus = string(agentctl.StatusBlocked)
}

// agentHere reports an agent open in the row's worktree, which is who
// Forward sends to, nil where the host was not read.
func agentHere(l *Local, r *row) *bool {
	if l == nil || !l.HostRead {
		return nil
	}

	here := r.Worktree != nil && len(l.Workspaces[r.Worktree.Path].Agents) > 0

	return &here
}

// waits reports an agent that waits for a person in its own pane. A question
// of its own in the inbox comes first, answered or not: f10 shows that one
// blocked in its pane too. So does a step f10 takes itself, which goes on.
func (r *row) waits() bool {
	return r.wait != nil && r.Stage != StageDone && !r.asks() && !r.answered() && !r.driveAt()
}

// driveAt reports a step the daemon takes itself.
func (r *row) driveAt() bool { return r.under() && r.Doing.By == drivestore.ByDrive }

func (r *row) tracked() bool { return r.Task != nil && !closed(r.Task.Status) }

func (r *row) open() bool { return r.PR != nil && r.PR.Status == forge.Open }

type counts struct {
	Step              string
	Round, Open, Asks int
}

func (r *row) block() (counts, bool) {
	if r.PR == nil || r.PR.Block == nil {
		return counts{}, false
	}

	b := r.PR.Block

	return counts{Step: b.Step, Round: b.Round, Open: b.Open, Asks: b.Asks}, true
}

// reviewStep reads an entry as the flow names it: `review:local` is review.
func reviewStep(entry string) bool {
	step := flow.Parse(entry).Step

	return step == "review" || step == "resolve" || step == "judge"
}

// planJudge is a ship run at a judge its pipeline puts before implement:
// the plan is written and being checked, no code yet. The leaf's place
// tells the two judges of one pipeline apart, else its first entry counts.
func planJudge(run *state.Run) bool {
	if run.Ship != "running" {
		return false
	}

	if flow.Parse(run.Leaf).Step != "judge" {
		return false
	}

	at := run.At - 1
	if at < 0 || at >= len(run.Pipeline) || run.Pipeline[at] != run.Leaf {
		at = slices.Index(run.Pipeline, run.Leaf)
	}

	implement := slices.IndexFunc(run.Entries(), func(e flow.Entry) bool { return e.Step == "implement" })

	return at >= 0 && implement > at
}

// stage applies the rules in order. withLocal says the local collector
// ran, so an absence there is evidence. An ask and a block lie over the
// place the row's own work reached, and only a landed part comes before them.
func (r *row) stage(withLocal bool, since time.Time) {
	set := func(stage, from string) { r.Stage, r.StageFrom = stage, from }

	place, from := r.placed(withLocal, since)
	r.place = place

	// the stage, the bar and the next command agree: no finish is offered
	// while somebody still has to accept a task of the bundle
	if place == StageReady && r.bundleOwed {
		place, from = StageInReview, FromLocal
	}

	switch {
	case place == StageDone || place == StageMergedUnfinished:
		set(place, from)

	case r.asks():
		set(StageAsksWaiting, FromLocal)
	// the block counts a driven question too, and only a full read renews it:
	// one answered since, or an agent at work, is newer than its count
	case blockAsks(r) && !r.answered() && !r.running():
		set(StageAsksWaiting, FromTrace)

	// the stop was for the question, which is answered
	case r.answered() && place != "":
		set(place, from)

	// a run stopped by a conflict that is being settled is not blocked
	case r.stopped() && !r.under():
		set(StageBlocked, FromLocal)
	// a verdict file is never archived, so it holds only a task still
	// open or with a request in the window
	case (r.Verdict == "rethink" || r.Verdict == "stop") && !r.live() && (r.tracked() || r.PR != nil):
		set(StageBlocked, FromLocal)

	case place == "":
		r.dropped = true
	default:
		set(place, from)
	}
}

// placed is where the row's own work stands and its evidence, "" for a
// row with nothing to list.
func (r *row) placed(withLocal bool, since time.Time) (string, string) {
	switch {
	case r.landed(withLocal, since) && !r.heldOpen(withLocal):
		// only a worktree left on disk still holds work; a branch left
		// behind is a note on a done row
		finished := r.finishedMerge()

		r.Where.BranchLeft = !finished && r.Worktree == nil &&
			((withLocal && r.Branch != nil) || (r.PR.HeadExists != nil && *r.PR.HeadExists))

		switch {
		case withLocal && (r.Worktree != nil || r.driveAt() && !r.Finished) && !finished:
			return StageMergedUnfinished, FromLocal
		case withLocal:
			return StageDone, FromLocal
		default:
			return StageDone, FromGuessed
		}

	// merged into a branch that has not landed: its bundle's merge lands it
	case r.absorbed != nil && !r.followUp:
		return StageInReview, FromGuessed

	case r.readyTrace():
		return StageReady, FromTrace
	case r.readyGuessed():
		return StageReady, FromGuessed

	case r.running() && planJudge(r.Run):
		return StagePlanned, FromLocal
	case r.running() && r.Run.Ship == "running" && reviewStep(r.Run.Leaf):
		return StageInReview, FromLocal
	case withLocal && r.Findings != nil && r.Findings.Open > 0 && r.open():
		return StageInReview, FromLocal
	case blockInReview(r):
		return StageInReview, FromTrace
	case r.open() && (len(r.PR.Reviews) > 0 || len(r.PR.Reviewers) > 0 ||
		r.PR.Decision == forge.ChangesRequested || r.PR.RemoteOpen):
		return StageInReview, FromGuessed

	case r.open() && !r.PR.Draft && r.PR.Block != nil:
		return StagePROpen, FromTrace
	case r.open() && !r.PR.Draft:
		return StagePROpen, FromGuessed

	case r.running() && r.Run.Ship == "running":
		return StageImplementing, FromLocal
	case r.open() && r.PR.Draft:
		return StageImplementing, FromGuessed

	// local facts with no request behind them count for a task the
	// tracker still lists: a worktree or a plan left behind by a task
	// closed long ago is not work in flight. A worktree with work newer
	// than the task's finish is a later part, whatever the tracker says
	case r.tracked() && r.Worktree != nil && r.Worktree.Ahead > 0:
		return StageImplementing, FromLocal
	case r.reopened(withLocal) && r.Worktree.Tip.After(r.FinishedAt):
		return StageImplementing, FromLocal
	case r.live() && r.Run.Plan == "running":
		return StagePlanning, FromLocal
	// a worktree with nothing ahead is a started task with no code yet
	case r.tracked() && (r.Plan || r.Worktree != nil):
		return StagePlanned, FromLocal
	case r.reopened(withLocal):
		return StagePlanned, FromLocal

	// a parent whose subtasks all finished, which a batch or the watcher left open
	case r.Task != nil && !closed(r.Task.Status) && r.Delivered && !r.Finished:
		return StageReady, FromLocal
	case r.Task != nil && !closed(r.Task.Status):
		return StageNext, FromTracker

	default:
		return "", ""
	}
}

// readyTrace and readyGuessed are a request nothing holds back from a
// merge: its review clean by the state block, else approved on the host.
func (r *row) readyTrace() bool {
	return r.open() && !r.PR.Draft && mergeReady(r.PR.Mergeable) && r.PR.Checks != forge.Red && blockClean(r)
}

func (r *row) readyGuessed() bool {
	return r.open() && !r.PR.Draft && mergeReady(r.PR.Mergeable) &&
		r.PR.Checks != forge.Red && r.PR.Decision == forge.Approved && r.PR.Block == nil
}

// landed is the row's request merged in the window with no later part in
// flight after it.
func (r *row) landed(withLocal bool, since time.Time) bool {
	if r.PR == nil || r.PR.Status != forge.Merged || r.PR.Absorbed || r.PR.MergedAt.Before(since) {
		return false
	}

	if r.running() && r.Run.Updated.After(r.PR.MergedAt) {
		return false
	}

	// a finish older than this merge was an earlier part's, and the
	// worktree is then this request's own leftover
	return !r.reopened(withLocal) || r.FinishedAt.Before(r.PR.MergedAt)
}

// reopened is a task with a worktree holding work newer than its last
// finish: finish removes the worktree, so this one belongs to a later part.
func (r *row) reopened(withLocal bool) bool {
	if !withLocal || r.Worktree == nil || r.FinishedAt.IsZero() {
		return false
	}

	return r.Worktree.Tip.After(r.FinishedAt) || r.Plan || r.running()
}

// heldOpen is a merged request that declared a part of a task the tracker
// still lists, once its worktree is cleaned up: the task goes on.
func (r *row) heldOpen(withLocal bool) bool {
	return r.declared() && r.tracked() && (!withLocal || r.Worktree == nil || r.finishedMerge())
}

// finishedMerge reports the ledger's finish standing for the row's merged
// request: one older than the merge was an earlier part's.
func (r *row) finishedMerge() bool {
	return r.Finished && (r.FinishedAt.IsZero() || r.PR == nil || !r.FinishedAt.Before(r.PR.MergedAt))
}

// declared reports the row's request saying it delivers part of its task:
// in its state block, else by a `Part of #n` body with no closing keyword.
func (r *row) declared() bool {
	if r.PR == nil {
		return false
	}

	if r.PR.Block != nil && r.PR.Block.Part {
		return true
	}

	n := issueNumber(r.Key)

	return n != "" && partOf(r.PR.Body, n) && !forge.Closes(r.PR.Body, n)
}

// issueNumber is the digits a task id ends in, which on a host's own
// issues is the issue a body names.
func issueNumber(key string) string {
	at := len(key)
	for at > 0 && key[at-1] >= '0' && key[at-1] <= '9' {
		at--
	}

	if requestKey(key) {
		return ""
	}

	return key[at:]
}

func partOf(body, number string) bool {
	return regexp.MustCompile(`(?i)\bPart of #` + regexp.QuoteMeta(number) + `\b`).MatchString(body)
}

// partLanded reports a base whose part merged with nothing after it in
// flight, which is what releases a task built on it.
func (r *row) partLanded() bool {
	if r.Stage == StageDone || r.Stage == StageMergedUnfinished {
		return true
	}

	merged := len(r.Series) > 0 || (r.PR != nil && r.PR.Status == forge.Merged)

	return merged && !r.open() && !r.running() && r.Worktree == nil
}

func blockAsks(r *row) bool {
	b, ok := r.block()

	return ok && b.Asks > 0
}

// mergeReady: the host's merge state holds nothing back.
func mergeReady(mergeable string) bool {
	return mergeable != forge.Conflicts && mergeable != forge.Blocked && mergeable != forge.Behind
}

func blockClean(r *row) bool {
	b, ok := r.block()

	return ok && b.Round > 0 && b.Open == 0
}

func blockInReview(r *row) bool {
	b, ok := r.block()

	return ok && r.open() && reviewStep(b.Step) && b.Open > 0
}

// ClosedStatus reports a tracker status the board reads as closed.
func ClosedStatus(status string) bool { return closed(status) }

func closed(status string) bool { return forge.ClosedWord(status) }

// settleBases applies the base rule in dependency order: a row whose base
// row is not merged is blocked, unless a run is working on it or it is
// already past the point a base can hold it (done, merged, asking).
func settleBases(rows []*row) {
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.Key
	}

	SettleBases(keys, func(i int) string { return rows[i].Base }, func(i, b int) {
		if b < 0 {
			return
		}

		r, base := rows[i], rows[b]

		// merging releases a dependent; the base's leftover worktree or
		// branch is its own chore
		holds := !base.dropped && !base.partLanded()

		// an absorbed task's work is in its base's branch, so nothing waits
		if holds && !r.running() && !r.dropped && !earlyStage(r.Stage) && r.absorbed == nil {
			r.Stage, r.StageFrom = StageBlocked, r.BaseFrom
			r.BlockedBy = []string{base.Key}
		}
	})
}

// earlyStage is a stage the base rule never overrides: the rules before it.
func earlyStage(stage string) bool {
	return stage == StageDone || stage == StageMergedUnfinished || stage == StageAsksWaiting || stage == StageBlocked
}

func priorityRank(t *Task) int {
	if t == nil {
		return len(trackerdriver.Priorities)
	}

	if i, ok := trackerdriver.PriorityRank(t.Priority); ok {
		return i
	}

	return len(trackerdriver.Priorities)
}
