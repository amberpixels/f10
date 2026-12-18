// Package deliver is the daemon's router from ledger events to the people
// who should hear of them. A batch's end, a halted task and a batch's ask go
// to the pane that started the batch. The drive only writes ledger rows, so
// a new event or a new sink is added here alone.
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
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// Kinds are the ledger kinds the router reads: the three it delivers, and an
// ask's answer, which drops the ask while it still waits.
var Kinds = []string{ledger.BatchEnded, ledger.TaskHalted, ledger.AskRaised, ledger.AskAnswered}

const (
	// PaneWait is how long a busy starting pane holds a delivery before it
	// falls back to the project's main worktree.
	PaneWait = 30 * time.Minute
	// HaltGrace holds a halt back, so a batch end that follows at once
	// folds it into one prompt.
	HaltGrace = 30 * time.Second
	// maxFails moves a delivery to the next target after this many prompt
	// errors on one.
	maxFails      = 3
	keepDelivered = 7 * 24 * time.Hour
)

// A Host is what the pane sink needs of the agent host.
type Host interface {
	Agents(ctx context.Context) ([]agentctl.AgentInfo, error)
	Workspaces(ctx context.Context) ([]agentctl.Workspace, error)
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
	Now     func() time.Time
	Log     func(format string, args ...any)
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

	for _, d := range slices.Clone(st.Pending) {
		if d.Kind == ledger.TaskHalted && now.Sub(d.At) < HaltGrace {
			continue
		}

		r.try(ctx, &st, d, now)
	}

	return nil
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

	// no sink has a target: the status line, the inbox and notify carry it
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

// take turns one ledger row into a pending delivery, or drops the ones it
// settles: an answer drops its ask, a batch's end folds that batch's halts.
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
		d, ok := batchEnded(e)
		if !ok {
			return
		}

		st.Pending = slices.DeleteFunc(st.Pending, func(p Delivery) bool {
			return p.Kind == ledger.TaskHalted && p.Batch == d.Batch && p.Root == d.Root
		})
		st.Pending = append(st.Pending, d)
	case ledger.TaskHalted:
		if d, ok := taskHalted(ed, e); ok {
			st.Pending = append(st.Pending, d)
		}
	case ledger.AskRaised:
		if d, ok := askRaised(ed, e); ok {
			st.Pending = append(st.Pending, d)
		}
	}
}

func batchEnded(e ledger.Event) (Delivery, bool) {
	p, err := ledger.Decode[*ledger.BatchEndedPayload](e)
	if (err != nil && !errors.Is(err, ledger.ErrNewerVersion)) || p.GetBatch() == 0 || p.GetRoot() == "" {
		return Delivery{}, false
	}

	n := int(p.GetBatch())
	head := fmt.Sprintf("batch %d ended", n)

	if p.GetCode() != 0 {
		head += fmt.Sprintf(" (exit %d)", p.GetCode())
	}

	return Delivery{
		Event: e.ID, Kind: e.Kind, Batch: n, Root: p.GetRoot(), Main: p.GetMain(), At: e.At,
		Text: frame(e.Kind, n, head, strings.TrimSpace(p.GetReport()),
			"Print the report above as written, then go on with what you were doing."),
	}, true
}

func taskHalted(ed edition.Edition, e ledger.Event) (Delivery, bool) {
	p, err := ledger.Decode[*ledger.TaskHaltedPayload](e)
	if (err != nil && !errors.Is(err, ledger.ErrNewerVersion)) || p.GetBatch() == 0 || p.GetRoot() == "" {
		return Delivery{}, false
	}

	n := int(p.GetBatch())
	body := fmt.Sprintf("%s halted at %s: %s", e.Task, p.GetSkill(), p.GetReason())

	return Delivery{
		Event: e.ID, Kind: e.Kind, Batch: n, Root: p.GetRoot(), Main: p.GetMain(), Task: e.Task, At: e.At,
		Text: frame(e.Kind, n, fmt.Sprintf("batch %d halted a task", n), body,
			"Tell the user in one line; "+ed.CLI()+" resume "+e.Task+" goes on once it is settled."),
	}, true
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
		Text: frame(
			e.Kind,
			n,
			fmt.Sprintf("%s in batch %d asks", task, n),
			body,
			"Tell the user in one line. Answer it with "+ed.SkillPrefix()+"inbox: a reply typed here does not reach the asking agent.",
		),
	}, true
}

// frame wraps a delivery in a tag, so the ask hook reads it as injected and
// never takes it for the typed answer to this pane's own ask.
func frame(kind string, batch int, head, body, ending string) string {
	return fmt.Sprintf(
		"<f10-event kind=%q batch=\"%d\">\n%s\n\n%s\n\n%s\n</f10-event>", kind, batch, head, body, ending,
	)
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
