package explain

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// DraftSuffix ends every draft's name: `<name>.draft.md` beside `<name>.md`.
const DraftSuffix = ".draft.md"

// A Draft is a whole explanation, on its way to a record or read back from
// one. It opens with the Meta header, a `# ` title and the subject block,
// then holds the beats, each under a `## <n>` heading.
type Draft struct {
	Meta   Meta
	Title  string
	Header string
	Beats  []Beat
	// Settled is what a paced read changed, which the session appends
	Settled string
}

// A Beat is one claim of the explanation, with the questions asked after it.
type Beat struct {
	Text string
	QAs  []QA
}

// A QA is one question the reader asked and the answer it got.
type QA struct {
	Question string
	Answer   string
}

const (
	questionMark   = "> Q: "
	settledHeading = "## Settled"
)

var beatHeading = regexp.MustCompile(`^##\s+\d+\s*$`)

// Parse reads a draft or a record. A `## <n>`, a `> Q:` or a `## Settled`
// inside a code fence is the beat's text, so fences are tracked line by line.
func Parse(text string) Draft {
	meta, body, _ := ParseMeta(text)

	d := ParseBody(body)
	d.Meta = meta

	return d
}

// ParseBody reads an explanation as an agent wrote it, before it has a
// header, so an opening line that looks like one stays text.
func ParseBody(text string) Draft {
	var (
		d      Draft
		header []string
		part   []string
		end    func(string) // stores the part being read, nil in the header
		fence  string
	)

	begin := func(next func(string)) {
		if end != nil {
			end(strings.TrimSpace(strings.Join(part, "\n")))
		}

		part, end = nil, next
	}

	for line := range strings.SplitSeq(text, "\n") {
		if fence == "" {
			switch question, asked := strings.CutPrefix(line, questionMark); {
			case beatHeading.MatchString(line):
				begin(func(s string) { d.Beats = append(d.Beats, Beat{Text: s}) })

				continue
			case len(d.Beats) > 0 || end != nil:
				if strings.TrimSpace(line) == settledHeading {
					begin(func(s string) { d.Settled = s })

					continue
				}

				if asked {
					begin(func(s string) {
						last := &d.Beats[len(d.Beats)-1]
						last.QAs = append(last.QAs, QA{Question: strings.TrimSpace(question), Answer: s})
					})

					continue
				}
			}
		}

		fence = fenceAfter(fence, line)

		switch {
		case end != nil:
			part = append(part, line)
		case d.Title == "" && len(header) == 0 && strings.HasPrefix(line, "# "):
			d.Title = strings.TrimSpace(strings.TrimPrefix(line, "# "))
		default:
			header = append(header, line)
		}
	}

	begin(nil)

	d.Header = strings.TrimSpace(strings.Join(header, "\n"))

	return d
}

// Plain is a text a model wrote, made safe to stand in a record. A line outside
// a fence that would open a beat, a question or the settled note is escaped.
func Plain(text string) string {
	var out []string

	fence := ""

	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		if fence == "" && (beatHeading.MatchString(line) || strings.TrimSpace(line) == settledHeading ||
			strings.HasPrefix(line, questionMark)) {
			line = `\` + strings.TrimLeft(line, " \t")
		}

		fence = fenceAfter(fence, line)
		out = append(out, line)
	}

	return strings.Join(out, "\n")
}

// fenceAfter is the code fence still open after line, "" for none.
func fenceAfter(fence, line string) string {
	trimmed := strings.TrimSpace(line)

	f := fenceOf(trimmed)
	if f == "" {
		return fence
	}

	switch {
	case fence == "":
		return f
	case strings.HasPrefix(trimmed, fence) && strings.TrimLeft(trimmed, fence[:1]) == "":
		return ""
	}

	return fence
}

// fenceOf is the run of backticks or tildes that opens or closes a code
// fence on this line, "" when the line is no fence.
func fenceOf(trimmed string) string {
	for _, c := range []string{"`", "~"} {
		n := len(trimmed) - len(strings.TrimLeft(trimmed, c))
		if n >= 3 {
			return strings.Repeat(c, n)
		}
	}

	return ""
}

// closed is text with a fence left open in it closed, since an open one
// would take in every beat after it when the file is read back.
func closed(text string) string {
	fence := ""
	for line := range strings.SplitSeq(text, "\n") {
		fence = fenceAfter(fence, line)
	}

	if fence != "" {
		return text + "\n" + fence
	}

	return text
}

// Render writes the draft back, the beats numbered from 1 in their order.
func (d Draft) Render() string {
	var b strings.Builder

	if meta := d.Meta.Render(); meta != "" {
		b.WriteString(meta + "\n")
	}

	b.WriteString(d.render(true))

	return b.String()
}

// Text is the explanation read whole: no header and no beat numbers.
func (d Draft) Text() string { return d.render(false) }

func (d Draft) render(numbered bool) string {
	var b strings.Builder

	if d.Title != "" {
		b.WriteString("# " + d.Title + "\n\n")
	}

	if d.Header != "" {
		b.WriteString(d.Header + "\n\n")
	}

	for i, beat := range d.Beats {
		if numbered {
			b.WriteString("## " + strconv.Itoa(i+1) + "\n\n")
		}

		b.WriteString(closed(beat.Text) + "\n\n")

		for _, qa := range beat.QAs {
			// one line, since the mark covers only the line it opens
			b.WriteString(questionMark + strings.Join(strings.Fields(qa.Question), " ") + "\n\n" +
				closed(qa.Answer) + "\n\n")
		}
	}

	if d.Settled != "" {
		b.WriteString(settledHeading + "\n\n" + d.Settled + "\n")
	}

	return strings.TrimRight(b.String(), "\n") + "\n"
}

// KeyOf is the name a draft path reserves, an error for a path that is no draft.
func KeyOf(draft string) (string, error) {
	base := filepath.Base(draft)
	if !strings.HasSuffix(base, DraftSuffix) || base == DraftSuffix {
		return "", fmt.Errorf("%s is not a paced explain draft (<key>%s)", draft, DraftSuffix)
	}

	return strings.TrimSuffix(base, DraftSuffix), nil
}
