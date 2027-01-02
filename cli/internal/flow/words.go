package flow

import "slices"

// Words are one step as a person reads it: its name in a list, and what goes
// on while a run is at it.
type Words struct{ Name, Doing string }

// steps names every step f10 ships. A project's own step goes by its entry.
var steps = map[string]Words{
	"capture":   {"Write the task", "Writing the task"},
	"debug":     {"Debug", "Debugging"},
	"plan":      {"Plan", "Planning"},
	"implement": {"Build", "Building"},
	"review":    {"Review", "Reviewing"},
	"resolve":   {"Settle the findings", "Settling the findings"},
	"judge":     {"Judge", "Judging"},
	"cleanup":   {"Clean up", "Cleaning up"},
	"commit":    {"Commit", "Committing"},
	"push":      {"Push", "Pushing"},
	"pr":        {"Open the PR", "Opening the PR"},
	"ci":        {"Fix the checks", "Fixing the checks"},
	"catchup":   {"Catch up", "Catching up with the base"},
	"demo":      {"Demo", "Making the demo"},
	"handoff":   {"Handoff", "Writing the handoff"},
	"deploy":    {"Deploy", "Deploying"},
	"finish":    {"Finish", "Finishing"},
}

// WordsOf are an entry's words with no flow around it to read.
func WordsOf(e Entry) Words {
	if e.Label != "" {
		return Words{Name: e.Label, Doing: "At " + e.Label}
	}

	if w, ok := steps[e.Step]; ok {
		return w
	}

	return Words{Name: e.String(), Doing: "At " + e.String()}
}

// JudgeWords are a judge's, by what it judges: task, plan or change.
func JudgeWords(judged string) Words {
	return Words{Name: "Judge the " + judged, Doing: "Judging the " + judged}
}

// WordsAt are entry i's words. What stands before it decides what a judge
// judges, and whether a `pr` opens the request or updates it.
func (f Flow) WordsAt(i int) Words {
	e := f[i]

	switch {
	case e.Label != "":
	case e.Step == "judge":
		return JudgeWords(f.JudgeKind(i))
	case e.Step == "pr" && slices.ContainsFunc(f[:i], func(b Entry) bool { return b.Step == "pr" }):
		return Words{Name: "Update the PR", Doing: "Updating the PR"}
	}

	return WordsOf(e)
}
