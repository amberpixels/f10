// Package callout keeps a task's original text, word for word, in a callout
// at the top of a rewritten one, and tells the two apart again.
package callout

import (
	"errors"
	"iter"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Heading opens the callout and says which text wins. The callout is found by
// it, so a new wording must keep reading this one, or a rewrite would nest.
const Heading = "Original request (replaced by the text below)"

const (
	summaryLine = "<summary>" + Heading + "</summary>"
	quoteLine   = "> **" + Heading + "**"
	closeLine   = "</details>"

	// past either, the original is collapsed
	longLines = 10
	longRunes = 800
)

// ErrBroken is a callout a hand edit left without its tags, or behind a code
// fence that never closes.
var ErrBroken = errors.New("the callout holding the original request was edited and can no longer be read")

var (
	openRE = regexp.MustCompile(`^<details\b[^>]*>$`)
	tagRE  = regexp.MustCompile(`(?i)</?details\b[^>]*>`)
	codeRE = regexp.MustCompile("`[^`]+`|``.+?``")
	// up to three spaces may stand before a fence
	fenceRE = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
)

// Compose puts original in a callout above settled. The callout is a
// <details>, or a quote when plain is set or when the original would break
// out of a <details>. An empty original gets no callout.
func Compose(original, settled string, plain bool) (string, error) {
	original, settled = trimBlank(original), trimBlank(settled)

	switch _, held, err := Split(settled); {
	case err != nil:
		return "", err
	case held:
		return "", errors.New("the new text holds the original's callout; pass only the text that goes below it")
	}

	if original == "" {
		return settled, nil
	}

	head := details(original)
	if plain || !encloses(original) {
		head = quote(original)
	}

	body := head + "\n\n" + settled

	if back, ok, err := Split(body); err != nil || !ok || back != (Parts{Original: original, Rest: settled}) {
		return "", errors.New("the original request does not read back unchanged from its callout")
	}

	return body, nil
}

// Parts are a body's original request and the text around its callout.
type Parts struct{ Original, Rest string }

// Split takes a body apart. With no callout it reports false, and Rest is
// the body.
func Split(body string) (Parts, bool, error) {
	lines := strings.Split(body, "\n")

	c, ok, err := find(lines)
	if err != nil || !ok {
		return Parts{Rest: body}, false, err
	}

	inner := slices.Clone(lines[c.from:c.to])
	if c.quoted {
		for i, l := range inner {
			inner[i] = strings.TrimPrefix(strings.TrimPrefix(l, ">"), " ")
		}
	}

	above := trimBlank(strings.Join(lines[:c.start], "\n"))
	below := trimBlank(strings.Join(lines[c.end:], "\n"))

	if above != "" && below != "" {
		above += "\n\n"
	}

	return Parts{Original: trimBlank(strings.Join(inner, "\n")), Rest: above + below}, true, nil
}

// Outside is text's lines that no callout holds, each with its index among
// all lines. Whoever reads a `<key>: <id>` line reads through it, so the
// original's lines state nothing. A broken callout hides no line.
func Outside(text string) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		lines := strings.Split(text, "\n")

		// a bundle's read holds a body per member, so there may be several
		for at := 0; at < len(lines); {
			c, ok, err := find(lines[at:])
			if err != nil || !ok {
				c.start = len(lines) - at
				c.end = c.start
			}

			for i := at; i < at+c.start; i++ {
				if !yield(i, lines[i]) {
					return
				}
			}

			at += c.end
		}
	}
}

// A span is one callout's lines. All of it is in [start, end) and the
// original in [from, to).
type span struct {
	start, from, to, end int
	quoted               bool
}

// find is the first callout, skipping one shown as an example in a fence.
func find(lines []string) (span, bool, error) {
	var f fence

	hidden := false // the open fence holds a callout's heading

	for i, line := range lines {
		inFence := f.step(line)
		line = strings.TrimRight(line, " \t\r")

		if inFence {
			hidden = f.mark != "" && (hidden || line == quoteLine || line == summaryLine)

			continue
		}

		switch line {
		case quoteLine:
			end := i + 1
			for end < len(lines) && strings.HasPrefix(lines[end], ">") {
				end++
			}

			return span{start: i, from: i + 1, to: end, end: end, quoted: true}, true, nil
		case summaryLine:
			if i == 0 || !openRE.MatchString(strings.TrimRight(lines[i-1], " \t\r")) {
				return span{}, false, ErrBroken
			}

			end := closing(lines[i+1:])
			if end < 0 {
				return span{}, false, ErrBroken
			}

			end += i + 1

			return span{start: i - 1, from: i + 1, to: end, end: end + 1}, true, nil
		}
	}

	// an example's fence closes, so one still open may hide a real callout
	if hidden {
		return span{}, false, ErrBroken
	}

	return span{}, false, nil
}

// closing is the index of the line that ends a <details> opened above lines,
// or -1. Tags count wherever they stand, as in encloses, so the two agree.
func closing(lines []string) int {
	depth := 1

	for i, line := range lines {
		for _, tag := range tags(line) {
			depth += step(tag)

			if depth == 0 {
				if strings.TrimRight(line, " \t\r") != closeLine {
					return -1
				}

				return i
			}
		}
	}

	return -1
}

// tags is a line's details tags. One in inline code is only named, not used.
func tags(line string) []string {
	return tagRE.FindAllString(codeRE.ReplaceAllString(line, ""), -1)
}

func step(tag string) int {
	if strings.HasPrefix(tag, "</") {
		return -1
	}

	return 1
}

// encloses reports that text can sit in a <details>: its own tags balance,
// and it leaves no fence or comment open to swallow the text below.
func encloses(text string) bool {
	depth := 0

	var f fence

	for line := range strings.SplitSeq(text, "\n") {
		for _, tag := range tags(line) {
			if depth += step(tag); depth < 0 {
				return false
			}
		}

		f.step(line)
	}

	return depth == 0 && f.mark == "" && strings.LastIndex(text, "<!--") <= strings.LastIndex(text, "-->")
}

// A fence is the code fence open at a line, mark "" for none.
type fence struct{ mark string }

// step reads the next line and reports whether it belongs to a fence.
func (f *fence) step(line string) bool {
	mark, info := "", ""
	if m := fenceRE.FindStringSubmatch(strings.TrimRight(line, " \t\r")); len(m) > 2 {
		mark, info = m[1], m[2]
	}

	if f.mark != "" {
		if mark != "" && info == "" && strings.HasPrefix(mark, f.mark) {
			f.mark = ""
		}

		return true
	}

	// a backtick after the marks makes the line inline code, not a fence
	if strings.HasPrefix(mark, "`") && strings.Contains(info, "`") {
		return false
	}

	f.mark = mark

	return mark != ""
}

func details(original string) string {
	tag := "<details open>"
	if strings.Count(original, "\n") >= longLines || utf8.RuneCountInString(original) > longRunes {
		tag = "<details>"
	}

	// the hosts render markdown in a <details> only after a blank line
	return tag + "\n" + summaryLine + "\n\n" + original + "\n\n" + closeLine
}

func quote(original string) string {
	lines := strings.Split(original, "\n")
	for i, l := range lines {
		if lines[i] = ">"; l != "" {
			lines[i] = "> " + l
		}
	}

	return quoteLine + "\n>\n" + strings.Join(lines, "\n")
}

// trimBlank drops the blank lines around text and keeps its first line's
// indent, which markdown reads.
func trimBlank(text string) string {
	text = strings.TrimRight(text, " \t\r\n")

	for {
		first, rest, ok := strings.Cut(text, "\n")
		if !ok || strings.TrimSpace(first) != "" {
			return text
		}

		text = rest
	}
}
