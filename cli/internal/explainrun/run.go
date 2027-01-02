package explainrun

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

// Limit bounds one explain. It stays under the ten minutes a daemon's drain
// waits, so an upgrade never cuts one off.
const Limit = 8 * time.Minute

// A Runner makes runs in this process and stops them.
type Runner struct {
	// Background is where a run lives once its call has returned.
	Background func(what string) (context.Context, func(), error)

	mu   sync.Mutex
	live map[string]*liveRun
}

type liveRun struct {
	cancel  context.CancelFunc
	ended   chan struct{}
	stopped bool // asked to stop before it had anything to save
	saving  bool // past the point where a stop could still leave nothing
}

// A Request is one start.
type Request struct {
	Subject Subject
	Asked   string
	Again   bool
	Env     []string // the environment the model runs in, from Env
}

func mainOf(t *target.Target) string { return cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot) }

// Start explains a subject, and returns once the run is going. It returns the
// saved explain instead when one still answers, and the run already going
// when one explains the same thing.
func (rn *Runner) Start(ctx context.Context, t *target.Target, q Request) (Run, *records.Record, error) {
	asked := strings.Join(strings.Fields(q.Asked), " ")
	if len(asked) > maxText {
		return Run{}, nil, invalid("say what you want to know in under %d characters", maxText)
	}

	m, err := gather(ctx, t, q.Subject)
	if err != nil {
		return Run{}, nil, err
	}

	root := t.Layout.StorageRoot

	if !q.Again {
		if rec, err := current(ctx, root, m, asked); err != nil || rec != nil {
			return Run{}, rec, err
		}
	}

	r := Run{About: m.about, Subject: m.subject, Asked: asked, Task: m.meta.Task}

	return rn.begin(ctx, t, r, Limit, func(ctx context.Context, c *liveRun) (string, error) {
		return rn.explain(ctx, t, m, asked, q.Env, c)
	})
}

// Question is one asked about a saved explain, under its beat or, with
// 0, about the whole of it.
type Question struct {
	Record string
	Beat   int
	Text   string
	Env    []string
	// File reads one of a task's files again, nil for one that is gone
	File func(File) *File
}

// Ask answers a question in a run of its own and saves the answer with the
// explain.
func (rn *Runner) Ask(ctx context.Context, t *target.Target, q Question) (Run, error) {
	text := strings.Join(strings.Fields(q.Text), " ")

	switch {
	case text == "":
		return Run{}, invalid("the question is empty")
	case len(text) > maxQuestion:
		return Run{}, invalid("ask in under %d characters", maxQuestion)
	}

	rec, _, at, err := records.Answerable(t.Layout.StorageRoot, q.Record, q.Beat)
	if err != nil {
		return Run{}, err
	}

	r := Run{
		About: "question " + rec.Name + " " + strconv.Itoa(at), Subject: rec.Subject, Asked: text, Task: rec.Task,
		Record: rec.Name, Question: text, Beat: at, Whole: q.Beat == 0,
	}

	run, _, err := rn.begin(ctx, t, r, explain.AskTimeout, func(ctx context.Context, c *liveRun) (string, error) {
		q.Text = text

		return rec.Name, rn.answer(ctx, t, q, at, c)
	})

	return run, err
}

// ErrElsewhere is a stop of a run another process makes.
var ErrElsewhere = errors.New("this explain runs in a command of its own: press Ctrl+C there")

// Stop ends a run and returns how it ended, which is done for one that was
// already saving.
func (rn *Runner) Stop(ctx context.Context, root storage.Root, id string) (Run, error) {
	rn.mu.Lock()

	c := rn.live[id]
	if c != nil && !c.saving {
		c.stopped = true
		c.cancel()
	}
	rn.mu.Unlock()

	if c != nil {
		select {
		case <-c.ended:
		case <-ctx.Done():
			return Run{}, ctx.Err()
		}
	}

	r, err := Get(root, id)
	if err == nil && r.State == Running {
		err = ErrElsewhere
	}

	return r, err
}

// begin writes the run's file and does work in the background. A run that
// ends any way but well leaves its reason there and nothing else.
func (rn *Runner) begin(
	ctx context.Context, t *target.Target, r Run, limit time.Duration,
	work func(context.Context, *liveRun) (string, error),
) (Run, *records.Record, error) {
	root, main := t.Layout.StorageRoot, mainOf(t)

	// a run may be the first thing written in a repository, and an untracked
	// file of it would make every later explain read as over uncommitted work
	if !t.OutOfTree() {
		ignore := archive.ExcludeRuns
		if t.Effective.Visibility == "stealth" {
			ignore = archive.ExcludeF10
		}

		_, _ = ignore(ctx, main)
	}

	unlock, err := lock(root)
	if err != nil {
		return Run{}, nil, err
	}
	defer unlock()

	prune(root, time.Now())

	for _, other := range List(root) {
		if other.State == Running && strings.EqualFold(other.About, r.About) && sameWords(other.Asked, r.Asked) {
			return other, nil, nil
		}
	}

	bg, done, err := rn.Background("explain")
	if err != nil {
		return Run{}, nil, err
	}

	r.ID, r.State, r.Started = newID(time.Now()), Running, time.Now()

	slot, n, err := takeSlot(r.ID, r.Subject)
	if err != nil {
		done()

		return Run{}, nil, err
	}

	r.Slot = n

	if err := r.save(root); err != nil {
		slot.Release()
		done()

		return Run{}, nil, err
	}

	// the call's values, such as its environment, without its end
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	unhook := context.AfterFunc(bg, cancel)
	c := &liveRun{cancel: cancel, ended: make(chan struct{})}

	rn.mu.Lock()
	if rn.live == nil {
		rn.live = map[string]*liveRun{}
	}
	rn.live[r.ID] = c
	rn.mu.Unlock()

	tell(ctx, main, r)

	go func(r Run) {
		record, err := work(ctx, c)

		rn.mu.Lock()
		stopped := c.stopped
		rn.mu.Unlock()

		r.Ended = time.Now()

		switch {
		case err == nil:
			r.State, r.Record = Done, record
		case stopped:
			r.State = Stopped
		case bg.Err() != nil:
			r.State, r.Reason = Interrupted, interruptedReason
		case errors.Is(err, context.DeadlineExceeded):
			r.State, r.Reason = Failed, fmt.Sprintf("no answer within %d minutes", int(limit.Minutes()))
		default:
			r.State, r.Reason = Failed, err.Error()
		}

		_ = r.save(root)

		// only now: a stop that finds no live run takes one still marked as
		// running for another process's
		rn.mu.Lock()
		delete(rn.live, r.ID)
		rn.mu.Unlock()

		tell(context.WithoutCancel(ctx), main, r)
		unhook()
		cancel()
		slot.Release()
		close(c.ended)
		done()
	}(r)

	return r, nil, nil
}

func newID(now time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)

	return now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// commit reports whether the run may still write, after which a stop waits.
func (rn *Runner) commit(ctx context.Context, c *liveRun) error {
	rn.mu.Lock()
	defer rn.mu.Unlock()

	if c.stopped {
		return context.Canceled
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	c.saving = true

	return nil
}

// inputs writes files into a folder of their own, removed by the func it
// returns. Its path has no link in it, because a confined run follows none.
func inputs(files map[string]string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "explain-")
	if err != nil {
		return "", nil, err
	}

	remove := func() { _ = os.RemoveAll(dir) }

	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			remove()

			return "", nil, err
		}
	}

	return gitx.Resolved(dir), remove, nil
}

// profile is what the project's agents map gives the explain step. A model
// it leaves open is the person's own choice in Claude's settings, which a
// confined run does not read by itself.
func profile(t *target.Target, env []string) agentctl.Profile {
	p := runplan.AgentMapOf(t.Effective).ProfileFor(facts.ExplainStep, "").Profile
	if p.Model == "" {
		p.Model = runplan.ClaudeDefaultModel(runplan.ClaudeSettingsIn(envValue(env, "CLAUDE_CONFIG_DIR")))
	}

	return p
}

func (rn *Runner) explain(
	ctx context.Context, t *target.Target, m material, asked string, env []string, c *liveRun,
) (string, error) {
	dir, remove, err := inputs(m.files)
	if err != nil {
		return "", err
	}
	defer remove()

	var reply struct {
		Title string   `json:"title"`
		Intro string   `json:"intro"`
		Beats []string `json:"beats"`
		Paths []string `json:"paths"`
	}

	if err := (call{
		Dir: m.dir, Inputs: dir, Prompt: m.prompt(asked, dir, overlay(t.Layout)), Schema: explainSchema,
		Profile: profile(t, env), Env: env,
	}).ask(ctx, &reply); err != nil {
		return "", err
	}

	d := explain.Draft{
		Meta:   m.meta,
		Title:  cmp.Or(strings.Join(strings.Fields(reply.Title), " "), m.subject),
		Header: explain.Plain(reply.Intro),
	}

	for _, b := range reply.Beats {
		if b = explain.Plain(b); b != "" {
			d.Beats = append(d.Beats, explain.Beat{Text: b})
		}
	}

	if len(d.Beats) == 0 {
		return "", errNoReply
	}

	d.Meta.Subject, d.Meta.Asked, d.Meta.Written = m.subject, asked, time.Now()
	d.Meta.Mode, d.Meta.About, d.Meta.Given = explain.ModePlain, m.about, m.given

	if !m.change && len(m.files) == 0 {
		for _, p := range reply.Paths {
			if rel, ok := reviews.RepoPath(ctx, m.dir, p); ok && !slices.Contains(d.Meta.Paths, rel) {
				d.Meta.Paths = append(d.Meta.Paths, rel)
			}
		}
	}

	if err := rn.commit(ctx, c); err != nil {
		return "", err
	}

	path, err := explain.Save(t.Layout.StorageRoot.Explains(), d)

	return strings.TrimSuffix(filepath.Base(path), ".md"), err
}

func (rn *Runner) answer(ctx context.Context, t *target.Target, q Question, at int, c *liveRun) error {
	root := t.Layout.StorageRoot

	rec, d, _, err := records.Answerable(root, q.Record, at)
	if err != nil {
		return err
	}

	m := behind(ctx, t, rec, q.File)

	dir, remove, err := inputs(m.files)
	if err != nil {
		return err
	}
	defer remove()

	beat := at
	if q.Beat == 0 {
		beat = 0
	}

	var reply struct {
		Answer string `json:"answer"`
	}

	if err := (call{
		Dir: m.dir, Inputs: dir, Schema: answerSchema, Profile: profile(t, q.Env), Env: q.Env,
		Prompt: answerPrompt(d, beat, q.Text, movedNote(records.NewMover(ctx, mainOf(t)).Of(ctx, rec)), dir, m),
	}).ask(ctx, &reply); err != nil {
		return err
	}

	text := explain.Plain(reply.Answer)
	if text == "" {
		return errNoReply
	}

	if err := rn.commit(ctx, c); err != nil {
		return err
	}

	unlock, err := lock(root)
	if err != nil {
		return err
	}
	defer unlock()

	return records.AddAnswer(root, q.Record, at, explain.QA{Question: q.Text, Answer: text})
}

// behind is what the explain was made from, read again for a question about
// it. A change that can no longer be read leaves the code alone to answer.
func behind(
	ctx context.Context, t *target.Target, rec records.Record, file func(File) *File,
) material {
	kind, what, _ := strings.Cut(rec.Explain.About, " ")

	var s Subject

	switch n := requestOf(rec.Subject); {
	case kind == "request":
		s.Request, _ = strconv.Atoi(what)
	case kind == "task":
		s.Task = what
	case kind == "" && n > 0:
		s.Request = n
	case kind == "" && rec.Task != "" && len(rec.Paths) == 0:
		s.Task = rec.Task
	}

	gone := false

	if named, ok := FileOf(rec.Explain.About); ok {
		if file != nil {
			s.File = file(named)
		}

		gone = s.File == nil
	}

	if s.Request > 0 || s.Task != "" || s.File != nil {
		if m, err := gather(ctx, t, s); err == nil {
			return m
		}
	}

	m := material{dir: mainOf(t)}
	if gone {
		m.notes = append(m.notes, "The explanation is of a file that can no longer be read. "+
			"Answer from the explanation, and say that the file is gone.")
	}

	if wts, err := gitx.Worktrees(ctx, m.dir); err == nil && rec.Branch != "" {
		m.dir = cmp.Or(stack.WorktreeOf(wts, rec.Branch), m.dir)
	}

	return m
}

// movedNote tells a question's run how old the explanation is.
func movedNote(m records.Moved) string {
	switch {
	case m.State == records.Counted && m.Commits == 0:
		return ""
	case m.State == records.Counted:
		return "The code has moved since it was written: " + strconv.Itoa(m.Commits) + " commits."
	}

	return "The code may have moved since it was written."
}
