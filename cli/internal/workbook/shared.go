package workbook

import (
	"strings"

	"github.com/amberpixels/f10/cli/internal/taskid"
)

// StepCarriers is each step to the skills whose built text includes it. A
// test holds it equal to the include fences under skills/.
var StepCarriers = map[string][]string{
	"audit":           {"audit"},
	"brainstorm":      {"brainstorm"},
	"capture":         {"audit", "capture"},
	"capture-adapter": {"audit", "capture"},
	"catchup":         {"catchup", "ci", "ship"},
	"ci":              {"ci", "ship"},
	"cleanup":         {"cleanup", "ship"},
	"commit":          {"ship"},
	"debug":           {"debug"},
	"demo":            {"demo", "ship"},
	"deploy":          {"ship"},
	"explain":         {"explain"},
	"handoff":         {"handoff", "ship"},
	"implement":       {"ship"},
	"investigate":     {"plan", "ship"},
	"judge":           {"judge", "ship"},
	"plan":            {"plan", "ship"},
	"pr":              {"ship"},
	"propose":         {"start"},
	"push":            {"ship"},
	"resolve":         {"resolve", "ship"},
	"review":          {"resolve", "review", "ship"},
	"review-ci":       {"resolve", "review", "ship"},
	"review-host":     {"resolve", "review", "ship"},
	"standup":         {"standup"},
	"now":             {"now", "standup"},
}

// The source files anchors point into, named once.
const (
	mBinary = "modes/binary.md"
)

func at(file string, quotes ...string) []Anchor {
	out := make([]Anchor, 0, len(quotes))
	for _, q := range quotes {
		out = append(out, Anchor{File: file, Quote: q})
	}

	return out
}

// state is a badge or run-state call: its verb, then the verb's arguments.
func state(verb string, args ...string) Part {
	return Part{Tool: ToolCLI, Path: []string{"state", verb}, Args: args}
}

// badge opens a phase, joined to the step's first real command by the caller.
func badge(phase, status string, leaf ...string) Part {
	return state("set", append([]string{phase, status}, leaf...)...)
}

// commitLine is the commit through the binary, which adds the trailers
// itself and commits nothing when it cannot read them.
func commitLine(stepFlag string, extra ...Flag) Line {
	c := cli("commit").F("step", stepFlag)
	c.Flags = append(c.Flags, extra...)

	// the subject's -m comes first: git takes the first paragraph as the subject
	return line(c.F("m", `"<subject>"`).F("m", `"[<body>]"`))
}

// transientTask names a transient task to f10 commit, because the trailers
// read the task from the branch, and an untracked chore commits on a branch
// whose name carries none. A tracker task's branch names it already.
func transientTask(a Args) []Flag {
	if taskid.IsTransient(a.Task) {
		return []Flag{{Name: "task", Value: a.Task}}
	}

	return nil
}

// commitAction commits through the binary, which adds the trailers (docs/concepts.md, Commits).
// note is the stealth rule, stealthNote's text, because a commit leaves the
// machine.
func commitAction(note, stepFlag, when string, extra ...Flag) Action {
	return Action{
		Text: "Commit in the repo's style, small and conventional, with no AI attribution lines; " +
			"the command adds the trailers. " + note + ".",
		When: when,
		Run:  []Line{commitLine(stepFlag, extra...)},
	}
}

// verifyAction runs the declared verify, or settles it.
func verifyAction(f Facts) Action {
	if f.VerifyScoped {
		return Action{
			Text: "Run verify: the project declares a list cut to the branch's diff. Read it right before verify runs, since the diff grows, and run the commands it names. Fix whatever you broke.",
			Run:  []Line{line(cli("config").A("verify"))},
		}
	}

	if f.Verify != "" {
		return Action{
			Text: "Run verify: " + f.Verify + ". Fix whatever you broke.",
		}
	}

	return Action{
		Text: "Settle verify: the project declares no one-line verify. Run this and use the commands it names, or the repo's own; the report names the commands you chose.",
		Run:  []Line{line(cli("config").A("verify"))},
	}
}

// askAction is how a question travels: AskUserQuestion, or a driven ask.
// Inside a ship run the stop and the answer name the flow entry, never the
// step, because a leaf that is no entry loses the place in the walk. With no
// phase, leaf is the part of the skill the answer goes on to.
func askAction(a Args, phase, leaf, what string) Action {
	if !a.Driven {
		return Action{Text: "Ask " + what + " in one AskUserQuestion, the default first and recommended."}
	}

	// a skill with no phase of its own has no badge to stop
	if phase == "" {
		return Action{
			Text: "Ask " + what + " as one driven ask: numbered questions, options in brackets with the default first; " +
				"print the banner it prints, verbatim, in a code fence, and end the turn. " +
				"When the answer arrives, the second line is the first call.",
			Run: []Line{
				line(state("ask", `"1. <question> [<default> | <other>]"`, `"<context>"`)),
				line(state("step", leaf)),
			},
		}
	}

	if phase == "ship" {
		leaf = entryLeaf(a, leaf)
	}

	var at []string
	if leaf != "" {
		at = []string{leaf}
	}

	return Action{
		Text: "Ask " + what + " as one driven ask: numbered questions, options in brackets with the default first; " +
			"stop blocked in the same call; print the banner it prints, verbatim, in a code fence, and end the turn. " +
			"When the answer arrives, the second line is the first call, with the same leaf.",
		Run: []Line{
			then(
				state("ask", `"1. <question> [<default> | <other>]"`, `"<context>"`),
				badge(phase, "blocked", at...),
			),
			line(badge(phase, "running", at...)),
		},
	}
}

// entryLeaf is the ship badge's leaf: the run's flow entry when the
// procedure is rendered for one, else fallback. A labelled entry is quoted,
// since zsh reads its bracket as a glob.
func entryLeaf(a Args, fallback string) string {
	if a.Entry == "" {
		return fallback
	}

	if strings.ContainsAny(a.Entry, "[]") {
		return "'" + a.Entry + "'"
	}

	return a.Entry
}

// withWhen sets the condition only the run can settle on an action.
func withWhen(act Action, when string) Action {
	act.When = when

	return act
}

// failAction is the failed or partial badge before the report (conventions/core.md).
func failAction(phase string) Action {
	return Action{
		Text: "On a failure: mark the badge failed (partial when this run left commits, a PR or a deploy), note what failed and what unblocks it, then print the failure block and stop.",
		Run: []Line{then(
			badge(phase, "failed|partial", "<leaf>"),
			state("note", `"<what failed>"`, `"<next>"`),
		)},
	}
}

// refsAction titles every task a text names before it leaves the machine.
func refsAction() Action {
	return Action{
		Text: "Name other tasks by title: one call gives every title and url; a closed one prints [closed], which stays out of the text.",
		Run:  []Line{line(cli("task", "ref").A("<id>...").F("md", ""))},
	}
}

// stealthNote is the rule for text that leaves the machine.
func stealthNote(f Facts) string {
	if f.Public {
		return "visibility is public: plans and .f10/ paths may be named"
	}

	return "stealth: never name f10, plans or .f10/ in anything that leaves the machine"
}

// lessonsAction reads the lessons before the first edit.
func lessonsAction() Action {
	return Action{
		Text: "Read the lessons for every file the plan names, all in one call, before the first edit.",
		Run:  []Line{line(cli("lore", "lessons").A("<path>"))},
	}
}

// additionAction records work beyond the task when it happens: origin is
// who a step's own additions come from, and when is the step's case.
func additionAction(a Args, origin, when string) Action {
	return Action{
		Text: "Record each addition (docs/lore.md): work that changes what the software does or exposes and that neither " +
			"the task nor the plan asked for, never a rename, a typo or a fix inside the planned work. " +
			"One or two lines on what was added and why, written now and not at the end of the run. " +
			"When the unit's header says the flow's last pr entry has run, also supersede the intent, " +
			"so it describes what ships. A failure is one line in the report.",
		When: when,
		Run: []Line{
			and(
				cli("lore", "change").A(id(a)),
				cli(
					"lore",
					"add",
				).A("addition").
					F("change", "<change>").
					F("origin", origin).
					F("m", `"<what was added, and why>"`),
			),
			line(cli("lore", "add").A("intent").F("change", "<change>").F("supersedes", "<the standing intent's id>").
				F("m", `"<what the change does now, and why>"`)),
		},
	}
}
