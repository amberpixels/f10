package workbook

import (
	"strings"
)

// sShip is ship's own text, whose mechanics the ship procedure carries.
const sShip = "skills/ship/SKILL.md"

// The skills: each one's badge calls, the steps it runs in order and its
// exit. A step's own commands are its step procedure, which the skill names.

func init() {
	skill("capture", "turn a description into a tracker task", stepsSkill("capture", "plan", "capture"))
	skill("plan", "fetch, investigate and plan a task, then stop", planSkill)
	skill(
		"debug",
		"a report traced to its cause, then a task and a plan",
		stepsSkill("capture", "plan", "debug", "capture", "fetch", "investigate", "plan"),
	)
	skill("ship", "take a task through the project's flow", shipSkill)
	skill("judge", "a verdict on an idea, task, plan or PR", stepsSkill("", "", "judge"))
	skill("review", "a blind local review into a findings file", stepsSkill("", "resolve", "review"))
	skill("resolve", "settle a review's findings", stepsSkill("", "", "resolve"))
	skill("cleanup", "tighten a change before review", stepsSkill("", "", "cleanup"))
	skill("catchup", "bring the branch up to date with its base", stepsSkill("", "", "catchup"))
	skill("ci", "triage a red CI run on the task's PR", stepsSkill("", "", "ci"))
	skill("handoff", "what a change leaves for whoever ships it", stepsSkill("", "", "handoff"))
	skill("demo", "see what a change does before merging it", stepsSkill("", "", "demo"))
	skill("explain", "explain a change or a concept to a peer", stepsSkill("", "", "explain"))
	skill("audit", "review what shipped over a window", stepsSkill("", "", "audit"))
	skill("brainstorm", "think an idea through before it becomes a task", stepsSkill("", "capture", "brainstorm"))
	skill("standup", "a status report since the last standup", standupSkill)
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

// stepsSkill runs the named steps in order under one phase badge. next is
// the skill the Exit offers, "" for none.
func stepsSkill(phase, next string, steps ...string) func(Facts, Args) []Action {
	return func(f Facts, a Args) []Action {
		var out []Action

		for _, s := range steps {
			act := Action{
				Text: "Run the " + s + " procedure.",
				Run:  []Line{line(cli("workbook").A(stepName(s)))},
			}

			if phase != "" && len(out) == 0 {
				act.Run[0] = then(badge(phase, "running"), cli("workbook").A(stepName(s)))
			}

			out = append(out, act)
		}

		return append(out, exitAction(f, a, next))
	}
}

// stepName is the name the workbook command takes for a step.
func stepName(s string) string {
	if _, clash := registry[KindSkill][s]; clash {
		return StepPrefix + s
	}

	return s
}

func exitAction(f Facts, a Args, next string) Action {
	if next == "" {
		return Action{Text: "Stop at the report."}
	}

	return Action{
		Text: "Stop at the report, and offer the next skill in one line: " + f.Edition.Skill(
			next,
		) + " " + id(
			a,
		) + ". A chained `&& /" + f.Edition.Prefix() + "...` runs instead of being offered.",
	}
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
		{Text: "Read the task.", Run: []Line{line(cli("workbook").A("fetch"))}},
		{
			Text: "Investigate it (stale first under stale_after, debug for a bug).",
			Run:  []Line{line(cli("workbook").A("investigate"))},
		},
		{Text: "Write the plan.", Run: []Line{line(cli("workbook").A(stepName("plan")))}},
	}

	if !a.Driven {
		out = append(out, Action{
			Text:     "Offer to fill the plan's open gaps in one AskUserQuestion, a question per gap.",
			Replaces: at(cGaps, "**Filling** is one `AskUserQuestion`, a question per open gap"),
		})
	} else {
		out = append(out, Action{
			Text:     "Driven: every gap stays on its default and the report lists it.",
			Replaces: at(cGaps, "A driven run never offers it: each gap stays on its default"),
		})
	}

	return append(out, exitAction(f, a, "ship"))
}

func shipSkill(f Facts, a Args) []Action {
	name := a.Flow
	if name == "" {
		name = "default"
	}

	flowCmd := cli("flow").A(name)
	if a.Pace != "" {
		flowCmd = flowCmd.F("pace", a.Pace)
	}

	entries := "the entries it prints"
	if fl, ok := f.Flows[name]; ok && len(fl) > 0 {
		entries = strings.Join(fl.Written(), " ")
	}

	out := []Action{
		{
			Text: "Reuse a saved plan, never asking: " + f.root(
				"plans/"+id(a)+".md",
			) + ". Missing: run the plan skill's steps first.",
			Run:      []Line{then(badge("plan", "prior"), cli("plan", "read").A(id(a)))},
			Replaces: at(sShip, "A plan from an earlier run (plan file, or reuse) adds `f10-state.sh set plan prior`."),
		},
		{
			Text:     "Resolve the flow under the run's pace and run its entries in its order (declared: " + entries + "). A skipped entry does not run; a trailing finish is the daemon's.",
			Run:      []Line{line(flowCmd)},
			Replaces: at(sShip, "Once the flow is chosen, run `f10 flow <name> [--pace <name>]`."),
		},
		{
			Text: "Declare the pipeline once, every entry after plan, finish left out; quote an entry with a [label].",
			Run:  []Line{line(state("pipeline", "<entry>..."))},
			Replaces: at(
				sShip,
				"**Badge** (`conventions/report.md`): `f10-state.sh pipeline <entry>...` once the flow is selected",
			),
		},
		{
			Text: "Before each entry: its badge, the PR's checks once a pr entry ran (red runs the ci procedure first), " +
				"and the procedure of the entry's step, the entry cut at its `:` and `[` (review:local runs step:review). " +
				"A review entry then runs step:resolve.",
			Run: []Line{
				then(
					badge("ship", "running", "<entry>"),
					cli("pr", "checks").F("brief", ""),
					cli("workbook").A(StepPrefix+"<step>"),
				),
				line(cli("workbook").A(StepPrefix + "resolve")),
			},
			Replaces: at(sShip, "4. **Read the checks at each boundary** once the branch has an open PR"),
		},
		{
			Text: "The catchup guard before implement, each pr and a change judge on a clean tree: integrate only for merge, rebase or onto.",
			Run:  []Line{line(cli("pr", "catchup").F("guard", "<implement|pr|judge>"))},
			Replaces: at(sShip,
				"`f10 pr catchup --guard implement` prints `method: skip`",
				"the first and each refresh: `f10 pr catchup --guard pr` first"),
		},
		{
			Text: "Lore after the last entry: each decision the hand-off noted, then lessons (read the standing ones first). A failure is one line in the report.",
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
		{Text: "Run the standup procedure.", Run: []Line{line(cli("workbook").A(stepName("standup")))}},
		{
			Text: "Once delivered, mark the period reported.",
			Run:  []Line{line(cli("standup", "mark").F("since", "<since>"))},
		},
		exitAction(f, a, ""),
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
			Run:  []Line{line(cli("workbook").A("propose"))},
		},
		{
			Text: "Everything else goes to start verbatim; resuming a stopped batch is resume with any task of it.",
			Run: []Line{
				line(cli("start").A("<the arguments as typed>")),
				line(cli("resume").A("<task-id>")),
			},
		},
		exitAction(f, a, ""),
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
