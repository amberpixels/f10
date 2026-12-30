package explain

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// A Question is what the reader asked, with what the answer must see.
// That is the beats already read, the unread ones and the earlier questions.
type Question struct {
	Text   string
	Title  string
	Shown  []Beat
	Unread []string
}

// A Reply is the answer and the unread beats rewritten for it. Keep means
// the reply carried no beats the viewer could read, so the unread ones stay.
type Reply struct {
	Answer string   `json:"answer"`
	Beats  []string `json:"beats"`
	Keep   bool     `json:"-"`
}

// An Asker answers a question about the explanation.
type Asker interface {
	Ask(ctx context.Context, q Question) (Reply, error)
}

// replySchema is what --json-schema holds the fork's reply to.
const replySchema = `{"type":"object","properties":{` +
	`"answer":{"type":"string"},` +
	`"beats":{"type":"array","items":{"type":"string"}}},` +
	`"required":["answer","beats"]}`

// Fork answers through a fork of the explain session, so the answer has the
// codebase context that session gathered and the session itself is left as
// it was. Its tools are read-only (ForkArgs), because the viewer alone
// writes the draft.
type Fork struct {
	Session string
	Dir     string
}

// Ask runs one headless turn on the fork.
func (f Fork) Ask(ctx context.Context, q Question) (Reply, error) {
	res, err := shell.CaptureInput(ctx, f.Dir, Prompt(q), "claude", ForkArgs(f.Session)...)
	if err != nil {
		return Reply{}, err
	}

	reply, err := ParseResult(res.Stdout)
	// a failed run says why in its reply, where it wrote one
	if res.Code != 0 && !isRefusal(err) {
		return Reply{}, fmt.Errorf("claude exited %d: %s", res.Code, firstLine(res.Stderr+res.Stdout))
	}

	return reply, err
}

// ForkArgs is the fork's command line. --tools removes every other tool,
// since --allowedTools alone only pre-approves these three and a permissive
// default mode would still let the fork edit. The prompt goes on stdin,
// because both flags are variadic and would read it as one more tool name.
func ForkArgs(session string) []string {
	return []string{
		"-p", "--resume", session, "--fork-session",
		"--output-format", "json", "--json-schema", replySchema,
		"--tools", readOnlyTools, "--allowedTools", readOnlyTools,
	}
}

const readOnlyTools = "Read,Grep,Glob"

// Prompt is the fork's turn: the question, the beats as the reader has them,
// and paced mode's rule for what a question does to the unread rest.
func Prompt(q Question) string {
	var b strings.Builder

	b.WriteString("You are answering a question the reader asked while reading your paced explanation")
	if q.Title != "" {
		b.WriteString(" of " + q.Title)
	}

	b.WriteString(" in a popup. Do not edit any file.\n\n")

	b.WriteString("Beats the reader has read:\n\n")

	for i, s := range q.Shown {
		b.WriteString("## " + strconv.Itoa(i+1) + "\n\n" + s.Text + "\n\n")

		for _, qa := range s.QAs {
			b.WriteString("> Q: " + qa.Question + "\n\n" + qa.Answer + "\n\n")
		}
	}

	b.WriteString("Beats not read yet:\n\n")

	if len(q.Unread) == 0 {
		b.WriteString("(none)\n\n")
	}

	for i, beat := range q.Unread {
		b.WriteString("## " + strconv.Itoa(len(q.Shown)+i+1) + "\n\n" + beat + "\n\n")
	}

	b.WriteString("The reader's question: " + q.Text + "\n\n")
	b.WriteString("Reply with `answer`: the answer in two or three lines. " +
		"Reply with `beats`: the unread beats rewritten for the answer, in order. " +
		"Cut a beat the answer made redundant, add one for what the question showed was missing, " +
		"and rewrite one the answer changed. Keep every other unread beat as it is. " +
		"Each beat is one claim and its evidence, at most three lines, without a heading. " +
		"Never repeat a beat the reader has read.")

	return b.String()
}

// An Envelope is what `claude -p --output-format json` prints around the
// model's reply.
type Envelope struct {
	Result           string          `json:"result"`
	IsError          bool            `json:"is_error"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	// APIError names a failure before any call, such as no_credential, and
	// APIStatus is the status of a call that failed
	APIError  string `json:"api_error"`
	APIStatus int    `json:"api_error_status"`
}

// A RefusalError is a run that Claude ended with an error of its own.
type RefusalError struct{ Envelope }

func (e *RefusalError) Error() string {
	return cmp.Or(firstLine(e.Result), "claude reported an error")
}

func isRefusal(err error) bool {
	_, ok := errors.AsType[*RefusalError](err)

	return ok
}

// ParseEnvelope reads the envelope, an error reply as a RefusalError.
func ParseEnvelope(stdout string) (Envelope, error) {
	var out Envelope

	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		return Envelope{}, fmt.Errorf("reading claude's reply: %w", err)
	}

	if out.IsError {
		return out, &RefusalError{out}
	}

	return out, nil
}

// Decode reads the schema's reply into v. It is in structured_output, and an
// older CLI leaves it as JSON in result. It reports false for neither.
func (e Envelope) Decode(v any) bool {
	for _, raw := range [][]byte{e.StructuredOutput, []byte(unfence(e.Result))} {
		if len(raw) > 0 && json.Unmarshal(raw, v) == nil {
			return true
		}
	}

	return false
}

// ParseResult reads the answer to a question. A reply that is not JSON at
// all is kept as the answer alone.
func ParseResult(stdout string) (Reply, error) {
	out, err := ParseEnvelope(stdout)
	if err != nil {
		return Reply{}, err
	}

	if r, ok := decodeReply(out.StructuredOutput); ok {
		return r, nil
	}

	if r, ok := decodeReply([]byte(unfence(out.Result))); ok {
		return r, nil
	}

	if strings.TrimSpace(out.Result) == "" {
		return Reply{}, errors.New("claude's reply was empty")
	}

	return Reply{Answer: strings.TrimSpace(out.Result), Keep: true}, nil
}

func decodeReply(raw []byte) (Reply, bool) {
	var r Reply
	if len(raw) == 0 || json.Unmarshal(raw, &r) != nil || strings.TrimSpace(r.Answer) == "" {
		return Reply{}, false
	}

	r.Answer = strings.TrimSpace(r.Answer)
	// a reply that names no beats array leaves the unread ones as they were
	r.Keep = r.Beats == nil

	return r, true
}

// unfence drops a ```json fence a model may wrap its JSON in.
func unfence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}

	s = strings.TrimPrefix(s, "```")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}

	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}

	return s
}
