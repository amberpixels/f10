package facts

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/dashboard"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/standup"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

// A Kind is what a setting may hold.
type Kind interface {
	// Parse reads a value as a person types it into the YAML its file takes.
	// The error says in plain words what is wrong with it.
	Parse(text string) (*yaml.Node, error)
	// Format is a value from a file as text that Parse reads back.
	Format(value *yaml.Node) string
	// Shape describes the kind for whoever draws a control for it.
	Shape() Shape
}

// A Shape is a kind as plain data.
type Shape struct {
	Name    string   `json:"name"`
	Choices []string `json:"choices,omitempty"`
	// Alone are the choices that stand for the whole value, never beside others
	Alone []string `json:"alone,omitempty"`
	// Example is a value, for a kind whose choices are not a list
	Example string `json:"example,omitempty"`
	// Parts are the fields of a value that has several, and Each is what
	// every key of a map holds
	Parts []Part `json:"parts,omitempty"`
	Each  *Shape `json:"each,omitempty"`
}

// A Part is one field of a value that has several.
type Part struct {
	Name  string `json:"name"`
	Shape Shape  `json:"kind"`
	// Label and About are its words for a page, and Words those of its choices
	Label string          `json:"label,omitempty"`
	About string          `json:"about,omitempty"`
	Words map[string]Word `json:"-"`
	// Needs is the value another part has to have for this one to count
	Needs *Need `json:"-"`
	// NoControl says a page keeps it as it is and offers no control
	NoControl bool `json:"-"`
}

// The names a Shape has.
const (
	shapeSwitch   = "switch"
	shapeChoice   = "choice"
	shapeChoices  = "choices"
	shapeNumber   = "number"
	shapeDuration = "duration"
	shapeTime     = "time"
	shapeText     = "text"
	shapeCommand  = "command"
	shapeList     = "list"
	shapeAgent    = "agent"
	shapeFlow     = "flow"
	shapePaceStep = "pace step"
	shapeMap      = "map"
	shapeFields   = "fields"
)

// Single says a value is one word or a plain list, whose text holds nothing
// but the value: no fields and no keys of its own.
func (s Shape) Single() bool {
	return slices.Contains([]string{
		shapeSwitch, shapeChoice, shapeChoices, shapeNumber, shapeDuration, shapeTime, shapeText, shapeList, shapeAgent,
	}, s.Name)
}

func textNode(text string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text}
}

func listNode(items []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, item := range items {
		n.Content = append(n.Content, textNode(item))
	}

	return n
}

// shownNode is any value as text: a word as it is, the rest as YAML on a line.
func shownNode(n *yaml.Node) string {
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}

	text, err := yamledit.Render(n)
	if err != nil {
		return ""
	}

	return text
}

// A wordKind is a value of one line. Words are the ones it takes, and with
// check nil the only ones.
type wordKind struct {
	name    string
	words   []string
	check   func(string) error
	example string
}

func (k wordKind) Parse(text string) (*yaml.Node, error) {
	if text = strings.TrimSpace(text); text == "" {
		return nil, errors.New("the value is empty; unset the setting to go back to its default")
	}

	if strings.ContainsAny(text, "\r\n") && k.name != shapeCommand {
		return nil, fmt.Errorf("%q is more than one line", text)
	}

	if err := k.verify(text); err != nil {
		return nil, err
	}

	return textNode(text), nil
}

func (k wordKind) Format(n *yaml.Node) string { return shownNode(n) }

func (k wordKind) Shape() Shape { return Shape{Name: k.name, Choices: k.words, Example: k.example} }

func (k wordKind) verify(text string) error {
	switch {
	case slices.Contains(k.words, text):
		return nil
	case k.check != nil:
		return k.check(text)
	}

	return fmt.Errorf("%q is not one of %s", text, strings.Join(k.words, ", "))
}

func onOff() Kind { return wordKind{name: shapeSwitch, words: []string{"on", "off"}} }

func oneOf(words ...string) Kind { return wordKind{name: shapeChoice, words: words} }

func anyText(string) error { return nil }

func text(example string, check func(string) error) Kind {
	return wordKind{name: shapeText, check: check, example: example}
}

func command() Kind { return wordKind{name: shapeCommand, check: anyText} }

// A listKind is several values, written with commas between them or as a
// YAML list, which can also be empty or hold a comma. Words are single words
// that stand for the whole list.
type listKind struct {
	words   []string
	choices []string
	check   func([]string) error
	example string
}

func (k listKind) Parse(text string) (*yaml.Node, error) {
	text = strings.TrimSpace(text)

	switch {
	case text == "":
		return nil, errors.New("the value is empty; write [] for an empty list, or unset the setting")
	case slices.Contains(k.words, text):
		return textNode(text), nil
	}

	var items []string

	if strings.HasPrefix(text, "[") {
		if err := yaml.Unmarshal([]byte(text), &items); err != nil {
			return nil, fmt.Errorf("%q is not a list, like [a, b]", text)
		}
	} else {
		for item := range strings.SplitSeq(text, ",") {
			if item = strings.TrimSpace(item); item != "" {
				items = append(items, item)
			}
		}
	}

	if k.check != nil {
		if err := k.check(items); err != nil {
			return nil, err
		}
	}

	return listNode(items), nil
}

func (k listKind) Format(n *yaml.Node) string {
	if n.Kind != yaml.SequenceNode {
		return shownNode(n)
	}

	items := make([]string, len(n.Content))

	for i, c := range n.Content {
		items[i] = c.Value
	}

	plain := strings.Join(items, ", ")
	if back, err := k.Parse(plain); err != nil || !yamledit.Equal(back, listNode(items)) {
		return shownNode(listNode(items))
	}

	return plain
}

func (k listKind) Shape() Shape {
	s := Shape{Name: shapeList, Choices: k.choices, Example: k.example}
	if k.choices != nil {
		s.Name = shapeChoices
		s.Choices, s.Alone = slices.Concat(k.words, k.choices), k.words
	}

	return s
}

func each(check func(string) error) func([]string) error {
	return func(items []string) error {
		for _, item := range items {
			if err := check(item); err != nil {
				return fmt.Errorf("%q: %w", item, err)
			}
		}

		return nil
	}
}

// A yamlKind is a value with several parts, written as YAML on one line.
// into decodes and checks it, and word is a form that is no YAML.
type yamlKind struct {
	shape Shape
	into  func(*yaml.Node) error
	word  func(string) (*yaml.Node, bool)
}

func (k yamlKind) Parse(text string) (*yaml.Node, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("the value is empty; unset the setting to go back to its default")
	}

	var node *yaml.Node

	if k.word != nil {
		if n, ok := k.word(text); ok {
			node = n
		}
	}

	if node == nil {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil || len(doc.Content) == 0 {
			return nil, fmt.Errorf("%q is not YAML, like %s", text, k.shape.Example)
		}

		node = doc.Content[0]
	}

	if k.into != nil {
		err := k.into(node)
		if list, ok := errors.AsType[MistakesError](err); ok {
			return nil, list
		} else if err != nil {
			return nil, errors.New(plainYAMLError(err, k.shape.Example))
		}
	}

	return node, nil
}

func (k yamlKind) Format(n *yaml.Node) string { return shownNode(n) }

func (k yamlKind) Shape() Shape { return k.shape }

// flowKind is a flow's entries, one string or a list.
type flowKind struct{ yamlKind }

func newFlowKind() Kind {
	return flowKind{yamlKind{
		shape: Shape{Name: shapeFlow, Example: DefaultFlow},
		word: func(text string) (*yaml.Node, bool) {
			if strings.HasPrefix(text, "[") {
				return nil, false
			}

			return textNode(strings.Join(splitFlow(text), " ")), true
		},
		into: func(n *yaml.Node) error {
			var f Flow
			if err := n.Decode(&f); err != nil {
				return err
			}

			// the name is checked where the flow has one
			return flowMistakes("default", f, false).orNil()
		},
	}}
}

// Parse also reads a flow in parts, a list of {step, arg, label}.
func (k flowKind) Parse(text string) (*yaml.Node, error) {
	var parts []FlowPart
	if !strings.HasPrefix(strings.TrimSpace(text), "[") || !inParts(text, &parts) {
		return k.yamlKind.Parse(text)
	}

	written := make([]string, len(parts))

	for i, p := range parts {
		written[i] = flow.Entry(p).Written()

		// the flow is written as words, so a space would cut the entry in two
		if len(strings.Fields(written[i])) != 1 {
			return nil, MistakesError{
				{Step: i, Text: fmt.Sprintf("%q: a step is one word, with no space in it", written[i])},
			}
		}
	}

	if err := flowMistakes("default", written, false).orNil(); err != nil {
		return nil, err
	}

	return textNode(strings.Join(written, " ")), nil
}

func (k flowKind) Format(n *yaml.Node) string {
	var f Flow
	if n.Decode(&f) != nil {
		return shownNode(n)
	}

	return strings.Join(f, " ")
}

// like is value written in the form the file already has: a flow kept as a
// list stays one.
func (k flowKind) like(value, old *yaml.Node) *yaml.Node {
	if old == nil || old.Kind != yaml.SequenceNode || value.Kind != yaml.ScalarNode {
		return value
	}

	return listNode(splitFlow(value.Value))
}

// like keeps a list of one that is written as a bare word.
func (k listKind) like(value, old *yaml.Node) *yaml.Node {
	if old == nil || old.Kind != yaml.ScalarNode || value.Kind != yaml.SequenceNode || len(value.Content) != 1 {
		return value
	}

	return value.Content[0]
}

// Like is value in the form old has in the file, where the kind has two.
func Like(k Kind, value, old *yaml.Node) *yaml.Node {
	if l, ok := k.(interface {
		like(value, old *yaml.Node) *yaml.Node
	}); ok {
		return l.like(value, old)
	}

	return value
}

// joined is a check's lines as one error, prefix cut from each.
func joined(bad []string, prefix string) error {
	if len(bad) == 0 {
		return nil
	}

	for i := range bad {
		bad[i] = strings.TrimPrefix(bad[i], prefix)
	}

	return errors.New(strings.Join(bad, "; "))
}

// A mapKind is a map a person names the keys of. each is what a key holds.
type mapKind struct {
	keys  []string // the only keys it takes, nil for any
	key   func(string) error
	each  func(key string) Kind
	word  string // a single word that stands for the whole map
	parts bool   // the keys are fields, each with a shape of its own
}

func (k mapKind) Parse(text string) (*yaml.Node, error) {
	if text = strings.TrimSpace(text); k.word != "" && text == k.word {
		return textNode(text), nil
	}

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil || len(doc.Content) == 0 ||
		doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%q is not a map, like {key: value}", text)
	}

	node := doc.Content[0]

	if !k.parts {
		node.Style = 0 // a map a person would write with a line per key
	}

	var bad MistakesError

	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value

		kind, err := k.entry(key)
		if err != nil {
			bad = append(bad, under(key, err, "")...)

			continue
		}

		value, err := kind.Parse(kind.Format(node.Content[i+1]))
		if err != nil {
			bad = append(bad, under(key, err, key+": ")...)

			continue
		}

		node.Content[i+1] = value
	}

	if len(bad) > 0 {
		return nil, bad
	}

	return node, nil
}

func (k mapKind) Format(n *yaml.Node) string { return shownNode(n) }

func (k mapKind) Shape() Shape {
	s := Shape{Name: shapeMap, Choices: k.keys}

	if !k.parts {
		one := k.each("")
		shape := one.Shape()
		s.Each = &shape

		return s
	}

	s.Name, s.Choices = shapeFields, nil
	for _, key := range k.keys {
		s.Parts = append(s.Parts, Part{Name: key, Shape: k.each(key).Shape()})
	}

	return s
}

// like keeps the form of each key the old map has.
func (k mapKind) like(value, old *yaml.Node) *yaml.Node {
	if old == nil || old.Kind != yaml.MappingNode || value.Kind != yaml.MappingNode {
		return value
	}

	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: slices.Clone(value.Content)}

	for i := 0; i+1 < len(out.Content); i += 2 {
		key := out.Content[i].Value
		if was := yamledit.Lookup(old, []string{key}); was != nil {
			out.Content[i+1] = Like(k.each(key), out.Content[i+1], was)
		}
	}

	return out
}

// entry is what key of the map holds, and why the map cannot have the key.
func (k mapKind) entry(key string) (Kind, error) {
	if k.keys != nil && !slices.Contains(k.keys, key) {
		return nil, fmt.Errorf("%q is not one of %s", key, strings.Join(k.keys, ", "))
	}

	if k.key != nil {
		if err := k.key(key); err != nil {
			return nil, err
		}
	}

	return k.each(key), nil
}

func mapOf(k Kind, key func(string) error) mapKind {
	return mapKind{key: key, each: func(string) Kind { return k }}
}

func fields(kinds map[string]Kind) mapKind {
	return mapKind{
		parts: true, keys: slices.Sorted(maps.Keys(kinds)),
		each: func(key string) Kind { return kinds[key] },
	}
}

func paceStepKind(step string, check func(string, Pace) []string, at string) Kind {
	shape := Shape{Name: shapePaceStep, Choices: []string{"off"}, Example: "{rounds: 1}"}

	for _, d := range dials {
		if d.step == step {
			shape.Parts = append(shape.Parts, Part{Name: d.name, Shape: Shape{Name: shapeChoice, Choices: d.order}})
		}
	}

	return yamlKind{shape: shape, into: func(n *yaml.Node) error {
		var p Pace

		doc := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{textNode(step), n}}
		if err := doc.Decode(&p); err != nil {
			return err
		}

		return joined(check("p", p), at+step+": ")
	}}
}

func paceKind() Kind {
	return mapKind{each: func(step string) Kind { return paceStepKind(step, CheckPace, "paces.p.") }}
}

func ceilingKind() Kind {
	return mapKind{each: func(step string) Kind {
		if step == "except" {
			return listKind{check: each(checkPaceName), example: "ultra"}
		}

		return paceStepKind(step, func(_ string, p Pace) []string {
			return CheckCeiling(Ceiling{Pace: p})
		}, "ceiling.")
	}}
}

// profileKind is an agent profile, a word such as opus:high.
type profileKind struct{ wordKind }

func agentKind() Kind {
	return profileKind{wordKind{name: shapeAgent, check: discard(agentctl.ParseProfile), example: "opus:high"}}
}

// Parse also reads a profile in parts, {model, effort}.
func (k profileKind) Parse(text string) (*yaml.Node, error) {
	var p ProfilePart
	if !strings.HasPrefix(strings.TrimSpace(text), "{") || !inParts(text, &p) {
		return k.wordKind.Parse(text)
	}

	// alone, a segment is an effort only when it is exactly such a word
	efforts := agentctl.Kinds[agentctl.DefaultKind].Efforts
	if p.Effort != "" && !slices.Contains(efforts, p.Effort) {
		return nil, inField("effort", fmt.Errorf("%q is not an effort (%s)", p.Effort, strings.Join(efforts, ", ")))
	}

	if slices.Contains(efforts, strings.ToLower(p.Model)) {
		return nil, inField("model", fmt.Errorf("%q is an effort and no model", p.Model))
	}

	segs := []string{p.Model, p.Effort}
	// a kind is written only in front of both, else it would read as a model
	if p.Kind != "" && p.Model != "" && p.Effort != "" {
		segs = append([]string{p.Kind}, segs...)
	} else if p.Kind != "" && p.Kind != agentctl.DefaultKind {
		return nil, fmt.Errorf("%s needs a model and an effort", p.Kind)
	}

	return k.wordKind.Parse(strings.Join(slices.DeleteFunc(segs, func(s string) bool { return s == "" }), ":"))
}

func (k profileKind) Shape() Shape {
	s := k.wordKind.Shape()
	efforts := agentctl.Kinds[agentctl.DefaultKind].Efforts
	models := map[string]Word{}

	for _, m := range agentctl.ModelFamilies {
		models[m] = Word{Label: strings.ToUpper(m[:1]) + m[1:]}
	}

	s.Parts = []Part{
		{
			Name: "model", Label: "Model", Words: models,
			Shape: Shape{Name: shapeText, Choices: agentctl.ModelFamilies, Example: "claude-opus-5"},
		},
		{Name: "effort", Label: "Effort", Words: effortWords, Shape: Shape{Name: shapeChoice, Choices: efforts}},
	}

	return s
}

var effortWords = map[string]Word{
	"low": {Label: "Low"}, "medium": {Label: "Medium"}, "high": {Label: "High"},
	"xhigh": {Label: "Very high"}, "max": {Label: "Most"},
}

func agentsKind() Kind {
	return mapOf(agentKind(), func(key string) error {
		err := CheckAgentKey(key, nil)
		if err != nil {
			return errors.New(strings.TrimPrefix(err.Error(), "agents."+key+": "))
		}

		return nil
	})
}

// aService is a service, whose parts a person writes on a line each.
type aService struct{ yamlKind }

func (k aService) Parse(text string) (*yaml.Node, error) {
	n, err := k.yamlKind.Parse(text)
	if err == nil {
		n.Style = 0
	}

	return n, err
}

func serviceKind() Kind {
	return aService{yamlKind{
		shape: Shape{
			Name: "service", Example: "{command: bin/dev, port: task}",
			Parts: []Part{
				{
					Name: "command", Shape: command().Shape(), Label: "Command",
					About: "One line of shell. It reads its port as $PORT.",
				},
				{
					Name: "port", Label: "Port", About: "With none, the server listens on no port.",
					Shape: Shape{Name: shapeText, Choices: []string{PortTask, PortFree}, Example: "3000"},
					Words: map[string]Word{PortTask: {Label: "One per task"}, PortFree: {Label: "Any free one"}},
				},
				{
					Name:  "port_base",
					Label: "Counted from",
					Shape: Shape{Name: shapeNumber, Example: strconv.Itoa(DefaultPortBase)},
					About: "A task's port is this plus its number. Two servers need numbers a thousand apart.",
					Needs: &Need{Name: "port", Is: PortTask},
				},
				{
					Name: "scope", Label: "Who has it", About: "",
					Shape: Shape{Name: shapeChoice, Choices: []string{ServiceScopeTask, ServiceScopeShared}},
					Words: map[string]Word{
						ServiceScopeTask: {Label: "Each task"}, ServiceScopeShared: {Label: "The whole project"},
					},
				},
				{
					Name:  "dir",
					Label: "Folder",
					About: "Inside the checkout.",
					Shape: Shape{Name: shapeText, Example: "admin"},
				},
				{
					Name: "ready", Label: "Ready when", Shape: Shape{Name: shapeText, Example: "http /up"},
					About: "The word port, or http and a path, or log and a pattern.",
				},
				{Name: "env", Label: "Extra variables", Shape: Shape{Name: shapeMap}, NoControl: true},
			},
		},
		into: func(n *yaml.Node) error {
			// a value in parts is all text, and this one is a number
			if base := yamledit.Lookup(n, []string{"port_base"}); base != nil {
				base.Tag, base.Style = "", 0
			}

			var d ServiceDecl
			if err := decodeStrict(n, &d); err != nil {
				return err
			}

			_, err := d.settle("service")

			return err
		},
	}}
}

func checksKind() Kind {
	return yamlKind{
		shape: Shape{
			Name: "checks", Example: "[{run: just test, paths: [cli/**]}]",
			Parts: []Part{
				{Name: "run", Shape: command().Shape()},
				{Name: "paths", Shape: Shape{Name: shapeList}},
			},
		},
		into: func(n *yaml.Node) error {
			var list []VerifyDecl
			if err := decodeStrict(n, &list); err != nil {
				return err
			}

			return joined(checkVerify(list), "verify: ")
		},
	}
}

// decodeStrict refuses a key the type does not have, which a node's own
// Decode lets through.
func decodeStrict(n *yaml.Node, into any) error {
	out, err := yaml.Marshal(n)
	if err != nil {
		return err
	}

	dec := yaml.NewDecoder(strings.NewReader(string(out)))
	dec.KnownFields(true)

	return dec.Decode(into)
}

var yamlLine = regexp.MustCompile(`^line \d+: `)

// plainYAMLError is a decoder's error without line numbers and the words
// about Go types.
func plainYAMLError(err error, example string) string {
	te, ok := errors.AsType[*yaml.TypeError](err)
	if !ok {
		return yamlLine.ReplaceAllString(err.Error(), "")
	}

	lines := make([]string, len(te.Errors))

	for i, line := range te.Errors {
		line = yamlLine.ReplaceAllString(line, "")

		if name, ok := strings.CutPrefix(line, "field "); ok {
			if name, _, ok := strings.Cut(name, " not found in type"); ok {
				line = name + " is not a key it takes"
			}
		}

		if strings.HasPrefix(line, "cannot unmarshal ") {
			what := "part of it"
			if _, rest, ok := strings.Cut(line, "`"); ok {
				if value, _, ok := strings.Cut(rest, "`"); ok {
					what = strconv.Quote(value)
				}
			}

			line = what + " does not fit there; write it like " + example
		}

		lines[i] = line
	}

	return strings.Join(lines, "; ")
}

// yamlOf is a value whose own file checks it.
func yamlOf(name, example string) Kind { return yamlKind{shape: Shape{Name: name, Example: example}} }

var weekdays = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

func daysKind(words ...string) Kind {
	return listKind{
		words: words, choices: weekdays, example: "mon, tue, wed",
		check: func(days []string) error {
			_, err := calendar.ParseWorkdays(days)

			return err
		},
	}
}

func blocksKind(page string) Kind {
	for _, p := range dashboard.Pages {
		if p.Name == page {
			return listKind{choices: p.Blocks}
		}
	}

	return listKind{}
}

func pagesKind() Kind {
	return mapKind{each: func(page string) Kind {
		return fields(map[string]Kind{"blocks": blocksKind(page), "template": text("now.html", anyText)})
	}}
}

func labelsByKind(keys []string) Kind {
	k := mapOf(listKind{example: "bug"}, nil)
	k.keys = keys

	return k
}

func checkID(value string) error {
	if idPrefix(value) == "" {
		return fmt.Errorf("%q has no id format like `ABC-###`", value)
	}

	return nil
}

func checkTitle(value string) error { return discard(tasktitle.Parse)(value) }

func checkEnvKey(name string) error {
	if !envKeyRE.MatchString(name) {
		return errors.New("not an environment variable name")
	}

	return nil
}

func checkEdition(value string) error { return discard(edition.Parse)(value) }

func checkUpkeep(glob string) error { return standup.CheckGlob(glob) }
