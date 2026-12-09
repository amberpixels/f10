package workbook

// StepCarriers is each step to the skills whose built text includes it. A
// test holds it equal to the include fences under skills/.
var StepCarriers = map[string][]string{
	"audit":           {"audit"},
	"brainstorm":      {"brainstorm"},
	"capture":         {"audit", "capture", "debug", "plan", "ship"},
	"capture-adapter": {"audit", "capture", "debug", "plan", "ship"},
	"catchup":         {"catchup", "ci", "ship"},
	"ci":              {"ci", "ship"},
	"cleanup":         {"cleanup", "ship"},
	"commit":          {"ship"},
	"debug":           {"debug", "plan", "ship"},
	"demo":            {"demo", "ship"},
	"deploy":          {"ship"},
	"explain":         {"explain"},
	"fetch":           {"debug", "plan", "ship"},
	"handoff":         {"handoff", "ship"},
	"implement":       {"ship"},
	"investigate":     {"debug", "plan", "ship"},
	"judge":           {"debug", "judge", "plan", "ship"},
	"plan":            {"debug", "plan", "ship"},
	"pr":              {"ship"},
	"propose":         {"start"},
	"push":            {"ship"},
	"resolve":         {"resolve", "ship"},
	"review":          {"resolve", "review", "ship"},
	"review-ci":       {"resolve", "review", "ship"},
	"review-host":     {"resolve", "review", "ship"},
	"stale":           {"debug", "plan", "ship"},
	"standup":         {"standup"},
}

// The source files anchors point into, named once.
const (
	cContext = "conventions/context.md"
	cLatency = "conventions/latency.md"
	cFailure = "conventions/failure.md"
	cGaps    = "conventions/gaps.md"
	cReport  = "conventions/report.md"
	mDriven  = "modes/driven.md"
	mBinary  = "modes/binary.md"
	mHelp    = "modes/help.md"
	mDryRun  = "modes/dry-run.md"
)

func at(file string, quotes ...string) []Anchor {
	out := make([]Anchor, 0, len(quotes))
	for _, q := range quotes {
		out = append(out, Anchor{File: file, Quote: q})
	}

	return out
}

func anchors(groups ...[]Anchor) []Anchor {
	var out []Anchor
	for _, g := range groups {
		out = append(out, g...)
	}

	return out
}

// state is a badge or run-state call.
func state(args ...string) Part { return script("f10-state.sh", args...) }

// badge opens a phase, joined to the step's first real command by the caller.
func badge(phase, status string, leaf ...string) Part {
	return state(append([]string{"set", phase, status}, leaf...)...)
}

// commitLine is the commit with its trailers in one call: a failed trailers
// call stops the commit.
func commitLine(traces bool, stepFlag string, extra ...Flag) Line {
	tr := cli("trace", "trailers").F("step", stepFlag)
	tr.Flags = append(tr.Flags, extra...)

	if !traces {
		return line(shell(`git commit -m "<subject>" [-m "<body>"]`))
	}

	tr.Capture = "trailers"

	return and(tr, shell(`git commit -m "<subject>" [-m "<body>"] -m "$trailers"`))
}

// commitAction is conventions/context.md → Commits.
func commitAction(traces bool, stepFlag, when string, extra ...Flag) Action {
	return Action{
		Text: "Commit in the repo's style, small and conventional, with no AI attribution lines; the trailers and the commit go in one call.",
		When: when,
		Run:  []Line{commitLine(traces, stepFlag, extra...)},
		Replaces: at(cContext,
			"Small, conventional commits in the repo's style, with no AI attribution lines.",
			"**Trailers** and the commit go in one call:",
			"`--step` is `implement` for implemented code"),
	}
}

// verifyAction runs the declared verify, or settles it.
func verifyAction(f Facts) Action {
	if f.Verify != "" {
		return Action{
			Text:     "Run verify: " + f.Verify + ". Fix whatever you broke.",
			Replaces: at(cContext, "Run what it names, keeping the \"never run X\" rules."),
		}
	}

	return Action{
		Text: "Settle verify: the project declares no one-line verify. Run this and use the commands it names, or the repo's own; the report names the commands you chose.",
		Run:  []Line{line(cli("config").A("verify"))},
		Replaces: at(
			cContext,
			"A `judgment` or `absent` line is yours to settle, and the report names the commands you chose.",
		),
	}
}

// askAction is how a question travels: AskUserQuestion, or a driven ask.
func askAction(a Args, phase, leaf, what string) Action {
	if !a.Driven {
		return Action{Text: "Ask " + what + " in one AskUserQuestion, the default first and recommended."}
	}

	return Action{
		Text: "Ask " + what + " as one driven ask: numbered questions, options in brackets with the default first; stop blocked in the same call; print the banner it prints, verbatim, in a code fence, and end the turn.",
		Run: []Line{then(
			state("ask", `"1. <question> [<default> | <other>]"`, `"<context>"`),
			badge(phase, "blocked", leaf),
		)},
		Replaces: at(mDriven,
			"Run `f10-state.sh ask \"<questions>\" [\"<context>\"]`, each argument on one line.",
			"Append `; f10-state.sh set <phase> blocked [<leaf>]`.",
			"Print that banner verbatim as the final message"),
	}
}

// failAction is conventions/failure.md's badge before the report.
func failAction(phase string) Action {
	return Action{
		Text: "On a failure: mark the badge failed (partial when this run left commits, a PR or a deploy), note what failed and what unblocks it, then print the failure block and stop.",
		Run: []Line{then(
			badge(phase, "failed|partial", "<leaf>"),
			state("note", `"<what failed>"`, `"<next>"`),
		)},
		Replaces: at(cFailure,
			"**Mark the badge before the report**: `f10-state.sh set <phase> failed`.",
			"In the same call, `f10-state.sh note \"<what failed>\" \"<next>\"`."),
	}
}

// refsAction titles every task a text names before it leaves the machine.
func refsAction() Action {
	return Action{
		Text: "Name other tasks by title: one call gives every title and url; a closed one prints [closed], which stays out of the text.",
		Run:  []Line{line(cli("task", "ref").A("<id>...").F("md", ""))},
		Replaces: at(cContext,
			"**One `f10 task ref <id>... --md`** gives every title and url"),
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
		Replaces: at("steps/implement.md",
			"Run `f10 lore lessons <path>` once for each file the plan's stages name"),
	}
}
