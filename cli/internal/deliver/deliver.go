// Package deliver is the daemon's router from ledger events to the people
// who should hear of them. A batch's end and a halted task go to the status
// line as a notice, and a halt to a notification. Only under reports: pane
// are they, and a batch's ask, also typed into the pane that started the
// batch. The drive only writes ledger rows, so a new event or a new carrier
// is added here alone.
package deliver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Kinds are the ledger kinds the router reads: the three it delivers, an
// ask's answer, which drops the ask while it still waits, and what became of a
// parent, which it only shows.
var Kinds = []string{
	ledger.BatchEnded, ledger.TaskHalted, ledger.AskRaised, ledger.AskAnswered, ledger.ParentDelivered,
}

const (
	// PaneWait is how long a busy starting pane holds a delivery before it
	// is dropped. No other pane ever gets it.
	PaneWait = 30 * time.Minute
	// HaltGrace holds a halt's prompt back, so a batch end that follows at
	// once folds it into one prompt. Its notification never waits.
	HaltGrace = 30 * time.Second
	// maxFails drops a delivery after this many prompt errors on its pane.
	maxFails      = 3
	keepDelivered = 7 * 24 * time.Hour
)

// A Host is what the pane sink needs of the agent host.
type Host interface {
	Agents(ctx context.Context) ([]agentctl.AgentInfo, error)
	Prompt(ctx context.Context, name, text string) error
}

// A Sink routes deliveries to one kind of target.
type Sink interface {
	// Route picks d's target now. It returns a target to send to, or a
	// wait. Neither leaves d to the next sink.
	Route(ctx context.Context, d *Delivery, now time.Time) (Route, error)
	// Send hands d to target.
	Send(ctx context.Context, target string, d Delivery) error
}

// A Route is a sink's answer for one delivery.
type Route struct {
	Target string
	Wait   bool
}

// A Delivery is one event waiting for its target.
type Delivery struct {
	Event string    `json:"event"` // the ledger row's id
	Kind  string    `json:"kind"`
	Batch int       `json:"batch"`
	Root  string    `json:"root"`
	Main  string    `json:"main"`
	Task  string    `json:"task,omitempty"`
	Ask   string    `json:"ask,omitempty"` // an ask's id, which its answer names
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
	// Failed counts prompt errors by target, so one dead pane never holds it
	Failed map[string]int `json:"failed,omitempty"`
}

// Router reads the ledger after its cursor and hands each event to its sinks.
type Router struct {
	Dir string // where deliveries.json lives
	// Ledgers are the ledger paths to read: every edition's, because each
	// batch records into its own edition's ledger
	Ledgers func() []string
	Sinks   []Sink
	// Inbox is an edition's inbox dir, where its notices are written; nil
	// is each edition's own
	Inbox func(edition.Edition) string
	// Tell notifies the user of one event; nil sends none
	Tell func(ctx context.Context, ev asknotify.Event) error
	// RunsAgain reads whether a halted task of the project at main runs again
	// since, so its halt is not shown once more. A nil one knows of none
	RunsAgain func(main string) func(row string, since time.Time) bool
	Now       func() time.Time
	Log       func(format string, args ...any)
}

// Pending reports deliveries waiting, so the daemon does not idle out on them.
func (r *Router) Pending() bool {
	st, err := load(r.Dir)

	return err == nil && len(st.Pending) > 0
}

// Pass reads new events and tries every pending delivery once.
func (r *Router) Pass(ctx context.Context) error {
	now := r.now()

	st, err := load(r.Dir)
	if err != nil {
		return err
	}

	if err := r.read(ctx, &st); err != nil {
		return err
	}

	st.prune(now)

	if err := save(r.Dir, st); err != nil {
		return err
	}

	r.tell(ctx, &st)

	for _, d := range slices.Clone(st.Pending) {
		if d.Kind == ledger.TaskHalted && now.Sub(d.At) < HaltGrace {
			continue
		}

		r.try(ctx, &st, d, now)
	}

	return nil
}

// tell sends the notifications a read queued. Each is claimed by a save
// before it goes out, so a daemon that dies mid-send never repeats it.
func (r *Router) tell(ctx context.Context, st *state) {
	for len(st.Notify) > 0 {
		ev := st.Notify[0]
		st.Notify = st.Notify[1:]

		if err := save(r.Dir, *st); err != nil {
			r.log("claiming the notification of %s %s: %v", ev.Task, ev.What, err)

			return
		}

		if r.Tell == nil {
			continue
		}

		if err := r.Tell(ctx, ev); err != nil {
			r.log("notifying %s %s: %v", ev.Task, ev.What, err)
		}
	}
}

// try routes d through the first sink that has a target for it or waits
// on one. The claim is saved before the send, so a daemon that dies
// mid-send never sends it twice. A failed send puts it back.
func (r *Router) try(ctx context.Context, st *state, d Delivery, now time.Time) {
	for _, s := range r.Sinks {
		rt, err := s.Route(ctx, &d, now)
		if err != nil {
			r.log("routing %s of batch %d: %v", d.Kind, d.Batch, err)
			st.replace(d)
			_ = save(r.Dir, *st)

			return
		}

		if rt.Wait {
			st.replace(d)
			_ = save(r.Dir, *st)

			return
		}

		if rt.Target == "" {
			continue
		}

		st.drop(d.Event)
		st.Delivered[d.Event] = now

		if err := save(r.Dir, *st); err != nil {
			r.log("claiming %s of batch %d: %v", d.Kind, d.Batch, err)

			return
		}

		if err := s.Send(ctx, rt.Target, d); err != nil {
			r.log("delivering %s of batch %d to %s: %v", d.Kind, d.Batch, rt.Target, err)

			if d.Failed == nil {
				d.Failed = map[string]int{}
			}

			d.Failed[rt.Target]++
			delete(st.Delivered, d.Event)
			st.Pending = append(st.Pending, d)
			_ = save(r.Dir, *st)

			return
		}

		r.log("delivered %s of batch %d to %s", d.Kind, d.Batch, rt.Target)

		return
	}

	// no sink has a target: the status line, the inbox and the notification
	// already carry it
	r.log("no pane for %s of batch %d: dropped", d.Kind, d.Batch)
	st.drop(d.Event)
	st.Delivered[d.Event] = now
	_ = save(r.Dir, *st)
}

// read reads every ledger after its cursor. The first pass ever starts each
// at its tail, so history is never replayed. A ledger that appears later is
// read from its first row, as a new edition's batch writes there first.
func (r *Router) read(ctx context.Context, st *state) error {
	first := st.Cursors == nil
	if first {
		st.Cursors = map[string]string{}
	}

	var errs []error

	for _, path := range r.Ledgers() {
		if err := r.readOne(ctx, st, path, first); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func (r *Router) readOne(ctx context.Context, st *state, path string, first bool) error {
	tail := ledger.OpenTail(path)
	defer tail.Close()

	cursor, seen := st.Cursors[path]
	if first {
		end, err := tail.End(ctx)
		if err != nil {
			return err
		}

		st.Cursors[path] = end

		return nil
	}

	if !seen {
		cursor = "0"
	}

	ed := edition.Of(strings.TrimSuffix(filepath.Base(path), ".db"))

	for {
		page, err := tail.After(ctx, cursor, ledger.Narrow{Kinds: Kinds})
		if err != nil {
			return err
		}

		for _, p := range page.Rows {
			r.take(st, ed, p.Event)
		}

		cursor = page.Next
		st.Cursors[path] = cursor

		if !page.Full {
			return nil
		}
	}
}

// take shows one ledger row on the status line and queues its notification.
// Under reports: pane it also becomes a pending prompt. It drops the
// deliveries a row settles: an answer drops its ask, a batch's end folds
// that batch's halts.
func (r *Router) take(st *state, ed edition.Edition, e ledger.Event) {
	if _, done := st.Delivered[e.ID]; done || st.has(e.ID) {
		return
	}

	switch e.Kind {
	case ledger.AskAnswered:
		p, err := ledger.Decode[*ledger.AskAnsweredPayload](e)
		if err == nil || errors.Is(err, ledger.ErrNewerVersion) {
			st.Pending = slices.DeleteFunc(
				st.Pending,
				func(d Delivery) bool { return d.Ask != "" && d.Ask == p.GetId() },
			)
		}

		return
	case ledger.BatchEnded:
		d, code, ok := batchEnded(ed, e)
		if !ok {
			return
		}

		rec := recordOf(d)
		r.ended(st, ed, d, rec, code == ui.ExitHalted)

		st.Pending = slices.DeleteFunc(st.Pending, func(p Delivery) bool {
			return p.Kind == ledger.TaskHalted && p.Batch == d.Batch && p.Root == d.Root
		})
		r.pend(st, d, rec)
	case ledger.TaskHalted:
		d, why, ok := taskHalted(ed, e)
		if !ok {
			return
		}

		// the row names the attempt, which the halt's own task id does not
		row, rec := d.Task, recordOf(d)
		if t := rec.On(d.Task, e.Branch); t != nil {
			if _, suffix := ref.SplitSuffix(t.ID); suffix != "" {
				row = t.ID
			}
		}

		if !r.again(d.Main)(row, d.At) {
			if err := asks.NoticeHalt(r.inbox(ed), d.Root, d.Batch, row, row+" halted"); err != nil {
				r.log("showing the halt of %s: %v", d.Task, err)
			}
		}

		st.Notify = append(st.Notify, asknotify.Event{Task: d.Task, What: asknotify.Halted, Text: why})
		r.pend(st, d, rec)
	case ledger.ParentDelivered:
		// nothing waits on the user, so it notifies nobody
		p, err := ledger.Decode[*ledger.ParentDeliveredPayload](e)
		if (err != nil && !errors.Is(err, ledger.ErrNewerVersion)) || p.GetOutcome() != ledger.ParentClosed ||
			p.GetRoot() == "" {
			return
		}

		if err := asks.NoticeClosed(r.inbox(ed), p.GetRoot(), p.GetParent()); err != nil {
			r.log("showing that %s closed: %v", p.GetParent(), err)
		}

		st.Delivered[e.ID] = r.now()
	case ledger.AskRaised:
		// the inbox segment shows an ask and its raise notified it once
		if d, ok := askRaised(ed, e); ok {
			r.pend(st, d, recordOf(d))
		}
	}
}

// ended shows a batch's end. Only a clean end under notify notifies: each
// halt already did when it happened, from its ledger row here or from the
// drive itself for a halt that writes none. A batch the user stopped shows
// as a finished one, which a status read clears, and notifies nobody.
func (r *Router) ended(st *state, ed edition.Edition, d Delivery, rec drivestore.Record, halted bool) {
	if halted && rec.Cancelled == nil {
		again := r.again(d.Main)
		left := slices.DeleteFunc(slices.Clone(rec.Tasks), func(t drivestore.Task) bool {
			return again(t.ID, t.HaltedAt())
		})

		still := func(t drivestore.Task) bool { return t.Outcome != nil && t.Outcome.Code == ui.ExitHalted }
		if len(left) < len(rec.Tasks) && !slices.ContainsFunc(left, still) {
			return
		}

		rec.Tasks = left
	}

	end := endOf(d, rec, halted)
	if rec.Cancelled != nil {
		halted = false
	}

	if err := asks.NoticeEnd(r.inbox(ed), d.Root, d.Batch, halted, end.line); err != nil {
		r.log("showing the end of batch %d: %v", d.Batch, err)
	}

	if !halted && rec.Cancelled == nil && rec.Reports == facts.ReportsNotify {
		st.Notify = append(st.Notify, asknotify.Event{Task: end.task, What: asknotify.Ended, Text: end.text})
	}
}

// again is RunsAgain for the project at main, a no for every task without it.
func (r *Router) again(main string) func(row string, since time.Time) bool {
	if r.RunsAgain == nil {
		return func(string, time.Time) bool { return false }
	}

	return r.RunsAgain(main)
}

// pend keeps d for the pane sink under reports: pane, and marks it seen
// otherwise, so a ledger read again shows and notifies nothing twice.
func (r *Router) pend(st *state, d Delivery, rec drivestore.Record) {
	if rec.Reports == facts.ReportsPane && rec.Pane != "" {
		st.Pending = append(st.Pending, d)

		return
	}

	st.Delivered[d.Event] = r.now()
}

// recordOf is d's batch record, zero when it does not read.
func recordOf(d Delivery) drivestore.Record {
	rec, err := drivestore.Read(d.Root, d.Batch)
	if err != nil || rec == nil {
		return drivestore.Record{}
	}

	return *rec
}

// An ending is a batch end as the user is told of it: the task it names, the
// notification's text and the notice's line.
type ending struct{ task, text, line string }

// endOf tells of a halted batch's halted tasks, of the tasks a stop by the
// user left open, else of all. A stop ends a running task with the halt code
// and leaves an asking one as it is. The line names every task, so the
// status line counts a task that two batches name once.
func endOf(d Delivery, rec drivestore.Record, halted bool) ending {
	word := "done"

	switch {
	case rec.Cancelled != nil:
		word = "stopped"
	case halted:
		word = "halted"
	case rec.PlanOnly:
		word = "planned"
	}

	if len(rec.Tasks) == 0 {
		task := "batch " + strconv.Itoa(d.Batch)

		return ending{task: task, text: task + " " + word, line: task + " " + word}
	}

	told := rec.Tasks

	if halted || rec.Cancelled != nil {
		told = nil

		for _, t := range rec.Tasks {
			if t.Outcome != nil && (t.Outcome.Code == ui.ExitHalted ||
				rec.Cancelled != nil && t.Outcome.Code == ui.ExitAsk) {
				told = append(told, t)
			}
		}

		if len(told) == 0 {
			told = rec.Tasks[:1]
		}
	}

	ids := make([]string, len(told))
	for i, t := range told {
		ids[i] = t.ID
	}

	all := strings.Join(ids, ref.Separator)
	end := ending{task: ids[0], text: ids[0] + " " + word, line: all + " " + word}

	// a bundle's own id holds the separator too, so each of its tasks counts
	if rest := strings.Count(all, ref.Separator) - strings.Count(ids[0], ref.Separator); rest > 0 {
		end.text += " +" + strconv.Itoa(rest)
	}

	return end
}

func (r *Router) inbox(ed edition.Edition) string {
	if r.Inbox != nil {
		return r.Inbox(ed)
	}

	return asks.DirOf(ed)
}

func batchEnded(ed edition.Edition, e ledger.Event) (Delivery, int, bool) {
	p, err := ledger.Decode[*ledger.BatchEndedPayload](e)
	if (err != nil && !errors.Is(err, ledger.ErrNewerVersion)) || p.GetBatch() == 0 || p.GetRoot() == "" {
		return Delivery{}, 0, false
	}

	n := int(p.GetBatch())
	what := "ended"

	if p.GetCode() != 0 {
		what += fmt.Sprintf(" (exit %d)", p.GetCode())
	}

	return Delivery{
		Event: e.ID, Kind: e.Kind, Batch: n, Root: p.GetRoot(), Main: p.GetMain(), At: e.At,
		Text: lines(asknotify.Marker(ed.CLI(), n, what), strings.TrimSpace(p.GetReport()),
			replyLine),
	}, int(p.GetCode()), true
}

// replyLine closes every prompt: the receiving agent knows the task, so it
// would otherwise answer with an analysis nobody asked for.
const replyLine = "reply: one line saying what happened; add no analysis unless the user asks"

func taskHalted(ed edition.Edition, e ledger.Event) (Delivery, string, bool) {
	p, err := ledger.Decode[*ledger.TaskHaltedPayload](e)
	if (err != nil && !errors.Is(err, ledger.ErrNewerVersion)) || p.GetBatch() == 0 || p.GetRoot() == "" {
		return Delivery{}, "", false
	}

	n := int(p.GetBatch())

	return Delivery{
		Event: e.ID, Kind: e.Kind, Batch: n, Root: p.GetRoot(), Main: p.GetMain(), Task: e.Task, At: e.At,
		Text: lines(
			asknotify.Marker(ed.CLI(), n, "halted "+e.Task),
			"skill:  "+p.GetSkill(),
			"reason: "+p.GetReason(),
			"resume: "+ed.CLI()+" resume "+e.Task,
			replyLine,
		),
	}, strings.Trim(p.GetSkill()+": "+p.GetReason(), ": "), true
}

// askRaised reads an ask's batch from its labels, else from the live batch
// holding its task. The Stop hook usually raises a batch's ask first, with no
// batch. The drive's later raise merges into it and writes no row.
func askRaised(ed edition.Edition, e ledger.Event) (Delivery, bool) {
	p, err := ledger.Decode[*ledger.AskRaisedPayload](e)
	if err != nil && !errors.Is(err, ledger.ErrNewerVersion) {
		return Delivery{}, false
	}

	a := p.GetAsk()
	labels := a.GetLabels()
	root, task := labels["root"], cmp.Or(labels["task"], e.Task)

	n, _ := strconv.Atoi(labels["batch"])
	if n == 0 && root != "" && task != "" {
		if l, ok := drivestore.Holding(root, task); ok {
			n = l.Number
		}
	}

	if n == 0 || root == "" {
		return Delivery{}, false
	}

	var qs []string
	for _, q := range a.GetQuestions() {
		line := fmt.Sprintf("%d. %s", q.GetN(), q.GetText())
		if len(q.GetOptions()) > 0 {
			line += " [" + strings.Join(q.GetOptions(), " | ") + "]"
		}

		qs = append(qs, line)
	}

	body := cmp.Or(strings.Join(qs, "\n"), a.GetText())

	return Delivery{
		Event: e.ID, Kind: e.Kind, Batch: n, Root: root, Main: labels["main"], Task: task, Ask: a.GetId(), At: e.At,
		Text: lines(
			asknotify.Marker(ed.CLI(), n, "asks "+task),
			body,
			"answer: "+ed.SkillPrefix()+"inbox (a reply here does not reach "+cmp.Or(task, "the asking agent")+")",
			replyLine,
		),
	}, true
}

// lines joins a delivery's marker and facts, one per line, so the prompt
// stays a few plain lines the ask hook reads as injected.
func lines(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "\n")
}

func (r *Router) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}

	return time.Now()
}

func (r *Router) log(format string, args ...any) {
	if r.Log != nil {
		r.Log(format, args...)
	}
}
