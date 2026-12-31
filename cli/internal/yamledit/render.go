package yamledit

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Render is value on one line, maps and lists in brackets.
func Render(value *yaml.Node) (string, error) { return render(value, nil, false) }

// render writes value on one line. A text keeps the quotes of the one it
// replaces, and in says it stands inside brackets, where more must be quoted.
func render(value, old *yaml.Node, in bool) (string, error) {
	switch value.Kind { //nolint:exhaustive // a document or an alias is no value to write
	case yaml.ScalarNode:
		if isNull(value) {
			return "null", nil
		}

		return scalar(value.Value, old, in)
	case yaml.SequenceNode:
		items := make([]string, len(value.Content))

		for i, c := range value.Content {
			text, err := render(c, nil, true)
			if err != nil {
				return "", err
			}

			items[i] = text
		}

		return "[" + strings.Join(items, ", ") + "]", nil
	case yaml.MappingNode:
		var pairs []string

		for i := 0; i+1 < len(value.Content); i += 2 {
			k, err := render(value.Content[i], nil, true)
			if err != nil {
				return "", err
			}

			v, err := render(value.Content[i+1], nil, true)
			if err != nil {
				return "", err
			}

			pairs = append(pairs, k+": "+v)
		}

		return "{" + strings.Join(pairs, ", ") + "}", nil
	}

	return "", ErrLayout
}

func scalar(text string, old *yaml.Node, in bool) (string, error) {
	if old != nil && old.Kind == yaml.ScalarNode {
		switch {
		case old.Style&yaml.SingleQuotedStyle != 0 && !strings.ContainsAny(text, "\r\n\t"):
			return "'" + strings.ReplaceAll(text, "'", "''") + "'", nil
		case old.Style&yaml.DoubleQuotedStyle != 0:
			return quoted(text)
		}
	}

	if plain(text, in) {
		return text, nil
	}

	return quoted(text)
}

// plain says text reads back as itself with no quotes.
func plain(text string, in bool) bool {
	probe := "k: " + text + "\n"
	if in {
		probe = "{k: " + text + ", l: m}\n"
	}

	root, err := Parse([]byte(probe))
	if err != nil || root == nil || len(root.Content) < 2 || in && len(root.Content) != 4 {
		return false
	}

	v := root.Content[1]
	if v.Kind != yaml.ScalarNode || v.Style != 0 || v.Tag == "!!null" || v.Value != text ||
		v.LineComment+v.HeadComment+v.FootComment+root.Content[0].FootComment != "" {
		return false
	}

	// go-yaml quotes what an older YAML reads as a number, such as 05:00, or
	// as true and false, such as off. These files write the last sort bare
	if v.Tag != "!!str" || slices.Contains([]string{"y", "n", "yes", "no", "on", "off"}, strings.ToLower(text)) {
		return true
	}

	out, err := yaml.Marshal(text)

	return err == nil && !strings.HasPrefix(string(out), `"`)
}

func quoted(text string) (string, error) {
	out, err := yaml.Marshal(
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text, Style: yaml.DoubleQuotedStyle},
	)
	if err != nil {
		return "", err
	}

	line := strings.TrimSuffix(string(out), "\n")
	if strings.Contains(line, "\n") {
		return "", ErrLayout // the encoder folds a very long text
	}

	return line, nil
}
