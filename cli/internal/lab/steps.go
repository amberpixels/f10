package lab

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// outputLimit caps the result text a step carries, because the timeline
// shows it on demand and the raw transcript endpoint keeps it whole.
const outputLimit = 4096

// outsideNote marks a file whose after tree the replay of Write and Edit
// calls does not reach, so some of its changed lines name no step.
const outsideNote = "changed outside Write and Edit"

// A Timeline is a run's transcript as steps, and for each file the steps
// that wrote its lines in the after tree.
type Timeline struct {
	Steps []Step                 `json:"steps"`
	Files map[string]FileWriters `json:"files"`
}

// A Step is one tool call, one block of the agent's text, or the end of a
// turn, in transcript order. N is its index in Timeline.Steps.
type Step struct {
	N    int    `json:"n"`
	Kind string `json:"kind"`
	AtMS int64  `json:"at_ms"`
	// DurMS is a call's time from its use to its result.
	DurMS   int64           `json:"dur_ms,omitempty"`
	Tool    string          `json:"tool,omitempty"`
	Subject string          `json:"subject,omitempty"`
	Path    string          `json:"path,omitempty"`
	Outside bool            `json:"outside,omitempty"`
	Sub     bool            `json:"sub,omitempty"`
	Error   bool            `json:"error,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Output  string          `json:"output,omitempty"`
	// Text is a text step's words, or a turn's final reply.
	Text    string  `json:"text,omitempty"`
	CostUSD float64 `json:"cost_usd,omitempty"`
	// Lines is where the after tree still holds what this call wrote. A
	// heredoc may write several files, so each range names its file.
	Lines []FileRange `json:"lines,omitempty"`
	// Overwritten is a write whose every line a later step or command replaced.
	Overwritten bool `json:"overwritten,omitempty"`
}

// A LineRange is lines start to end of the after tree, 1-based, inclusive.
type LineRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// A FileRange is lines of one file of the after tree.
type FileRange struct {
	LineRange

	Path string `json:"path"`
}

// FileWriters is who wrote a file's lines. A span's Steps are in the order
// they wrote, so the last one wrote what the line holds now.
type FileWriters struct {
	Spans []Span `json:"spans"`
	Note  string `json:"note,omitempty"`
}

// A Span is lines start to end written by the same steps.
type Span struct {
	LineRange

	Steps []int `json:"steps"`
}

const (
	kindCall = "call"
	kindText = "text"
	kindTurn = "turn"
)

// event is the part of a stream-json transcript line the timeline reads.
type event struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Cwd     string `json:"cwd"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Parent    *string         `json:"parent_tool_use_id"`
	UseResult json.RawMessage `json:"tool_use_result"`
	CostUSD   float64         `json:"total_cost_usd"`
	DurMS     int64           `json:"duration_ms"`
	Result    string          `json:"result"`
	IsError   bool            `json:"is_error"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// call is a file-changing call the replay applies, with what its result said.
type call struct {
	step     int
	path     string
	tool     string
	input    json.RawMessage
	original *string
	// heredoc is set for a Bash call's write through cat and a heredoc
	heredoc *heredoc
	done    bool
	failed  bool
}

// Steps reads run's transcript into a timeline and replays its Write, Edit
// and MultiEdit calls over the before tree, so each changed line of the
// after tree names the steps that wrote it.
func Steps(ctx context.Context, run Run) (Timeline, error) {
	events, err := run.Transcript(ctx)
	if err != nil {
		return Timeline{}, err
	}

	t := Timeline{Steps: []Step{}, Files: map[string]FileWriters{}}
	calls := parseSteps(events, &t)

	writers, err := replay(ctx, run, calls)
	if err != nil {
		return Timeline{}, err
	}

	files, err := run.Files(ctx)
	if err != nil {
		return Timeline{}, err
	}

	for _, f := range files {
		w, touched := writers[f.Path]
		if f.Status == Unchanged || f.Status == Deleted {
			continue
		}

		if !touched {
			// a shell command or a formatter made this change
			t.Files[f.Path] = FileWriters{Spans: []Span{}, Note: outsideNote}

			continue
		}

		t.Files[f.Path] = w.result(&t, f.Path)
	}

	for _, c := range calls {
		s := &t.Steps[c.step]
		// a failed Bash may never have reached its heredoc, so its lines
		// missing from the after tree says nothing about a later step
		if c.done && !c.failed && !s.Error && len(s.Lines) == 0 {
			s.Overwritten = true
		}
	}

	return t, nil
}

// parseSteps appends a step per call, text block and turn end, and returns
// the calls the replay applies, in order.
func parseSteps(events []Event, t *Timeline) []*call {
	var (
		cwd   string
		calls []*call
		open  = map[string]int{}
		edits = map[string][]*call{}
	)

	add := func(s Step) int {
		s.N = len(t.Steps)
		t.Steps = append(t.Steps, s)

		return s.N
	}

	for _, ev := range events {
		var e event
		if json.Unmarshal(ev.Event, &e) != nil {
			continue
		}

		switch e.Type {
		case "system":
			if e.Subtype == "init" && e.Cwd != "" {
				cwd = e.Cwd
			}
		case "assistant":
			for _, b := range blocks(e.Message.Content) {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						add(Step{Kind: kindText, AtMS: ev.AtMS, Text: b.Text, Sub: e.Parent != nil})
					}
				case "tool_use":
					s := Step{Kind: kindCall, AtMS: ev.AtMS, Tool: b.Name, Input: b.Input, Sub: e.Parent != nil}
					s.Path, s.Outside = filePath(b.Input, cwd)
					s.Subject = subject(b.Input, s.Path, cwd)
					n := add(s)
					open[b.ID] = n

					if isFileWrite(b.Name) && s.Path != "" {
						c := &call{step: n, path: s.Path, tool: b.Name, input: b.Input}
						calls = append(calls, c)
						edits[b.ID] = []*call{c}
					}

					if b.Name == "Bash" {
						var in struct {
							Command string `json:"command"`
						}

						_ = json.Unmarshal(b.Input, &in)
						for _, h := range heredocs(in.Command, cwd) {
							c := &call{step: n, path: h.path, tool: b.Name, heredoc: &h}
							calls = append(calls, c)
							edits[b.ID] = append(edits[b.ID], c)
						}
					}
				}
			}
		case "user":
			for _, b := range blocks(e.Message.Content) {
				n, ok := open[b.ToolUseID]
				if b.Type != "tool_result" || !ok {
					continue
				}

				delete(open, b.ToolUseID)
				s := &t.Steps[n]
				s.DurMS = max(ev.AtMS-s.AtMS, 0)
				s.Error = b.IsError
				s.Output = clip(resultText(b.Content), outputLimit)

				for _, c := range edits[b.ToolUseID] {
					c.done = true
					// a Bash error is the whole command's exit status, and a
					// later command (go build) failing leaves the heredoc
					// written; one that never ran drops out at the after tree
					if c.heredoc == nil {
						c.failed = b.IsError
						c.original = originalFile(e.UseResult)
					}
				}
			}
		case "result":
			add(
				Step{
					Kind:    kindTurn,
					AtMS:    ev.AtMS,
					DurMS:   e.DurMS,
					CostUSD: e.CostUSD,
					Text:    e.Result,
					Error:   e.IsError,
				},
			)
		}
	}

	return calls
}

func isFileWrite(tool string) bool {
	return tool == "Write" || tool == "Edit" || tool == "MultiEdit"
}

// blocks reads a message's content, which a user turn may hold as a plain
// string rather than a list of blocks.
func blocks(raw json.RawMessage) []block {
	var bs []block
	if json.Unmarshal(raw, &bs) != nil {
		return nil
	}

	return bs
}

func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}

	var parts []string
	for _, b := range blocks(raw) {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}

	return strings.Join(parts, "\n")
}

func originalFile(raw json.RawMessage) *string {
	var r struct {
		OriginalFile *string `json:"originalFile"`
	}

	if json.Unmarshal(raw, &r) != nil {
		return nil
	}

	return r.OriginalFile
}

// filePath is the run path a file tool names. A path outside the agent's
// working directory names no file of the run.
func filePath(input json.RawMessage, cwd string) (string, bool) {
	var in struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	}

	if json.Unmarshal(input, &in) != nil {
		return "", false
	}

	p := cmp.Or(in.FilePath, in.NotebookPath)
	if p == "" {
		return "", false
	}

	if !strings.HasPrefix(p, "/") {
		return strings.TrimPrefix(p, "./"), false
	}

	if cwd != "" && strings.HasPrefix(p, cwd+"/") {
		return p[len(cwd)+1:], false
	}

	return "", true
}

// subject is a call's one line: its file, else the first line of the input
// field that says what it does.
func subject(input json.RawMessage, file, cwd string) string {
	if file != "" {
		return file
	}

	var in map[string]any
	if json.Unmarshal(input, &in) != nil {
		return ""
	}

	for _, k := range []string{"file_path", "command", "pattern", "description", "skill", "prompt", "url", "query"} {
		s, ok := in[k].(string)
		if !ok || strings.TrimSpace(s) == "" {
			continue
		}

		line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
		if cwd != "" {
			line = strings.ReplaceAll(line, cwd+"/", "")
		}

		return line
	}

	return ""
}

// clip shortens s to n bytes on a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}

	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}

	return s[:n] + "\n…"
}

// heredocRe finds a heredoc that cat writes to a file, either way round:
// `cat > f <<'EOF'` or `cat <<'EOF' > f`. The first form's groups are the
// redirect (1), the path (2) and the tag (3); the second's are the tag (4),
// the redirect (5) and the path (6).
var heredocRe = regexp.MustCompile(
	`cat\s*(>>?)\s*['"]?([^\s'"<>;&|]+)['"]?\s*<<-?\s*['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?[^\n]*\n` +
		`|cat\s*<<-?\s*['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?\s*(>>?)\s*['"]?([^\s'"<>;&|]+)['"]?[^\n]*\n`)

// heredoc is a file a Bash command writes through a heredoc.
type heredoc struct {
	path   string
	body   string
	append bool
}

// heredocs is every file command writes with cat and a heredoc. One after
// a cd is left out, because its path is no longer read against cwd.
func heredocs(command, cwd string) []heredoc {
	var out []heredoc

	for _, m := range heredocRe.FindAllStringSubmatchIndex(command, -1) {
		g := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}

			return command[m[2*i]:m[2*i+1]]
		}

		redirect, target, tag := g(1), g(2), g(3)
		if tag == "" {
			tag, redirect, target = g(4), g(5), g(6)
		}

		if strings.Contains(command[:m[0]], "cd ") {
			continue
		}

		body, ok := heredocBody(command[m[1]:], tag)
		if !ok {
			continue
		}

		p := target
		if strings.HasPrefix(p, "/") {
			if cwd == "" || !strings.HasPrefix(p, cwd+"/") {
				continue
			}

			p = p[len(cwd)+1:]
		}

		out = append(out, heredoc{path: path.Clean(p), body: body, append: redirect == ">>"})
	}

	return out
}

// heredocBody is the text up to the line that is tag alone.
func heredocBody(rest, tag string) (string, bool) {
	var body strings.Builder

	for line := range strings.Lines(rest) {
		if strings.TrimRight(line, "\n") == tag {
			return body.String(), true
		}

		body.WriteString(line)
	}

	return "", false
}

// lineOwners is a file as the replay holds it: its lines, and for each the
// steps that wrote it, in the order they wrote.
type lineOwners struct {
	// text is the file whole, since an edit may match its final newline
	text   string
	lines  []string
	owners [][]int
	// drifted is set once the replay could not follow the file, so its
	// lines past that point may name no step though one wrote them
	drifted bool
}

// replay applies each file's calls in order and reconciles the result with
// the after tree.
func replay(ctx context.Context, run Run, calls []*call) (map[string]*lineOwners, error) {
	files := map[string]*lineOwners{}

	for _, c := range calls {
		if !c.done || c.failed {
			continue
		}

		f, ok := files[c.path]
		if !ok {
			text, err := sideText(ctx, run, Before, c.path)
			if err != nil {
				return nil, err
			}

			lines := splitLines(text)
			f = &lineOwners{text: text, lines: lines, owners: make([][]int, len(lines))}
			files[c.path] = f
		}

		f.apply(c)
	}

	for p, f := range files {
		text, err := sideText(ctx, run, After, p)
		if err != nil {
			return nil, err
		}

		if text != f.text {
			f.drifted = true
		}

		f.carry(text, -1)
	}

	return files, nil
}

func sideText(ctx context.Context, run Run, side Side, p string) (string, error) {
	b, err := run.Content(ctx, side, p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	return string(b), err
}

// apply moves the file to the text c leaves. When the file is not as c
// found it, the result's original text, if any, is taken first.
func (f *lineOwners) apply(c *call) {
	next, ok := edited(f.text, c)
	if !ok && c.original != nil {
		f.drifted = true
		f.carry(*c.original, -1)
		next, ok = edited(f.text, c)
	}

	if !ok {
		f.drifted = true

		return
	}

	f.carry(next, c.step)
}

// edited is the text c leaves when applied to text, and false when c's old
// string is not in it.
func edited(text string, c *call) (string, bool) {
	if h := c.heredoc; h != nil {
		if h.append {
			return text + h.body, true
		}

		return h.body, true
	}

	if c.tool == "Write" {
		var in struct {
			Content *string `json:"content"`
		}

		if json.Unmarshal(c.input, &in) != nil || in.Content == nil {
			return "", false
		}

		return *in.Content, true
	}

	var in struct {
		editPair

		Edits []editPair `json:"edits"`
	}

	if json.Unmarshal(c.input, &in) != nil {
		return "", false
	}

	pairs := in.Edits
	if c.tool == "Edit" {
		pairs = []editPair{in.editPair}
	}

	for _, e := range pairs {
		var ok bool
		if text, ok = e.apply(text); !ok {
			return "", false
		}
	}

	return text, true
}

type editPair struct {
	Old        *string `json:"old_string"`
	New        *string `json:"new_string"`
	ReplaceAll bool    `json:"replace_all"`
}

// apply edits text as the Edit tool does. An empty old string writes a new
// file, which Edit allows only where the file is empty.
func (e editPair) apply(text string) (string, bool) {
	if e.Old == nil || e.New == nil {
		return "", false
	}

	if *e.Old == "" {
		return *e.New, strings.TrimSpace(text) == ""
	}

	if !strings.Contains(text, *e.Old) {
		return "", false
	}

	if e.ReplaceAll {
		return strings.ReplaceAll(text, *e.Old, *e.New), true
	}

	return strings.Replace(text, *e.Old, *e.New, 1), true
}

// carry moves the file to next. Equal lines keep their owners. With a step,
// a changed line is that step's, and a line that replaced one in place also
// keeps who wrote the line before it. With no step (-1), a changed line
// names nobody, because no call wrote it.
func (f *lineOwners) carry(text string, step int) {
	next := splitLines(text)
	m := matchLines(f.lines, next)
	owners := make([][]int, len(next))

	i, j := 0, 0
	for i <= len(f.lines) {
		// the next matched pair, or the ends of both files
		mi := i
		for mi < len(f.lines) && m[mi] < 0 {
			mi++
		}

		mj := len(next)
		if mi < len(f.lines) {
			mj = m[mi]
		}

		if step >= 0 {
			for t := j; t < mj; t++ {
				var prev []int
				if i+(t-j) < mi {
					prev = f.owners[i+(t-j)]
				}

				owners[t] = appendOwner(prev, step)
			}
		}

		if mi == len(f.lines) {
			break
		}

		owners[mj] = f.owners[mi]
		i, j = mi+1, mj+1
	}

	f.text, f.lines, f.owners = text, next, owners
}

// appendOwner adds step as the latest writer, once.
func appendOwner(prev []int, step int) []int {
	out := make([]int, 0, len(prev)+1)
	for _, s := range prev {
		if s != step {
			out = append(out, s)
		}
	}

	return append(out, step)
}

// result turns the owners into spans, and gives each step its ranges.
func (f *lineOwners) result(t *Timeline, file string) FileWriters {
	w := FileWriters{Spans: []Span{}}
	if f.drifted {
		w.Note = outsideNote
	}

	for i, o := range f.owners {
		line := i + 1
		if len(o) == 0 {
			continue
		}

		if n := len(w.Spans); n > 0 && w.Spans[n-1].End == line-1 && slices.Equal(w.Spans[n-1].Steps, o) {
			w.Spans[n-1].End = line
		} else {
			w.Spans = append(w.Spans, Span{LineRange: LineRange{line, line}, Steps: o})
		}

		for _, s := range o {
			st := &t.Steps[s]
			if n := len(st.Lines); n > 0 && st.Lines[n-1].Path == file && st.Lines[n-1].End == line-1 {
				st.Lines[n-1].End = line
			} else {
				st.Lines = append(st.Lines, FileRange{Path: file, LineRange: LineRange{line, line}})
			}
		}
	}

	return w
}

// splitLines is text's lines, with no empty last line for a final newline.
func splitLines(text string) []string {
	if text == "" {
		return []string{}
	}

	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}
