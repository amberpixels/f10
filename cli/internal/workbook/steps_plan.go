package workbook

// The steps that turn an idea or a task into a plan.

const (
	sCapture = "steps/capture.md"
	sAdapter = "steps/capture-adapter.md"
	sFetch   = "steps/fetch.md"
	sStale   = "steps/stale.md"
	sInvest  = "steps/investigate.md"
	sDebug   = "steps/debug.md"
	sJudge   = "steps/judge.md"
	sPlan    = "steps/plan.md"
	sPropose = "steps/propose.md"
	sBrain   = "steps/brainstorm.md"
)

func init() {
	step("capture", "from a description to a task on the tracker", captureStep)
	step("capture-adapter", "create a task when task create cannot", captureAdapterStep)
	step("fetch", "read a task", fetchStep)
	step("stale", "judge an old task before it is planned", staleStep)
	step("investigate", "what a fetched task needs, before it is planned", investigateStep)
	step("debug", "a report traced to its cause, then attributed", debugStep)
	step("judge", "a verdict on an idea, task, plan or change", judgeStep)
	step("plan", "the plan file, its history and its intent", planStep)
	step("brainstorm", "an idea thought through before it becomes a task", brainstormStep)
	step("propose", "the bundles and order for a set of tasks", proposeStep)
}

func captureStep(f Facts, a Args) []Action {
	create := cli("task", "create").F("kind", "<bug|refactor|spike>").F("priority", "<priority>").
		F("label", "<label>").F("set", "<key>=<value>")

	out := []Action{
		refsAction(),
		{
			Text: "Create the task: the draft on stdin, `# <title>` first. A bug or a refactor gets --kind, a debug brief always --kind bug, a spike --kind spike only when the user calls it one. The command adds tracker.create's status and labels, so pass only defaults project.md states in prose. It prints the new id.",
			Run:  []Line{line(create), line(cli("task", "open").A("<id>").F("link", ""))},
		},
		{
			Text: "A dropped --set is retried on the created task, never by creating again.",
			When: "task create warned that a --set was dropped",
			Run:  []Line{line(cli("task", "update").A("<id>").F("set", "<key>=<value>"))},
		},
		{
			Text: "A split: create the parent first, then each subtask with --parent, then check the links; exit 3 from children means the parent gets a checklist of its subtasks.",
			When: "the description splits into pieces that ship on their own",
			Run: []Line{
				line(cli("task", "create").F("parent", "<parent>")),
				line(cli("task", "update").A("<id>").F("parent", "<parent>")),
				line(cli("task", "children").A("<parent>")),
			},
		},
		{
			Text: "Record a regression the user claimed, once the task exists; a failure is one line in the report.",
			When: "the description says it is a regression of another task",
			Run: []Line{
				line(cli("task", "regression").A("<new-id>").F("claimed", "<id>").F("text", `"<the phrase>"`)),
			},
		},
	}

	if !f.HostIssues {
		out = append(out, Action{
			Text: "Exit 3 from task create means nothing here creates tasks: follow the capture-adapter procedure.",
			When: "task create exits 3",
		})
	}

	return append(out, Action{
		Text: "Report the task's facts block (a split: the parent with its children). The hook records the task on the run.",
		Run: []Line{
			line(cli("task", "report").A(id(a))),
			line(cli("task", "report").F("children", "").A("<parent>")),
		},
		Replaces: at(
			sCapture,
		),
	})
}

func captureAdapterStep(f Facts, _ Args) []Action {
	create := "the project's create adapter"
	if f.CreateCmd != "" {
		create = f.CreateCmd
	}

	return []Action{
		{
			Text: "Create the task through " + create + ", the draft rendered for the tracker; an After: line is what task ref --md prints on a GFM tracker, else the bare id.",
			Run:  []Line{line(cli("task", "ref").A("<id>").F("md", ""))},
		},
		{
			Text: "Retitle the new task when config shows a tracker.title other than none; a failed retitle is reported, and the task is never created again.",
			Run:  []Line{line(cli("task", "retitle").A("<id>"))},
		},
	}
}

func fetchStep(f Facts, a Args) []Action {
	read := Action{
		Text: "Read the task, unless the skill's preamble already printed it; a bundle reads every member.",
		Run:  []Line{line(cli("task", "read").A(id(a)))},
	}

	if f.FetchCmd != "" {
		read.Text += " When it says it cannot read this tracker, read it with the fetch adapter: " + f.FetchCmd + "."
	}

	return []Action{
		read,
		{
			Text: "With no id given, take the branch's task.",
			When: "no task id was given",
			Run:  []Line{line(cli("task", "current"))},
		},
	}
}

func staleStep(f Facts, a Args) []Action {
	if !f.StaleAfter {
		return []Action{{Text: "stale_after is off in this project: there is nothing to check."}}
	}

	return []Action{
		{
			Text: "Check the task's age: fresh, undated or judged go on; needs judge runs the judge procedure on `task <id>` under the plan badge.",
			Run: []Line{
				line(cli("task", "stale").A(id(a)).F("created", "<date>")),
				then(badge("plan", "running", "judge"), cli("task", "read").A(id(a))),
			},
		},
		{
			Text: "Any verdict but proceed stops the run blocked, driven or not, with no ask.",
			When: "the judge did not say proceed",
			Run: []Line{
				then(
					badge("plan", "blocked", "judge"),
					state(
						"note",
						`"stale task: <verdict> - <reason>"`,
						`"<verdict file>; <the anyway command> to go on, or close the task"`,
					),
				),
			},
		},
	}
}

func investigateStep(f Facts, a Args) []Action {
	out := []Action{}

	if f.StaleAfter {
		out = append(
			out,
			Action{
				Text: "stale_after is set: run the stale procedure first.",
				Run:  []Line{line(cli("workbook").A("step:stale"))},
			},
		)
	}

	if a.Kind == KindBug || a.Kind == "" {
		debug := Action{
			Text: "A bug runs the debug procedure, then its attribution, under the plan badge's debug leaf.",
			When: "the kind is bug",
			Run:  []Line{then(badge("plan", "running", "debug"), cli("workbook").A("step:debug"))},
		}

		if !f.Debug {
			debug.Text = "debug: off - trace the root cause from the code with no debug pass, and the brief says the pass was off."
			debug.Run = nil
		}

		out = append(out, debug)
	}

	return out
}

func debugStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Open the debug leaf in the capture phase when debug runs on its own.",
			Run:  []Line{line(badge("capture", "running", "debug"))},
		},
	}

	if a.Driven {
		out = append(out, Action{
			Text: "Driven: a costly reproduction follows debug_costly=" + f.DebugCostly + "; a report with more than three problems, or a cause not confirmed, is one ask each.",
		})
	}

	return append(out, Action{
		Text: "Attribute: once a task id exists, record the commit that introduced the bug, for every outcome.",
		Run: []Line{line(cli("task", "regression").A(id(a)).F("commit", "<sha>").F("lines", "<path:start-end>").
			F("found-by", "<bisect|blame>").
			F("confidence", "<confirmed|likely|unclear>").F("repro", "<outcome's first word>"))},
	})
}

func judgeStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Gather the subject: a task and its plan, or a PR's diff and comments; on a plan or a change, the history of its files in the same message.",
			Run: []Line{
				line(cli("task", "read").A(id(a))),
				line(cli("plan", "read").A(id(a))),
				line(cli("pr", "diff").A("[<PR>]")),
				line(cli("pr", "view").F("comments", "").A("[<PR>]")),
				line(cli("history").F("task", id(a)).A("<path>...")),
			},
		},
		{
			Text: "Write the verdict file at " + f.root(
				"verdicts/"+id(a)+"/<n>.md",
			) + " (the next n), its header lines in order: task, subject, verdict, reason, run, blind, decision. It stays under the storage root.",
		},
		{
			Text: "With a task id, add the verdict to lore beside the file; a failure is one line in the report.",
			Run: []Line{and(
				cli("lore", "change").A(id(a)),
				cli("lore", "add").A("verdict").F("change", "<change>").F("outcome", "<verdict>").F("gate", "judge").
					F("commit", "<HEAD's sha>").F("judged", "<task|plan|change>").F("m", "<reason>"),
			)},
		},
		{
			Text: "Ship, before pr: stop ends blocked with a note; a driven rethink is one ask.",
			When: "a judge entry in a ship run before pr, verdict stop",
			Run: []Line{then(
				badge("ship", "blocked", "judge"),
				state("note", `"stop: <the reason, one line>"`, `"<the smallest thing that would change the verdict>"`),
			)},
		},
		withWhen(askAction(a, "ship", "judge",
			"the verdict's changes or objections, the judge's answer first and block the run among the options"),
			"a judge entry in a ship run whose verdict the judge step's route says to ask about"),
	}

	if f.Traces {
		out = append(out, Action{
			Text: "Ship, after pr: read the PR, then leave the trace on its head: the judge status, a comment, then the state block; " + stealthNote(
				f,
			) + ".",
			When: "a judge entry in a ship run after pr",
			Run: []Line{
				line(cli("pr", "view")),
				line(
					cli(
						"pr",
						"status",
					).F("name", "judge").
						F("state", "<success|failure>").
						F("sha", "<pushed sha>").
						F("m", "'<text>'"),
				),
				line(cli("pr", "comment")),
				line(cli("trace", "state").F("step", "judge")),
			},
		})
	}

	return out
}

func planStep(f Facts, a Args) []Action {
	plan := f.root("plans/" + id(a) + ".md")

	return []Action{
		{
			Text: "Once the stages are drafted, read the history of every file they name in one call, and revise the draft against it; a replan runs it again.",
			Run:  []Line{line(cli("history").F("task", id(a)).A("<path>..."))},
			Replaces: at(
				sPlan,
			),
		},
		{
			Text: "An existing plan is archived, never edited: move it to the next archive number, then write the new one with no read first.",
			When: "a plan file already exists",
			Run: []Line{
				line(
					shell(
						"mkdir -p " + f.root(
							"plans/archive/",
						) + " && mv " + plan + " " + f.root(
							"plans/archive/"+id(a)+".<N>.md",
						),
					),
				),
			},
		},
		{
			Text: "Write the plan to " + plan + ", the main agent and never a subagent. " + stealthNote(f) + ".",
		},
		{
			Text: "Record the intent once the file is on disk; a replan passes --supersedes with the standing intent's id. A failure is one line in the hand-off.",
			Run: []Line{
				line(cli("lore", "change").A(id(a))),
				line(cli("lore", "add").A("intent").F("change", "<change>").F("m", `"<what and why>"`)),
				line(cli("lore", "show").A("<change>").F("json", "")),
			},
		},
		{
			Text: "A plan that departs from a lesson or decision records its own decision once the file is on disk.",
			When: "the history names a lesson or decision the plan overrides",
			Run: []Line{
				line(cli("lore", "add").A("decision").F("change", "<change>").F("anchor", "<the entry's anchor>").
					F("chosen", "<the plan's approach>").
					F("rejected", "'<what the entry holds>: <why it no longer holds>'").F("m", `"<why>"`)),
			},
			Replaces: at(
				sPlan,
			),
		},
		{
			Text: "Report the task with its plan row; the hook closes the plan phase once the file is on disk.",
			Run:  []Line{line(cli("task", "report").A(id(a)).F("plan", plan))},
		},
	}
}

func brainstormStep(_ Facts, _ Args) []Action {
	return []Action{
		{
			Text: "Before stating the settled shape, refresh every task it builds on or changes, since one may have finished.",
			Run:  []Line{line(cli("task", "ref").A("<id>..."))},
			Replaces: at(
				sBrain,
			),
		},
	}
}

func proposeStep(_ Facts, _ Args) []Action {
	return []Action{
		{
			Text: "Read the tasks: a parent's open children, each task, and the plan of each that has one.",
			Run: []Line{
				line(cli("task", "children").A("<id>").F("json", "")),
				line(cli("task", "read").A("<id>")),
				line(cli("plan", "read").A("<id>")),
			},
		},
		{
			Text: "Write the facts file, then run the proposal with the ids as given; it prints the bundles, the order and the one command to run.",
			Run:  []Line{line(cli("start").A("<ids>").F("propose", "").F("facts", "<file>"))},
		},
	}
}
