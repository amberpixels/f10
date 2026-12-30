package finish

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// hostLag is how long a finish on record stands in for the tracker's own word
// and for the branch being gone: a closing keyword fires some seconds after
// the merge, and a finish deletes its branch last.
const hostLag = 10 * time.Minute

// parentsWait bounds the wait for a finish beside this one to settle its
// parents. It is a var so a test shortens it.
var parentsWait = time.Minute

// lockParents holds every other finish under the storage root off its own
// parent check until release.
func lockParents(in FinishInput) (func(), error) {
	if in.Root == "" {
		return func() {}, nil
	}

	return flock.Wait(drivestore.ParentsLock(in.Root), parentsWait)
}

// finishRows reads the ledger's finishes and parent rows of dir's project
// since the time given, oldest first. A test swaps it.
var finishRows = func(ctx context.Context, dir string, since time.Time) ([]ledger.Event, error) {
	return ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
		Project: ledger.Where(ctx, dir).Project,
		Kinds:   []string{ledger.TaskFinished, ledger.ParentDelivered},
		Since:   since,
	})
}

// A climb closes parents whose last open subtask is done, from the tasks just
// finished up. It runs with nobody to ask, under lockParents.
type climb struct {
	parentReport

	in        FinishInput
	dry       bool // the janitor's dry run: say what would close
	finishing []string
	seen      map[string]bool
	requests  func() ([]string, error) // the tasks of every open request
}

func newClimb(ctx context.Context, in FinishInput, finishing []string) *climb {
	return &climb{
		in: in, finishing: slices.Clone(finishing), seen: map[string]bool{},
		requests: func() ([]string, error) {
			if in.Host.Local || in.Host.Name == "" {
				return nil, nil
			}

			prs, err := in.Host.OpenRequests(ctx)

			return bundle.TasksOf(prefixOf(in), prs), err
		},
	}
}

// climbParents settles the parents of every task this finish closed. It runs
// after the landing and after this finish is on record, so of two finishes at
// once the second to take the lock always sees the first.
func climbParents(ctx context.Context, in FinishInput, closes func() bool) parentReport {
	if in.Parent == nil || in.Subtasks == nil || !closes() {
		return parentReport{}
	}

	members := closingMembers(in)
	in.Parent = remembered(in.Parent) // asked before the lock, and again under it

	// without a parent there is nothing to wait for
	if !hasParent(ctx, in, members) {
		return parentReport{}
	}

	release, err := lockParents(in)
	if err != nil {
		return parentReport{notes: []string{fmt.Sprintf("could not settle the parent of %s: %v", in.Task.ID, err)}}
	}
	defer release()

	c := newClimb(ctx, in, refIDs(members))

	rows, err := finishRows(ctx, in.Main, time.Time{})
	if err != nil {
		c.notes = append(c.notes, "the finishes beside this one were not read: "+err.Error())
	}

	c.beside(rows, time.Now().Add(-hostLag))
	c.up(ctx, members)

	return c.parentReport
}

type parentLookup = func(context.Context, ref.Ref) (ref.Ref, error)

// remembered reads each task's parent once.
func remembered(parent parentLookup) parentLookup {
	type answer struct {
		parent ref.Ref
		err    error
	}

	read := map[string]answer{}

	return func(ctx context.Context, r ref.Ref) (ref.Ref, error) {
		a, ok := read[r.ID]
		if !ok {
			a.parent, a.err = parent(ctx, r)
			read[r.ID] = a
		}

		return a.parent, a.err
	}
}

// hasParent reports a member with a parent, or one whose parent could not be
// read, which the climb then says.
func hasParent(ctx context.Context, in FinishInput, members []ref.Ref) bool {
	return slices.ContainsFunc(members, func(m ref.Ref) bool {
		p, err := in.Parent(ctx, m)

		return p.ID != "" || (err != nil && !errors.Is(err, tasksource.ErrNoParentLink))
	})
}

// beside takes in what other finishes recorded since the time given: a task
// they finished counts as finishing, and a parent they closed is settled. A
// batch's own finishes count however old. A part delivery never does, since
// its task stays open.
func (c *climb) beside(rows []ledger.Event, since time.Time) {
	part := map[string]bool{}

	for _, e := range rows {
		recent := !e.At.Before(since)

		switch e.Kind {
		case ledger.TaskFinished:
			p, err := ledger.Decode[*ledger.TaskFinishedPayload](e)
			if err != nil {
				continue
			}

			id := strings.ToUpper(e.FinishedTask())
			part[id] = p.GetPart()

			if recent && !p.GetPart() {
				c.finishing = append(c.finishing, id)
			}
		case ledger.ParentDelivered:
			if !recent {
				continue
			}

			p, err := ledger.Decode[*ledger.ParentDeliveredPayload](e)
			if err == nil && p.GetOutcome() == ledger.ParentClosed {
				c.seen[strings.ToUpper(p.GetParent())] = true
			}
		}
	}

	for _, id := range c.in.Done {
		if !part[strings.ToUpper(id)] {
			c.finishing = append(c.finishing, id)
		}
	}
}

// up settles the parent of each task, then the parent of each parent it
// closed.
func (c *climb) up(ctx context.Context, tasks []ref.Ref) {
	for queue := slices.Clone(tasks); len(queue) > 0; queue = queue[1:] {
		task := queue[0]

		parent, err := c.in.Parent(ctx, task)
		if errors.Is(err, tasksource.ErrNoParentLink) || (err == nil && parent.ID == "") {
			continue
		}

		if err != nil {
			c.notes = append(c.notes, fmt.Sprintf("could not tell whether %s's parent is done: %v", task.ID, err))

			continue
		}

		if c.seen[strings.ToUpper(parent.ID)] || c.in.closedOnTracker(ctx, parent) {
			continue
		}

		if c.settle(ctx, parent, task.ID) {
			queue = append(queue, parent)
		}
	}
}

// settle closes parent when nothing says that work is left, and says what
// does otherwise. child, when given, must be among its subtasks.
func (c *climb) settle(ctx context.Context, parent ref.Ref, child string) bool {
	unknown := func(err error) bool {
		c.notes = append(c.notes, fmt.Sprintf("could not tell whether %s is done: %v", parent.ID, err))

		return false
	}

	kids, err := c.in.Subtasks(ctx, parent)
	if errors.Is(err, tasksource.ErrNoParentLink) || (err == nil && len(kids) == 0) {
		return false
	}

	if err != nil {
		return unknown(err)
	}

	if child != "" && !slices.ContainsFunc(kids, func(k stack.ChildRow) bool { return k.ID == child }) {
		return false
	}

	c.seen[strings.ToUpper(parent.ID)] = true

	left, err := unfinishedSubtasks(ctx, c.in, kids, c.finishing)
	if err != nil {
		return unknown(err)
	}

	if n := len(left.open); n > 0 {
		c.notes = append(c.notes, fmt.Sprintf("%s stays open: %d %s open", parent.ID, n,
			textx.Plural(n, "subtask is", "subtasks are")))

		return false
	}

	p := &deliveredParent{ref: parent, subtasks: childIDs(kids)}

	if reasons := slices.Concat(left.branched, c.holds(ctx, parent, kids)); len(reasons) > 0 {
		c.hold(ctx, p, parent.ID+" stays open: "+strings.Join(reasons, ", "))

		return false
	}

	if c.dry {
		c.notes = append(c.notes, "would close "+parent.ID+": every subtask is done")
		c.finishing = append(c.finishing, parent.ID)

		return true
	}

	note, done, err := closeDelivered(ctx, c.in, parent, p.subtasks)
	if err != nil {
		c.hold(ctx, p, parent.ID+" stays open: "+err.Error())

		return false
	}

	if !done {
		c.hold(ctx, p, parent.ID+": "+note)

		return false
	}

	c.closed = append(c.closed, parent.ID)
	c.finishing = append(c.finishing, parent.ID)
	c.notes = append(c.notes, parent.ID+" "+note)

	recordFinished(ctx, c.in.Main, FinishedEvent(parent.ID, c.in.Caller.by(), time.Now()))
	recordParentDelivered(ctx, c.in, p, ledger.ParentClosed)

	return true
}

// hold leaves a parent open though every subtask is closed. The row is how the
// janitor and the board find it again, so the janitor writes no second one.
func (c *climb) hold(ctx context.Context, p *deliveredParent, line string) {
	c.notes = append(c.notes, line)
	c.held = append(c.held, line)

	if c.in.Caller != CallerJanitor {
		recordParentDelivered(ctx, c.in, p, ledger.ParentLeft)
	}
}

// holds is everything of the parent's own that says work is left: a branch, an
// open request, a box in its text. A read that fails holds it too.
func (c *climb) holds(ctx context.Context, parent ref.Ref, kids []stack.ChildRow) []string {
	var out []string

	x, err := stack.LoadBranchIndex(ctx, c.in.Main)
	if err == nil {
		var branch string
		if branch, err = x.Any(ctx, parent.ID); branch != "" {
			out = append(out, "it has a branch of its own, "+branch)
		}
	}

	if err != nil {
		out = append(out, "its branches could not be read: "+err.Error())
	}

	switch tasks, err := c.requests(); {
	case err != nil:
		out = append(out, "the open requests could not be read: "+err.Error())
	case slices.ContainsFunc(tasks, func(id string) bool { return strings.EqualFold(id, parent.ID) }):
		out = append(out, "it has an open request of its own")
	}

	if c.in.Body == nil {
		return out
	}

	body, err := c.in.Body(ctx, parent)
	if err != nil {
		return append(out, "its text could not be read: "+err.Error())
	}

	if n := openBoxes(body, kids); n > 0 {
		out = append(
			out,
			fmt.Sprintf("%d %s not ticked", n, textx.Plural(n, "box in its text is", "boxes in its text are")),
		)
	}

	return out
}

var (
	openBox  = regexp.MustCompile(`^[\s>]*(?:[-*+]|\d+[.)])\s+\[ \]\s+(.*\S)`)
	fence    = regexp.MustCompile("^[\\s>]*(```+|~~~+)")
	mdTarget = regexp.MustCompile(`^\[.*\]\(([^()\s]+)\)$`)
)

// openBoxes counts the task-list boxes in body not ticked, outside code
// fences. One that names only a subtask does not count, since every subtask is
// closed by now and the host ticks such a box late, or never.
func openBoxes(body string, kids []stack.ChildRow) int {
	n, inFence := 0, ""

	for line := range strings.Lines(body) {
		if m := fence.FindStringSubmatch(line); m != nil {
			switch {
			case inFence == "":
				inFence = m[1]
			case strings.HasPrefix(m[1], inFence):
				inFence = ""
			}

			continue
		}

		if m := openBox.FindStringSubmatch(line); inFence == "" && m != nil && !namesChild(m[1], kids) {
			n++
		}
	}

	return n
}

// namesChild reports text that is only a reference to one of kids: its id, its
// number, its url or a link to it.
func namesChild(text string, kids []stack.ChildRow) bool {
	if m := mdTarget.FindStringSubmatch(text); m != nil {
		text = m[1]
	}

	return slices.ContainsFunc(kids, func(k stack.ChildRow) bool {
		return strings.EqualFold(text, k.ID) || (k.URL != "" && text == k.URL) ||
			(k.Number > 0 && text == "#"+strconv.Itoa(k.Number))
	})
}

// allDropped reports that every subtask closed as won't do, by the tracker's
// word or the newest finish on record. The ids in finishing are being closed
// so now.
func allDropped(ctx context.Context, in FinishInput, kids []stack.ChildRow, finishing []string) bool {
	rows, _ := finishRows(ctx, in.Main, time.Time{}) // unread, only the tracker's word counts
	dropped := map[string]bool{}

	for _, e := range rows {
		if e.Kind != ledger.TaskFinished {
			continue
		}

		if p, err := ledger.Decode[*ledger.TaskFinishedPayload](e); err == nil {
			dropped[strings.ToUpper(e.FinishedTask())] = p.GetWontDo() != ""
		}
	}

	return !slices.ContainsFunc(kids, func(k stack.ChildRow) bool {
		return !k.Dropped && !dropped[strings.ToUpper(k.ID)] && !slices.Contains(finishing, k.ID)
	})
}

// leftParents is the parents whose newest row left them open, oldest first: a
// finish of the parent itself, or a later row of its own, takes one off.
func leftParents(rows []ledger.Event) []string {
	var ids []string

	drop := func(id string) {
		ids = slices.DeleteFunc(ids, func(have string) bool { return strings.EqualFold(have, id) })
	}

	for _, e := range rows {
		switch e.Kind {
		case ledger.TaskFinished:
			drop(e.FinishedTask())
		case ledger.ParentDelivered:
			p, err := ledger.Decode[*ledger.ParentDeliveredPayload](e)
			if err != nil || p.GetParent() == "" {
				continue
			}

			drop(p.GetParent())

			if p.GetOutcome() == ledger.ParentLeft {
				ids = append(ids, p.GetParent())
			}
		}
	}

	return ids
}

// closeLeft closes the parents a finish left open, once nothing holds them any
// more, and returns a line for each and for each still held. in is the
// project's finish input with CallerJanitor. resolve reads an id.
func closeLeft(
	ctx context.Context,
	in FinishInput,
	resolve func(context.Context, string) (ref.Ref, error),
	dry bool,
) []string {
	rows, err := finishRows(ctx, in.Main, time.Time{})
	if err != nil {
		return []string{"the parents left open were not read: " + err.Error()}
	}

	if len(leftParents(rows)) == 0 {
		return nil
	}

	release, err := lockParents(in)
	if err != nil {
		return []string{"the parents left open were not settled: " + err.Error()}
	}
	defer release()

	// again, since a finish may have settled one while this waited
	if rows, err = finishRows(ctx, in.Main, time.Time{}); err != nil {
		return []string{"the parents left open were not read: " + err.Error()}
	}

	c := newClimb(ctx, in, nil)
	c.dry = dry

	for _, id := range leftParents(rows) {
		parent, err := resolve(ctx, id)
		if err != nil {
			c.notes = append(c.notes, fmt.Sprintf("%s stays open: %v", id, err))

			continue
		}

		if c.seen[strings.ToUpper(parent.ID)] {
			continue
		}

		if in.closedOnTracker(ctx, parent) {
			if !dry {
				recordParentDelivered(ctx, in, &deliveredParent{ref: parent}, ledger.ParentSettled)
			}

			continue
		}

		if c.settle(ctx, parent, "") {
			c.up(ctx, []ref.Ref{parent})
		}
	}

	return c.notes
}
