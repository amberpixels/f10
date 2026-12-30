package explain

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/fsx"
)

// ErrNoSession is the reply to a question when the viewer has no explain
// session to fork, so it can show beats but answer nothing.
var ErrNoSession = errors.New("questions need the explain session, and this viewer was opened without one")

// AskTimeout bounds one question, because a fork re-reads the explain
// session's whole context and a stalled one would hold the reader forever.
const AskTimeout = 5 * time.Minute

// ErrSaved is the reply to a question about a saved explain: the session
// that wrote it may be long gone, and reading one calls no model.
var ErrSaved = errors.New("a saved explain answers no questions: ask in a session or on its page")

// Replay shows a saved explain one beat at a time, each with the questions
// asked under it then. It writes nothing and calls no model.
func Replay(ctx context.Context, in io.Reader, w io.Writer, d Draft, interrupts <-chan os.Signal) error {
	v := newView(w)
	v.saved = true
	r := reader{d: d, v: v, interrupts: interrupts}

	return r.run(ctx, in)
}

// Read shows the draft one beat at a time. Enter or `.` shows the next one
// with no model call, and `q` ends. Any other line is a question for asker,
// whose reply rewrites the unread beats on disk. An interrupt cancels a
// waiting question only, and at the prompt it ends the read. Every ending
// writes the record and deletes the draft, ctx's included.
func Read(
	ctx context.Context, in io.Reader, w io.Writer, draft string, asker Asker, interrupts <-chan os.Signal,
) error {
	text, err := os.ReadFile(draft)
	if err != nil {
		return fmt.Errorf("reading the draft: %w", err)
	}

	if _, err := KeyOf(draft); err != nil {
		return err
	}

	d := Parse(string(text))
	if len(d.Beats) == 0 {
		return fmt.Errorf("%s holds no beats (## 1, ## 2, ...)", draft)
	}

	r := reader{d: d, draft: draft, v: newView(w), asker: asker, interrupts: interrupts}

	return r.run(ctx, in)
}

type reader struct {
	d          Draft
	draft      string // "" for a saved explain, which is only read
	v          *view
	asker      Asker
	interrupts <-chan os.Signal
	shown      int // the beats read so far
}

// run is the loop both reads share: the next beat on Enter until the end.
func (r *reader) run(ctx context.Context, in io.Reader) error {
	v := r.v

	v.intro(r.d)
	r.next()

	lines := readLines(in)

	for {
		v.prompt(r.done())

		var (
			line string
			ok   bool
		)

		// a line already waiting was typed ahead, so its echo landed above
		// this prompt, not under it
		select {
		case line, ok = <-lines:
			v.clearPrompt(line, false)
		default:
			select {
			case <-ctx.Done():
				v.clearPrompt("", false)

				return r.finish()
			case <-r.interrupts:
				v.clearPrompt("", false)

				return r.finish()
			case line, ok = <-lines:
				v.clearPrompt(line, ok && strings.HasSuffix(line, "\n"))
			}
		}

		if !ok {
			return r.finish()
		}

		switch reply := strings.TrimSpace(line); reply {
		case "", ".":
			if r.done() {
				return r.finish()
			}

			r.next()
		case "q", "stop":
			return r.finish()
		default:
			r.ask(ctx, reply)
		}
	}
}

// readLines feeds in's lines to a channel, closed at EOF, so the loop can
// stop on ctx while a read is pending.
func readLines(in io.Reader) <-chan string {
	ch := make(chan string)

	go func() {
		defer close(ch)

		br := bufio.NewReader(in)

		for {
			line, err := br.ReadString('\n')
			if line != "" || err == nil {
				ch <- line
			}

			if err != nil {
				return
			}
		}
	}()

	return ch
}

func (r *reader) done() bool { return r.shown >= len(r.d.Beats) }

func (r *reader) next() {
	if r.done() {
		return
	}

	beat := r.d.Beats[r.shown]
	r.shown++
	r.v.beat(r.shown, len(r.d.Beats), beat.Text)

	for _, qa := range beat.QAs {
		r.v.answer(qa.Question, qa.Answer)
	}
}

func (r *reader) ask(ctx context.Context, question string) {
	if r.asker == nil {
		err := ErrNoSession
		if r.draft == "" {
			err = ErrSaved
		}

		r.v.failedAsk(question, err)

		return
	}

	r.v.waiting()

	n := r.shown

	var unread []string
	for _, b := range r.d.Beats[n:] {
		unread = append(unread, b.Text)
	}

	reply, err := r.askOnce(ctx, Question{
		Text: question, Title: r.d.Title, Shown: r.d.Beats[:n], Unread: unread,
	})
	if err != nil {
		r.v.failedAsk(question, err)

		return
	}

	r.v.answer(question, reply.Answer)

	last := &r.d.Beats[n-1]
	last.QAs = append(last.QAs, QA{Question: question, Answer: reply.Answer})

	if !reply.Keep {
		r.d.Beats = r.d.Beats[:n:n]
		for _, text := range reply.Beats {
			r.d.Beats = append(r.d.Beats, Beat{Text: text})
		}
	}

	// the draft on disk follows, so a viewer that dies here loses no answer
	if err := fsx.WriteFile(r.draft, []byte(r.d.Render()), 0o600); err != nil {
		r.v.failed(fmt.Errorf("saving the answer: %w", err))
	}
}

// askOnce runs one question under AskTimeout, and an interrupt cancels it
// alone, so a stalled fork costs the question, not the unread beats.
func (r *reader) askOnce(ctx context.Context, q Question) (Reply, error) {
	qctx, cancel := context.WithTimeout(ctx, AskTimeout)
	defer cancel()

	type result struct {
		reply Reply
		err   error
	}

	done := make(chan result, 1)

	go func() {
		reply, err := r.asker.Ask(qctx, q)
		done <- result{reply, err}
	}()

	select {
	case res := <-done:
		if errors.Is(qctx.Err(), context.DeadlineExceeded) {
			return Reply{}, fmt.Errorf("no answer within %s; the question was dropped", AskTimeout)
		}

		return res.reply, res.err
	case <-r.interrupts:
		cancel()
		<-done

		return Reply{}, errors.New("question cancelled")
	}
}

// finish writes the record, with how many beats the reader saw. The unread
// ones stay in it, since they were paid for. A saved explain only ends.
func (r *reader) finish() error {
	unread := len(r.d.Beats) - r.shown

	if r.draft == "" {
		if r.done() && r.d.Settled != "" {
			r.v.settled(r.d.Settled)
		}

		r.v.end("", unread)

		return nil
	}

	if r.d.Title == "" {
		r.d.Title = "Explanation"
	}

	r.d.Meta.Read, r.d.Meta.Total = r.shown, len(r.d.Beats)

	path, err := Finish(r.draft, r.d.named(r.draft, time.Now()))
	if err != nil {
		return err
	}

	r.v.end(path, unread)

	return nil
}
