package facts

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

// A flow is every step a task runs through: a leading `plan` runs only for a
// task with no plan file, and /f10:ship runs the entries after it. An entry
// is a step or `step:arg`, one shell word each.

// DefaultFlow is the flow a project that declares none runs.
const DefaultFlow = "plan implement pr finish"

// FlowDefault is the flow a task takes when it names none, which every
// project has.
const FlowDefault = "default"

// Flow is one declared flow's entries as written, before flow.Of parses
// them: a list, or one string split on whitespace and arrows, never on
// commas, which an argument may hold.
type Flow []string

// UnmarshalYAML accepts a sequence of entries or one string.
func (f *Flow) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.SequenceNode:
		var list []string
		if err := node.Decode(&list); err != nil {
			return err
		}

		*f = Flow(trimSteps(list))
	case yaml.ScalarNode:
		*f = splitFlow(node.Value)
	default:
		return fmt.Errorf("line %d: a list of entries or one `plan implement pr` string", node.Line)
	}

	return nil
}

// MarshalYAML writes the flow as one space-separated string, the shape
// f10 init writes.
func (f Flow) MarshalYAML() (any, error) { return strings.Join(f, " "), nil }

// splitFlow reads `plan implement → review:local → pr`: whitespace and
// arrows separate.
func splitFlow(text string) Flow {
	var out Flow

	for tok := range strings.FieldsSeq(strings.NewReplacer("→", " ", "->", " ").Replace(text)) {
		if tok = strings.Trim(tok, "*_`"); tok != "" {
			out = append(out, tok)
		}
	}

	return out
}

// By is who a review entry runs: the local review, the CI review, or both.
// CIOptional is a `ci?`, which runs only where it can (Settle).
type By struct {
	Local, CI, CIOptional bool
}

// ReviewBy reads a review entry's argument: none, `local` or `host` the
// local review (`host` on the host's own code review), `ci` the CI review,
// `local+ci` both in either order, `ci?` marking the CI review optional.
// False for any other argument.
func ReviewBy(arg string) (By, bool) {
	switch strings.ToLower(arg) {
	case "", "local", "host":
		return By{Local: true}, true
	case "ci":
		return By{CI: true}, true
	case "ci?":
		return By{CI: true, CIOptional: true}, true
	case "local+ci", "ci+local":
		return By{Local: true, CI: true}, true
	case "local+ci?", "ci?+local":
		return By{Local: true, CI: true, CIOptional: true}, true
	}

	return By{}, false
}

// Settle decides an optional CI review: it runs when a remote reviewer is
// declared and a pr or push comes before it, and is dropped otherwise,
// with the reason. A required one comes back as it is.
func (b By) Settle(remote, published bool) (By, string) {
	if !b.CIOptional {
		return b, ""
	}

	b.CIOptional = false

	switch {
	case !remote:
		b.CI = false

		return b, "no remote reviewer declared"
	case !published:
		b.CI = false

		return b, "no pr or push before it"
	}

	return b, ""
}

// Arg is the argument that runs b: local, ci or local+ci, a `?` kept;
// "" when b runs nothing.
func (b By) Arg() string {
	ci := "ci"
	if b.CIOptional {
		ci = "ci?"
	}

	switch {
	case b.Local && b.CI:
		return "local+" + ci
	case b.CI:
		return ci
	case b.Local:
		return "local"
	}

	return ""
}

// ReservedFlowName is the one name no flow may take: `flow next` is a command.
const ReservedFlowName = "next"

var (
	flowNameRE  = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	stepNameRE  = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	labelNameRE = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
)

// checkFlowName reports why a flow cannot take the name.
func checkFlowName(name string) []string { return flowLines(name, flowNameMistakes(name)) }

const fieldName = "name"

// flowNameMistakes is why a flow cannot take the name.
func flowNameMistakes(name string) MistakesError {
	var bad MistakesError

	wrong := func(format string, args ...any) {
		bad = append(bad, Mistake{Step: -1, Field: fieldName, Text: fmt.Sprintf(format, args...)})
	}

	if !flowNameRE.MatchString(name) {
		wrong("%q is not a lowercase name", name)
	}

	// `flow next` is a command, so `flow next` could never list this flow
	if name == ReservedFlowName {
		wrong("%q is reserved for the `flow next` command; name the flow otherwise", name)
	}

	// `hotfix-2: text` typed to a skill reads as the task hotfix-2
	if taskid.IsWord(name) {
		wrong("%q has the shape of a task id, so a skill would read it as a task; name the flow otherwise", name)
	}

	return bad
}

// flowLine is a flow's mistake as the check of a file words it.
func flowLine(name string, m Mistake) string {
	if m.Field == fieldName {
		return "flows: " + m.Text
	}

	return "flows." + name + ": " + m.Text
}

func flowLines(name string, bad MistakesError) []string {
	var out []string
	for _, m := range bad {
		out = append(out, flowLine(name, m))
	}

	return out
}

// checkFlow is flowMistakes as the check of a file words them.
func checkFlow(name string, written []string, localOnly bool, others ...string) []string {
	return flowLines(name, flowMistakes(name, written, localOnly, others...))
}

// flowMistakes reports what is wrong with one flow. Step names are not checked
// against a vocabulary: a project-defined step is any overlay's name. others
// is every step the declared flows name, which no label may take. A
// localOnly flow's finish may follow a commit, since it lands the branch here.
func flowMistakes(name string, written []string, localOnly bool, others ...string) MistakesError {
	bad := flowNameMistakes(name)

	if len(written) == 0 {
		return append(bad, Mistake{Step: -1, Text: "no entries"})
	}

	parsed := flow.Of(written)
	bad = append(bad, checkLabels(written, parsed, others)...)

	for i, entry := range parsed {
		// the written text, since a parsed `review:` has lost its colon
		e, _ := flow.CutLabel(written[i])
		step, arg := entry.Step, entry.Arg
		colon := strings.Contains(e, ":")

		wrong := func(format string, args ...any) {
			bad = append(bad, Mistake{Step: i, Text: fmt.Sprintf(format, args...)})
		}

		switch {
		case !stepNameRE.MatchString(step):
			wrong("%q is not a step name", e)
		case colon && arg == "":
			wrong("%q has a colon and no argument", e)
		case step == "review" && !validBy(arg):
			wrong("%q names no reviewer; write review:local, review:host, "+
				"review:ci, review:local+ci, review:ci? or review:local+ci?", e)
		case step == "catchup":
			wrong("catchup is never an entry: ship catches up before implement, " +
				"pr and a change judge; the catchup key picks merge, rebase or off")
		case stands(step, StandsFirst) && i > 0:
			wrong("%s comes first, since ship runs only the entries after it; "+
				"stale_after judges a task before planning it", step)
		case step == finishStep && arg != "":
			wrong("%q: finish takes no argument", e)
		case stands(step, StandsLast) && i < len(parsed)-1:
			wrong("%s comes last, since the daemon runs it once ship is done", step)
		case step == finishStep && !slices.ContainsFunc(parsed[:i], func(e flow.Entry) bool {
			return e.Step == "pr" || localOnly && e.Step == "commit"
		}):
			wrong("finish merges an open PR, so a pr entry comes before it")
		case step == "judge" && !parsed.Plans() && parsed.JudgeKind(i) == "plan":
			wrong("a judge before implement judges the plan, and the flow writes none; lead with plan")
		}
	}

	return bad
}

// checkLabels reports a label that is not lower kebab-case, repeats in its
// flow, or names a step.
func checkLabels(written []string, parsed flow.Flow, others []string) MistakesError {
	var bad MistakesError

	seen := map[string]bool{}

	for i := range written {
		label, entry := parsed[i].Label, strings.TrimSpace(written[i])

		wrong := func(format string, args ...any) {
			bad = append(bad, Mistake{Step: i, Field: "label", Text: fmt.Sprintf(format, args...)})
		}

		switch {
		case label == "" && strings.ContainsAny(entry, "[]"):
			wrong("%q: a label is a name in brackets after the entry, as pr[pr-polish]", entry)
		case label == "":
			continue
		case !labelNameRE.MatchString(label):
			wrong("%q: label %q is not lower kebab-case", entry, label)
		case slices.Contains(flow.GenericSteps, label) || slices.Contains(others, label):
			wrong("%q: label %q is a step's name, so status would show a step that did not run", entry, label)
		case seen[label]:
			wrong("label %q names two entries", label)
		}

		seen[label] = true
	}

	return bad
}

// FlowSteps is every step the flows name, their labels cut.
func FlowSteps[F ~[]string](flows map[string]F) []string {
	var steps []string

	for _, f := range flows {
		for _, e := range f {
			if step := flow.Parse(e).Step; !slices.Contains(steps, step) {
				steps = append(steps, step)
			}
		}
	}

	return steps
}

func validBy(arg string) bool {
	_, ok := ReviewBy(arg)

	return ok
}

// checkRemoteReview warns about a required CI review that cannot run: no
// remote reviewer, or no pr or push before it. An optional one (`ci?`)
// never warns: dropping it is what `?` asks for.
func (e *Effective) checkRemoteReview() {
	for _, name := range e.FlowNames() {
		f := e.Flows[name]

		for i, entry := range f {
			if by, _ := ReviewBy(entry.Arg); entry.Step != "review" || !by.CI || by.CIOptional {
				continue
			}

			switch {
			case !e.Review.Remote():
				e.problem(false, "flows.%s: %s reads a CI review, and Review declares no remote reviewer; "+
					"write ci? to run it only where one is", name, entry.String())
			case !f.PublishedBefore(i):
				e.problem(false, "flows.%s: %s reads a CI review on the PR, and no pr or push comes before it",
					name, entry.String())
			}

			break
		}
	}
}

// FlowNames is every declared flow, default first, then by name.
func (e *Effective) FlowNames() []string {
	names := slices.Sorted(maps.Keys(e.Flows))
	if i := slices.Index(names, "default"); i > 0 {
		names = append([]string{"default"}, slices.Delete(names, i, i+1)...)
	}

	return names
}

// Flow is the named flow, in any case, and whether it is declared.
func (e *Effective) Flow(name string) (flow.Flow, bool) {
	for declared, f := range e.Flows {
		if strings.EqualFold(declared, name) {
			return f, true
		}
	}

	return nil, false
}

func flowsShown(flows map[string]flow.Flow, names []string) string {
	shown := make([]string, 0, len(names))
	for _, name := range names {
		shown = append(shown, name+": "+strings.Join(flows[name].Written(), " "))
	}

	return strings.Join(shown, "; ")
}

// resolveFlows settles flows and flow_by_area: the frontmatter's flows,
// else the default.
func (e *Effective) resolveFlows(fm *layered) {
	if fm.Flows == nil {
		e.Flows = map[string]flow.Flow{"default": flow.Of(strings.Fields(DefaultFlow))}
		e.Facts = append(e.Facts, Fact{Key: "flows", Value: "default: " + DefaultFlow, Origin: OriginOf(OriginDefault)})
	} else {
		e.Flows = map[string]flow.Flow{}

		for name, f := range fm.Flows {
			e.Flows[name] = flow.Of(f)
		}

		// start and drive run default unasked, so a project naming only
		// other flows still has one
		if _, ok := e.Flows["default"]; !ok {
			e.Flows["default"] = flow.Of(strings.Fields(DefaultFlow))
		}

		e.Facts = append(e.Facts, Fact{
			Key: "flows", Value: flowsShown(e.Flows, e.FlowNames()),
			Origin: DeclaredFrontmatter(fm.origin["flows"]),
		})
	}

	e.FlowByArea = fm.FlowByArea

	e.checkRemoteReview()

	if e.FlowByArea != nil {
		e.Facts = append(e.Facts, Fact{
			Key:    "flow_by_area",
			Value:  mapShown(e.FlowByArea),
			Origin: DeclaredFrontmatter(fm.origin["flow_by_area"]),
		})

		for _, area := range slices.Sorted(maps.Keys(e.FlowByArea)) {
			if _, ok := e.Flows[e.FlowByArea[area]]; !ok {
				e.problem(true, "project.md frontmatter: flow_by_area: %q maps to %q, which names no flow",
					area, e.FlowByArea[area])
			}
		}
	}

	e.resolveUntracked(fm)
}

// resolveUntracked settles the flows that need no tracker task. Each names
// a declared flow, and none is a flow flow_by_area can pick, because that
// map lets the task's area choose, and only the user may skip the tracker.
func (e *Effective) resolveUntracked(fm *layered) {
	if fm.Untracked == nil {
		return
	}

	for _, name := range fm.Untracked {
		name = strings.ToLower(strings.TrimSpace(name))

		if _, ok := e.Flows[name]; !ok {
			e.problem(true, "project.md frontmatter: untracked: %q names no flow", name)

			continue
		}

		for _, area := range slices.Sorted(maps.Keys(e.FlowByArea)) {
			if e.FlowByArea[area] == name {
				e.problem(true, "project.md frontmatter: untracked: %q is the flow flow_by_area gives %q, "+
					"and a flow an area picks cannot skip the tracker", name, area)
			}
		}

		if !slices.Contains(e.Untracked, name) {
			e.Untracked = append(e.Untracked, name)
		}
	}

	e.Facts = append(e.Facts, Fact{
		Key: "untracked", Value: strings.Join(e.Untracked, ", "),
		Origin: DeclaredFrontmatter(fm.origin["untracked"]),
	})
}

// UntrackedFlow reports a flow that needs no tracker task, "" being default.
func (e *Effective) UntrackedFlow(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		name = "default"
	}

	return slices.Contains(e.Untracked, name)
}

// CheckEdition adds an error for each skill ed cut that a flow needs: an
// entry naming it, or ship, which every flow runs through. The daemon never
// prompts a skill the edition's plugin lacks, so such a flow cannot run.
func (e *Effective) CheckEdition(ed edition.Edition) {
	if len(ed.CutSkills()) == 0 {
		return
	}

	for _, name := range e.FlowNames() {
		steps := []string{"ship"}
		for _, entry := range e.Flows[name] {
			steps = append(steps, entry.Step)
		}

		var seen []string

		for _, step := range steps {
			if !ed.CutsSkill(step) || slices.Contains(seen, step) {
				continue
			}

			seen = append(seen, step)
			e.problem(true, "flows.%s: %s is a skill the %s edition cuts; remove it from the flow, "+
				"or install an edition that keeps it", name, step, ed.Name())
		}
	}
}
