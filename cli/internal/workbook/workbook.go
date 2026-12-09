// Package workbook holds the mechanical procedure for each skill and step:
// which command to run, with which flags, in which order, filled in from the
// repo's facts. Procedures are data, so a test checks every command they
// name against the command tree and they cannot drift from the binary.
// Judgment (what makes a good task, plan or finding) stays in the skills.
package workbook

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// The two kinds of procedure.
const (
	KindSkill = "skill"
	KindStep  = "step"
)

// StepPrefix picks the step where a skill has the same name.
const StepPrefix = "step:"

// A Procedure is the ordered actions for one skill or step.
type Procedure struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Summary string   `json:"summary"`
	Actions []Action `json:"actions"`
}

// An Action is one thing to do. Run holds its command lines, in order. When
// is a condition only the run can settle; a condition the facts settle was
// resolved when the procedure was built. Replaces are the sentences of the
// prose this action stands in for.
type Action struct {
	Text     string   `json:"text"`
	When     string   `json:"when,omitempty"`
	Run      []Line   `json:"run,omitempty"`
	Replaces []Anchor `json:"replaces,omitempty"`
}

// An Anchor is a phrase that occurs exactly once in a source file under
// steps/, conventions/, modes/ or skills/. A test resolves every one.
type Anchor struct {
	File  string `json:"file"`
	Quote string `json:"quote"`
}

// A builder is how a procedure is produced for given facts and arguments.
type builder struct {
	kind    string
	summary string
	build   func(f Facts, a Args) []Action
}

var registry = map[string]map[string]builder{KindSkill: {}, KindStep: {}}

func register(kind, name, summary string, build func(Facts, Args) []Action) {
	if _, dup := registry[kind][name]; dup {
		panic("workbook: " + kind + " " + name + " registered twice")
	}

	registry[kind][name] = builder{kind: kind, summary: summary, build: build}
}

func step(name, summary string, build func(Facts, Args) []Action) {
	register(KindStep, name, summary, build)
}

func skill(name, summary string, build func(Facts, Args) []Action) {
	register(KindSkill, name, summary, build)
}

// Names are every procedure's name under the edition: the skills it keeps,
// then the steps those skills carry, a step whose name a skill also has
// written with StepPrefix.
func Names(e edition.Edition) []string {
	var out []string

	for _, n := range slices.Sorted(maps.Keys(registry[KindSkill])) {
		if !e.CutsSkill(n) {
			out = append(out, n)
		}
	}

	for _, n := range slices.Sorted(maps.Keys(registry[KindStep])) {
		if StepCut(e, n) {
			continue
		}

		if _, clash := registry[KindSkill][n]; clash {
			n = StepPrefix + n
		}

		out = append(out, n)
	}

	return out
}

// Steps are every registered step's name.
func Steps() []string { return slices.Sorted(maps.Keys(registry[KindStep])) }

// Skills are every registered skill's name.
func Skills() []string { return slices.Sorted(maps.Keys(registry[KindSkill])) }

// StepCut reports a step no skill the edition keeps carries. The edition
// cuts skills only, so a step is cut when every skill that includes it is.
func StepCut(e edition.Edition, name string) bool {
	carriers := StepCarriers[name]
	if len(carriers) == 0 {
		return false
	}

	for _, s := range carriers {
		if !e.CutsSkill(s) {
			return false
		}
	}

	return true
}

// UnknownError is a name no procedure has, or one the edition cuts.
type UnknownError struct {
	Name    string
	Edition string
	Cut     bool
	Names   []string
}

func (e UnknownError) Error() string {
	if e.Cut {
		return fmt.Sprintf("%s is not part of the %s edition", e.Name, e.Edition)
	}

	return "no skill or step named " + e.Name
}

// Lookup builds the procedure a name gives: a bare name is the skill, else
// the step; StepPrefix forces the step.
func Lookup(name string, f Facts, a Args) (Procedure, error) {
	e := f.Edition
	unknown := UnknownError{Name: name, Edition: e.Name(), Names: Names(e)}

	kind, n := KindSkill, name
	if s, ok := strings.CutPrefix(name, StepPrefix); ok {
		kind, n = KindStep, s
	}

	b, ok := registry[kind][n]
	if !ok && kind == KindSkill {
		kind = KindStep
		b, ok = registry[kind][n]
	}

	if !ok {
		return Procedure{}, unknown
	}

	if (kind == KindSkill && e.CutsSkill(n)) || (kind == KindStep && StepCut(e, n)) {
		unknown.Cut = true
		return Procedure{}, unknown
	}

	return Procedure{Name: n, Kind: kind, Summary: b.summary, Actions: b.build(f, a)}, nil
}

// Render prints the procedure as numbered actions, each command line on its
// own indented line, the way an agent copies it.
func Render(p Procedure, f Facts) string {
	var b strings.Builder

	fmt.Fprintf(&b, "%s workbook · %s %s - %s\n", f.Edition.CLI(), p.Kind, p.Name, p.Summary)

	if facts := f.line(); facts != "" {
		fmt.Fprintf(&b, "facts: %s\n", facts)
	}

	b.WriteString("\n")

	for i, a := range p.Actions {
		fmt.Fprintf(&b, "%d. %s\n", i+1, a.Text)

		if a.When != "" {
			fmt.Fprintf(&b, "   when: %s\n", a.When)
		}

		for _, l := range a.Run {
			fmt.Fprintf(&b, "   $ %s\n", l.Render(f.Edition))
		}
	}

	return b.String()
}

// Words counts the words a procedure's rendered text holds, the size an
// agent reads in place of the prose its anchors mark.
func Words(p Procedure, f Facts) int { return len(strings.Fields(Render(p, f))) }

// id is the task id, or its placeholder.
func id(a Args) string { return cmp.Or(a.Task, "<id>") }

// AllAnchors is every anchor any procedure carries, under every fixture and
// argument set, mapped to the procedures that carry it ("step plan").
func AllAnchors() map[Anchor][]string {
	out := map[Anchor][]string{}

	for _, f := range Fixtures() {
		for _, a := range ArgSets() {
			for kind, names := range registry {
				for name, b := range names {
					by := kind + " " + name

					for _, act := range b.build(f, a) {
						for _, an := range act.Replaces {
							if !slices.Contains(out[an], by) {
								out[an] = append(out[an], by)
							}
						}
					}
				}
			}
		}
	}

	for an := range out {
		slices.Sort(out[an])
	}

	return out
}
