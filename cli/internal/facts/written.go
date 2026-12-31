package facts

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

// Written is the value in force at a place as its file has it, with
// the layer that set it. It is nil where no file sets it. A fact's value is
// text for a person, and this is what a command can write back.
func (e *Effective) Written(p Place) (*yaml.Node, Origin) {
	path := p.Path

	if e.layers == nil {
		return nil, Origin{}
	}

	// the layer that set the nearest key the merge works by: one that sets
	// `tracker` replaces the whole of it
	for i := len(path); i > 0; i-- {
		key := strings.Join(path[:i], ".")

		if label, ok := e.layers.origin[key]; ok {
			root := e.layers.written[label]

			return yamledit.Lookup(root, p.PathIn(root)), e.layers.originOf(key)
		}
	}

	return nil, Origin{}
}

// InForce is the value at a place as text a command takes, with where it
// comes from. The text is "" where nothing sets it and its default is no
// value of the kind.
func (e *Effective) InForce(p Place) (string, Origin) {
	if n, origin := e.Written(p); n != nil {
		return p.Kind.Format(n), origin
	}

	key := p.Dotted()

	switch {
	case key == "tracker.kind" && e.TrackerKind != "":
		return string(e.TrackerKind), OriginOf(OriginDetected)
	case key == "tracker.id" && e.IDPrefix != "":
		return e.IDPrefix + "-###", e.IDPrefixOrigin
	case key == "flows.default":
		return DefaultFlow, OriginOf(OriginDefault)
	case len(p.Path) == 3 && p.Path[0] == "paces" && e.PaceSet != nil:
		if d, ok := e.PaceSet.Paces[p.Path[1]].Steps[p.Path[2]]; ok {
			var n yaml.Node
			if n.Encode(d) == nil {
				return p.Kind.Format(&n), e.PaceSet.Origins[p.Path[1]+"."+p.Path[2]]
			}
		}
	}

	for _, f := range e.Facts {
		if f.Key != key {
			continue
		}

		// a default list is said in words, which any list kind would take
		if f.Origin.Kind == OriginDefault && p.Kind.Shape().Name == shapeList {
			continue
		}

		// a fact worded for a person is no value
		if _, err := p.Kind.Parse(f.Value); err == nil {
			return f.Value, f.Origin
		}
	}

	if key == p.Key {
		return p.Default, OriginOf(OriginDefault)
	}

	return "", OriginOf(OriginDefault)
}

// Finishes names each way a run started here ends in a finish that nobody
// asks about. Each is a flow under a pace, or a flow alone for the pace a run
// takes when it names none.
func (e *Effective) Finishes() map[string]bool {
	out := map[string]bool{}
	if e.PaceSet == nil {
		return out
	}

	unnamed := e.PaceSet.Default
	if unnamed == "" {
		unnamed = DefaultPaceName
	}

	for name, f := range e.Flows {
		for _, pace := range append(e.PaceSet.Names(), "") {
			picked := pace
			if pace == "" {
				picked = unnamed
			}

			r, err := e.PaceSet.ResolveFlow(name, f, picked)
			if err != nil {
				continue
			}

			if run := r.RunFlow(); slices.ContainsFunc(run, func(e flow.Entry) bool { return e.Step == finishStep }) {
				out[strings.TrimSuffix(name+" at pace "+pace, " at pace ")] = true
			}
		}
	}

	return out
}
