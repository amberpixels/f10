package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/boardsnap"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/candidates"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
)

const (
	// dayCheckEvery is how often the host is asked for one project, however
	// many pages are open on it: the poller's interval.
	dayCheckEvery = follow.RequestsEvery
	// dayCheckDays is how far back a Day's unfinished requests stay asked
	// about, so a check never grows with the history.
	dayCheckDays = 14
)

// dayStates reads where requests stand from the project's host, the way the
// board reaches it. A test swaps it.
var dayStates = func(ctx context.Context, t *target.Target, numbers []int) (map[int]forge.PullState, error) {
	h, err := hostops.HostOf(t)
	if err != nil {
		return nil, err
	}

	host := h.Host
	host.RetryTransient = true

	states, errs := host.PullsState(ctx, numbers)

	var failed []error

	for _, n := range numbers {
		if err := errs[n]; err != nil && !errors.Is(err, forge.ErrNotFound) {
			failed = append(failed, err)
		}
	}

	return states, errors.Join(failed...)
}

type dayService struct {
	sup Supervisor

	// poller reads the host for the Day and for every followed project, so
	// requests have one read path. Handler shares one with the event service
	once   sync.Once
	poller *follow.Poller
}

// daySources is where a Day's facts come from besides its rows.
type daySources struct {
	place ledger.Place
	now   time.Time
	zone  string
	saved func() (lookaround.Board, bool)
	// live is the machine's live runs, laid over each row's progress. A nil
	// one lays none. checkout is the main checkout, which matches a run
	// with no worktree
	live     func() []*state.Run
	checkout string
	// own is the saved board's rows that are the reader's, by key in upper
	// case, and whether the reader is known. Nil is a reader not known
	own func() (map[string]bool, bool)
	// ed names the commands a settle forwards
	ed   edition.Edition
	refs func(ids []string) map[string]ledger.TaskRef
	// remember keeps a task's title for refs to find, nil where nothing is kept
	remember func(refs ...ledger.TaskRef)
	// states reads the host. What it gave before failing is still used
	states   func(numbers []int) (map[int]forge.PullState, error)
	workdays func() (calendar.Workdays, error)
	events   func() ([]ledger.Event, error)
	record   func(events ...ledger.Event)

	// key names the project to the poller: its saved board's key
	key string
	// facts is the saved board's file as read, with nothing laid over it,
	// which is what a change is measured against. Nil is none saved
	facts func() (lookaround.Facts, bool)
	// changes is the project's request and tracker rows the poller compares with
	changes func() ([]ledger.Event, error)
	// bind adds what only a real target has: the tracker, the rate limit's
	// reset and the watcher's nudge. Nil adds nothing
	bind func(*follow.Project)
	// under is these sources reading under another context: the poller
	// reads after the call that made them ended. Nil is sources that hold
	// no context, used as they are
	under func(ctx context.Context) daySources
	// env is the caller's environment, nil for the daemon's own
	env []string

	// pool is the saved board's pool of tracker tasks, and marks the
	// person's hides and bring-backs, oldest first. Nil reads none
	pool  func() (board.SavedPool, bool)
	marks func() ([]ledger.Event, error)
	// declared is the project's candidates key
	declared candidates.Declared
}

// caller is ctx running its commands in the caller's environment. The
// poller gets this one, so the tracker and the host are asked as the caller
// would ask them, after its call ended too.
func (src daySources) caller(ctx context.Context) context.Context {
	return shell.WithEnv(ctx, src.env)
}

// in is src reading under ctx.
func (src daySources) in(ctx context.Context) daySources {
	if src.under == nil {
		return src
	}

	return src.under(ctx)
}

func (src daySources) today() string { return src.now.Format(time.DateOnly) }

func (src daySources) log() (day.Log, error) {
	events, err := src.events()
	if err != nil {
		return day.Log{}, err
	}

	return day.Read(events), nil
}

// write records one row of the Day, about task when it names one.
func (src daySources) write(kind, source, task string, payload proto.Message) error {
	e, err := ledger.NewEvent(kind, payload)
	if err != nil {
		return err
	}

	e.Project, e.ProjectLocal, e.Checkout = src.place.Project, src.place.ProjectLocal, src.place.Checkout
	e.Task, e.Source = task, source

	src.record(e)

	return nil
}

// rows is the saved board's rows by key, upper case: the task id for every
// row a task names, since a finished task is off the tracker's list.
func (src daySources) rows() map[string]lookaround.Row {
	saved, _ := src.saved()
	out := map[string]lookaround.Row{}

	for _, r := range saved.Rows {
		out[strings.ToUpper(r.Key)] = r
	}

	return out
}

// dateOf is the date a request names, today when it names none.
func (src daySources) dateOf(date string) (string, error) {
	if date == "" {
		return src.today(), nil
	}

	if !day.ValidDate(date) {
		return "", invalid("date " + strconv.Quote(date) + " is not a date like 2026-12-28")
	}

	return date, nil
}

// openDate is dateOf for a write: a Day before today takes no change.
func (src daySources) openDate(date string) (string, error) {
	date, err := src.dateOf(date)
	if err != nil {
		return "", err
	}

	if date < src.today() {
		return "", invalid("the Day of " + date + " is past, and a past Day takes no change")
	}

	return date, nil
}

func (s *dayService) GetDay(
	ctx context.Context, req *connect.Request[f10v1.GetDayRequest],
) (*connect.Response[f10v1.GetDayResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	date, err := src.dateOf(m.GetDate())
	if err != nil {
		return nil, err
	}

	if m.GetCheck() {
		s.check(ctx, src)
	}

	d, err := s.day(src, date)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.GetDayResponse{Day: d}), nil
}

func (s *dayService) ProposeDay(
	ctx context.Context, req *connect.Request[f10v1.ProposeDayRequest],
) (*connect.Response[f10v1.ProposeDayResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	date, err := propose(src, m.GetProposal())
	if err != nil {
		return nil, err
	}

	d, err := s.day(src, date)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.ProposeDayResponse{Day: d}), nil
}

func (s *dayService) EditDay(
	ctx context.Context, req *connect.Request[f10v1.EditDayRequest],
) (*connect.Response[f10v1.EditDayResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	date, err := edit(src, m.GetEdit())
	if err != nil {
		return nil, err
	}

	d, err := s.day(src, date)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.EditDayResponse{Day: d}), nil
}

func (s *dayService) MoveTask(
	ctx context.Context, req *connect.Request[f10v1.MoveTaskRequest],
) (*connect.Response[f10v1.MoveTaskResponse], error) {
	m := req.Msg

	src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	date, to, err := move(src, m)
	if err != nil {
		return nil, err
	}

	d, err := s.day(src, date)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.MoveTaskResponse{Day: d, To: to}), nil
}

func (s *dayService) poll() *follow.Poller {
	s.once.Do(func() {
		if s.poller == nil {
			s.poller = &follow.Poller{}
		}
	})

	return s.poller
}

func (s *dayService) sources(
	ctx context.Context, req connect.AnyRequest, project string, caller *f10v1.CallerContext,
) (daySources, error) {
	ctx, c := withCaller(ctx, req, caller)

	t, err := callerTarget(ctx, s.sup, project, c, "day")
	if err != nil {
		return daySources{}, err
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)

	place := ledger.Where(ctx, main)

	src := s.sourcesOf(ctx, place, main, t)
	src.env = shell.EnvOf(ctx)
	src.under = func(ctx context.Context) daySources { return s.sourcesOf(ctx, place, main, t) }

	return src, nil
}

// sourcesOf is the sources of the project at place, whose main checkout is
// main. With no target nothing in them runs git or reaches the host, which
// is how a read of many projects stays on saved data.
func (s *dayService) sourcesOf(ctx context.Context, place ledger.Place, main string, t *target.Target) daySources {
	key := boardsnap.Key(ctx, place.Project, main)

	saved := func() (lookaround.Board, bool) {
		cfg, _, err := scope.ReadBoardConfig()
		if err != nil {
			return lookaround.Board{}, false
		}

		return board.SavedOf(ctx, place.Project, main, time.Now(), board.People(cfg.People))
	}

	src := daySources{
		key: key,
		facts: func() (lookaround.Facts, bool) {
			snap, ok := boardsnap.Load(boardsnap.Path(key))

			return snap.Facts, ok
		},
		changes: func() ([]ledger.Event, error) {
			return ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
				Project: place.Project, Kinds: follow.Kinds, Since: time.Now().Add(-follow.Known),
			})
		},
		place:    place,
		now:      time.Now(),
		zone:     day.LocalZone(),
		live:     func() []*state.Run { return liveRuns(ctx) },
		checkout: main,
		ed:       edition.From(ctx),
		saved:    saved,
		own: func() (map[string]bool, bool) {
			b, _ := saved()
			mine, known := board.Owned(ctx, b)
			out := map[string]bool{}

			for i, r := range b.Rows {
				out[strings.ToUpper(r.Key)] = mine[i]
			}

			return out, known
		},
		refs:     func(ids []string) map[string]ledger.TaskRef { return ledger.LookupRefs(ctx, place.Project, ids) },
		remember: func(refs ...ledger.TaskRef) { ledger.RememberRefs(ctx, place.Project, refs...) },
		states: func([]int) (map[int]forge.PullState, error) {
			return nil, errors.New("this read asks no host")
		},
		workdays: scope.ReadWorkdays,
		events: func() ([]ledger.Event, error) {
			return ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{Project: place.Project, Kinds: day.Kinds})
		},
		record: func(events ...ledger.Event) { ledger.Record(ctx, events...) },
		pool: func() (board.SavedPool, bool) {
			cfg, _, err := scope.ReadBoardConfig()
			if err != nil {
				return board.SavedPool{}, false
			}

			return board.SavedPoolOf(ctx, place.Project, main, board.People(cfg.People))
		},
		marks: func() ([]ledger.Event, error) {
			return ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
				Project: place.Project, Kinds: []string{ledger.CandidateMarked},
			})
		},
	}

	if t != nil {
		src.declared = t.Effective.Candidates
		src.bind = func(p *follow.Project) { s.bind(t, p) }
		src.states = func(numbers []int) (map[int]forge.PullState, error) {
			return dayStates(ctx, t, numbers)
		}
	}

	return src
}

// unknown is the ids of tasks the project does not know: neither a tracker
// task on the saved board nor among the tasks the ledger has seen. A row with
// only its key gives no title, so the ledger is asked.
func (src daySources) unknown(rows map[string]lookaround.Row, ids []string) []string {
	var ask []string

	for _, id := range ids {
		if rows[strings.ToUpper(id)].Task == nil {
			ask = append(ask, id)
		}
	}

	if len(ask) == 0 {
		return nil
	}

	seen := map[string]bool{}

	// a backlog task past the board's first page is still the project's
	if src.pool != nil {
		if saved, ok := src.pool(); ok {
			for _, t := range saved.Tasks {
				seen[strings.ToUpper(t.ID)] = true
			}
		}
	}

	for id := range src.refs(ask) {
		seen[strings.ToUpper(id)] = true
	}

	var out []string

	for _, id := range ask {
		if !seen[strings.ToUpper(id)] {
			out = append(out, id)
		}
	}

	return out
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

// labelMax is the longest label a proposal may give a task: what fits
// a stop of the page's timeline.
const labelMax = 40

// validLabel checks a task's short name. Empty is none.
func validLabel(label string) error {
	if utf8.RuneCountInString(label) > labelMax {
		return invalid(fmt.Sprintf("label %q is longer than %d characters", label, labelMax))
	}

	if strings.ContainsAny(label, "\r\n") {
		return invalid(fmt.Sprintf("label %q holds a line break", label))
	}

	return nil
}

// fill gives a placed task its request, from the saved board.
func fill(it *f10v1.DayItem, rows map[string]lookaround.Row) {
	if it.GetPr() == 0 {
		if pr := rows[strings.ToUpper(it.GetTask())].Where.PR; pr != nil {
			it.Pr = int32(pr.Number) //nolint:gosec // a request number
		}
	}
}

// sized gives each placed task the size of its change, read from the host.
func sized(src daySources, items []*f10v1.DayItem) {
	var numbers []int

	for _, it := range items {
		if it.GetPr() > 0 {
			numbers = append(numbers, int(it.GetPr()))
		}
	}

	if len(numbers) == 0 {
		return
	}

	// a host that fails leaves the sizes out: the proposal is still saved
	states, _ := src.states(numbers)

	for _, it := range items {
		if st, ok := states[int(it.GetPr())]; ok {
			it.Additions, it.Deletions = int32(st.Additions), int32(st.Deletions) //nolint:gosec // line counts
		}
	}
}

// whose says whether row is the reader's own, and whether it is a
// teammate's the reader took over by starting it on this machine. With the
// reader not known every row counts as theirs, so such a machine still
// gets a Day.
func (src daySources) whose() func(row lookaround.Row) (mine, taken bool) {
	own, known := map[string]bool{}, false
	if src.own != nil {
		own, known = src.own()
	}

	return func(row lookaround.Row) (bool, bool) {
		// a row nobody is named on is nobody else's: an unassigned task with no branch yet
		if !known || own[strings.ToUpper(row.Key)] || row.Who.Person == "" {
			return true, false
		}

		return false, row.Where.Worktree != ""
	}
}

// askedFor reports a task the person put in the Day themselves: they added
// it, or put it off to this date.
func askedFor(t day.Task) bool {
	return t.Carried != nil || slices.Contains(t.Yours, day.YoursAdded)
}

// openDay is the Day of date without the teammates' open tasks an earlier
// proposal placed, and those tasks' rows. Every reader of today's Day takes
// it from here, so the page, the candidates and the picker agree. A past
// Day reads as it stood.
func (src daySources) openDay(log day.Log, date string, rows map[string]lookaround.Row) (day.Day, []lookaround.Row) {
	d := log.Day(date)
	if date < src.today() {
		return d, nil
	}

	whose := src.whose()

	ours := func(row lookaround.Row) bool {
		mine, taken := whose(row)

		return mine || taken || !row.Theirs
	}

	var left []lookaround.Row

	d.Tasks = slices.DeleteFunc(d.Tasks, func(t day.Task) bool {
		row, held := rows[strings.ToUpper(t.ID)]
		// a finished task stays: one taken over has lost its worktree by then
		done := t.State == day.Finished || row.Stage == lookaround.StageDone ||
			row.Progress != nil && row.Progress.Step == lookaround.StepDone

		if !held || done || askedFor(t) || ours(row) {
			return false
		}

		// one request lands a bundle, so any member of the reader's keeps it
		lead := row
		if row.In != "" {
			lead = rows[strings.ToUpper(row.In)]
		}

		if b := lead.Bundle; b != nil && slices.ContainsFunc(b.Members, func(m lookaround.Member) bool {
			member, held := rows[strings.ToUpper(m.Key)]

			return held && ours(member)
		}) {
			return false
		}

		left = append(left, row)

		return true
	})

	return d, left
}

// theirs refuses a proposal that places a teammate's task: one the board
// holds that is neither the reader's nor taken over, unless the person
// put it in the Day themselves.
func (src daySources) theirs(rows map[string]lookaround.Row, date string, items []*f10v1.DayItem) error {
	log, err := src.log()
	if err != nil {
		return err
	}

	asked := map[string]bool{}

	for _, t := range log.Day(date).Tasks {
		if askedFor(t) {
			asked[strings.ToUpper(t.ID)] = true
		}
	}

	whose := src.whose()

	for i, it := range items {
		row, held := rows[strings.ToUpper(it.GetTask())]
		if !held || asked[strings.ToUpper(it.GetTask())] {
			continue
		}

		if mine, taken := whose(row); !mine && !taken {
			return invalid(fmt.Sprintf(
				"tasks[%d]: %s is %s's, and a teammate's task gets into the Day only by the person's word\n"+
					"fix: leave it out of the proposal",
				i, it.GetTask(), row.Who.Person,
			))
		}
	}

	return nil
}

// propose saves a proposal and returns its date.
func propose(src daySources, in *f10v1.DayProposed) (string, error) {
	if in == nil {
		return "", invalid("a proposal is needed")
	}

	p, _ := proto.Clone(in).(*f10v1.DayProposed)

	date, err := src.openDate(p.GetDay())
	if err != nil {
		return "", err
	}

	p.Day, p.Zone = date, cmp.Or(p.GetZone(), src.zone)
	if _, err := time.LoadLocation(p.GetZone()); err != nil || p.GetZone() == "Local" {
		return "", invalid("zone " + strconv.Quote(p.GetZone()) + " is not a zone like Europe/Berlin")
	}

	var ids []string

	for i, it := range p.GetTasks() {
		if !artifactTask.MatchString(it.GetTask()) {
			return "", invalid(fmt.Sprintf("tasks[%d]: %q is not a task id", i, it.GetTask()))
		}

		if slices.ContainsFunc(ids, func(id string) bool { return strings.EqualFold(id, it.GetTask()) }) {
			return "", invalid(fmt.Sprintf("tasks[%d]: %s is in the proposal twice", i, it.GetTask()))
		}

		if err := validWindow(it.GetWindow(), p.GetZone()); err != nil {
			return "", fmt.Errorf("tasks[%d] %s: %w", i, it.GetTask(), err)
		}

		it.Label = strings.TrimSpace(it.GetLabel())
		if err := validLabel(it.GetLabel()); err != nil {
			return "", fmt.Errorf("tasks[%d] %s: %w", i, it.GetTask(), err)
		}

		for _, h := range it.GetNoteWhile() {
			if !slices.Contains(lookaround.Holds, h) {
				return "", invalid(fmt.Sprintf(
					"tasks[%d] %s: note_while %q is not one of %s",
					i, it.GetTask(), h, strings.Join(lookaround.Holds, ", "),
				))
			}
		}

		if j := slices.IndexFunc(p.GetTasks()[:i], func(o *f10v1.DayItem) bool {
			return it.GetLabel() != "" && strings.EqualFold(o.GetLabel(), it.GetLabel())
		}); j >= 0 {
			return "", invalid(fmt.Sprintf(
				"tasks[%d] %s: its label %q is also the label of tasks[%d] %s",
				i, it.GetTask(), it.GetLabel(), j, p.GetTasks()[j].GetTask(),
			))
		}

		ids = append(ids, it.GetTask())
	}

	for i, o := range p.GetLeftOut() {
		if !artifactTask.MatchString(o.GetTask()) {
			return "", invalid(fmt.Sprintf("left_out[%d]: %q is not a task id", i, o.GetTask()))
		}
	}

	rows := src.rows()
	if unknown := src.unknown(rows, ids); len(unknown) > 0 {
		return "", invalid("the project knows no task " + strings.Join(unknown, ", "))
	}

	if err := src.theirs(rows, date, p.GetTasks()); err != nil {
		return "", err
	}

	if err := src.hidden(rows, date, p.GetTasks()); err != nil {
		return "", err
	}

	for _, it := range p.GetTasks() {
		fill(it, rows)
	}

	sized(src, p.GetTasks())

	return date, src.write(ledger.DayProposed, ledger.Claimed, "", p)
}

// edit saves one change a person made and returns its date.
//
//nolint:cyclop // one case per kind of change, each with its own refusal
func edit(src daySources, in *f10v1.DayEdited) (string, error) {
	if in == nil || in.GetChange() == nil {
		return "", invalid("a change is needed")
	}

	e, _ := proto.Clone(in).(*f10v1.DayEdited)

	date, err := src.openDate(e.GetDay())
	if err != nil {
		return "", err
	}

	e.Day = date

	log, err := src.log()
	if err != nil {
		return "", err
	}

	d := log.Day(date)

	// the page names a bundle by its lead, and the ledger holds the member
	// that stands for it: the change goes to that entry
	stand := standIn(d, src.rows())
	if e.GetTask() != "" {
		e.Task = stand(e.GetTask())
	}

	if o := e.GetOrder(); o != nil {
		for i, id := range o.GetTasks() {
			o.Tasks[i] = stand(id)
		}
	}

	inDay := func() error {
		if !slices.ContainsFunc(d.Tasks, func(t day.Task) bool { return strings.EqualFold(t.ID, e.GetTask()) }) {
			return invalid("task " + strconv.Quote(e.GetTask()) + " is not in the Day of " + date)
		}

		return nil
	}

	switch c := e.GetChange().(type) {
	case *f10v1.DayEdited_Order:
		// an order that names no task gives the order back to the facts
		if c.Order == nil {
			c.Order = &f10v1.DayOrder{}
		}

		e.Task = ""
	case *f10v1.DayEdited_Window:
		if err := validWindow(c.Window, cmp.Or(d.Zone, src.zone)); err != nil {
			return "", err
		}

		if c.Window == nil {
			c.Window = &f10v1.DayWindow{}
		}

		if err := inDay(); err != nil {
			return "", err
		}
	case *f10v1.DayEdited_Added:
		if c.Added == nil {
			c.Added = &f10v1.DayItem{}
		}

		task := cmp.Or(e.GetTask(), c.Added.GetTask())
		if !artifactTask.MatchString(task) {
			return "", invalid("task " + strconv.Quote(task) + " is not a task id")
		}

		rows := src.rows()
		if unknown := src.unknown(rows, []string{task}); len(unknown) > 0 {
			return "", invalid("the project knows no task " + task)
		}

		if err := validWindow(c.Added.GetWindow(), cmp.Or(d.Zone, src.zone)); err != nil {
			return "", err
		}

		// a label is a proposal's, which checks it against the Day's other labels
		e.Task, c.Added.Task, c.Added.Label = task, task, ""
		fill(c.Added, rows)
		sized(src, []*f10v1.DayItem{c.Added})
	default:
		if err := inDay(); err != nil {
			return "", err
		}
	}

	return date, src.write(ledger.DayEdited, ledger.Observed, e.GetTask(), e)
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

// move puts a task off to the next working day, and returns the date it
// left and the date it goes to.
func move(src daySources, m *f10v1.MoveTaskRequest) (string, string, error) {
	date, err := src.openDate(m.GetDate())
	if err != nil {
		return "", "", err
	}

	log, err := src.log()
	if err != nil {
		return "", "", err
	}

	d := log.Day(date)
	named := standIn(d, src.rows())(m.GetTask())

	at := slices.IndexFunc(d.Tasks, func(t day.Task) bool { return strings.EqualFold(t.ID, named) })
	if at < 0 {
		return "", "", invalid("task " + strconv.Quote(m.GetTask()) + " is not in the Day of " + date)
	}

	if d.Tasks[at].State == day.Finished {
		return "", "", invalid(
			"task " + d.Tasks[at].ID + " is finished: its request merged, so there is nothing to put off",
		)
	}

	workdays, err := src.workdays()
	if err != nil {
		return "", "", err
	}

	from, _ := time.ParseInLocation(time.DateOnly, date, src.now.Location())
	to := calendar.NextWorkday(from, workdays).Format(time.DateOnly)

	// a date the person named, which must be after the Day the task leaves
	if named := strings.TrimSpace(m.GetTo()); named != "" {
		if !day.ValidDate(named) {
			return "", "", invalid("date " + strconv.Quote(named) + " is not a date like 2026-12-28")
		}

		if named <= date {
			return "", "", invalid("a task moves to a later day, and " + named + " is not after " + date)
		}

		to = named
	}

	w, _ := proto.Clone(m.GetWindow()).(*f10v1.DayWindow)
	if w == nil {
		if w, err = clockWindow(
			m.GetStartClock(),
			m.GetEndClock(),
			cmp.Or(m.GetZone(), d.Zone, src.zone),
			to,
		); err != nil {
			return "", "", err
		}
	}

	if err := validWindow(w, cmp.Or(d.Zone, src.zone)); err != nil {
		return "", "", err
	}
	task := d.Tasks[at].ID
	row := src.rows()[strings.ToUpper(task)]

	// the record keeps how far the task was, in the bar's words: its step
	// and its move, else the board's own for a row with no progress
	stage, next := row.Stage, cmp.Or(row.Next.Text, row.Next.Command)
	if p := src.progress(row); p != nil {
		stage, next = stepText(p), cmp.Or(p.GetMove(), next)
	}

	return date, to, src.write(ledger.DayTaskMoved, ledger.Observed, task, &f10v1.DayTaskMoved{
		Day: date, Task: task, To: to, Reason: strings.TrimSpace(m.GetReason()), Window: w,
		Stage: stage, Next: next,
	})
}

// check reads the host once for the project when a read is due, through the
// poller, which records what landed. A failure only leaves the Day as folded.
func (s *dayService) check(ctx context.Context, src daySources) {
	s.poll().Check(src.caller(ctx), src.key, src.project(), src.now)
}

// project binds the project to the poller: what to read, how, and the
// Day's own record of what landed. Each read runs under the context the
// poller gives it, never the one src was made under.
func (src daySources) project() follow.Project {
	p := follow.Project{
		Recorder: func(ctx context.Context) follow.Recorder { return src.in(ctx).recorder() },
		Requests: func(ctx context.Context, now time.Time) ([]follow.Target, []follow.Target, error) {
			return at(src.in(ctx), now).targets()
		},
		States: func(ctx context.Context, numbers []int) (map[int]forge.PullState, error) {
			return src.in(ctx).states(numbers)
		},
		Landed: func(ctx context.Context, now time.Time, states map[int]forge.PullState) error {
			return at(src.in(ctx), now).landed(states)
		},
	}

	if src.bind != nil {
		src.bind(&p)
	}

	return p
}

func (src daySources) recorder() follow.Recorder {
	r := follow.Recorder{Place: src.place, Saved: src.facts, Events: src.changes, Write: src.record}
	if r.Events == nil {
		r.Events = func() ([]ledger.Event, error) { return nil, nil }
	}

	return r
}

// at is src read at another time.
func at(src daySources, now time.Time) daySources {
	src.now = now

	return src
}

// pending is the tasks of today's Day and the recent saved Days the host has
// not settled, each with the request the board found for it since.
func (src daySources) pending() ([]day.Pending, error) {
	log, err := src.log()
	if err != nil {
		return nil, err
	}

	pending := log.Pending(src.today(), dayCheckDays)
	rows := src.rows()

	for i := range pending {
		p := &pending[i]

		row := rows[strings.ToUpper(p.Task)]

		// a member lands with its bundle's request, never with its own one
		// merged into the bundle's branch
		if row.In != "" {
			p.PR = 0
			if pr := rows[strings.ToUpper(row.In)].Where.PR; pr != nil {
				p.PR = pr.Number
			}

			continue
		}

		// a task proposed with no request takes the one the board found since
		if pr := row.Where.PR; p.PR == 0 && pr != nil {
			p.PR = pr.Number
		}
	}

	return pending, nil
}

// targets is the requests to read: the Day's pending ones, and every other
// open request on the saved board.
func (src daySources) targets() ([]follow.Target, []follow.Target, error) {
	pending, err := src.pending()
	if err != nil {
		return nil, nil, err
	}

	var days, onBoard []follow.Target

	for _, p := range pending {
		if p.PR > 0 {
			days = append(days, follow.Target{PR: p.PR, Task: p.Task})
		}
	}

	saved, _ := src.saved()

	for _, r := range saved.Rows {
		if pr := r.Where.PR; pr != nil && pr.State == forge.Open {
			t := follow.Target{PR: pr.Number}
			if r.Task != nil {
				t.Task = r.Task.ID
			}

			onBoard = append(onBoard, t)
		}
	}

	return days, onBoard, nil
}

// landed records each pending task whose request the read found merged or
// closed.
func (src daySources) landed(states map[int]forge.PullState) error {
	pending, err := src.pending()
	if err != nil {
		return err
	}

	for _, p := range pending {
		st, ok := states[p.PR]
		if !ok || st.Status != forge.Merged && st.Status != forge.Closed {
			continue
		}

		// a request already recorded as closed is asked about again, since it
		// can be reopened and merged, and is not recorded as closed twice
		if st.Status == forge.Closed && p.State == day.Closed {
			continue
		}

		landed := &f10v1.DayTaskLanded{
			Day: p.Day, Task: p.Task, Pr: int32(p.PR), State: day.Merged, //nolint:gosec // a request number
			At: timestamppb.New(st.MergedAt),
		}
		if st.Status == forge.Closed {
			landed.State, landed.At = day.ClosedLanded, timestamppb.New(st.ClosedAt)
		}

		if werr := src.write(ledger.DayTaskLanded, ledger.Observed, p.Task, landed); werr != nil {
			err = errors.Join(err, werr)
		}
	}

	return err
}

// day is the Day of date as the API carries it: the fold, with each task's
// title, request and board state beside it.
//
//nolint:funlen // one message, built field by field
func (s *dayService) day(src daySources, date string) (*f10v1.Day, error) {
	log, err := src.log()
	if err != nil {
		return nil, err
	}

	rows := src.rows()
	d, left := src.openDay(log, date, rows)

	// a past Day reads as it stood, so only today's and later ones fold
	if date >= src.today() {
		foldBundles(&d, rows)
	}

	// what the poller last read: a copy, since a read may be running meanwhile
	check := s.poll().StatusOf(src.key)

	runs := src.liveRuns()
	facts := src.factsOf(d, rows, check.States, runs)

	// a past Day reads as its rows left it: its tasks are settled
	if date >= src.today() {
		day.Arrange(&d, facts, src.now)
	}

	// every id the Day names, its title asked of the ledger where the board has none
	var missing []string

	want := func(id string) {
		if rows[strings.ToUpper(id)].Task == nil || rows[strings.ToUpper(id)].Task.Title == "" {
			missing = append(missing, id)
		}
	}

	for _, t := range d.Tasks {
		want(t.ID)

		for _, a := range t.After {
			want(a)
		}

		if b := rows[strings.ToUpper(t.ID)].Bundle; b != nil {
			for _, m := range b.Members {
				want(m.Key)
			}
		}
	}

	for _, o := range d.LeftOut {
		want(o.Task)
	}

	for _, m := range d.Moved {
		want(m.Task)
	}

	for _, r := range left {
		want(r.Key)
	}

	refs := map[string]ledger.TaskRef{}

	if len(missing) > 0 {
		for id, r := range src.refs(missing) {
			refs[strings.ToUpper(id)] = r
		}
	}

	ref := func(id string) *f10v1.TaskRef {
		if r := rows[strings.ToUpper(id)]; r.Task != nil && r.Task.Title != "" {
			return boardTaskOf(r.Task).GetRef()
		}

		if r, ok := refs[strings.ToUpper(id)]; ok {
			return &f10v1.TaskRef{Id: r.ID, Title: r.Title, Url: r.URL, ApiUrl: r.APIURL}
		}

		return &f10v1.TaskRef{Id: id}
	}

	out := &f10v1.Day{
		Date: d.Date, Zone: cmp.Or(d.Zone, src.zone), Saved: d.Saved, Editable: date >= src.today(),
		Next: d.Next, Earlier: d.Earlier, Later: d.Later, CheckError: check.Host.Error, HandOrder: d.HandOrder,
	}
	if !check.Host.Answered.IsZero() {
		out.CheckedAt = timestamppb.New(check.Host.Answered)
	}

	for _, g := range d.Groups {
		out.Groups = append(out.Groups, &f10v1.DayGroup{Name: g.Name, Reason: g.Reason})
	}

	whose := src.whose()

	for _, t := range d.Tasks {
		row, held := rows[strings.ToUpper(t.ID)]
		task := dayTask(src, t, row, check.States, ref, runs)

		if held {
			_, task.TakenOver = whose(row)
		}

		out.Tasks = append(out.Tasks, task)
	}

	if date >= src.today() {
		out.Candidates, out.CandidatesMore = src.candidates(d, rows, facts, ref, runs)
	}

	for _, o := range d.LeftOut {
		out.LeftOut = append(out.LeftOut, &f10v1.DayOut{Task: ref(o.Task), Reason: o.Reason, Yours: o.Yours})
	}

	for _, r := range left {
		out.Teammates = append(out.Teammates, &f10v1.DayTeammate{Task: ref(r.Key), Who: r.Who.Person})
	}

	for _, m := range d.Moved {
		out.Moved = append(out.Moved, &f10v1.DayMoved{
			Task: ref(m.Task), To: m.To, Reason: m.Reason, Window: m.Window, Stage: m.Stage, Next: m.Next,
		})
	}

	return out, nil
}

//
//nolint:lostfield // the request is the board's own ref where the board holds it, converted by prRefOf
func dayTask(
	src daySources, t day.Task, row lookaround.Row, states map[int]forge.PullState, ref func(string) *f10v1.TaskRef,
	runs []*state.Run,
) *f10v1.DayTask {
	out := &f10v1.DayTask{
		Task: ref(t.ID), Label: t.Label, Group: t.Group, Note: t.Note, Window: t.Window, Yours: t.Yours,
		Must: t.MustToday, Alone: t.Alone, NoteOutdated: t.NoteOutdated,
		Additions: int32(t.Additions), Deletions: int32(t.Deletions), //nolint:gosec // line counts
		State: f10v1.DayTaskState_DAY_TASK_STATE_PLANNED, Stage: row.Stage,
	}

	for _, a := range t.After {
		out.After = append(out.After, ref(a))
	}

	if row.Next.Command != "" || row.Next.Text != "" {
		out.Next = &f10v1.Next{Command: row.Next.Command, Text: row.Next.Text}
	}

	if c := t.Carried; c != nil {
		out.Carried = &f10v1.DayCarried{From: c.From, Reason: c.Reason, Stage: c.Stage, Next: c.Next}
	}

	out.Progress = progressOf(row, runs, src.place.Project, src.checkout)
	out.Members = bundleOf(row, src.place.Project, func(m lookaround.Member) *f10v1.TaskRef { return ref(m.Key) }).
		GetMembers()

	// a request opened after the one the Day recorded as merged is a later
	// part: the task is planned again, on its new request
	later := laterPart(t, row)

	number := t.PR
	if pr := row.Where.PR; pr != nil && (number == 0 || later) {
		number = pr.Number
	}

	st, read := states[number]

	switch pr := row.Where.PR; {
	case number == 0:
	case pr != nil && pr.Number == number:
		out.Pr = prRefOf(pr)
	case read:
		out.Pr = &f10v1.PrRef{Number: prNumber(number), Title: st.Title, Url: st.URL, State: st.Status}
	default:
		out.Pr = &f10v1.PrRef{Number: prNumber(number), Url: requestURL(src.place.Project, number)}
	}

	// the size as last read, which a push since the proposal may have moved
	if read {
		out.Additions, out.Deletions = int32(st.Additions), int32(st.Deletions) //nolint:gosec // line counts
	}

	switch {
	case later:
	case t.State == day.Finished:
		out.State = f10v1.DayTaskState_DAY_TASK_STATE_FINISHED
		// a row whose request is still open is older than the merge
		current := row.Where.PR == nil || row.Where.PR.State != forge.Open
		out.Progress = landedProgress(out.GetProgress(), current)

		// the bundle's merge is every member's
		for _, m := range out.GetMembers() {
			m.Progress = landedProgress(m.GetProgress(), current)
		}
	case t.State == day.Closed:
		out.State = f10v1.DayTaskState_DAY_TASK_STATE_CLOSED
	}

	if out.GetState() == f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		out.Settle = settleOf(src.ed, row, out.GetProgress())
	}

	if out.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		out.LandedAt = timestamppb.New(t.LandedAt)

		// the saved board can be older than the host's word that it landed
		if out.GetPr() != nil {
			out.Pr.State = forge.Merged
			if t.State == day.Closed {
				out.Pr.State = forge.Closed
			}
		}
	}

	return out
}

// prNumber is a request's number as the messages carry it.
func prNumber(n int) int32 {
	return int32(n) //nolint:gosec // a request number
}

// progress is the row's progress with the machine's live runs over it.
func (src daySources) progress(row lookaround.Row) *f10v1.Progress {
	return progressOf(row, src.liveRuns(), src.place.Project, src.checkout)
}

func (src daySources) liveRuns() []*state.Run {
	if src.live == nil {
		return nil
	}

	return src.live()
}

// laterPart reports a task the Day recorded as merged whose board row has
// a later part with a request of its own. A follow-up reopens the task by
// itself.
func laterPart(t day.Task, row lookaround.Row) bool {
	p, pr := row.Progress, row.Where.PR
	if t.State != day.Finished || p == nil || pr == nil || p.Step == lookaround.StepDone {
		return false
	}

	return pr.State == forge.Open && pr.Number != t.PR
}

// landedProgress is the bar of a task the Day knows merged. The saved board
// can be older than that, so its step is done whatever such a row said. A
// row that has gone on to a later part keeps its own bar. current says the
// row is not behind the merge.
func landedProgress(p *f10v1.Progress, current bool) *f10v1.Progress {
	// a later part with no request yet, started or not, is where the task
	// stands, and the home and the card say the same
	if current && p.GetPart() > 1 && p.GetStep() != lookaround.StepDone {
		return p
	}

	return &f10v1.Progress{Step: lookaround.StepDone, Part: p.GetPart(), Parts: p.GetParts()}
}

// stepText is a progress as one phrase, such as "reviewed, review 2, part 2".
func stepText(p *f10v1.Progress) string {
	out := p.GetStep()
	if p.GetRound() > 1 {
		out += ", review " + strconv.Itoa(int(p.GetRound()))
	}

	if p.GetPart() > 1 {
		out += ", part " + strconv.Itoa(int(p.GetPart()))
	}

	return out
}

// factsOf is what the board knows of each task the order reads: the Day's
// tasks and every other row, by the fold's key. A change's size is the
// host's last word where the poller has one.
func (src daySources) factsOf(
	d day.Day, rows map[string]lookaround.Row, states map[int]forge.PullState, runs []*state.Run,
) map[string]day.Fact {
	out := map[string]day.Fact{}

	size := func(row lookaround.Row, fallback int) int {
		if pr := row.Where.PR; pr != nil {
			if st, ok := states[pr.Number]; ok {
				return st.Additions + st.Deletions
			}
		}

		return fallback
	}

	for k, row := range rows {
		p := progressOf(row, runs, src.place.Project, src.checkout)
		if p == nil {
			continue
		}

		out[day.Key(k)] = day.Fact{Known: true, Step: p.GetStep(), Holds: p.GetHolds(), Size: size(row, 0)}
	}

	for _, t := range d.Tasks {
		f, ok := out[day.Key(t.ID)]
		if !ok {
			continue
		}

		// a later part's request is the row's, and the Day's size is the old one's
		if st, read := states[t.PR]; read && f.Size == 0 {
			f.Size = st.Additions + st.Deletions
		} else if f.Size == 0 {
			f.Size = t.Additions + t.Deletions
		}

		out[day.Key(t.ID)] = f
	}

	return out
}

// settleOf is the command that has the task's agent settle the first thing
// it can, empty with nothing to settle or no worktree to send it to.
func settleOf(ed edition.Edition, row lookaround.Row, p *f10v1.Progress) string {
	if row.Where.Worktree == "" || !taskKey(row.Key) || p.GetMover() == lookaround.MoverAgent {
		return ""
	}

	for _, h := range p.GetHolds() {
		switch h {
		case lookaround.HoldFindings, lookaround.HoldChangesRequested:
			return nextaction.Resolve.For(ed, row.Key)
		case lookaround.HoldConflict, lookaround.HoldBehind:
			return nextaction.Catchup.For(ed, row.Key)
		case lookaround.HoldChecksRed:
			return nextaction.CI.For(ed, row.Key)
		}
	}

	return ""
}

// foldBundles makes each bundle one task of the Day, named by its lead,
// since one request lands every member. The lead's own entry stands for
// the bundle where the Day names it, else the first member's does, with its
// note, window and after. The ledger keeps naming the members, so nothing
// is rewritten: a task proposed alone can join a bundle a day later.
func foldBundles(d *day.Day, rows map[string]lookaround.Row) {
	leadOf := func(id string) (string, bool) {
		row, ok := rows[strings.ToUpper(id)]
		if !ok || row.In == "" {
			return id, false
		}

		if lead, ok := rows[strings.ToUpper(row.In)]; ok {
			return lead.Key, true
		}

		return row.In, true
	}

	named := map[string]bool{}
	for _, t := range d.Tasks {
		named[strings.ToUpper(t.ID)] = true
	}

	seen := map[string]bool{}
	tasks := d.Tasks[:0:0]

	for _, t := range d.Tasks {
		lead, member := leadOf(t.ID)
		k := strings.ToUpper(lead)

		if member {
			if named[k] || seen[k] {
				continue
			}

			seen[k] = true
			t.ID, t.PR = lead, 0

			// its own request merging into the branch landed nothing: the
			// bundle's request does, and a lead may have none yet
			if pr := rows[k].Where.PR; pr == nil || pr.State != forge.Merged {
				t.State, t.LandedAt = day.Planned, time.Time{}
			}
		}

		tasks = append(tasks, t)
	}

	for i := range tasks {
		var after []string

		for _, a := range tasks[i].After {
			lead, _ := leadOf(a)

			// a member's own bundle is not something it waits for
			if strings.EqualFold(lead, tasks[i].ID) ||
				slices.ContainsFunc(after, func(have string) bool { return strings.EqualFold(have, lead) }) {
				continue
			}

			after = append(after, lead)
		}

		tasks[i].After = after
	}

	d.Tasks = tasks
}

// standIn answers the id of the Day's entry that stands for a task.
// That is the task's own entry. For a lead the Day names only through its
// members, it is the first of those members.
func standIn(d day.Day, rows map[string]lookaround.Row) func(string) string {
	return func(id string) string {
		in := func(want string) bool {
			return slices.ContainsFunc(d.Tasks, func(t day.Task) bool { return strings.EqualFold(t.ID, want) })
		}

		b := rows[strings.ToUpper(id)].Bundle
		if in(id) || b == nil {
			return id
		}

		for _, t := range d.Tasks {
			if slices.ContainsFunc(
				b.Members,
				func(m lookaround.Member) bool { return strings.EqualFold(m.Key, t.ID) },
			) {
				return t.ID
			}
		}

		return id
	}
}
