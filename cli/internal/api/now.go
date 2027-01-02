package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
)

const (
	// untouchedAfter is how long nothing has to happen to a task of Now
	// before the list says so.
	untouchedAfter = 7 * 24 * time.Hour
	// manyOpen is the most open tasks that still count as a few.
	manyOpen = 10
	// finishedMax is how many finished tasks Now lists before it only
	// counts them.
	finishedMax = 20
)

func (s *dayService) GetNow(
	ctx context.Context, req *connect.Request[f10v1.GetNowRequest],
) (*connect.Response[f10v1.GetNowResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	if m.GetCheck() {
		s.check(ctx, src)
	}

	n, err := s.now(src)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.GetNowResponse{Now: n}), nil
}

func (s *dayService) ProposeNow(
	ctx context.Context, req *connect.Request[f10v1.ProposeNowRequest],
) (*connect.Response[f10v1.ProposeNowResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	if err := propose(src, m.GetProposal()); err != nil {
		return nil, err
	}

	n, err := s.now(src)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.ProposeNowResponse{Now: n}), nil
}

func (s *dayService) EditNow(
	ctx context.Context, req *connect.Request[f10v1.EditNowRequest],
) (*connect.Response[f10v1.EditNowResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	if err := edit(src, m.GetEdit()); err != nil {
		return nil, err
	}

	n, err := s.now(src)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.EditNowResponse{Now: n}), nil
}

func (s *dayService) PutOff(
	ctx context.Context, req *connect.Request[f10v1.PutOffRequest],
) (*connect.Response[f10v1.PutOffResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	backOn, named, err := takeOff(src, m)
	if err != nil {
		return nil, err
	}

	n, err := s.now(src)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.PutOffResponse{Now: n, BackOn: backOn, DayNamed: named}), nil
}

func (s *dayService) GetFinished(
	ctx context.Context, req *connect.Request[f10v1.GetFinishedRequest],
) (*connect.Response[f10v1.GetFinishedResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	out, err := finished(src, m.GetFrom(), m.GetTo(), m.GetZone())
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(out), nil
}

// onTable is Now's fold with the board laid over it. The board knows what no
// row says: that a task has a later part, or which bundle it ships in.
type onTable struct {
	fold day.Now
	// entries are the open tasks as the ledger names them, and tasks the
	// reader's among them. left are the teammates' rows taken out
	entries []day.Task
	tasks   []day.Task
	left    []lookaround.Row
	// ended are the tasks that left Now by ending, as they last stood
	ended    []day.Task
	putOff   []day.PutOff
	sentBack []day.SentBack
	landed   []day.Landing
	// again are the ended tasks the board, read since, shows open once more
	again map[string]bool
	// bundled are the tasks that ended with their bundle's finish, which no
	// row of their own says yet
	bundled []bundledEnd
	// day is the working day the list is read on, nil with no calendar, and
	// changes when it reads differently with nothing done
	day     *calendar.Workday
	changes time.Time
}

// A bundledEnd is a member of a bundle that a finish of its lead ended.
type bundledEnd struct {
	task   string
	lead   lookaround.Row
	finish day.Finish
}

// recordable reports an end no merge will record: the bundle had no request
// left to merge.
func (b bundledEnd) recordable() bool {
	pr := b.lead.Where.PR

	return b.finish.WontDo || pr == nil || pr.State == forge.Closed
}

// leadOf is the id a task goes by: its bundle's lead for a member.
func leadOf(rows map[string]lookaround.Row, id string) string {
	row := rows[strings.ToUpper(id)]
	if row.In == "" {
		return id
	}

	return cmp.Or(rows[strings.ToUpper(row.In)].Key, row.In)
}

// bundleEnded reports a member's bundle that ended after since: its lead's
// request merged, or the lead was finished or closed with none.
func (n onTable) bundleEnded(lead lookaround.Row, since time.Time) (day.Finish, bool) {
	if f, ok := n.fold.Finishes[strings.ToUpper(lead.Key)]; ok && !f.At.Before(since) {
		return f, true
	}

	return day.Finish{}, lead.Where.PR != nil && lead.Where.PR.State == forge.Merged
}

// stillOpen reports a task the fold took as ended that the board shows open.
func (n onTable) stillOpen(s day.Settled, rows map[string]lookaround.Row) bool {
	row, held := rows[strings.ToUpper(s.ID)]
	if !held {
		return false
	}

	if s.Tracker {
		// the tracker opened it again, and no read recorded that yet
		return row.Task != nil && row.Task.Status != "" && !lookaround.ClosedStatus(row.Task.Status)
	}

	if f, ok := n.fold.Finishes[strings.ToUpper(s.ID)]; ok && f.WontDo && !f.At.Before(s.At) {
		return false
	}

	// a member's own request only merged into the bundle's branch
	if row.In != "" {
		_, ended := n.bundleEnded(rows[strings.ToUpper(row.In)], s.JoinedAt)

		return !ended
	}

	p, pr := row.Progress, row.Where.PR
	if p == nil || p.Step == lookaround.StepDone {
		return false
	}

	// a row whose request is the one that landed is older than the landing
	if pr != nil && pr.State == forge.Open {
		return s.PR != 0 && pr.Number != s.PR
	}

	return p.Part > 1
}

// endedInBundle notes a task that its bundle's finish ended after since, and
// reports whether it did. A merge is recorded by the check, with the host's
// time, so only a finish row counts here.
func endedInBundle(n *onTable, rows map[string]lookaround.Row, id string, since time.Time) (day.Finish, bool) {
	row := rows[strings.ToUpper(id)]
	if row.In == "" {
		return day.Finish{}, false
	}

	lead := rows[strings.ToUpper(row.In)]

	f, ended := n.bundleEnded(lead, since)
	if !ended || f.At.IsZero() {
		return day.Finish{}, false
	}

	n.bundled = append(n.bundled, bundledEnd{id, lead, f})

	// one landing for the bundle, unless a row says it already
	if !f.WontDo && !slices.ContainsFunc(n.landed, func(l day.Landing) bool {
		return strings.EqualFold(l.Task, lead.Key) && !l.At.Before(since)
	}) {
		n.landed = append(n.landed, day.Landing{Task: lead.Key, At: f.At})
	}

	return f, true
}

// openAgain reports an ended task that is open on a board read since it
// ended. An older board says nothing: it was read while the task was open.
func (src daySources) openAgain(t day.Task, rows map[string]lookaround.Row, pool board.SavedPool) bool {
	if !pool.ReadAt.After(t.LandedAt) {
		return false
	}

	if row, held := rows[strings.ToUpper(t.ID)]; held {
		return row.Progress != nil && row.Progress.Step != lookaround.StepDone &&
			(row.Task == nil || !lookaround.ClosedStatus(row.Task.Status))
	}

	return slices.ContainsFunc(pool.Tasks, func(p lookaround.PoolTask) bool {
		return strings.EqualFold(p.ID, t.ID) && !lookaround.ClosedStatus(p.Status)
	})
}

// table is Now as every reader of it takes it.
//
//nolint:gocognit,cyclop // the lists, in the order one takes a task from the next
func (src daySources) table(rows map[string]lookaround.Row) (onTable, error) {
	events, err := src.events()
	if err != nil {
		return onTable{}, err
	}

	n := onTable{fold: day.FoldNow(events)}
	n.putOff, n.sentBack, n.landed = n.fold.PutOff, n.fold.SentBack, slices.Clone(n.fold.Landed)

	for _, s := range n.fold.Settled {
		switch {
		case !n.stillOpen(s, rows):
			n.ended = append(n.ended, s.Task)
		case s.PutOff != nil:
			n.putOff = append(n.putOff, *s.PutOff)
		case s.SentBack != nil:
			n.sentBack = append(n.sentBack, *s.SentBack)
		default:
			t := s.Task
			t.State, t.LandedAt = day.Planned, time.Time{}

			if n.fold.Known(t.ID, t.PR) {
				t.PR, t.Additions, t.Deletions = 0, 0, 0
			}

			n.entries = append(n.entries, t)
		}
	}

	// a request that closed can be open again, or have a newer one
	reopened := func(t day.Task) day.Task {
		row := rows[strings.ToUpper(t.ID)]

		if pr := row.Where.PR; row.In == "" && pr != nil && pr.State == forge.Open {
			if t.State = day.Planned; pr.Number != t.PR {
				t.PR, t.Additions, t.Deletions = pr.Number, 0, 0
			}

			t.LandedAt = time.Time{}
		}

		return t
	}

	for _, t := range n.fold.Tasks {
		if f, ended := endedInBundle(&n, rows, t.ID, t.JoinedAt); ended {
			t.State, t.LandedAt = day.Finished, f.At
			n.ended = append(n.ended, t)

			continue
		}

		n.entries = append(n.entries, reopened(t))
	}

	n.putOff = slices.DeleteFunc(slices.Clone(n.putOff), func(p day.PutOff) bool {
		_, ended := endedInBundle(&n, rows, p.Task, p.At)

		return ended
	})
	n.sentBack = slices.DeleteFunc(slices.Clone(n.sentBack), func(b day.SentBack) bool {
		_, ended := endedInBundle(&n, rows, b.Task, b.At)

		return ended
	})

	if n.day, err = src.workday(n.fold.LastDay != ""); err != nil {
		return onTable{}, err
	}

	// after every put-off task is known: the board adds the ones with a later
	// part above, and a bundle's end takes some away
	if n.day != nil {
		back, off := day.Back(n.putOff, *n.day, src.now)
		for i, t := range back {
			if n.fold.Known(t.ID, t.PR) {
				t.PR, t.Additions, t.Deletions = 0, 0, 0
			}

			back[i] = reopened(t)
		}

		n.putOff = off
		n.entries = day.ReadOn(slices.Concat(back, n.entries), n.fold.Worked, *n.day)
		n.changes = day.ChangesAt(n.entries, off, *n.day, src.now)
	} else {
		// with the calendar turned off nothing brings a task back
		for i := range n.putOff {
			p := &n.putOff[i]
			p.BackOn, p.DayNamed, p.Window = "", false, nil
		}
	}

	var pool board.SavedPool
	if src.pool != nil {
		pool, _ = src.pool()
	}

	n.again = map[string]bool{}

	for _, t := range n.ended {
		if src.openAgain(t, rows, pool) {
			n.again[strings.ToUpper(t.ID)] = true
		}
	}

	n.entries = n.fold.InHand(n.entries)
	n.tasks, n.left = src.mineOf(n.entries, rows)

	// a bundle goes by its lead, and one on the table is not off it too
	named := map[string]bool{}
	for _, t := range n.entries {
		named[strings.ToUpper(leadOf(rows, t.ID))] = true
	}

	n.putOff = onceByLead(n.putOff, rows, named, func(p *day.PutOff) *string { return &p.Task })
	n.sentBack = onceByLead(n.sentBack, rows, named, func(b *day.SentBack) *string { return &b.Task })

	slices.SortStableFunc(n.putOff, func(a, b day.PutOff) int { return b.At.Compare(a.At) })

	return n, nil
}

// onceByLead names each entry by its bundle's lead and keeps the first of
// each name, leaving out the ones in named, which it adds to.
func onceByLead[T any](in []T, rows map[string]lookaround.Row, named map[string]bool, id func(*T) *string) []T {
	var out []T

	for _, e := range in {
		at := id(&e)
		*at = leadOf(rows, *at)

		if k := strings.ToUpper(*at); !named[k] {
			named[k] = true
			out = append(out, e)
		}
	}

	return out
}

// now is Now as the API carries it, in the order the board's facts give.
//
//nolint:funlen // one message, built field by field
func (s *dayService) now(src daySources) (*f10v1.Now, error) {
	rows := src.rows()

	n, err := src.table(rows)
	if err != nil {
		return nil, err
	}

	// what the poller last read: a copy, since a read may be running meanwhile
	check := s.poll().StatusOf(src.key)

	folded := day.Day{Tasks: slices.Clone(n.tasks)}
	foldBundles(&folded, rows)

	// what must land first and has landed holds nothing back
	for i := range folded.Tasks {
		folded.Tasks[i].After = slices.DeleteFunc(slices.Clone(folded.Tasks[i].After), func(id string) bool {
			return slices.ContainsFunc(n.ended, func(t day.Task) bool {
				return strings.EqualFold(leadOf(rows, t.ID), id)
			})
		})
	}

	facts := src.factsOf(folded.Tasks, rows, check.States)
	d := day.ArrangeNow(folded.Tasks, n.fold.Groups, n.fold.HandOrder, facts, n.day, src.now)
	done, count, since := n.finished(rows)

	ids := slices.Concat(taskIDs(d.Tasks, rows), taskIDs(done, rows))
	for _, r := range n.left {
		ids = append(ids, r.Key)
	}

	for _, p := range n.putOff {
		ids = append(ids, p.Task)
	}

	for _, b := range n.sentBack {
		ids = append(ids, b.Task)
	}

	ref := src.namer(rows, ids)

	out := &f10v1.Now{
		Next: d.Next, HandOrder: d.HandOrder, CheckError: check.Host.Error, LastDay: n.fold.LastDay,
		FinishedCount: int32(count), Many: len(d.Tasks) > manyOpen, //nolint:gosec // a count of tasks
	}
	if !check.Host.Answered.IsZero() {
		out.CheckedAt = timestamppb.New(check.Host.Answered)
	}

	if !since.IsZero() {
		out.FinishedSince = timestamppb.New(since)
	}

	if n.day != nil {
		out.Calendar = &f10v1.NowCalendar{
			Date: n.day.Date, Zone: src.zone, Working: n.day.Working,
			StartsAt: timestamppb.New(n.day.Start), ChangesAt: timestamppb.New(n.changes),
		}
	}

	for _, g := range d.Groups {
		out.Groups = append(out.Groups, &f10v1.DayGroup{Name: g.Name, Reason: g.Reason})
	}

	whose := src.whose()
	moved := src.lastMoved(d.Tasks, rows)

	for _, t := range d.Tasks {
		row, held := rows[strings.ToUpper(t.ID)]
		task := dayTask(src, t, row, check.States, ref)

		if held {
			_, task.TakenOver = whose(row)
		}

		if at := moved(t); !at.IsZero() {
			task.MovedAt = timestamppb.New(at)
			task.Untouched = src.now.Sub(at) >= untouchedAfter
		}

		if !t.JoinedAt.IsZero() {
			task.JoinedAt = timestamppb.New(t.JoinedAt)
		}

		out.Tasks = append(out.Tasks, task)
	}

	for _, t := range done {
		out.Finished = append(out.Finished, dayTask(src, t, rows[strings.ToUpper(t.ID)], check.States, ref))
	}

	out.Candidates, out.CandidatesMore = src.candidates(n, rows, facts, ref)

	for _, r := range n.left {
		out.Teammates = append(out.Teammates, &f10v1.DayTeammate{Task: ref(r.Key), Who: r.Who.Person})
	}

	for _, p := range n.putOff {
		out.Held = append(out.Held, &f10v1.NowHeld{
			Task: ref(p.Task), Reason: p.Reason, PutOff: true, At: timestamppb.New(p.At),
			BackOn: p.BackOn, DayNamed: p.DayNamed, Window: p.Window, Stage: p.Stage, Next: p.Next,
		})
	}

	for _, b := range n.sentBack {
		out.Held = append(out.Held, &f10v1.NowHeld{Task: ref(b.Task), Reason: b.Reason, At: timestamppb.New(b.At)})
	}

	return out, nil
}

// finished is the tasks that landed since the newest proposal, with how many
// there are and since when. With a calendar it is since the working day
// started. They are oldest first and at most finishedMax. A bundle is one, by
// its lead.
func (n onTable) finished(rows map[string]lookaround.Row) ([]day.Task, int, time.Time) {
	since := n.fold.Since
	if n.day != nil {
		since = n.day.Start
	}

	open := map[string]bool{}
	for _, t := range n.entries {
		open[strings.ToUpper(leadOf(rows, t.ID))] = true
	}

	landed := slices.Clone(n.landed)
	slices.SortStableFunc(landed, func(a, b day.Landing) int { return a.At.Compare(b.At) })

	var out []day.Task

	for _, l := range landed {
		id := leadOf(rows, l.Task)
		if l.At.Before(since) || open[strings.ToUpper(id)] ||
			slices.ContainsFunc(out, func(t day.Task) bool { return strings.EqualFold(t.ID, id) }) {
			continue
		}

		t := day.Task{ID: id}

		for _, e := range n.ended {
			if strings.EqualFold(e.ID, l.Task) || strings.EqualFold(leadOf(rows, e.ID), id) {
				t = e
			}
		}

		t.ID, t.State, t.LandedAt = id, day.Finished, l.At
		t.PR = cmp.Or(l.PR, t.PR)
		out = append(out, t)
	}

	count := len(out)
	if since.IsZero() && count > 0 {
		since = out[0].LandedAt
	}

	return out[max(0, count-finishedMax):], count, since
}

// lastMoved answers when anything last happened to a task: it joined, the
// board saw activity on it, or the ledger got a row about it. Any member
// counts for its bundle.
func (src daySources) lastMoved(tasks []day.Task, rows map[string]lookaround.Row) func(day.Task) time.Time {
	members := func(id string) []string {
		ids := []string{id}
		if b := rows[strings.ToUpper(id)].Bundle; b != nil {
			for _, m := range b.Members {
				ids = append(ids, m.Key)
			}
		}

		return ids
	}

	var ids []string
	for _, t := range tasks {
		ids = append(ids, members(t.ID)...)
	}

	var seen map[string]time.Time
	if src.moved != nil {
		seen = src.moved(ids)
	}

	return func(t day.Task) time.Time {
		last := t.JoinedAt

		for _, id := range members(t.ID) {
			for _, at := range []time.Time{rows[strings.ToUpper(id)].LastActivity, seen[id]} {
				if at.After(last) {
					last = at
				}
			}
		}

		return last
	}
}

// theirs refuses a proposal that places a teammate's task: one the board
// holds that is neither the reader's nor taken over, unless the person put
// it in Now themselves.
func (src daySources) theirs(n onTable, rows map[string]lookaround.Row, items []*f10v1.DayItem) error {
	whose := src.whose()

	for i, it := range items {
		row, held := rows[strings.ToUpper(it.GetTask())]
		if !held || slices.ContainsFunc(n.entries, func(t day.Task) bool {
			return askedFor(t) && strings.EqualFold(t.ID, it.GetTask())
		}) {
			continue
		}

		if mine, taken := whose(row); !mine && !taken {
			return invalid(fmt.Sprintf(
				"tasks[%d]: %s is %s's, and a teammate's task gets into Now only by the person's word\n"+
					"fix: leave it out of the proposal",
				i, it.GetTask(), row.Who.Person,
			))
		}
	}

	return nil
}

// off refuses a proposal that places a task the person put off or sent back.
func (src daySources) off(n onTable, rows map[string]lookaround.Row, items []*f10v1.DayItem) error {
	how := map[string]string{}

	for _, p := range n.putOff {
		how[strings.ToUpper(p.Task)] = "put off"
	}

	for _, b := range n.sentBack {
		how[strings.ToUpper(b.Task)] = "sent back"
	}

	for i, it := range items {
		word := how[strings.ToUpper(leadOf(rows, it.GetTask()))]
		if word == "" {
			continue
		}

		return invalid(fmt.Sprintf(
			"tasks[%d]: the person %s %s, and it gets back into Now only by their word\n"+
				"fix: leave it out, or run `%s now add %s` when they asked for it",
			i, word, it.GetTask(), src.ed.CLI(), it.GetTask(),
		))
	}

	return nil
}

// reopened is the tasks of a proposal that had ended and are open again. It
// refuses one that is still ended, which the list would drop in silence. One
// on another request than the one that landed is a new round by itself.
func (src daySources) reopened(n onTable, items []*f10v1.DayItem) ([]string, error) {
	var out []string

	for i, it := range items {
		at := slices.IndexFunc(n.ended, func(t day.Task) bool { return strings.EqualFold(t.ID, it.GetTask()) })
		if at < 0 {
			continue
		}

		if n.again[strings.ToUpper(it.GetTask())] {
			out = append(out, it.GetTask())

			continue
		}

		if was := n.ended[at].PR; was != 0 && it.GetPr() != 0 && int(it.GetPr()) != was {
			continue
		}

		return nil, invalid(fmt.Sprintf(
			"tasks[%d]: %s is finished or closed\n"+
				"fix: leave it out, or run `%s now add %s` when the person wants it back",
			i, it.GetTask(), src.ed.CLI(), it.GetTask(),
		))
	}

	return out, nil
}

// dated checks a time to land in and a task that must be done on a date,
// which only a calendar gives a meaning. at names the entry.
func (src daySources) dated(n onTable, at string, it *f10v1.DayItem) error {
	switch {
	case n.day != nil:
		if err := validWindow(it.GetWindow(), src.zone); err != nil {
			return fmt.Errorf("%s%w", at, err)
		}
	case it.GetWindow().GetStart() != nil || it.GetWindow().GetEnd() != nil:
		return invalid(
			at + "a window needs working days, and this project has none: leave window out and say the time in " +
				"the note, or declare `workdays` in project.md",
		)
	case it.GetMust():
		return invalid(
			at + "must needs working days, and this project has none: leave must out and say it in the note, " +
				"or declare `workdays` in project.md",
		)
	}

	return nil
}

// propose saves a proposal.
func propose(src daySources, in *f10v1.NowProposed) error {
	if in == nil {
		return invalid("a proposal is needed")
	}

	p, _ := proto.Clone(in).(*f10v1.NowProposed)

	rows := src.rows()

	n, err := src.table(rows)
	if err != nil {
		return err
	}

	var ids []string

	for i, it := range p.GetTasks() {
		if !taskfiles.IsKey(it.GetTask()) {
			return invalid(fmt.Sprintf("tasks[%d]: %q is not a task id", i, it.GetTask()))
		}

		if slices.ContainsFunc(ids, func(id string) bool { return strings.EqualFold(id, it.GetTask()) }) {
			return invalid(fmt.Sprintf("tasks[%d]: %s is in the proposal twice", i, it.GetTask()))
		}

		if err := src.dated(n, fmt.Sprintf("tasks[%d] %s: ", i, it.GetTask()), it); err != nil {
			return err
		}

		it.Label = strings.TrimSpace(it.GetLabel())
		if err := validLabel(it.GetLabel()); err != nil {
			return fmt.Errorf("tasks[%d] %s: %w", i, it.GetTask(), err)
		}

		for _, h := range it.GetNoteWhile() {
			if !slices.Contains(lookaround.Holds, h) {
				return invalid(fmt.Sprintf(
					"tasks[%d] %s: note_while %q is not one of %s",
					i, it.GetTask(), h, strings.Join(lookaround.Holds, ", "),
				))
			}
		}

		if j := slices.IndexFunc(p.GetTasks()[:i], func(o *f10v1.DayItem) bool {
			return it.GetLabel() != "" && strings.EqualFold(o.GetLabel(), it.GetLabel())
		}); j >= 0 {
			return invalid(fmt.Sprintf(
				"tasks[%d] %s: its label %q is also the label of tasks[%d] %s",
				i, it.GetTask(), it.GetLabel(), j, p.GetTasks()[j].GetTask(),
			))
		}

		ids = append(ids, it.GetTask())
	}

	if unknown := src.unknown(rows, ids); len(unknown) > 0 {
		return invalid("the project knows no task " + strings.Join(unknown, ", "))
	}

	if err := src.theirs(n, rows, p.GetTasks()); err != nil {
		return err
	}

	if err := src.off(n, rows, p.GetTasks()); err != nil {
		return err
	}

	if err := src.hidden(n, rows, p.GetTasks()); err != nil {
		return err
	}

	for _, it := range p.GetTasks() {
		fill(it, rows)
	}

	if p.Reopened, err = src.reopened(n, p.GetTasks()); err != nil {
		return err
	}

	sized(src, p.GetTasks())

	return src.write(ledger.NowProposed, ledger.Claimed, "", p)
}

// edit saves one change a person made.
//
//nolint:cyclop // one case per kind of change, each with its own refusal
func edit(src daySources, in *f10v1.NowEdited) error {
	if in == nil || in.GetChange() == nil {
		return invalid("a change is needed")
	}

	e, _ := proto.Clone(in).(*f10v1.NowEdited)
	rows := src.rows()

	n, err := src.table(rows)
	if err != nil {
		return err
	}

	// the page names a bundle by its lead, and the ledger holds the member
	// that stands for it: the change goes to that entry
	stand := standIn(n.entries, rows)
	if e.GetTask() != "" {
		e.Task = stand(e.GetTask())
	}

	switch c := e.GetChange().(type) {
	case *f10v1.NowEdited_Order:
		// an order that names no task gives the order back to the facts
		if c.Order == nil {
			c.Order = &f10v1.DayOrder{}
		}

		for i, id := range c.Order.GetTasks() {
			c.Order.Tasks[i] = stand(id)
		}

		e.Task = ""
	case *f10v1.NowEdited_Added:
		if c.Added == nil {
			c.Added = &f10v1.DayItem{}
		}

		task := cmp.Or(e.GetTask(), c.Added.GetTask())
		if !taskfiles.IsKey(task) {
			return invalid("task " + strconv.Quote(task) + " is not a task id")
		}

		if unknown := src.unknown(rows, []string{task}); len(unknown) > 0 {
			return invalid("the project knows no task " + task)
		}

		if err := src.dated(n, "", c.Added); err != nil {
			return err
		}

		// a label is a proposal's, which checks it against its other labels
		e.Task, c.Added.Task, c.Added.Label = task, task, ""
		fill(c.Added, rows)
		sized(src, []*f10v1.DayItem{c.Added})
	default:
		if !slices.ContainsFunc(n.entries, func(t day.Task) bool { return strings.EqualFold(t.ID, e.GetTask()) }) {
			return invalid("task " + strconv.Quote(e.GetTask()) + " is not in Now")
		}

		it := &f10v1.DayItem{Must: e.GetMust(), Window: e.GetWindow()}
		if err := src.dated(n, "", it); err != nil {
			return err
		}
	}

	if _, ok := e.GetChange().(*f10v1.NowEdited_Removed); ok {
		for _, id := range n.together(rows, e.GetTask()) {
			one, _ := proto.Clone(e).(*f10v1.NowEdited)
			one.Task = id

			if err := src.write(ledger.NowEdited, ledger.Observed, id, one); err != nil {
				return err
			}
		}

		return nil
	}

	return src.write(ledger.NowEdited, ledger.Observed, e.GetTask(), e)
}

// validWindow checks a window and names the zone of one that names none.
// nil and a window with neither end are both no window.
func validWindow(w *f10v1.DayWindow, zone string) error {
	if w.GetStart() == nil && w.GetEnd() == nil {
		return nil
	}

	if w.GetZone() == "" {
		w.Zone = zone
	}

	if _, err := time.LoadLocation(w.GetZone()); err != nil || w.GetZone() == "Local" {
		return invalid("zone " + strconv.Quote(w.GetZone()) + " is not a zone like Europe/Berlin")
	}

	if w.GetStart() != nil && w.GetEnd() != nil && !w.GetEnd().AsTime().After(w.GetStart().AsTime()) {
		return invalid("a window ends after it starts")
	}

	return nil
}

// clockWindow is a window given as times of day, read on date in zone. It
// is nil when neither time is given.
func clockWindow(start, end, zone, date string) (*f10v1.DayWindow, error) {
	if start == "" && end == "" {
		return nil, nil //nolint:nilnil // no window asked for
	}

	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "Local" {
		return nil, invalid("zone " + strconv.Quote(zone) + " is not a zone like Europe/Berlin")
	}

	w := &f10v1.DayWindow{Zone: zone}

	for _, c := range []struct {
		clock string
		into  **timestamppb.Timestamp
	}{{start, &w.Start}, {end, &w.End}} {
		if c.clock == "" {
			continue
		}

		t, err := time.ParseInLocation(time.DateOnly+" 15:04", date+" "+c.clock, loc)
		if err != nil {
			return nil, invalid(strconv.Quote(c.clock) + " is not a time like 07:00")
		}

		*c.into = timestamppb.New(t)
	}

	return w, nil
}

// backOn is the date a task put off now is back, whether the person named
// it, and when it should land. All are empty in a project with no calendar.
func (src daySources) backOn(n onTable, m *f10v1.PutOffRequest) (string, bool, *f10v1.DayWindow, error) {
	to := strings.TrimSpace(m.GetTo())

	if n.day == nil {
		if to != "" || m.GetStartClock() != "" || m.GetEndClock() != "" {
			return "", false, nil, invalid(
				"a date or a time to come back needs working days, and this project has none\n" +
					"fix: put it off with a reason alone, or declare `workdays` in project.md",
			)
		}

		return "", false, nil, nil
	}

	named := to != ""

	switch {
	case !named:
		to = n.day.Next()
	case !day.ValidDate(to):
		return "", false, nil, invalid("date " + strconv.Quote(to) + " is not a date like 2026-12-28")
	case to <= n.day.Date:
		return "", false, nil, invalid(
			"a task is put off to a later day, and " + to + " is not after " + n.day.Date,
		)
	}

	w, err := clockWindow(m.GetStartClock(), m.GetEndClock(), cmp.Or(m.GetZone(), src.zone), to)
	if err != nil {
		return "", false, nil, err
	}

	if err := validWindow(w, src.zone); err != nil {
		return "", false, nil, err
	}

	if !day.BackAt(to, w, *n.day).After(src.now) {
		return "", false, nil, invalid(
			"that time is before the next day starts, so the task would be back at once\n" +
				"fix: leave it on the table, or give a later time or date",
		)
	}

	return to, named, w, nil
}

// together is the entries of Now that are one task on the page: the one given
// and every other member of its bundle. Taking one off takes them all, or the
// ones left would keep the bundle on the table. One put off already is among
// them, because its own date would bring the bundle back.
func (n onTable) together(rows map[string]lookaround.Row, entry string) []string {
	var ids []string

	add := func(id string) {
		if strings.EqualFold(leadOf(rows, id), leadOf(rows, entry)) &&
			!slices.ContainsFunc(ids, func(o string) bool { return strings.EqualFold(o, id) }) {
			ids = append(ids, id)
		}
	}

	for _, t := range n.entries {
		add(t.ID)
	}

	for _, p := range n.fold.PutOff {
		add(p.Task)
	}

	return ids
}

// takeOff takes a task off the table, with how far it was. It returns the
// date the task is back, and whether the person named it.
func takeOff(src daySources, m *f10v1.PutOffRequest) (string, bool, error) {
	task := m.GetTask()
	rows := src.rows()

	n, err := src.table(rows)
	if err != nil {
		return "", false, err
	}

	backOn, named, w, err := src.backOn(n, m)
	if err != nil {
		return "", false, err
	}

	entry := standIn(n.entries, rows)(task)

	at := slices.IndexFunc(n.entries, func(t day.Task) bool { return strings.EqualFold(t.ID, entry) })
	if at < 0 {
		return "", false, invalid("task " + strconv.Quote(task) + " is not in Now")
	}

	id := n.entries[at].ID
	row := rows[strings.ToUpper(id)]

	// the record keeps how far the task was, in the bar's words: its step
	// and its move, else the board's own for a row with no progress
	stage, next := row.Stage, cmp.Or(row.Next.Text, row.Next.Command)
	if p := src.progress(row); p != nil {
		stage, next = stepText(p), cmp.Or(p.GetMove(), next)
	}

	for _, id := range n.together(rows, id) {
		if err := src.write(ledger.NowPutOff, ledger.Observed, id, &f10v1.NowPutOff{
			Task: id, Reason: strings.TrimSpace(m.GetReason()), Stage: stage, Next: next,
			BackOn: backOn, DayNamed: named, Window: w,
		}); err != nil {
			return "", false, err
		}
	}

	return backOn, named, nil
}

// A pendingTask is a task whose request the host may still merge: one in Now
// or put off, or one that ended with no merge recorded.
type pendingTask struct {
	Task  string
	PR    int
	State string
	// Off marks a task that is not on the table: only a merge says anything
	// of it, and its request closing unmerged is not recorded
	Off bool
	// Bundle is the lead of the bundle it ships in, "" for one shipped alone
	Bundle string
}

// pending is the tasks the host has not settled, each with the request the
// board found for it since.
func (src daySources) pending() ([]pendingTask, error) {
	rows := src.rows()

	n, err := src.table(rows)
	if err != nil {
		return nil, err
	}

	var out []pendingTask

	add := func(p pendingTask) {
		row := rows[strings.ToUpper(p.Task)]

		// a member lands with its bundle's request, never with its own one
		// merged into the bundle's branch
		if row.In != "" {
			p.PR, p.Bundle = 0, leadOf(rows, p.Task)
			row = rows[strings.ToUpper(row.In)]
		}

		numbers := []int{p.PR}
		// the board's can be a later one, for a part or in place of one closed
		if pr := row.Where.PR; pr != nil && pr.Number != p.PR {
			numbers = append(numbers, pr.Number)
		}

		for _, number := range numbers {
			if number > 0 && !n.fold.Known(p.Task, number) {
				p.PR = number
				out = append(out, p)
			}
		}
	}

	for _, t := range n.entries {
		add(pendingTask{Task: t.ID, PR: t.PR, State: t.State})
	}

	for _, b := range n.bundled {
		if !b.recordable() {
			add(pendingTask{Task: b.task, Off: true})
		}
	}

	for _, p := range n.putOff {
		add(pendingTask{Task: p.Task, PR: p.PR, Off: true})
	}

	// one sent back can still merge, and is no candidate then
	for _, b := range n.sentBack {
		add(pendingTask{Task: b.Task, Off: true})
	}

	for _, s := range n.fold.Settled {
		pr := rows[strings.ToUpper(s.ID)].Where.PR
		// its own request is asked about for a while, and a later one the board
		// shows, such as its next part's, until its merge is recorded
		if s.Unread && src.now.Sub(s.At) < endedCheckDays*24*time.Hour || pr != nil && pr.Number != s.PR {
			add(pendingTask{Task: s.ID, PR: s.PR, Off: true})
		}
	}

	return out, nil
}

// endBundled records each member whose bundle ended with no request left to
// merge. The board shows a bundle for a while only, and the member would be
// open again once it is gone.
func (src daySources) endBundled() error {
	n, err := src.table(src.rows())
	if err != nil {
		return err
	}

	for _, b := range n.bundled {
		if !b.recordable() {
			continue
		}

		state := day.FinishedLanded
		if b.finish.WontDo {
			state = day.DroppedLanded
		}

		if werr := src.write(ledger.NowLanded, ledger.Observed, b.task, &f10v1.NowLanded{
			Task: b.task, State: state, At: timestamppb.New(b.finish.At), Bundle: b.lead.Key,
		}); werr != nil {
			err = errors.Join(err, werr)
		}
	}

	return err
}

// finished is what landed from one date to another, both included. They are
// dates of zone, or the working days of a project with a calendar.
func finished(src daySources, from, to, zone string) (*f10v1.GetFinishedResponse, error) {
	rows := src.rows()

	n, err := src.table(rows)
	if err != nil {
		return nil, err
	}

	zone = cmp.Or(zone, src.zone)
	if n.day != nil {
		zone = src.zone
	}

	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "Local" {
		return nil, invalid("zone " + strconv.Quote(zone) + " is not a zone like Europe/Berlin")
	}

	dateOf := func(t time.Time) string { return t.In(loc).Format(time.DateOnly) }
	if n.day != nil {
		dateOf = n.day.DateOf
	}

	from = cmp.Or(from, dateOf(src.now))
	to = cmp.Or(to, from)

	for _, date := range []string{from, to} {
		if _, err := src.dateOf(date); err != nil {
			return nil, err
		}
	}

	if to < from {
		return nil, invalid("a range ends on or after the date it starts, and " + to + " is before " + from)
	}

	landed := slices.DeleteFunc(slices.Clone(n.landed), func(l day.Landing) bool {
		date := dateOf(l.At)

		return date < from || date > to
	})
	slices.SortStableFunc(landed, func(a, b day.Landing) int { return a.At.Compare(b.At) })

	var ids []string
	for _, l := range landed {
		ids = append(ids, l.Task)
	}

	ref := src.namer(rows, ids)
	out := &f10v1.GetFinishedResponse{From: from, To: to, Zone: zone, Today: dateOf(src.now)}

	for _, l := range landed {
		t := &f10v1.FinishedTask{Task: ref(l.Task), LandedAt: timestamppb.New(l.At), Date: dateOf(l.At)}

		switch pr := rows[strings.ToUpper(l.Task)].Where.PR; {
		case l.PR == 0:
		case pr != nil && pr.Number == l.PR:
			t.Pr = prRefOf(pr)
		default:
			t.Pr = &f10v1.PrRef{
				Number: prNumber(l.PR), Url: requestURL(src.place.Project, l.PR), State: forge.Merged,
			}
			src.standLanded(t.GetPr(), l.HeldBy)
		}

		out.Tasks = append(out.Tasks, t)
	}

	return out, nil
}
