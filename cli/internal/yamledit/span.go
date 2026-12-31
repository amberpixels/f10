package yamledit

import (
	"bytes"
	"strings"

	"go.yaml.in/yaml/v3"
)

// span is where n starts and ends in the text, a comment after it left out.
func (e *editor) span(n *yaml.Node) (int, int, error) {
	start := e.offset(n)

	switch {
	case n.Kind == yaml.AliasNode, n.Anchor != "", n.Style&yaml.TaggedStyle != 0:
		return 0, 0, ErrLayout
	case n.Kind == yaml.ScalarNode:
		end, err := e.scalarEnd(n, start)

		return start, end, err
	case inline(n):
		end, err := e.bracketEnd(n, start)

		return start, end, err
	case len(n.Content) == 0:
		return 0, 0, ErrLayout
	}

	_, end, err := e.span(n.Content[len(n.Content)-1])

	return start, end, err
}

func (e *editor) scalarEnd(n *yaml.Node, start int) (int, error) {
	switch {
	case n.Style&yaml.DoubleQuotedStyle != 0:
		return e.quoteEnd(start, '"')
	case n.Style&yaml.SingleQuotedStyle != 0:
		return e.quoteEnd(start, '\'')
	case n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		return e.blockEnd(start), nil
	case isNull(n) && n.Value == "":
		return start, nil
	}

	if !bytes.HasPrefix(e.src[start:], []byte(n.Value)) {
		// a plain value over several lines, which nothing here writes
		return 0, ErrLayout
	}

	return start + len(n.Value), nil
}

func (e *editor) quoteEnd(start int, quote byte) (int, error) {
	if start >= len(e.src) || e.src[start] != quote {
		return 0, ErrLayout
	}

	for i := start + 1; i < len(e.src); i++ {
		switch {
		case quote == '"' && e.src[i] == '\\':
			i++
		case e.src[i] != quote:
		case quote == '\'' && i+1 < len(e.src) && e.src[i+1] == quote:
			i++
		default:
			return i + 1, nil
		}
	}

	return 0, ErrLayout
}

// blockEnd is the end of a | or > text: the last line that is
// indented under the line the text begins on.
func (e *editor) blockEnd(start int) int {
	line := bytes.LastIndexByte(e.src[:start], '\n') + 1
	indent := indentOf(e.src[line:])

	// a list item's dash is part of its indentation
	for strings.HasPrefix(string(e.src[line+indent:]), "- ") {
		indent += 2
	}

	end := e.lineEnd(start)

	for at := e.nextLine(end); at < len(e.src); at = e.nextLine(at) {
		text := e.src[at:e.lineEnd(at)]
		if len(bytes.TrimSpace(text)) == 0 {
			continue
		}

		if indentOf(text) <= indent {
			break
		}

		end = at + len(text)
	}

	return end
}

func indentOf(line []byte) int { return len(line) - len(bytes.TrimLeft(line, " ")) }

// bracketEnd is after the bracket that closes n: past its last value, then
// past spaces, commas and comments.
func (e *editor) bracketEnd(n *yaml.Node, start int) (int, error) {
	closing := byte('}')
	if n.Kind == yaml.SequenceNode {
		closing = ']'
	}

	at := start + 1

	if len(n.Content) > 0 {
		_, end, err := e.span(n.Content[len(n.Content)-1])
		if err != nil {
			return 0, err
		}

		at = end
	}

	for at < len(e.src) {
		switch c := e.src[at]; c {
		case closing:
			return at + 1, nil
		case ' ', '\t', '\r', '\n', ',', ':':
			at++
		case '#':
			at = e.lineEnd(at)
		default:
			return 0, ErrLayout
		}
	}

	return 0, ErrLayout
}
