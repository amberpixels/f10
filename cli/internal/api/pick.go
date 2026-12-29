package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/daypick"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// pickSources is the Day's sources for the repo at a checkout, so a pick
// over several repos writes to each one's own Day. A test swaps it.
type pickSources func(checkout string) (daySources, error)

func (s *dayService) pickSources(
	ctx context.Context, req connect.AnyRequest, caller *f10v1.CallerContext,
) pickSources {
	return func(checkout string) (daySources, error) { return s.sources(ctx, req, checkout, caller) }
}

func (s *dayService) OpenPick(
	ctx context.Context, req *connect.Request[f10v1.OpenPickRequest],
) (*connect.Response[f10v1.OpenPickResponse], error) {
	m := req.Msg
	cctx, c := withCaller(ctx, req, m.GetCaller())
	dir, now := daypick.Dir(ctx), time.Now()

	// the checkout's root, so a standup run from a directory inside it
	// finds the pick it opened from the root
	from := cmp.Or(c.GetCheckout(), c.GetCwd())
	if root := layout.Locate(cctx, from).CheckoutRoot; from != "" && root != "" {
		from = root
	}

	p, err := offered(s.pickSources(ctx, req, m.GetCaller()), m.GetPick(), from)
	if err != nil {
		return nil, err
	}

	// an answer the page took while no standup waited stands: asking again
	// would be the same question twice
	if owed := daypick.Untaken(dir, from, p.GetDate(), now); owed != nil && from != "" {
		return connect.NewResponse(&f10v1.OpenPickResponse{Answered: owed}), nil
	}

	if p, err = daypick.Open(dir, p, now); err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.OpenPickResponse{Pick: p}), nil
}

func (s *dayService) GetPick(
	ctx context.Context, req *connect.Request[f10v1.GetPickRequest],
) (*connect.Response[f10v1.GetPickResponse], error) {
	m := req.Msg
	dir, now := daypick.Dir(ctx), time.Now()

	if m.GetId() == "" {
		return connect.NewResponse(&f10v1.GetPickResponse{Pick: daypick.Newest(dir, now)}), nil
	}

	// a waiting read writes to the pick, so only the standup's own command
	// makes one: a device that may only read never marks an answer as taken
	get := daypick.Get
	if m.GetWait() && daemon.IsLocal(req) {
		get = daypick.Waited
	}

	p, err := get(dir, m.GetId(), now)
	if err != nil {
		return nil, pickError(err, m.GetId())
	}

	return connect.NewResponse(&f10v1.GetPickResponse{Pick: p}), nil
}

func (s *dayService) AnswerPick(
	ctx context.Context, req *connect.Request[f10v1.AnswerPickRequest],
) (*connect.Response[f10v1.AnswerPickResponse], error) {
	p, won, err := answerPick(s.pickSources(ctx, req, req.Msg.GetCaller()), daypick.Dir(ctx), req.Msg, time.Now())
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.AnswerPickResponse{Pick: p, Won: won}), nil
}

func (s *dayService) CancelPick(
	ctx context.Context, req *connect.Request[f10v1.CancelPickRequest],
) (*connect.Response[f10v1.CancelPickResponse], error) {
	p, err := daypick.Cancel(daypick.Dir(ctx), req.Msg.GetId())

	if closed, ok := errors.AsType[daypick.ClosedError](err); ok {
		p, err = closed.Pick, nil
	}

	if err != nil {
		return nil, pickError(err, req.Msg.GetId())
	}

	return connect.NewResponse(&f10v1.CancelPickResponse{Pick: p}), nil
}

func pickError(err error, id string) error {
	if errors.Is(err, daypick.ErrNotFound) {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("no pick %s", id))
	}

	return err
}

// offered checks an offer and fills what the server knows: each task's
// title and request, and the tick of a task today's Day already holds.
//
//nolint:cyclop,funlen // one refusal per way an offer can be wrong, each naming its entry
func offered(srcOf pickSources, in *f10v1.Pick, from string) (*f10v1.Pick, error) {
	if len(in.GetProjects()) == 0 {
		return nil, invalid("a pick offers at least one project's tasks")
	}

	if strings.Count(in.GetReport(), daypick.NextMarker) != 1 {
		return nil, invalid("the report marks its Next section once, with a line " + daypick.NextMarker)
	}

	p, _ := proto.Clone(in).(*f10v1.Pick)
	p.Checkout = from

	type repo struct {
		src  daySources
		rows map[string]bool
		day  day.Day
	}

	repos := map[string]*repo{}
	names := map[string]bool{}

	for i, proj := range p.GetProjects() {
		at := fmt.Sprintf("projects[%d]", i)

		if proj.GetName() == "" || names[proj.GetName()] {
			return nil, invalid(at + ": a project needs a name no other project of the pick has")
		}

		names[proj.GetName()] = true
		ids := map[string]bool{}

		for j, t := range proj.GetTasks() {
			at := fmt.Sprintf("%s.tasks[%d]", at, j)
			id := t.GetTask().GetId()

			switch {
			case !artifactTask.MatchString(id):
				return nil, invalid(fmt.Sprintf("%s: %q is not a task id", at, id))
			case ids[strings.ToUpper(id)]:
				return nil, invalid(fmt.Sprintf("%s: %s is offered twice", at, id))
			case strings.TrimSpace(t.GetTask().GetTitle()) == "":
				return nil, invalid(fmt.Sprintf("%s %s: a task is offered by its title", at, id))
			case t.GetSection() != daypick.Near && t.GetSection() != daypick.Start:
				return nil, invalid(fmt.Sprintf("%s %s: section is %s or %s", at, id, daypick.Near, daypick.Start))
			case t.GetCheckout() == "":
				return nil, invalid(
					fmt.Sprintf("%s %s: a task names the checkout of the repo whose Day it goes to", at, id),
				)
			}

			ids[strings.ToUpper(id)] = true

			r := repos[t.GetCheckout()]
			if r == nil {
				src, err := srcOf(t.GetCheckout())
				if err != nil {
					return nil, fmt.Errorf("%s %s: checkout %s: %w", at, id, t.GetCheckout(), err)
				}

				log, err := src.log()
				if err != nil {
					return nil, err
				}

				today, _ := src.openDay(log, src.today(), src.rows())
				r = &repo{src: src, rows: map[string]bool{}, day: today}
				repos[t.GetCheckout()] = r

				// the pick is for the day of the first repo it names
				p.Date, p.Zone = cmp.Or(p.GetDate(), src.today()), cmp.Or(p.GetZone(), src.zone)
			}

			rows := r.src.rows()
			row := rows[strings.ToUpper(id)]

			// an assigned task can come from an adapter that remembers
			// nothing: its title is kept, so the Day can add it later
			if len(r.src.unknown(rows, []string{id})) > 0 && r.src.remember != nil {
				r.src.remember(ledger.TaskRef{ID: id, Title: t.GetTask().GetTitle(), URL: t.GetTask().GetUrl()})
			}

			if row.Task != nil && row.Task.Title != "" {
				t.Task = boardTaskOf(row.Task).GetRef()
			}

			t.Pr = prRefOf(row.Where.PR)
			t.Ticked, t.Fixed = false, false

			if k := slices.IndexFunc(
				r.day.Tasks,
				func(d day.Task) bool { return strings.EqualFold(d.ID, id) },
			); k >= 0 {
				t.Ticked, t.Fixed = true, r.day.Tasks[k].Carried != nil
			}
		}
	}

	if len(repos) == 0 {
		return nil, invalid("a pick offers at least one task")
	}

	return p, nil
}

// answerPick claims the pick, then adds each ticked task its repo's Day
// does not hold as the person's own change. won is false when another way
// in answered first: the pick then carries that answer.
//
//nolint:lostfield // the pick is read from the store and claimed, not built from the request
func answerPick(
	srcOf pickSources, dir string, m *f10v1.AnswerPickRequest, now time.Time,
) (*f10v1.Pick, bool, error) {
	p, err := daypick.Get(dir, m.GetId(), now)
	if err != nil {
		return nil, false, pickError(err, m.GetId())
	}

	if m.GetWay() == f10v1.PickWay_PICK_WAY_UNSPECIFIED {
		return nil, false, invalid("an answer names its way in: the page or the chat")
	}

	picked, err := chosen(p, m.GetPicked())
	if err != nil {
		return nil, false, err
	}

	claimed, err := daypick.Claim(dir, m.GetId(), &f10v1.PickAnswer{
		Picked: picked, Text: m.GetText(), Way: m.GetWay(),
	}, now)

	var closed daypick.ClosedError

	switch {
	case errors.As(err, &closed) && closed.Pick.GetState() == f10v1.PickState_PICK_STATE_ANSWERED:
		return closed.Pick, false, nil
	case errors.As(err, &closed):
		return nil, false, connect.NewError(connect.CodeFailedPrecondition, err)
	case err != nil:
		return nil, false, pickError(err, m.GetId())
	}

	// the answer has reached the standup, so a Day that refuses a task is
	// named beside it, never an error of the answer
	if failed := addPicked(srcOf, claimed); len(failed) > 0 {
		claimed.Answer.Failed = failed
		daypick.Failed(dir, claimed.GetId(), failed)
	}

	return claimed, true, nil
}

// chosen is the answer's ticks in the offer's order, each checked as
// offered, with the fixed ticks added: a task put off to today is next
// whatever the answer says.
func chosen(p *f10v1.Pick, in []*f10v1.PickChoice) ([]*f10v1.PickChoice, error) {
	ticked := map[string]map[string]bool{}

	for _, c := range in {
		at := slices.IndexFunc(
			p.GetProjects(),
			func(x *f10v1.PickProject) bool { return x.GetName() == c.GetProject() },
		)
		if at < 0 {
			return nil, invalid("the pick offers no project " + c.GetProject())
		}

		for _, id := range c.GetTasks() {
			if !slices.ContainsFunc(p.GetProjects()[at].GetTasks(), func(t *f10v1.PickTask) bool {
				return strings.EqualFold(t.GetTask().GetId(), id)
			}) {
				return nil, invalid(fmt.Sprintf("the pick offers no task %s in %s", id, c.GetProject()))
			}

			if ticked[c.GetProject()] == nil {
				ticked[c.GetProject()] = map[string]bool{}
			}

			ticked[c.GetProject()][strings.ToUpper(id)] = true
		}
	}

	var out []*f10v1.PickChoice

	for _, proj := range p.GetProjects() {
		c := &f10v1.PickChoice{Project: proj.GetName()}

		for _, t := range proj.GetTasks() {
			if t.GetFixed() || ticked[proj.GetName()][strings.ToUpper(t.GetTask().GetId())] {
				c.Tasks = append(c.Tasks, t.GetTask().GetId())
			}
		}

		if len(c.GetTasks()) > 0 {
			out = append(out, c)
		}
	}

	return out, nil
}

// addPicked adds the answer's tasks to the Day of each one's repo, and
// names each one a Day refused.
func addPicked(srcOf pickSources, p *f10v1.Pick) []string {
	var failed []string

	for _, c := range p.GetAnswer().GetPicked() {
		at := slices.IndexFunc(
			p.GetProjects(),
			func(x *f10v1.PickProject) bool { return x.GetName() == c.GetProject() },
		)
		if at < 0 {
			continue
		}

		for _, t := range p.GetProjects()[at].GetTasks() {
			id := t.GetTask().GetId()
			if !slices.Contains(c.GetTasks(), id) {
				continue
			}

			if err := addToDay(srcOf, t.GetCheckout(), p.GetDate(), id); err != nil {
				failed = append(failed, c.GetProject()+" "+id+": "+err.Error())
			}
		}
	}

	return failed
}

func addToDay(srcOf pickSources, checkout, date, id string) error {
	src, err := srcOf(checkout)
	if err != nil {
		return err
	}

	log, err := src.log()
	if err != nil {
		return err
	}

	d, _ := src.openDay(log, date, src.rows())
	if slices.ContainsFunc(d.Tasks, func(t day.Task) bool { return strings.EqualFold(t.ID, id) }) {
		return nil
	}

	_, err = edit(src, &f10v1.DayEdited{
		Day: date, Task: id, Change: &f10v1.DayEdited_Added{Added: &f10v1.DayItem{Task: id}},
	})

	return err
}
