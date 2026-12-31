package facts

import (
	"errors"
	"slices"
	"strings"
)

// A Mistake is what is wrong with a setting and where in it, so a page can
// say it at that very place.
type Mistake struct {
	// Setting is the one it is about, such as flows.careful. A kind gives the
	// key of its map alone, and "" for the value itself.
	Setting string
	// Step is the flow's entry, from 0, and -1 when it is about none.
	Step int
	// Field is the part of a value that has several.
	Field string
	Text  string
}

// MistakesError is an error that says each of them.
type MistakesError []Mistake

func (m MistakesError) Error() string {
	lines := make([]string, len(m))
	for i, one := range m {
		lines[i] = one.Text
	}

	return strings.Join(lines, "; ")
}

// orNil is m as an error, nil with nothing wrong.
func (m MistakesError) orNil() error {
	if len(m) == 0 {
		return nil
	}

	return m
}

// under is err as mistakes of the map's key, with words before each text. An
// error of another type becomes one mistake.
func under(key string, err error, words string) MistakesError {
	var list MistakesError
	if !errors.As(err, &list) {
		list = MistakesError{{Step: -1, Text: err.Error()}}
	}

	out := slices.Clone(list)
	for i := range out {
		out[i].Setting = strings.Trim(key+"."+out[i].Setting, ".")
		out[i].Text = words + out[i].Text
	}

	return out
}

// In is err as mistakes of the setting called name.
func In(name string, err error) MistakesError { return under(name, err, "") }

func inField(field string, err error) error {
	return MistakesError{{Step: -1, Field: field, Text: err.Error()}}
}

// A Wrong is a mistake with the line the check of a whole file prints for it,
// which is how the two are matched.
type Wrong struct {
	Mistake

	Line string
}

// WrongIn is what the check of a frontmatter block finds in its flows and
// its services. The whole block is read, because a change of one flow can
// make another one wrong.
func WrongIn(block []byte) []Wrong {
	d, err := decodeDeclared(block)
	if err != nil {
		return nil
	}

	var out []Wrong

	steps := FlowSteps(d.Flows)
	for name, written := range d.Flows {
		for _, m := range flowMistakes(name, written, false, steps...) {
			line := flowLine(name, m)
			m.Setting = "flows." + name
			out = append(out, Wrong{Mistake: m, Line: line})
		}
	}

	return append(out, serviceMistakes(d.Services)...)
}
