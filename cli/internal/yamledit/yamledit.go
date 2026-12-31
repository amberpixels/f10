// Package yamledit changes one value in a YAML mapping and leaves every
// other byte as it was. go-yaml says where a node starts and never where it
// ends. So each edit is made on the text and then proved, because the result
// is parsed again and must differ in that value alone.
package yamledit

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ErrLayout is a value written in a way this package does not edit. The
// text is then left alone, and a person changes it by hand.
var ErrLayout = errors.New("written in a way that cannot be changed in place")

// Parse is the block's mapping, nil for a block that holds none.
func Parse(block []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(block, &doc); err != nil {
		return nil, err
	}

	if doc.Kind == 0 || len(doc.Content) == 0 || isNull(doc.Content[0]) {
		return nil, nil
	}

	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: not a map of settings", doc.Content[0].Line)
	}

	return doc.Content[0], nil
}

// Lookup is the value at path under root, nil when nothing is there.
func Lookup(root *yaml.Node, path []string) *yaml.Node {
	for _, key := range path {
		if root == nil || root.Kind != yaml.MappingNode {
			return nil
		}

		i := indexOf(root, key)
		if i < 0 {
			return nil
		}

		root = root.Content[i+1]
	}

	return root
}

// indexOf is where key stands in m's content, -1 when it does not. Case
// counts, since most of these keys are names a person chose.
func indexOf(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}

	return -1
}

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag == "!!null" }

// Set is block with value at path, the maps above it made where missing.
func Set(block []byte, path []string, value *yaml.Node) ([]byte, error) {
	e, err := newEditor(block)
	if err != nil {
		return nil, err
	}

	if err := e.set(path, value); err != nil {
		return nil, err
	}

	return e.finish(func(root *yaml.Node) *yaml.Node { return withValue(root, path, value) })
}

// Unset is block without the value at path. A map it leaves empty goes too,
// because an empty map is not the same as none.
func Unset(block []byte, path []string) ([]byte, error) {
	e, err := newEditor(block)
	if err != nil {
		return nil, err
	}

	if Lookup(e.root, path) == nil {
		return block, nil
	}

	// up to the last map that keeps another key
	for len(path) > 1 && len(Lookup(e.root, path[:len(path)-1]).Content) == 2 {
		path = path[:len(path)-1]
	}

	if err := e.remove(path); err != nil {
		return nil, err
	}

	return e.finish(func(root *yaml.Node) *yaml.Node { return without(root, path) })
}

// A splice replaces the bytes from one offset to another.
type splice struct {
	from, to int
	text     string
}

type editor struct {
	src     []byte
	root    *yaml.Node
	lines   []int // where each line starts
	eol     string
	step    int // how far a nested map is indented
	splices []splice
}

func newEditor(block []byte) (*editor, error) {
	root, err := Parse(block)
	if err != nil {
		return nil, err
	}

	e := &editor{src: block, root: root, lines: []int{0}, eol: "\n", step: 2}

	for i, c := range block {
		if c == '\n' {
			e.lines = append(e.lines, i+1)
		}
	}

	if bytes.Contains(block, []byte("\r\n")) {
		e.eol = "\r\n"
	}

	if root != nil {
		for i := 1; i < len(root.Content); i += 2 {
			if c := root.Content[i]; c.Kind == yaml.MappingNode && !inline(c) && c.Column > root.Column {
				e.step = c.Column - root.Column

				break
			}
		}
	}

	return e, nil
}

// inline is a map or list written in brackets.
func inline(n *yaml.Node) bool { return n.Style&yaml.FlowStyle != 0 }

// finish applies the splices and proves the result against the tree the
// change should give.
func (e *editor) finish(change func(*yaml.Node) *yaml.Node) ([]byte, error) {
	slices.SortStableFunc(e.splices, func(a, b splice) int { return a.from - b.from })

	var (
		out bytes.Buffer
		at  int
	)

	for _, s := range e.splices {
		if s.from < at || s.to < s.from {
			return nil, ErrLayout
		}

		out.Write(e.src[at:s.from])
		out.WriteString(s.text)

		at = s.to
	}

	out.Write(e.src[at:])

	got, err := Parse(out.Bytes())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrLayout, err)
	}

	want := change(e.root)
	if want != nil && len(want.Content) == 0 {
		want = nil
	}

	if !Equal(got, want) {
		return nil, ErrLayout
	}

	return out.Bytes(), nil
}

// Equal says two trees hold the same data, whatever their style and the
// order of a map's keys.
func Equal(a, b *yaml.Node) bool {
	if a == nil || b == nil {
		return a == b
	}

	if a.Kind != b.Kind || a.Anchor != b.Anchor || isNull(a) != isNull(b) || len(a.Content) != len(b.Content) {
		return false
	}

	if (a.Kind == yaml.ScalarNode || a.Kind == yaml.AliasNode) && !isNull(a) && a.Value != b.Value {
		return false
	}

	if a.Kind == yaml.MappingNode {
		return samePairs(a.Content, b.Content)
	}

	return slices.EqualFunc(a.Content, b.Content, Equal)
}

// samePairs says two maps hold the same keys and values, in any order.
func samePairs(a, b []*yaml.Node) bool {
	left := slices.Clone(b)

	for i := 0; i+1 < len(a); i += 2 {
		at := 0
		for at < len(left) && (!Equal(a[i], left[at]) || !Equal(a[i+1], left[at+1])) {
			at += 2
		}

		if at >= len(left) {
			return false
		}

		left = slices.Delete(left, at, at+2)
	}

	return true
}

// withValue is root with value at path, root itself left as it is.
func withValue(root *yaml.Node, path []string, value *yaml.Node) *yaml.Node {
	if len(path) == 0 {
		return value
	}

	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if root != nil && root.Kind == yaml.MappingNode {
		out.Anchor, out.Content = root.Anchor, slices.Clone(root.Content)
	}

	if i := indexOf(out, path[0]); i >= 0 {
		out.Content[i+1] = withValue(out.Content[i+1], path[1:], value)

		return out
	}

	key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: path[0]}
	out.Content = append(out.Content, key, withValue(nil, path[1:], value))

	return out
}

func without(root *yaml.Node, path []string) *yaml.Node {
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Anchor: root.Anchor, Content: slices.Clone(root.Content)}
	i := indexOf(out, path[0])

	if len(path) == 1 {
		out.Content = slices.Delete(out.Content, i, i+2)
	} else {
		out.Content[i+1] = without(out.Content[i+1], path[1:])
	}

	return out
}

func (e *editor) set(path []string, value *yaml.Node) error {
	if e.root == nil {
		text, err := e.nested(path, value, 0)
		if err != nil {
			return err
		}

		e.add(len(e.src), len(e.src), e.lineBreak(len(e.src))+text+e.eol)

		return nil
	}

	m := e.root

	for i, key := range path {
		at := indexOf(m, key)
		if at < 0 {
			return e.insert(m, path[i:], value)
		}

		k, v := m.Content[at], m.Content[at+1]

		switch {
		case i == len(path)-1:
			return e.replace(k, v, value, inline(m))
		case isNull(v):
			return e.replace(k, v, withValue(nil, path[i+1:], value), inline(m))
		case v.Anchor != "" || v.Kind == yaml.AliasNode:
			return ErrLayout // the change would show wherever it is reused
		case v.Kind != yaml.MappingNode:
			return fmt.Errorf("line %d: %s is not a map", v.Line, key)
		}

		m = v
	}

	return nil
}

// replace writes value where old stands, under the key k.
func (e *editor) replace(k, old, value *yaml.Node, in bool) error {
	if Equal(old, value) {
		return nil
	}

	if old.Anchor != "" || old.Kind == yaml.AliasNode {
		return ErrLayout
	}

	switch {
	case old.Kind == yaml.MappingNode && value.Kind == yaml.MappingNode && len(old.Content) > 0 && len(value.Content) > 0:
		return e.replaceMap(old, value)
	case old.Kind == yaml.SequenceNode && value.Kind == yaml.SequenceNode && len(value.Content) > 0 && !inline(old):
		return e.replaceList(old, value)
	}

	start, end, err := e.span(old)
	if err != nil {
		return err
	}

	if old.Kind == value.Kind {
		if lost, err := e.hasComment(old); err != nil || lost {
			return ErrLayout
		}
	}

	text, err := render(value, old, in)
	if err != nil {
		return err
	}

	// a value on the key's own line keeps its place, and one that starts
	// below comes up to it
	if old.Line == k.Line && !isNull(old) {
		e.add(start, end, text)

		return nil
	}

	_, keyEnd, err := e.span(k)
	if err != nil {
		return err
	}

	colon := bytes.IndexByte(e.src[keyEnd:], ':')
	if colon < 0 || strings.TrimSpace(string(e.src[keyEnd:keyEnd+colon])) != "" {
		return ErrLayout
	}

	from := keyEnd + colon + 1

	if isNull(old) {
		if start != end {
			e.add(start, end, text)
		} else {
			e.add(from, from, " "+text)
		}

		return nil
	}

	// a comment beside the key stays there
	note := strings.TrimSpace(string(e.src[from:e.lineEnd(from)]))
	if note != "" {
		note = " " + note
	}

	e.add(from, end, " "+text+note)

	return nil
}

// replaceMap changes the keys that differ, so what stands around the others
// stays.
func (e *editor) replaceMap(old, value *yaml.Node) error {
	// with no key in common there is nothing to keep, and removing each
	// would empty the map on the way
	common := false

	for i := 0; i < len(value.Content); i += 2 {
		common = common || indexOf(old, value.Content[i].Value) >= 0
	}

	if !common {
		if lost, err := e.hasComment(old); err != nil || lost {
			return ErrLayout
		}

		start, end, err := e.span(old)
		if err != nil {
			return err
		}

		if inline(old) {
			text, err := render(value, nil, true)
			e.add(start, end, text)

			return err
		}

		var lines []string

		for i := 0; i < len(value.Content); i += 2 {
			text, err := e.nested([]string{value.Content[i].Value}, value.Content[i+1], old.Column-1)
			if err != nil {
				return err
			}

			lines = append(lines, text)
		}

		e.add(start, end, strings.TrimLeft(strings.Join(lines, e.eol), " "))

		return nil
	}

	// neighbours go together, since each takes the comma beside it
	for i := 0; i < len(old.Content); i += 2 {
		last := i
		for last < len(old.Content) && indexOf(value, old.Content[last].Value) < 0 {
			last += 2
		}

		if last > i {
			if err := e.removeKeys(old, i, last-2); err != nil {
				return err
			}

			i = last
		}
	}

	for i := 0; i < len(value.Content); i += 2 {
		key, v := value.Content[i], value.Content[i+1]

		var err error
		if at := indexOf(old, key.Value); at >= 0 {
			err = e.replace(old.Content[at], old.Content[at+1], v, inline(old))
		} else {
			err = e.insert(old, []string{key.Value}, v)
		}

		if err != nil {
			return err
		}
	}

	return nil
}

// replaceList changes the items between the ones both lists start and end
// with.
func (e *editor) replaceList(old, value *yaml.Node) error {
	a, b := old.Content, value.Content

	head := 0
	for head < len(a) && head < len(b) && Equal(a[head], b[head]) {
		head++
	}

	tail := 0
	for tail < len(a)-head && tail < len(b)-head && Equal(a[len(a)-1-tail], b[len(b)-1-tail]) {
		tail++
	}

	gone, fresh := a[head:len(a)-tail], b[head:len(b)-tail]
	both := min(len(gone), len(fresh))

	for i := range both {
		if err := e.replace(gone[i], gone[i], fresh[i], false); err != nil {
			return err
		}
	}

	if len(gone) > both {
		from := e.lines[gone[both].Line-1]
		if dash := string(e.src[from:e.offset(gone[both])]); strings.TrimSpace(dash) != "-" {
			return ErrLayout
		}

		_, end, err := e.span(gone[len(gone)-1])
		if err != nil {
			return err
		}

		e.add(from, e.nextLine(end), "")

		return nil
	}

	if len(fresh) == both {
		return nil
	}

	var lines strings.Builder

	for _, item := range fresh[both:] {
		one, err := render(item, nil, false)
		if err != nil {
			return err
		}

		lines.WriteString(strings.Repeat(" ", old.Column-1) + "- " + one + e.eol)
	}

	at := e.lines[a[0].Line-1]

	if head+both > 0 {
		_, end, err := e.span(a[head+both-1])
		if err != nil {
			return err
		}

		at = e.nextLine(end)
	}

	e.add(at, at, e.lineBreak(at)+lines.String())

	return nil
}

// hasComment says a comment stands somewhere inside n, which writing n anew
// would lose.
func (e *editor) hasComment(n *yaml.Node) (bool, error) {
	at, end, err := e.span(n)
	if err != nil {
		return false, err
	}

	for _, c := range n.Content {
		from, to, err := e.span(c)
		if err != nil {
			return false, err
		}

		if from < at {
			return false, ErrLayout
		}

		if bytes.IndexByte(e.src[at:from], '#') >= 0 {
			return true, nil
		}

		if inside, err := e.hasComment(c); err != nil || inside {
			return inside, err
		}

		at = to
	}

	return len(n.Content) > 0 && bytes.IndexByte(e.src[at:end], '#') >= 0, nil
}

// insert adds path and its value as m's last key.
func (e *editor) insert(m *yaml.Node, path []string, value *yaml.Node) error {
	if m.Anchor != "" {
		return ErrLayout
	}

	start, end, err := e.span(m)
	if err != nil {
		return err
	}

	if inline(m) {
		text, err := render(withValue(nil, path, value), nil, true)
		if err != nil {
			return err
		}

		text = strings.TrimSuffix(strings.TrimPrefix(text, "{"), "}")

		if len(m.Content) == 0 {
			e.add(start, end, "{"+text+"}")

			return nil
		}

		_, last, err := e.span(m.Content[len(m.Content)-1])
		if err != nil {
			return err
		}

		e.add(last, last, ", "+text)

		return nil
	}

	text, err := e.nested(path, value, m.Column-1)
	if err != nil {
		return err
	}

	at := e.nextLine(end)
	e.add(at, at, e.lineBreak(at)+text+e.eol)

	return nil
}

// nested is `a:` over an indented `b: value`, with no line end.
func (e *editor) nested(path []string, value *yaml.Node, indent int) (string, error) {
	if len(path) == 0 {
		return "", ErrLayout
	}

	key, err := render(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: path[0]}, nil, false)
	if err != nil {
		return "", err
	}

	head := strings.Repeat(" ", indent) + key + ":"

	if len(path) > 1 {
		rest, err := e.nested(path[1:], value, indent+e.step)

		return head + e.eol + rest, err
	}

	text, err := render(value, nil, false)

	return head + " " + text, err
}

func (e *editor) remove(path []string) error {
	m := Lookup(e.root, path[:len(path)-1])

	i := indexOf(m, path[len(path)-1])

	return e.removeKeys(m, i, i)
}

// removeKeys takes out the keys of m from the one at i to the one at last.
func (e *editor) removeKeys(m *yaml.Node, i, last int) error {
	k, v := m.Content[i], m.Content[last+1]
	if m.Anchor != "" || k.Anchor != "" || v.Anchor != "" {
		return ErrLayout
	}

	_, end, err := e.span(v)
	if err != nil {
		return err
	}

	start := e.offset(k)

	if !inline(m) {
		line := e.lines[k.Line-1]
		if strings.TrimSpace(string(e.src[line:start])) != "" {
			return ErrLayout
		}

		e.add(line, e.nextLine(end), "")

		return nil
	}

	// the comma after it, or for the last key the one before it
	rest := e.src[end:]
	trimmed := bytes.TrimLeft(rest, " \t")

	if len(trimmed) > 0 && trimmed[0] == ',' {
		end += len(rest) - len(trimmed) + 1
		for end < len(e.src) && e.src[end] == ' ' {
			end++
		}

		e.add(start, end, "")

		return nil
	}

	if i > 0 {
		_, prev, err := e.span(m.Content[i-1])
		if err != nil {
			return err
		}

		if bytes.IndexByte(e.src[prev:start], '#') >= 0 {
			return ErrLayout
		}

		start = prev
	}

	e.add(start, end, "")

	return nil
}

func (e *editor) add(from, to int, text string) {
	e.splices = append(e.splices, splice{from: from, to: to, text: text})
}

// offset is where n starts in the text. A column counts characters.
func (e *editor) offset(n *yaml.Node) int {
	at := e.lines[min(n.Line, len(e.lines))-1]

	for range n.Column - 1 {
		if at >= len(e.src) {
			break
		}

		at++
		for at < len(e.src) && e.src[at]&0xC0 == 0x80 {
			at++
		}
	}

	return at
}

// lineEnd is the end of the line at stands on, before its line break.
func (e *editor) lineEnd(at int) int {
	end := len(e.src)
	if i := bytes.IndexByte(e.src[at:], '\n'); i >= 0 {
		end = at + i
	}

	if end > at && e.src[end-1] == '\r' {
		end--
	}

	return end
}

// nextLine is the start of the line after the one at stands on.
func (e *editor) nextLine(at int) int {
	if i := bytes.IndexByte(e.src[at:], '\n'); i >= 0 {
		return at + i + 1
	}

	return len(e.src)
}

// lineBreak is what must come before a new line put at the offset: a line
// break where the last line has none.
func (e *editor) lineBreak(at int) string {
	if at > 0 && at == len(e.src) && e.src[at-1] != '\n' {
		return e.eol
	}

	return ""
}
