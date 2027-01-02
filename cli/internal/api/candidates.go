package api

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/candidates"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/scope"
)

// poolView is the pool of Now's candidates beside what its candidates are drawn as.
type poolView struct {
	pool   candidates.Pool
	rows   map[string]lookaround.Row
	tasks  map[string]lookaround.PoolTask // by id, upper case
	readAt time.Time
	notes  []string
}

// poolOf builds the pool of what could join Now from the saved board, the
// saved pool and the person's marks. Nothing in it asks the host or the tracker.
//
//nolint:funlen // one input, gathered field by field
func (src daySources) poolOf(n onTable, rows map[string]lookaround.Row, facts map[string]day.Fact) poolView {
	v := poolView{rows: rows, tasks: map[string]lookaround.PoolTask{}}

	own, known := func(string) bool { return true }, false

	var pool []lookaround.PoolTask

	if src.pool != nil {
		if saved, ok := src.pool(); ok {
			pool, v.readAt = saved.Tasks, saved.ReadAt
			if saved.Known {
				own, known = saved.Own, true
			}

			if note := unnamedNote(saved); note != "" {
				v.notes = append(v.notes, note)
			}
		}
	}

	in := candidates.Input{Removed: map[string]string{}}
	whose := src.whose()
	order := maps.Clone(facts)

	if order == nil {
		order = map[string]day.Fact{}
	}

	for _, k := range slices.Sorted(maps.Keys(rows)) {
		row := rows[k]
		if row.Task == nil {
			continue
		}

		f := facts[day.Key(k)]
		if f.Known && f.Step == lookaround.StepDone {
			in.Out = append(in.Out, row.Task.ID)

			continue
		}

		// a bundle's member is no candidate: its lead stands for it
		if row.In != "" {
			in.Out = append(in.Out, row.Task.ID)

			continue
		}

		mine, taken := whose(row)
		pr := row.Where.PR

		in.Rows = append(in.Rows, candidates.Row{
			ID: row.Task.ID, Mine: mine, Taken: taken,
			Started:  f.Known && f.Step != lookaround.StepIdea,
			Request:  pr != nil && pr.State == forge.Open,
			Priority: row.Task.Priority, Status: row.Task.Status,
		})
	}

	statuses := make([]string, 0, len(pool))
	byCategory := map[string]string{}

	for _, t := range pool {
		k := strings.ToUpper(t.ID)
		v.tasks[k] = t

		statuses = append(statuses, t.Status)

		if t.Category != "" {
			byCategory[t.Status] = t.Category
		}

		if _, ok := order[day.Key(t.ID)]; !ok {
			order[day.Key(t.ID)] = day.Fact{Known: true, Step: lookaround.StepIdea}
		}

		task := candidates.Task{
			ID: t.ID, Status: t.Status, Priority: t.Priority, After: t.After, Parent: t.Parent, Mentions: t.Mentions,
			Unassigned: t.Assignee == "", Mine: t.Assignee != "" && (!known || own(t.Assignee)),
		}

		// a row can only take a task away: a teammate's branch on it makes it
		// theirs, and a row nobody is named on says nothing of the assignee
		if row, held := rows[k]; held && row.Who.Person != "" {
			if mine, taken := whose(row); !mine && !taken {
				task.Mine, task.Unassigned = false, false
			}
		}

		in.Pool = append(in.Pool, task)
	}

	in.Config = candidates.Settle(src.declared, statuses, byCategory)
	v.notes = append(v.notes, in.Config.Notes...)

	for _, t := range n.tasks {
		in.Out = append(in.Out, t.ID)

		if t.State == day.Planned {
			in.Planned = append(in.Planned, t.ID)
		}
	}

	// the saved board can be older than what ended a task. One read since
	// that shows it open again is believed
	for _, t := range n.ended {
		if !n.again[strings.ToUpper(t.ID)] {
			in.Out = append(in.Out, t.ID)
		}
	}

	for _, p := range n.putOff {
		in.PutOff = append(in.PutOff, candidates.PutOff{
			ID: p.Task, Reason: p.Reason, At: p.At, BackOn: p.BackOn, DayNamed: p.DayNamed,
		})
	}

	for _, b := range n.sentBack {
		in.Removed[b.Task] = b.Reason
	}

	if src.marks != nil {
		in.Marks = marksOf(src.marks())
	}

	in.Order = func(ids []string) []string { return day.ByFacts(ids, order, "", src.now) }
	in.Title = v.title
	v.pool = candidates.Build(in)

	return v
}

// unnamedNote says what to write in the people map where nothing tells the
// reader's tracker name and the pool holds tasks assigned to other names
// alone. It is "" otherwise.
func unnamedNote(p board.SavedPool) string {
	me := p.Unnamed
	if me == nil {
		return ""
	}

	assigned := false

	for _, t := range p.Tasks {
		if t.Assignee != "" && p.Own(t.Assignee) {
			return ""
		}

		assigned = assigned || t.Assignee != ""
	}

	if !assigned {
		return ""
	}

	const (
		lead = "nothing says which tracker name is yours, so every assigned task counts as a teammate's: "
		name = "tracker: <your name in the tracker>"
		file = " in ~/.f10/" + scope.BoardConfigFile
	)

	if me.Entry != "" {
		return lead + "add `" + name + "` to " + me.Entry + "'s entry under `people`" + file
	}

	known := "host: " + me.Login
	if me.Login == "" {
		known = "emails: [" + me.Email + "]"
	}

	return lead + "add `- {name: <you>, " + name + ", " + known + "}` under `people`" + file
}

// marksOf decodes the person's marks, oldest first. A row that does not
// decode is skipped.
func marksOf(events []ledger.Event, _ error) []candidates.Mark {
	var out []candidates.Mark

	for _, e := range events {
		p, err := ledger.Decode[*ledger.CandidateMarkedPayload](e)
		if err != nil || p.GetTask() == "" {
			continue
		}

		out = append(out, candidates.Mark{
			Task: p.GetTask(), Hidden: p.GetHidden(), Priority: p.GetPriority(), Status: p.GetStatus(),
			Rule: p.GetRule(), At: e.At,
		})
	}

	return out
}

// listed is the candidates an answer holds and how many it leaves out: what
// query finds, else the pool up to its limit, or whole with all.
func (v poolView) listed(query string, all bool) ([]candidates.Candidate, int) {
	switch {
	case strings.TrimSpace(query) != "":
		return v.pool.Find(query, v.title), 0
	case all:
		return v.pool.All, 0
	}

	return v.pool.Listed, v.pool.More
}

// title is the task's title as the board or the pool holds it, "" with none.
func (v poolView) title(id string) string {
	k := strings.ToUpper(id)
	if r := v.rows[k]; r.Task != nil && r.Task.Title != "" {
		return r.Task.Title
	}

	return v.tasks[k].Title
}

// ref is the task's ref from the board, else the pool, else other.
func (v poolView) ref(id string, other func(string) *f10v1.TaskRef) *f10v1.TaskRef {
	k := strings.ToUpper(id)
	if r := v.rows[k]; r.Task != nil && r.Task.Title != "" {
		return boardTaskOf(r.Task).GetRef()
	}

	if t, ok := v.tasks[k]; ok {
		return &f10v1.TaskRef{Id: t.ID, Title: t.Title, Url: t.URL, ApiUrl: t.APIURL}
	}

	if other != nil {
		return other(id)
	}

	return &f10v1.TaskRef{Id: id}
}

// message is one candidate as the API gives it.
func (src daySources) message(
	v poolView, c candidates.Candidate, other func(string) *f10v1.TaskRef,
) *f10v1.DayCandidate {
	row := v.rows[strings.ToUpper(c.ID)]
	out := &f10v1.DayCandidate{
		Task: v.ref(c.ID, other), Removed: c.Removed, Reason: c.Reason, Hidden: c.Hidden,
		Priority: c.Priority, Status: c.Status,
		Why:      &f10v1.CandidateWhy{Rule: c.Rule, Text: c.Why, Relation: c.Relation, TakenOver: c.TakenOver},
		Progress: progressOf(row, src.place.Project),
		PutOff:   c.PutOff,
		Size:     src.sizeOf(c.ID, cmp.Or(row.Size, v.tasks[strings.ToUpper(c.ID)].Size)),
	}

	if c.PutOff {
		out.PutOffAt = timestamppb.New(c.PutOffAt)
		out.BackOn, out.DayNamed = c.BackOn, c.DayNamed
	}

	if c.Related != "" {
		out.Why.Related = v.ref(c.Related, other)
	}

	if pr := row.Where.PR; pr != nil {
		out.Pr = prRefOf(pr)
	}

	return out
}

// candidatesMax is how many candidates Now lists before it only counts them.
const candidatesMax = 8

// candidates is the head of Now's pool, at most candidatesMax, with the
// count of the rest: the same list GetCandidates reads.
func (src daySources) candidates(
	n onTable, rows map[string]lookaround.Row, facts map[string]day.Fact,
	ref func(string) *f10v1.TaskRef,
) ([]*f10v1.DayCandidate, int32) {
	v := src.poolOf(n, rows, facts)

	head := v.pool.All
	if len(head) > candidatesMax {
		head = head[:candidatesMax]
	}

	out := make([]*f10v1.DayCandidate, 0, len(head))
	for _, c := range head {
		out = append(out, src.message(v, c, ref))
	}

	return out, int32(len(v.pool.All) - len(head)) //nolint:gosec // a count of tasks
}

// nowPool is the pool of what could join Now, with what draws it.
func (s *dayService) nowPool(src daySources) (poolView, error) {
	rows := src.rows()

	n, err := src.table(rows)
	if err != nil {
		return poolView{}, err
	}

	facts := src.factsOf(n.tasks, rows, s.poll().StatusOf(src.key).States)

	return src.poolOf(n, rows, facts), nil
}

func (s *dayService) GetCandidates(
	ctx context.Context, req *connect.Request[f10v1.GetCandidatesRequest],
) (*connect.Response[f10v1.GetCandidatesResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	v, err := s.nowPool(src)
	if err != nil {
		return nil, err
	}

	out := &f10v1.GetCandidatesResponse{Date: src.today(), Notes: v.notes}
	if !v.readAt.IsZero() {
		out.ReadAt = timestamppb.New(v.readAt)
	}

	listed, more := v.listed(m.GetQuery(), m.GetAll())
	out.More = int32(more) //nolint:gosec // a count of tasks

	// a task put off or sent back can be on neither the board nor the pool
	var ids []string

	for _, c := range slices.Concat(listed, v.pool.Hidden) {
		if v.title(c.ID) == "" {
			ids = append(ids, c.ID)
		}
	}

	ref := src.namer(v.rows, ids)

	for _, c := range listed {
		out.Candidates = append(out.Candidates, src.message(v, c, ref))
	}

	for _, c := range v.pool.Hidden {
		out.Hidden = append(out.Hidden, src.message(v, c, ref))
	}

	return connect.NewResponse(out), nil
}

func (s *dayService) MarkCandidate(
	ctx context.Context, req *connect.Request[f10v1.MarkCandidateRequest],
) (*connect.Response[f10v1.MarkCandidateResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	if err := s.mark(src, m.GetTask(), m.GetHidden()); err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.MarkCandidateResponse{}), nil
}

// mark records the person's word that task is hidden from the pool, or is
// back in it, with what is true of the task now.
func (s *dayService) mark(src daySources, task string, hidden bool) error {
	v, err := s.nowPool(src)
	if err != nil {
		return err
	}

	c, held := v.pool.Holds(task)
	if !held {
		return invalid("task " + cmp.Or(strings.TrimSpace(task), `""`) + " is not among the candidates")
	}

	return src.write(ledger.CandidateMarked, ledger.Observed, c.ID, &f10v1.CandidateMarked{
		Task: c.ID, Hidden: hidden, Priority: c.Priority, Status: c.Status, Rule: c.Rule,
	})
}

// hidden refuses a proposal that places a task the person marked as not a
// candidate, unless they added it to Now themselves since. So a hidden task
// stays out of Now whatever the proposal was made from.
func (src daySources) hidden(n onTable, rows map[string]lookaround.Row, items []*f10v1.DayItem) error {
	v := src.poolOf(n, rows, src.factsOf(n.tasks, rows, nil))

	for i, it := range items {
		c, held := v.pool.Holds(it.GetTask())
		if !held || !c.Hidden {
			continue
		}

		return invalid(fmt.Sprintf(
			"tasks[%d]: %s is marked as not a candidate, and such a task gets into Now only by the person's word\n"+
				"fix: leave it out, or bring it back with `%s now unhide %s` when they asked for it",
			i, it.GetTask(), src.ed.CLI(), it.GetTask(),
		))
	}

	return nil
}
