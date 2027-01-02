package statusview

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/runwait"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/tasktree"
)

// Stages, as `status <parent>` names them, one per row.
const (
	StageDone         = "done"
	stageShipped      = "shipped"
	stageAsking       = "asking"
	stageHalted       = "halted"
	stageImplementing = "implementing"
	stageReviewing    = "reviewing"
	stageResolving    = "resolving"
	stageJudging      = "judging"
	stagePlanning     = "planning"
	stagePlanned      = "planned"
	stageDrive        = "daemon" // f10 itself, at a step of its own
	stageAgent        = "agent"  // the agent, in a step the batch names
	stageWaiting      = "waiting"
	stageQueued       = "queued"
	stageNotStarted   = "not started"
)

// A TaskRow is one task as `status <parent>` lists it, and the shape its
// --json prints. A finished task with no branch left prints one alone.
type TaskRow struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url,omitempty"`
	Depth   int    `json:"depth"`
	After   string `json:"after,omitempty"`
	Stage   string `json:"stage"`
	Step    string `json:"step,omitempty"`
	PR      string `json:"pr,omitempty"`
	PRState string `json:"pr_state,omitempty"`
	Checks  string `json:"checks,omitempty"` // an open PR's head rollup: green, red or pending
	// Text says an open PR's description is behind its head, "" when it covers it
	Text  string `json:"text,omitempty"`
	Note  string `json:"note,omitempty"`
	Next  string `json:"next,omitempty"`
	Ask   string `json:"ask,omitempty"`
	Stuck string `json:"stuck,omitempty"` // why its batch cannot go on with it, as the batch noted
	Gates []gate `json:"gates,omitempty"`
	// Steps is the task's whole flow, entry by entry
	Steps []flowStep `json:"steps,omitempty"`
	// StageWord and Words are Stage and Step as a person reads them, "" where
	// the keys read well as they are
	StageWord string `json:"stage_word,omitempty"`
	Words     string `json:"words,omitempty"`
	// Doing is what its running batch does with it now
	Doing *drivestore.Doing `json:"doing,omitempty"`
}

// Finish settles the row's stage and the lines printed under it.
func (row *TaskRow) Finish(f lookaround.TaskFacts, baseDone bool) {
	row.Stage, row.Step = stageOf(f, baseDone)
	row.StageWord, row.Words = wordsOf(row.Stage, f.Run)

	// a shipped task whose finish drive holds says so where the step goes
	if row.Stage == stageShipped {
		for _, g := range row.Gates {
			if g.Step == "finish" && g.Via == viaDrive {
				row.Step = "finish: " + g.Text()
			}
		}
	}

	if row.Stage != stageAsking && row.Stage != StageDone {
		row.Doing = f.Doing
	}

	switch row.Stage {
	case stageAsking:
		row.Ask = f.Run.Ask
	case stageHalted:
		if f.Halt != nil {
			row.Note = f.Halt.Reason
		} else {
			row.Note, row.Next = f.Run.Note, f.Run.Next
		}
	default:
		if f.Run.Running() {
			row.Note, row.Next = f.Run.Note, f.Run.Next
		}
	}
}

// wordsOf is the stage and the step of a run in words, where its run tells
// them. A finish the batch holds and a wait keep the words they have.
func wordsOf(stage string, r *state.Run) (string, string) {
	if r == nil {
		return "", ""
	}

	switch stage {
	case stageImplementing, stageReviewing, stageResolving, stageJudging, stagePlanning:
		return state.Inline(lookaround.RunWord(r)), state.Inline(r.StepDoing())
	case stageAsking, stageHalted:
		return "", r.StepName()
	}

	return "", ""
}

// Shown is where the task stands as one phrase.
func (row *TaskRow) Shown() string {
	switch {
	case row.StageWord != "":
		return cmp.Or(row.Words, row.StageWord)
	case cmp.Or(row.Words, row.Step) != "":
		return row.Stage + ", " + cmp.Or(row.Words, row.Step)
	}

	return row.Stage
}

// GateColumn is the row's compact gates.
func (row *TaskRow) GateColumn() string {
	if len(row.Gates) == 0 {
		return ""
	}

	return compactGates(row.Gates)
}

func (row *TaskRow) stageShown() string { return cmp.Or(row.StageWord, row.Stage) }

// cells is the row's stage, step, gates and PR, and the lines under it.
func (row *TaskRow) cells(v RowView, withGates bool, faint lipgloss.Style) ([]tasktree.Cell, []tasktree.Note) {
	cells := []tasktree.Cell{{Text: row.stageShown()}, {Text: cmp.Or(row.Words, row.Step)}}

	if withGates {
		cells = append(cells, tasktree.Cell{Text: row.GateColumn()})
	}

	cells = append(cells, tasktree.Cell{Text: prColumn(*row)})

	if v.Term {
		stage, pr := StageStyle(row.Stage), row.PR

		cells[0].Render = func(s string) string { return stage.Render(s) }
		cells[1].Render = func(s string) string { return faint.Render(s) }
		cells[len(cells)-1].Render = func(s string) string { return render.Hyperlink(pr, s) }
	}

	// plain output prints no link, so a relayed tree keeps its urls as text
	notes := make([]tasktree.Note, 0, 5)
	if v.Plain {
		for _, u := range [][2]string{{"url", row.URL}, {"pr", row.PR}} {
			if u[1] != "" {
				notes = append(notes, tasktree.Note{Label: u[0], Text: u[1], Whole: true})
			}
		}
	}

	if gc := row.GateColumn(); v.Plain && gc != "" {
		notes = append(notes, tasktree.Note{Label: "gates", Text: gc})
	}

	for _, sub := range row.subLines() {
		notes = append(notes, tasktree.Note{Label: sub[0], Text: sub[1], Whole: sub[0] == "ask"})
	}

	return cells, notes
}

// subLines is what prints under a row: the ask, the halt reason and what
// unblocks it.
func (row *TaskRow) subLines() [][2]string {
	var out [][2]string

	note := "note"
	if row.Stage == stageHalted {
		note = "halt"
	}

	slow := ""
	if d := row.Doing; d != nil && d.Slow(time.Now()) && d.Look != "" {
		slow = "look at " + d.Look
	}

	for _, sub := range [][2]string{{"ask", row.Ask}, {"slow", slow}, {note, row.Note}, {"next", row.Next}, {"stuck", row.Stuck}} {
		if sub[1] != "" {
			out = append(out, sub)
		}
	}

	return out
}

// stageOf is the one mapping from a task's facts to its stage and step;
// baseDone says the base the task waits on is done.
func stageOf(f lookaround.TaskFacts, baseDone bool) (string, string) {
	r := f.Run

	// only a finish on record comes before a step under way: a merged request
	// still has its worktree to clean up
	recorded := f.Finished && f.FinishedFrom == lookaround.FinishedByLedger
	if f.Doing != nil && !recorded && (r == nil || r.Ask == "") {
		return doingStage(*f.Doing)
	}

	switch {
	case f.Finished || f.PR != nil && f.PR.Status == forge.Merged:
		return StageDone, "finish"
	case r != nil && r.Ask != "":
		return stageAsking, cmp.Or(r.LeafShown(), r.Furthest())
	case f.Halt != nil:
		return stageHalted, f.Halt.Skill
	case r != nil && r.Wait != "" && drivectl.StoppedRun(r):
		return stageWaiting, "on " + r.Wait
	case r != nil && drivectl.StoppedRun(r):
		return stageHalted, cmp.Or(r.LeafShown(), r.Furthest())
	case f.DrivePhase == drivestore.PhaseParked:
		return stageWaiting, "on " + cmp.Or(f.Base, "its base")
	case f.DrivePhase == drivestore.PhaseWaiting && f.DriveChecks:
		return stageWaiting, "for CI"
	case f.DrivePhase == drivestore.PhaseWaiting:
		return stageWaiting, "to finish after " + cmp.Or(f.Base, "its base")
	case r == nil && len(f.JoinWaits) > 0:
		return stageWaiting, drivectl.JoinWaitPhrase(f.JoinWaits, f.JoinPlan)
	case r == nil && f.Queued:
		return stageQueued, ""
	case r == nil && f.Base != "" && !baseDone && f.Driven:
		return stageWaiting, "after " + f.Base
	case r == nil && f.Base != "" && !baseDone:
		// only a drive holds a task for its base; nothing holds this one yet
		return stageNotStarted, "after " + f.Base
	case r == nil:
		return stageNotStarted, ""
	}

	switch r.Ship {
	case "running":
		switch r.Leaf {
		case "review":
			return stageReviewing, r.LeafShown()
		case "resolve":
			return stageResolving, r.LeafShown()
		case "judge":
			return stageJudging, r.LeafShown()
		default:
			return stageImplementing, cmp.Or(r.LeafShown(), "ship")
		}
	case "done":
		return stageShipped, cmp.Or(r.FinalShown(), "ship")
	}

	switch {
	case r.Capture == "running" || r.Plan == "running":
		return stagePlanning, r.Furthest()
	case r.Plan != state.Upcoming && r.Plan != "":
		return stagePlanned, "plan"
	}

	return stageNotStarted, ""
}

// doingStage is the stage and step of what a batch does with a task. The
// stage says who works, and the step is the phrase every surface prints.
func doingStage(d drivestore.Doing) (string, string) {
	line := d.Line(time.Now())

	switch d.By {
	case drivestore.ByDrive:
		return stageDrive, line
	case drivestore.ByAgent:
		return stageAgent, line
	}

	if line == stageQueued {
		return stageQueued, ""
	}

	return stageWaiting, strings.TrimLeft(strings.TrimPrefix(line, "waiting"), ": ")
}

// rowSource is what gathering rows reads from, bound once per status call.
type rowSource struct {
	Live   []*state.Run
	Events []ledger.Event // the rows read when ledger is nil
	// ledger reads the rows of the sessions that recorded ids
	ledger  func(ctx context.Context, ids ...string) []ledger.Event
	main    string       // where the branch records live
	storage storage.Root // where a live plan says a finished task came back
	prefix  string       // the task id prefix requests are matched by
	// Checkout is the task's branch and the checkout holding it, "" for none
	Checkout func(ctx context.Context, id, suffix string) (string, string)
	// Resolve is a reference as typed, in the project's id format; nil
	// takes it as written
	Resolve func(token string) string
	host    *hostops.Host
	// Driven holds every task id a running drive lists, bundle riders too
	Driven map[string]bool
	// Stuck is the note of each task whose agent shows as working long
	// after its run reported (stuckTasks)
	Stuck map[string]string
	// Doing is what the running batches do with their tasks
	Doing []drivestore.DoingOn
	// gates reads a task's gates; nil reads none
	gates func(ctx context.Context, id, branch, root string, run *state.Run) ([]gate, []flowStep)
	// Requests is every child's requests by upper-cased id, read once
	Requests map[string][]lookaround.PR
}

// RowsFrom builds a row per child from one host read of every child's
// requests, the local reads for each running beside the others', then
// decides the stages with each base's before its dependents'.
func (src rowSource) RowsFrom(ctx context.Context, kids []stack.ChildRow) []TaskRow {
	facts := make([]lookaround.TaskFacts, len(kids))
	rows := make([]TaskRow, len(kids))
	src.Requests = src.readRequests(ctx, kids)

	if src.ledger != nil {
		ids := make([]string, len(kids))
		for i, k := range kids {
			ids[i] = k.ID
		}

		src.ledger(ctx, ids...) // one read for every child, not one each
	}

	var wg sync.WaitGroup

	sem := make(chan struct{}, 4) // each row shells out to git

	for i, k := range kids {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			rows[i], facts[i] = src.Gather(ctx, k)
		})
	}

	wg.Wait()

	ids := make([]string, len(kids))
	for i, k := range kids {
		ids[i] = k.ID
	}

	lookaround.SettleBases(ids, func(i int) string { return facts[i].Base }, func(i, b int) {
		rows[i].Finish(facts[i], b >= 0 && rows[b].Stage == StageDone)
	})

	return rows
}

// Gather reads one task's facts: the live run in its checkout, else the
// ledger's last claim, the requests naming it (its branch's where it has
// one), and the base its branch records, else the tracker's.
func (src rowSource) Gather(ctx context.Context, k stack.ChildRow) (TaskRow, lookaround.TaskFacts) {
	row := TaskRow{
		ID: k.ID, Title: k.Title, URL: k.URL, Depth: k.Depth, After: k.After, Stuck: src.Stuck[strings.ToUpper(k.ID)],
	}
	f := lookaround.TaskFacts{
		Queued:      k.Queued,
		DrivePhase:  k.Phase,
		DriveChecks: k.OnChecks,
		JoinWaits:   k.Waits,
		JoinPlan:    k.WaitsPlan,
		Driven:      src.Driven[strings.ToUpper(k.ID)],
	}

	if k.Finished {
		f.Finished, f.FinishedFrom = true, lookaround.FinishedByTracker
	}

	branch, root := "", ""
	if src.Checkout != nil {
		branch, root = src.Checkout(ctx, k.ID, k.Suffix)
	}

	if d, ok := drivestore.DoingFor(src.Doing, k.ID, branch); ok {
		f.Doing = &d
	}

	if root != "" {
		if own, _ := taskRuns(InRoot(src.Live, root), k.ID); len(own) > 0 {
			// state.List sorts newest first
			f.Run = runwait.Settled(ctx, src.main, src.storage, branch, own[0])
		}
	}

	f.AddLedger(lookaround.FoldLedger(src.eventsOf(ctx, k.ID, branch), k.ID, src.idOf), src.storage.PlanLive(k.ID),
		k.Stated, tasksource.ClosedState(k.State))

	// another row may share the id's requests, so they are sorted as a copy;
	// a task with a branch reads that branch's requests only, since an older
	// merged request on another head says nothing about the work in it
	prs := slices.Clone(src.Requests[strings.ToUpper(k.ID)])
	if branch != "" {
		prs = slices.DeleteFunc(prs, func(p lookaround.PR) bool { return p.Head != branch })
	}

	f.SetPRs(prs)

	// the search is capped and lags a new request, so a branch the search
	// missed is read exactly; a request no id names, by the url the ledger kept
	for _, at := range []string{branch, f.PRURL} {
		if f.PR != nil || at == "" || src.host == nil {
			continue
		}

		if p, err := src.pullAt(ctx, at, branch); err == nil {
			f.SetPRs([]lookaround.PR{lookaround.NewPR(p)})
		}
	}

	if f.PR != nil {
		row.PR, row.PRState = f.PR.URL, f.PR.Status
		if f.PR.Status == forge.Open {
			row.Checks = f.PR.Checks

			f.PR.ReadText(ctx, src.main)
			row.Text = f.PR.Text
		}
	} else {
		row.PR = f.PRURL
	}

	var branchAfter string
	if branch != "" {
		branchAfter = branchmeta.Out(ctx, src.main, branch, branchmeta.After)
	}

	f.Base, f.BaseFrom = lookaround.BaseOf(branchAfter, f.PR, k.After)

	if src.gates != nil {
		row.Gates, row.Steps = src.gates(ctx, k.ID, branch, root, f.Run)
	}

	return row, f
}

// eventsOf is the task's ledger rows, its bundle lead's included.
func (src rowSource) eventsOf(ctx context.Context, id, branch string) []ledger.Event {
	if src.ledger == nil {
		return src.Events
	}

	return src.ledger(ctx, id, bundleLead(id, branch))
}

// idOf is token as an id. An empty token, a finish run with no argument
// from a session with no task, names nothing: resolving it would read the
// reader's own branch.
func (src rowSource) idOf(token string) string {
	if token == "" || src.Resolve == nil {
		return token
	}

	return src.Resolve(token)
}

// readRequests is every child's requests by upper-cased id, one host query
// for all of them. A failed read leaves each row to the url the ledger kept.
func (src rowSource) readRequests(ctx context.Context, kids []stack.ChildRow) map[string][]lookaround.PR {
	if src.host == nil || len(kids) == 0 {
		return nil
	}

	ids := make([]string, 0, len(kids))
	for _, k := range kids {
		if !slices.ContainsFunc(ids, func(id string) bool { return strings.EqualFold(id, k.ID) }) {
			ids = append(ids, k.ID)
		}
	}

	found, err := lookaround.TaskRequests(ctx, &src.host.Host, src.prefix, ids)
	if err != nil {
		return nil
	}

	out := make(map[string][]lookaround.PR, len(found))
	for id, prs := range found {
		out[strings.ToUpper(id)] = prs
	}

	return out
}

// RowView is how task rows print; plain is cut to a width and carries no
// urls, since a model reads it and runs `f10 task open --link` for one.
type RowView struct {
	Parent string // the parent's id, heading its children; "" for a task alone
	Width  int    // 0: no limit
	Term   bool
	Plain  bool
}

// stageOrder is the stages as a parent's heading counts them.
var stageOrder = []string{
	StageDone, stageShipped, stageAsking, stageHalted, stageImplementing, stageReviewing,
	stageResolving, stageJudging, stagePlanning, stagePlanned, stageDrive, stageAgent,
	stageWaiting, stageQueued, stageNotStarted,
}

// RenderRows prints the rows as a task tree under the parent's heading.
func RenderRows(w io.Writer, rows []TaskRow, v RowView) error {
	if len(rows) == 0 {
		_, err := fmt.Fprintln(w, "no children")

		return err
	}

	tree := tasktree.Tree{Align: true, Width: v.Width}
	if v.Parent != "" {
		tree.Head = v.Parent + "  " + stageCounts(rows)
	}

	links := render.LinksOn(v.Term)

	faint := lipgloss.NewStyle().Faint(true)
	if v.Term {
		tree.Label = func(s string) string { return faint.Render(s) }
	}

	// plain output keeps its rows narrow: the gates go on a line beneath
	withGates := !v.Plain && slices.ContainsFunc(rows, func(r TaskRow) bool { return r.GateColumn() != "" })

	tr := make([]tasksource.TreeRow, len(rows))
	for i, r := range rows {
		tr[i] = tasksource.TreeRow{ID: r.ID, Title: r.Title, URL: r.URL, Depth: r.Depth}
		links.Known("", r.ID, r.URL)
	}

	nodes := tasksource.SubtaskNodes(tr, tasksource.TreeOpts{
		TitleBelow: true,
		ID: func(i int) tasktree.Cell {
			c := tasktree.Cell{Text: stateGlyph(rows[i].Stage) + " " + rows[i].ID}
			if v.Term {
				glyph, id := stateGlyph(rows[i].Stage), links.ID("", rows[i].ID)
				c.Render = func(string) string { return glyph + " " + id }
			}

			return c
		},
		Extra: func(i int) ([]tasktree.Cell, []tasktree.Note) { return rows[i].cells(v, withGates, faint) },
	})

	return tree.Write(w, nodes)
}

// stateGlyph marks a row's stage at a glance: done, stopped, waiting on an
// answer, or anything else.
func stateGlyph(stage string) string {
	switch stage {
	case StageDone, stageShipped:
		return "✓"
	case stageHalted:
		return "✗"
	case stageAsking:
		return "?"
	}

	return "·"
}

// stageCounts is `4 done · 2 halted`, the stages in stageOrder.
func stageCounts(rows []TaskRow) string {
	n := map[string]int{}

	var words []string

	for _, st := range stageOrder {
		for _, r := range rows {
			if r.Stage != st {
				continue
			}

			word := r.stageShown()
			if n[word] == 0 {
				words = append(words, word)
			}

			n[word]++
		}
	}

	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = strconv.Itoa(n[w]) + " " + w
	}

	return strings.Join(parts, " · ")
}

// prColumn is `#128`, with the state beside it unless the PR is open, an
// open or merged PR's icon before it so the number reads as a PR. An open
// PR whose head rollup is red says so: the rollup counts every check, so
// finish, which counts only required ones where a branch declares any, may
// still merge it.
func prColumn(r TaskRow) string {
	if r.PR == "" {
		return ""
	}

	col := forge.PullNumber(r.PR)

	switch r.PRState {
	case "", forge.Open:
		if r.Checks == forge.Red {
			col += " checks red"
		}

		if r.Text != "" {
			col += " description " + r.Text
		}

		return statusGlyph(glyphOpenPR) + " " + col
	case forge.Merged:
		return statusGlyph(glyphMergedPR) + " " + col + " " + r.PRState
	}

	return col + " " + r.PRState
}

// The status tree's icons, by position in F10_STATUS_GLYPHS.
const (
	glyphOpenPR = iota
	glyphMergedPR
	glyphReview
	glyphJudge
)

// statusGlyph is a Nerd Font md-* icon, the only range that keeps one cell
// in Claude Code's output; F10_STATUS_GLYPHS replaces all four for a
// terminal without the font.
func statusGlyph(i int) string {
	glyphs := []string{"\U000F04C2", "\U000F062D", "\U000F0694", "\U000F029B"}
	if set := strings.Fields(os.Getenv("F10_STATUS_GLYPHS")); len(set) == len(glyphs) {
		glyphs = set
	}

	return glyphs[i]
}

// drivenTasks is every task a drive lists while its driver runs, by id,
// each bundle member on its own. A stopped drive holds nothing until it
// resumes, as its queue does not.
func drivenTasks(active []drivestore.Live) map[string]bool {
	out := map[string]bool{}

	for _, d := range active {
		if !d.Running {
			continue
		}

		for _, t := range d.Tasks {
			for _, id := range ref.TypedMembers(t.ID) {
				out[id] = true
			}
		}
	}

	return out
}

// stuckTasks is the note of every task a running batch says is stuck, by id,
// each bundle member on its own.
func stuckTasks(active []drivestore.Live) map[string]string {
	out := map[string]string{}

	for _, d := range active {
		for _, t := range d.Tasks {
			if !d.Running || t.Outcome != nil || t.Stuck == "" {
				continue
			}

			for _, id := range ref.TypedMembers(t.ID) {
				out[id] = t.Stuck
			}
		}
	}

	return out
}

// pullAt reads the request that decides branch the way finish does, in
// full since the row reads its trace block, and any other selector (a url
// the ledger kept) as itself.
func (src rowSource) pullAt(ctx context.Context, at, branch string) (forge.PR, error) {
	if at != branch {
		return src.host.PR(ctx, at)
	}

	return src.host.BranchPR(ctx, at)
}
