package facts

import (
	"os"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/layout"
)

// Where a step has to stand.
const (
	StandsFirst = "first"
	StandsLast  = "last"
)

// A Step is a step a flow can have, in words, with what its argument can be.
type Step struct {
	Name, Label, About string
	Stands             string // StandsFirst, StandsLast or "" for anywhere the check lets it
	// Args are the arguments it takes. ArgLabel asks for one, "" for a step
	// that takes none.
	ArgLabel string
	Args     []Arg
	// Several lets it take more than one of Args, with commas between them,
	// and Example is an argument that is written out.
	Several bool
	Example string
	// Own is a step the project defines itself.
	Own bool
}

// An Arg is one argument of a step in words, "" being none.
type Arg struct {
	Word

	Value string
}

// steps are the generic steps a flow can have, in the order most flows have
// them.
var steps = []Step{
	{Name: "plan", Label: "Plan", Stands: StandsFirst, About: "Writes how the task will be built, before any code."},
	{Name: "judge", Label: "Judge", About: "Doubts the plan, or after the build the change itself, and corrects it."},
	{Name: "implement", Label: "Build", About: "Writes the code and runs the checks."},
	{
		Name: "cleanup", Label: "Clean up", About: "Cuts leftovers, long comments and unclear text.",
		ArgLabel: "What to clean", Several: true, Args: []Arg{
			{Value: "code", Label: "Code"}, {Value: "comments", Label: "Comments"}, {Value: "prose", Label: "Text"},
		},
	},
	{Name: "commit", Label: "Commit", About: "Commits the work here. Nothing leaves this computer."},
	{Name: "push", Label: "Push", About: "Pushes the branch, with no pull request."},
	{Name: "pr", Label: "Pull request", About: "Opens the pull request, or brings an open one up to date."},
	{
		Name: "review", Label: "Review", About: "Finds bugs, then settles each finding.",
		ArgLabel: "Who reviews", Args: []Arg{
			{Value: "", Label: "As the speed says", Line: "An agent here, where the speed names nobody"},
			{Value: "local", Label: "An agent here"},
			{Value: "host", Label: "The agent's own review", Line: "Such as the one Claude Code has"},
			{Value: "ci", Label: "The review on the pull request"},
			{Value: "local+ci", Label: "An agent here, and the review on the pull request"},
			{Value: "ci?", Label: "The review on the pull request, if the project has one"},
			{Value: "local+ci?", Label: "An agent here, and the review on the pull request if the project has one"},
		},
	},
	{Name: "demo", Label: "Demo", About: "Shows what the change does."},
	{Name: "handoff", Label: "Hand-off", About: "Writes what to run or set once it ships."},
	{
		Name: "deploy", Label: "Deploy", About: "Puts the change on a running environment.",
		ArgLabel: "Where to", Example: "staging",
	},
	{
		Name:   "finish",
		Label:  "Finish",
		Stands: StandsLast,
		About:  "Merges the pull request and cleans up after the task.",
	},
}

func stands(step, where string) bool {
	return slices.ContainsFunc(steps, func(s Step) bool { return s.Name == step && s.Stands == where })
}

// stepNamed is the step called name, one the project defines when it is no
// generic one.
func stepNamed(name string) Step {
	if i := slices.IndexFunc(steps, func(s Step) bool { return s.Name == name }); i >= 0 {
		return steps[i]
	}

	label := strings.ReplaceAll(name, "-", " ")
	if label != "" {
		label = strings.ToUpper(label[:1]) + label[1:]
	}

	return Step{Name: name, Label: label, About: "This project's own step.", Own: true}
}

// StepsFor are the steps a flow of the project can have: the generic ones
// its edition keeps, then its own, which its instruction files define or a
// flow names already.
func (e *Effective) StepsFor(layers []layout.Layer, ed edition.Edition) []Step {
	var out []Step

	for _, s := range steps {
		if !ed.CutsSkill(s.Name) {
			out = append(out, s)
		}
	}

	var own []string

	for _, layer := range layers {
		entries, _ := os.ReadDir(layer.Dir)
		for _, file := range entries {
			if name, ok := strings.CutSuffix(file.Name(), ".md"); ok && !file.IsDir() && name != "project" {
				own = append(own, name)
			}
		}
	}

	own = append(own, e.FlowSteps()...)
	slices.Sort(own)

	for _, name := range slices.Compact(own) {
		if !slices.Contains(flow.GenericSteps, name) && stepNameRE.MatchString(name) {
			out = append(out, stepNamed(name))
		}
	}

	return out
}

// An AgentKey is a key of the models map in words.
type AgentKey struct{ Name, Label, About string }

const noReach = "It has no effect yet, because this step runs on the model of the task's agent."

// AgentKeys are the keys of the models map that change something, the one
// for every step first, and then each of set that is none of them.
func AgentKeys(set []string) []AgentKey {
	keys := append([]string{AgentKeyDefault, ExplainStep}, SpawningSteps...)
	for _, key := range set {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}

	out := make([]AgentKey, len(keys))
	for i, key := range keys {
		out[i] = agentKeyWords(key)
	}

	return out
}

var reachWords = map[string]AgentKey{
	AgentKeyDefault: {Label: "Every step", About: "Planning and building run on this one."},
	ExplainStep:     {Label: "Explain", About: "The explains started on these pages."},
	"review":        {Label: "Review", About: "The agent that looks for bugs."},
	"judge":         {Label: "Judge", About: "The agent that doubts the plan."},
	"cleanup":       {Label: "Clean up", About: "The agent that checks the rules of the text."},
	"audit":         {Label: "Audit", About: "The agents that look over what shipped."},
}

func agentKeyWords(key string) AgentKey {
	step, kind, scoped := strings.Cut(key, ".")

	k, ok := reachWords[step]
	if !ok {
		k = AgentKey{Label: stepNamed(step).Label, About: noReach}
	}

	k.Name = key

	if scoped {
		k.Label += ", for a " + kind
	}

	return k
}
