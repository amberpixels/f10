package explain

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// ErrNoSession is the reply to a question when the viewer has no explain
// session to fork, so it can show beats but answer nothing.
var ErrNoSession = errors.New("questions need the explain session, and this viewer was opened without one")

// AskTimeout bounds one question, because a fork re-reads the explain
// session's whole context and a stalled one would hold the reader forever.
const AskTimeout = 5 * time.Minute

// Read shows the draft one beat at a time: Enter (or `.`) shows the next
// one with no model call, `q` ends, and any other line is a question for
// asker, whose reply rewrites the unread beats on disk. An interrupt while
// a question waits cancels only that question; at the prompt it ends the
// read. Every ending, ctx's included, writes the record and deletes the draft.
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

	v := newView(w)
	r := reader{d: d, draft: draft, v: v, asker: asker, interrupts: interrupts}

	v.intro(d)
	r.next()

	lines := readLines(in)

	for {
		v.prompt(r.done())

		var (
			line string
			ok   bool
		)

		select {
		case <-ctx.Done():
			fmt.Fprintln(w)

			return r.finish()
		case <-interrupts:
			fmt.Fprintln(w)

			return r.finish()
		case line, ok = <-lines:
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

type reader struct {
	d          Draft
	draft      string
	v          view
	asker      Asker
	interrupts <-chan os.Signal
	shown      []Shown
}

func (r *reader) done() bool { return len(r.shown) == len(r.d.Beats) }

func (r *reader) next() {
	n := len(r.shown)
	r.v.beat(n+1, len(r.d.Beats), r.d.Beats[n])
	r.shown = append(r.shown, Shown{Beat: r.d.Beats[n]})
}

func (r *reader) ask(ctx context.Context, question string) {
	if r.asker == nil {
		r.v.failed(ErrNoSession)

		return
	}

	r.v.waiting()

	n := len(r.shown)

	reply, err := r.askOnce(ctx, Question{
		Text: question, Title: r.d.Title, Shown: r.shown, Unread: r.d.Beats[n:],
	})
	if err != nil {
		r.v.failed(err)

		return
	}

	r.v.answer(reply.Answer)

	last := &r.shown[n-1]
	last.QAs = append(last.QAs, QA{Question: question, Answer: reply.Answer})

	if reply.Keep {
		return
	}

	r.d.Beats = append(r.d.Beats[:n:n], reply.Beats...)
	// the draft on disk follows, so a viewer that dies here loses no rewrite
	if err := os.WriteFile(r.draft, []byte(r.d.Render()), 0o600); err != nil {
		r.v.failed(fmt.Errorf("saving the rewritten beats: %w", err))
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

// finish writes the record from the beats shown and the questions asked.
func (r *reader) finish() error {
	title := r.d.Title
	if title == "" {
		title = "Explanation"
	}

	path, err := Finish(r.draft, Record(title, r.shown))
	if err != nil {
		return err
	}

	r.v.end(path, len(r.d.Beats)-len(r.shown))

	return nil
}

// view draws the reader's screen. Its styles come from a renderer bound to
// the writer, so a pipe or NO_COLOR gets the same text without escapes.
type view struct {
	w           io.Writer
	faint, bold lipgloss.Style
}

func newView(w io.Writer) view {
	r := lipgloss.NewRenderer(w)

	return view{w: w, faint: r.NewStyle().Faint(true), bold: r.NewStyle().Bold(true)}
}

func (v view) intro(d Draft) {
	if d.Title != "" {
		fmt.Fprintln(v.w, v.bold.Render(d.Title))
	}

	if d.Header != "" {
		fmt.Fprintln(v.w, d.Header)
	}
}

func (v view) beat(n, total int, text string) {
	fmt.Fprintln(v.w)
	fmt.Fprintln(v.w, v.faint.Render(strconv.Itoa(n)+"/"+strconv.Itoa(total)))
	fmt.Fprintln(v.w, text)
}

func (v view) prompt(done bool) {
	hint := "Enter next · type a question · q close"
	if done {
		hint = "the end · Enter close · type a question"
	}

	fmt.Fprintln(v.w)
	fmt.Fprint(v.w, v.faint.Render(hint)+"\n> ")
}

func (v view) waiting() { fmt.Fprintln(v.w, v.faint.Render("asking...")) }

func (v view) answer(text string) {
	fmt.Fprintln(v.w)
	fmt.Fprintln(v.w, v.bold.Render("A: ")+text)
}

func (v view) failed(err error) { fmt.Fprintln(v.w, v.faint.Render("f10: "+err.Error())) }

func (v view) end(path string, unread int) {
	fmt.Fprintln(v.w)

	if unread > 0 {
		noun := " beats"
		if unread == 1 {
			noun = " beat"
		}

		fmt.Fprintln(v.w, v.faint.Render(strconv.Itoa(unread)+noun+" left unread"))
	}

	fmt.Fprintln(v.w, "record: "+path)
}
