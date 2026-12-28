package workbook

import (
	"maps"
	"slices"
	"strings"
)

// sShip is ship's own text, whose mechanics the ship procedure carries.
const sShip = "skills/ship/SKILL.md"

// The skills: each one's badge calls, the steps it runs in order and its
// exit. A step's own commands are its step procedure, which the skill names.

func init() {
	skill("capture", "turn a description into a tracker task", stepsSkill("capture", "capture"))
	skill("plan", "investigate and plan a task, then stop", planSkill)
	skill(
		"debug",
		"a report or a bug task traced to its cause, saved as a debug brief",
		stepsSkill("", "debug"),
	)
	skill("ship", "take a task through the project's flow", shipSkill)
	skill("judge", "a verdict on an idea, task, plan or PR", stepsSkill("", "judge"))
	skill("review", "a blind local review into a findings file", stepsSkill("", "review"))
	skill("resolve", "settle a review's findings", stepsSkill("", "resolve"))
	skill("cleanup", "tighten a change before review", stepsSkill("", "cleanup"))
	skill("catchup", "bring the branch up to date with its base", stepsSkill("", "catchup"))
	skill("ci", "triage a red CI run on the task's PR", stepsSkill("", "ci"))
	skill("handoff", "what a change leaves for whoever ships it", stepsSkill("", "handoff"))
	skill("demo", "see what a change does before merging it", stepsSkill("", "demo"))
	skill("explain", "explain a change or a concept to a peer", stepsSkill("", "explain"))
	skill("audit", "review what shipped over a window", stepsSkill("", "audit"))
	skill("brainstorm", "think an idea through before it becomes a task", stepsSkill("", "brainstorm"))
	skill("standup", "a status report since the last standup", standupSkill)
	skill("dashboard", "the Day proposed, saved and opened as a page", stepsSkill("", "dashboard"))
	skill("start", "start tasks, each in its own worktree and agent", startSkill)
	skill(
		"finish",
		"close a task: merge, archive, clean up",
		binarySkill(
			cli("finish").A("[<task-id>]"),
			at("skills/finish/SKILL.md", "Everything else goes to `f10 finish` verbatim."),
		),
	)
	skill(
		"status",
		"where a run is and what it waits on",
		binarySkill(
			cli("status").A("<task-id>").F("plain", ""),
			at("skills/status/SKILL.md", "1. Run `f10 status <task-id> --plain`."),
		),
	)
	skill(
		"board",
		"what changed today, or where every task stands",
		binarySkill(cli("board"), at("skills/board/SKILL.md", "Everything goes to `f10 board` verbatim:")),
	)
	skill(
		"read",
		"load a task into the session and stop",
		binarySkill(
			cli("task", "read").A("<arguments>"),
			at("skills/read/SKILL.md", "1. `f10 task read <arguments>` in one Bash call."),
		),
	)
	skill(
		"inbox",
		"the questions driven agents wait on, answered",
		binarySkill(cli("inbox", "list").F("json", ""), at("skills/inbox/SKILL.md", "1. Run `f10 inbox list --json`")),
	)
	skill(
		"resume",
		"hand the task in this pane back to the daemon",
		binarySkill(
			cli("resume"),
			at(
				"skills/resume/SKILL.md",
				"1. Run `f10 resume`, or `f10 resume --flow <flow>` with a word, in one Bash call.",
			),
		),
	)
}

// stepsSkill is a skill whose work is its own step, under one phase badge
// when phase is set. Its Exit offers what nexts holds for it.
func stepsSkill(phase, name string) func(Facts, Args) []Action {
	return func(f Facts, a Args) []Action {
		act := Action{
			Text: "Run the " + name + " procedure.",
			Run:  []Line{line(stepCall(a, stepName(name)))},
		}

		if phase != "" {
			act.Run[0] = then(badge(phase, "running"), stepCall(a, stepName(name)))
		}

		return []Action{act, exitAction(f, a, name)}
	}
}

// stepCall prints a step's procedure for the same run as the skill's own:
// without the task and --driven the step would be built for an undriven
// run, and its ask would open a dialog nobody sees.
func stepCall(a Args, name string) Part {
	c := cli("workbook").A(name)
	if a.Task != "" {
		c = c.F("task", a.Task)
	}

	if a.Driven {
		c = c.F("driven", "")
	}

	return c
}

// stepName is the name the workbook command takes for a step.
func stepName(s string) string {
	if _, clash := registry[KindSkill][s]; clash {
		return StepPrefix + s
	}

	return s
}

// A nextOffer is one skill an Exit offers, in the words of the skill's
// SKILL.md `Next:` line. Arg "<id>" is the task. Then chains a skill after.
// Step marks an offer the skill's step names rather than its Next: line.
type nextOffer struct {
	Skill, Arg, Then, When string
	Step                   bool
}

// nexts is what each skill's Exit offers, in its SKILL.md's `Next:` order,
// and a test holds the two together. Offers in a row with the same When are
// alternatives. An offer with no Skill names when none is offered.
var nexts = map[string][]nextOffer{
	"capture": {{Skill: "plan", Arg: "<id>"}},
	"plan":    {{Skill: "ship", Arg: "<id>"}},
	"review":  {{Skill: "resolve", Arg: "<id>"}},
	"cleanup": {{Skill: "review"}},
	"handoff": {{Skill: "finish", Arg: "<id>"}},
	"catchup": {{Skill: "ship", Arg: "<id>", When: "when the run came from ship's failure report"}},
	"brainstorm": {
		{Skill: "plan", Arg: "<id>", When: "once a shape is settled"},
		{Skill: "capture", Arg: "<id>", When: "when the task is a transient one"},
	},
	"judge": append(
		alternatives("on the idea's transient id after proceed on a raw idea", "plan", "capture"),
		nextOffer{Skill: "plan", When: "after rethink on a task"},
	),
	"resolve": {
		{Skill: "finish", Arg: "<id>", When: "when nothing is left to settle and a PR is open"},
		{Skill: "review", When: "only when the review step's Rounds calls for round two"},
	},
	"explain": {
		{Skill: "judge", When: "for a doubt about the shape"},
		{Skill: "review", When: "for a bug worth confirming"},
		{Skill: "demo", When: "for a thing worth seeing run"},
	},
	"audit": {
		{Skill: "start", Arg: "<task>", When: "for one task"},
		{Skill: "start", Arg: "<parent>", When: "once a parent and its subtasks exist"},
	},
	// the debug step's point 6 adds the raw report's line and the brief that holds no bug
	"debug": {
		{Skill: "plan", Arg: "<id>", When: "for a task, once its brief is saved"},
		{Skill: "capture", Arg: "<the brief's path>", Then: "plan", When: "for each brief of a raw report", Step: true},
		{When: "none after a `not a bug` brief", Step: true},
	},
}

func alternatives(when string, skills ...string) []nextOffer {
	out := make([]nextOffer, len(skills))
	for i, s := range skills {
		out[i] = nextOffer{Skill: s, Arg: "<id>", When: when}
	}

	return out
}

func exitAction(f Facts, a Args, skill string) Action {
	offers := nexts[skill]
	if len(offers) == 0 {
		return Action{Text: "Stop at the report."}
	}

	var groups []string

	for i := 0; i < len(offers); {
		var alts []string

		j := i
		for ; j < len(offers) && offers[j].When == offers[i].When; j++ {
			if o := offers[j]; o.Skill != "" {
				alts = append(alts, o.command(f, a))
			}
		}

		groups = append(groups, strings.TrimSpace(strings.Join(alts, " or ")+" "+offers[i].When))
		i = j
	}

	return Action{
		Text: "Stop at the report, and offer the next skill in one line: " + strings.Join(groups, "; ") +
			". A chained `&& /" + f.Edition.Prefix() + "...` runs instead of being offered.",
	}
}

func (o nextOffer) command(f Facts, a Args) string {
	c := f.Edition.Skill(o.Skill)

	switch o.Arg {
	case "":
	case "<id>":
		c += " " + id(a)
	default:
		c += " " + o.Arg
	}

	if o.Then != "" {
		c += " && " + f.Edition.Skill(o.Then)
	}

	return c
}

func planSkill(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "With no id given, take the branch's task, and say in one line which task and where from.",
			When: "no task id was given",
			Run:  []Line{line(cli("task", "current"))},
			Replaces: at("skills/plan/SKILL.md",
				"`f10 task current` prints an id (the branch's task): run it as a `<task-id>`."),
		},
		{
			Text: "A task taken from the branch gets its facts from the preamble run by hand, which prints them alone; follow its text.",
			When: "the preamble printed no task facts for the task",
			Run:  []Line{line(cli("preamble").A("--facts", "plan", "--", id(a)))},
		},
		{
			Text: "Investigate it, from the task and the task facts the preamble printed.",
			Run:  []Line{line(stepCall(a, "investigate"))},
		},
		{Text: "Write the plan.", Run: []Line{line(stepCall(a, stepName("plan")))}},
	}

	if !a.Driven {
		out = append(out, askAction(a, "plan", "", "whether to fill the plan's open gaps, a question per gap"))
	} else {
		out = append(out, Action{Text: "Driven: every gap stays on its default and the report lists it."})
	}

	return append(out, exitAction(f, a, "plan"))
}

func shipSkill(f Facts, a Args) []Action {
	name := a.Flow
	if name == "" {
		name = "default"
	}

	// The area-to-flow choice is the model's: the areas are plain words, and
	// a by-area flow starts before any plan names them.
	startName, byArea := name, ""
	if a.Flow == "" && len(f.FlowByArea) > 0 {
		startName = "<flow>"

		rows := make([]string, 0, len(f.FlowByArea))
		for _, area := range slices.Sorted(maps.Keys(f.FlowByArea)) {
			rows = append(rows, area+" -> "+f.FlowByArea[area])
		}

		byArea = " <flow> is the flow flow_by_area gives the task's area (" + strings.Join(rows, "; ") +
			"), else default; name the flow and the area in one line first."
	}

	start := cli("flow", "next").F("start", startName).F("task", id(a))
	if a.Pace != "" {
		start = start.F("pace", a.Pace)
	}

	next := cli("flow", "next")

	if a.Driven {
		start, next = start.F("driven", ""), next.F("driven", "")
	}

	entries := "the entries it prints"
	if fl, ok := f.Flows[name]; ok && len(fl) > 0 && byArea == "" {
		entries = strings.Join(fl.Written(), " ")
	}

	out := []Action{
		{
			Text: "Reuse a saved plan, never asking: " + f.root(
				"plans/"+id(a)+".md",
			) + ". Missing: run the investigate step on the task facts the preamble printed; the flow's first unit is the plan step.",
			Run: []Line{line(cli("plan", "read").A(id(a)))},
		},
		{
			Text: "Start the flow (declared: " + entries + "): it declares the badge's pipeline and prints the first unit, " +
				"its step, overlay and procedure. A daemon's resume steering adds --resume-at <entry> [--entry <n>]." + byArea,
			Run:      []Line{line(start)},
			Replaces: at(sShip, "- Start once the flow is chosen: `f10 flow next --start <flow> --task <id>`"),
		},
		{
			Text: "After each unit's work, ask for the next one until it prints `flow: done`. It moves the badge, reads the " +
				"checks once a pr entry ran and runs the catchup guard's check, and refuses to move on from a stopped ship.",
			Run:      []Line{line(next)},
			Replaces: at(sShip, "Do the unit's work as its text says, then run `f10 flow next`"),
		},
		{
			Text: "Lore after the last entry: each decision the hand-off noted, then lessons (read the standing ones first). " +
				"A flow with no pr entry brings the intent up to date here. A failure is one line in the report.",
			Run: []Line{
				line(cli("lore", "change").A(id(a))),
				line(cli("lore", "add").A("decision").F("change", "<change>").F("anchor", "<path:line[-end][#symbol]>").
					F("chosen", "<option>").F("rejected", "'option: reason'").F("m", "<why>")),
				line(cli("lore", "lessons").A("<path>")),
				line(
					cli(
						"lore",
						"add",
					).A("lesson").
						F("change", "<change>").
						F("anchor", "<path:line[-end][#symbol]>").
						F("m", "<text>"),
				),
			},
		},
	}

	if f.ReportBack {
		back := Action{
			Text: "Report back once the shipment left the machine (not after a flow ending at implement or commit): " +
				"one comment with the shipment rows and what changed, in a call of its own. Exit 3 is a normal end.",
			Run:      []Line{line(cli("task", "comment").A(id(a)).F("closed", ""))},
			Replaces: at(sShip, "2. `f10 task comment <id> --closed` with it on stdin, in a call of its own."),
		}

		if f.Shipped != "" {
			back.Run = append(back.Run, line(cli("task", "update").A(id(a)).F("status", f.Shipped)))
		}

		if closesOnMerge(f) {
			back.When = "the shipment is not a PR carrying the closing keyword, which links the issue by itself"
		}

		out = append(out, back)
	}

	out = append(out, Action{
		Text: "Close the phase, then the final report: the shipment rows, a checks row read once, review status, decisions and lessons lines.",
		Run:  []Line{then(badge("ship", "done"), cli("pr", "checks").F("brief", ""))},
	})

	return out
}

// closesOnMerge is a tracker on the host's issues, whose PR's closing keyword
// links the task and closes it on merge.
func closesOnMerge(f Facts) bool { return f.TrackerKind == "github" || f.TrackerKind == "gitlab" }

func standupSkill(f Facts, a Args) []Action {
	return []Action{
		{Text: "Run the standup procedure.", Run: []Line{line(stepCall(a, stepName("standup")))}},
		{
			Text: "Once delivered, mark the period reported.",
			Run:  []Line{line(cli("standup", "mark").F("since", "<since>"))},
		},
		exitAction(f, a, "standup"),
	}
}

func startSkill(f Facts, a Args) []Action {
	return []Action{
		{
			Text: "A description finds its tasks first.",
			When: "the argument is a description, not ids",
			Run:  []Line{line(cli("task", "search").A("<query>"))},
		},
		{
			Text: "--propose runs the propose procedure in this session and starts nothing.",
			When: "the argument has --propose",
			Run:  []Line{line(stepCall(a, "propose"))},
		},
		{
			Text: "Everything else goes to start verbatim; resuming a stopped batch is resume with any task of it.",
			Run: []Line{
				line(cli("start").A("<the arguments as typed>")),
				line(cli("resume").A("<task-id>")),
			},
		},
		exitAction(f, a, "start"),
	}
}

// binarySkill is a skill whose whole work is one command (modes/binary.md).
func binarySkill(p Part, replaces []Anchor) func(Facts, Args) []Action {
	return func(_ Facts, a Args) []Action {
		return []Action{
			{
				Text:     "Run it in one Bash call, the arguments as given, and print its output.",
				Run:      []Line{line(p)},
				Replaces: replaces,
			},
			{
				Text: "`flag provided but not defined` or an unknown command means an older binary shadows the plugin's: quote the version, point at doctor.",
				Run:  []Line{line(cli("doctor"))},
				Replaces: at(
					mBinary,
					"The error `flag provided but not defined`, or an unknown command, means an older `f10` earlier on `PATH` shadows the plugin's own.",
				),
			},
		}
	}
}
