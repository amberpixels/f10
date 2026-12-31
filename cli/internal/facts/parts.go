package facts

import (
	"encoding/json"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/flow"
)

// A FlowPart is an entry of a flow in parts, which a page changes without
// knowing how one is written.
type FlowPart struct {
	Step  string `json:"step"            yaml:"step"`
	Arg   string `json:"arg,omitempty"   yaml:"arg"`
	Label string `json:"label,omitempty" yaml:"label"`
}

// A ProfilePart is an agent profile in parts.
type ProfilePart struct {
	Kind   string `json:"kind,omitempty"   yaml:"kind"`
	Model  string `json:"model,omitempty"  yaml:"model"`
	Effort string `json:"effort,omitempty" yaml:"effort"`
}

// inParts reads text into parts, and is false when it is written otherwise.
func inParts(text string, into any) bool {
	var doc yaml.Node

	return yaml.Unmarshal([]byte(text), &doc) == nil && len(doc.Content) == 1 &&
		decodeStrict(doc.Content[0], into) == nil
}

// PartsOf is a value of the kind in parts, as JSON that Parse reads too. It
// is "" for a kind with none, and for a text it does not read.
func PartsOf(k Kind, text string) string {
	if text == "" {
		return ""
	}

	var parts any

	switch k.(type) {
	case flowKind:
		list := []FlowPart{}
		for _, entry := range splitFlow(text) {
			list = append(list, FlowPart(flow.Parse(entry)))
		}

		parts = list
	case profileKind:
		p, err := agentctl.ParseProfile(text)
		if err != nil {
			return ""
		}

		parts = ProfilePart(p)
	case aService:
		var doc yaml.Node
		if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 {
			return ""
		}

		parts = plainOf(doc.Content[0])
	default:
		return ""
	}

	out, err := json.Marshal(parts)
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}

// plainOf is a node as maps, lists and the text of each value as written, so
// that 1.10 is not read as a number on its way.
func plainOf(n *yaml.Node) any {
	switch n.Kind {
	case yaml.MappingNode:
		out := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			out[n.Content[i].Value] = plainOf(n.Content[i+1])
		}

		return out
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		for i, c := range n.Content {
			out[i] = plainOf(c)
		}

		return out
	default:
		return n.Value
	}
}
