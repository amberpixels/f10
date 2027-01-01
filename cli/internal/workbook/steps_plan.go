package workbook

// The steps that turn an idea or a task into a plan.

func init() {
	step("capture", "from a description to a task on the tracker", captureStep)
	step("capture-adapter", "create a task when task create cannot", captureAdapterStep)
	step("investigate", "what a fetched task needs, before it is planned", investigateStep)
	step("debug", "a report traced to its cause, then attributed", debugStep)
	step("judge", "a verdict on an idea, task, plan or change", judgeStep)
	step("plan", "the plan file, its history and its intent", planStep)
	step("brainstorm", "an idea thought through before it becomes a task", brainstormStep)
	step("propose", "the bundles and order for a set of tasks", proposeStep)
}

func captureStep(f Facts, a Args) []Action {
	props := func(c Part) Part {
		return c.F("kind", "<bug|refactor|spike>").F("priority", "<priority>").F("label", "<label>").
			F("assignee", "<assignee>").F("milestone", "<milestone>").F("set", "<key>=<value>").
			F("size", "<size>").F("size-by", "capture")
	}
	create := props(cli("task", "create"))

	out := []Action{
		refsAction(),
		{
			Text: "A transient id (`<prefix>-T<n>`): read it, and the plan saved under that id, then draft from them as below. Pipe the draft to task promote in place of task create: it creates the tracker task, renames the plan, verdicts and lore to the new id, and prints that id. A split promotes the transient to the parent, then creates each subtask with --parent. Promote takes one property flag, --assignee \"\", when the description asks for no one. So set the properties the draft settles on the new id in one update, each flag only when its value is settled, with --size always among them, so the update is never empty. An update the tracker refuses for the kind's label is run once more without --kind, and the report names the missing kind. A driver that refuses --milestone there has written the other properties: that is the milestone's drop, one line in the report. Neither is a failed step or a reason to promote or create again.",
			When: "the argument is a transient task's id",
			Run: []Line{
				line(cli("task", "read").A("<transient-id>")),
				line(cli("plan", "read").A("<transient-id>")),
				line(cli("task", "promote").A("<transient-id>")),
				line(props(cli("task", "update").A("<new-id>"))),
			},
		},
		{
			Text: "Create the task: the draft on stdin, `# <title>` first. A bug or a refactor gets --kind, a debug brief always --kind bug, a spike --kind spike only when the user calls it one. The command adds tracker.create's status, labels and assignee, so pass only defaults project.md states in prose, and --assignee \"\" when the description asks for no one. Pass --size with --size-by capture on every task, without --size-by for a size the user stated. Pass each other property flag only when the draft settles its value, and leave the rest out. It prints the new id.",
			Run:  []Line{line(create), line(cli("task", "open").A("<id>").F("link", ""))},
		},
		{
			Text: "A dropped --assignee and a --set a driver dropped are each retried on the created task, never by creating again. A dropped --milestone is not retried: the report names it in one line. A retry the tracker refuses is that property's drop, named in the report the same way, never a failed step.",
			When: "task create passed on a warning that --assignee was dropped, or on a driver's warning that a --set was dropped",
			Run: []Line{
				line(cli("task", "update").A("<id>").F("assignee", "<assignee>")),
				line(cli("task", "update").A("<id>").F("set", "<key>=<value>")),
			},
		},
		{
			Text: "A split: create the parent first, then each subtask with --parent and its own property flags, as on the create line above, then check the links; exit 3 from children means the parent gets a checklist of its subtasks.",
			When: "the description splits into pieces that ship on their own",
			Run: []Line{
				line(cli("task", "create").F("parent", "<parent>")),
				line(cli("task", "update").A("<id>").F("parent", "<parent>")),
				line(cli("task", "children").A("<parent>")),
			},
		},
		{
			Text: "A debug brief: once the task exists, move the brief to its id, then record what its Attribution section holds; a failure is one line in the report.",
			When: "the description is a debug brief's path",
			Run: []Line{
				line(cli("task", "brief").A("<new-id>").F("from", "<the brief's path>")),
				line(cli("task", "regression").A("<new-id>").F("commit", "<sha>").F("lines", "<path:start-end>").
					F("found-by", "<bisect|blame>").
					F("confidence", "<confirmed|likely|unclear>").F("repro", "<outcome's first word>").
					F("type", "<type>").F("qualifier", "<qualifier>").F("trigger", "<trigger>").
					F("question", `"<one line>"`).F("unreviewed", "<reason>")),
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
			Text: "Set the size of each task created, once it exists; without --size-by for a size the user stated. A size the tracker does not keep is one line in the report.",
			Run:  []Line{line(cli("task", "update").A("<id>").F("size", "<size>").F("size-by", "capture"))},
		},
		{
			Text: "Retitle the new task when config shows a tracker.title other than none; a failed retitle is reported, and the task is never created again.",
			Run:  []Line{line(cli("task", "retitle").A("<id>"))},
		},
	}
}

func investigateStep(f Facts, a Args) []Action {
	if a.Kind != KindBug && a.Kind != "" {
		return []Action{}
	}

	if !f.Debug {
		return []Action{
			{
				Text: "debug: off - trace the root cause from the code with no debug pass, and the brief says the pass was off.",
				When: "the kind is bug",
			},
		}
	}

	return []Action{
		{
			Text: "A bug the task facts name a debug brief for: read the brief, and check its file:line still reads as it says.",
			When: "the kind is bug and a debug brief is saved",
			Run:  []Line{line(cli("task", "brief").A(id(a)))},
		},
		{
			Text: "A bug with no debug brief goes to debug, with this skill chained after as it was typed. Run `" +
				f.Edition.Skill(
					"debug",
				) + " " + id(a) + " && <this skill as typed>` with the Skill tool, and follow nothing else here.",
			When: "you settled the kind as bug and no debug brief is saved",
		},
	}
}

func debugStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "A raw report opens the debug leaf in the capture phase. For a task the preamble read, it already opened the plan phase's.",
			When: "the input is a raw report",
			Run:  []Line{line(badge("capture", "running", "debug"))},
		},
	}

	if a.Driven {
		out = append(out, Action{
			Text: "Driven: a costly reproduction follows debug_costly=" + f.DebugCostly + "; a report with more than three problems, or a cause not confirmed, is one ask each.",
		})
	}

	return append(out,
		Action{
			Text: "Write the brief with Write, the main agent and never a subagent: a task's at the path this prints, a raw report's at " +
				f.root(
					"debug/<slug>.md",
				) + ". " + stealthNote(
				f,
			) + ".",
			Run: []Line{line(cli("task", "brief").A(id(a)))},
		},
		Action{
			Text: "Attribute, on a task, once the brief is on disk: record the commit that introduced the bug and the fault's pattern, for every outcome but not a bug. It writes the line it prints into the brief.",
			When: "the input is a task id",
			Run: []Line{line(cli("task", "regression").A(id(a)).F("commit", "<sha>").F("lines", "<path:start-end>").
				F("found-by", "<bisect|blame>").
				F("confidence", "<confirmed|likely|unclear>").F("repro", "<outcome's first word>").
				F("type", "<type>").F("qualifier", "<qualifier>").F("trigger", "<trigger>").
				F("question", `"<one line>"`).F("unreviewed", "<reason>"))},
		},
		Action{
			Text: "End with the command that goes on. A chained skill runs after a brief that names a bug. A task with no chain ends with `" +
				f.Edition.Skill(
					"plan",
				) + " " + id(
				a,
			) + "` offered. A raw report's brief goes to `" +
				f.Edition.Skill(
					"capture",
				) + " <the brief's path> && " + f.Edition.Skill(
				"plan",
			) + "`, run with the Skill tool.",
		},
	)
}

func judgeStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Gather the subject: a task and its plan, or a change's diff; on a plan or a change, the history of its files in the same message. " +
				"A PR's title, body and comments are read by the next action, never here.",
			Run: []Line{
				line(cli("task", "read").A(id(a))),
				line(cli("plan", "read").A(id(a))),
				line(cli("pr", "diff").A("[<PR>]")),
				line(cli("history").F("task", id(a)).A("<path>...")),
			},
		},
		{
			Text: "Write one line of your own that titles the diff, then read the PR with its comments, " +
				"and the change's intent and additions. In a ship run after pr, `no open PR` or `no PR read` fails the step.",
			When: "the subject is a change",
			Run: []Line{
				line(cli("pr", "view").F("comments", "").A("[<PR>]")),
				line(cli("lore", "change").A(id(a))),
				line(cli("lore", "show").A("<change>").F("json", "")),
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
		additionAction(a, "judge", "a ship run folded or built a change that adds behavior the task did not ask for"),
		{
			Text: "Ship, before pr: stop ends blocked with a note; a driven rethink is one ask.",
			When: "a judge entry in a ship run before pr, verdict stop",
			Run: []Line{then(
				badge("ship", "blocked", "judge"),
				state("note", `"stop: <the reason, one line>"`, `"<the smallest thing that would change the verdict>"`),
			)},
		},
		{
			Text: "Before planning, proceed: open the plan phase again, and a skill chained after this one runs.",
			When: "the task facts carry a `before planning:` line, verdict proceed",
			Run:  []Line{line(badge("plan", "running"))},
		},
		{
			Text: "Before planning, any other verdict stops the run blocked, driven or not, with no ask and no chained skill.",
			When: "the task facts carry a `before planning:` line, verdict not proceed",
			Run: []Line{
				then(
					badge("plan", "blocked", "judge"),
					state(
						"note",
						`"stale task: <verdict> - <reason>"`,
						`"<verdict file>; <the chained skill with anyway added> to go on, or close the task"`,
					),
				),
			},
		},
		withWhen(askAction(a, "ship", "judge",
			"the verdict's changes or objections, the judge's answer first and block the run among the options"),
			"a judge entry in a ship run whose verdict the judge step's route says to ask about"),
	}

	out = append(out, Action{
		Text: "Ship, after pr: correct the PR's wording, each line only for the text that is wrong: the intent, the title with no id, " +
			"the body with only the description's sentences changed; " + stealthNote(
			f,
		) + ". A failing lore add is one line in the report.",
		When: "a judge entry in a ship run after pr, verdict proceed or proceed with changes, on a PR whose mine: line says yes, " +
			"whose title, description or intent the change contradicts; " +
			"the title and body only where the PR adapter is the plain commands",
		Run: []Line{
			line(
				cli("lore", "add").A("intent").
					F("change", "<change>").
					F("supersedes", "<the standing intent's id>").
					F("m", `"<what the change does, and why>"`),
			),
			line(cli("pr", "edit").F("title", `"<title>"`)),
			line(cli("pr", "edit").F("body-file", "<file>")),
		},
	})

	if f.Traces {
		out = append(out, Action{
			Text: "Ship, after pr: leave the trace on the PR's head: the judge status, a comment, then the state block; " + stealthNote(
				f,
			) + ".",
			When: "a judge entry in a ship run after pr",
			Run: []Line{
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
		},
		{
			Text: "Set the task's size, each member's for a bundle. Skip it for a task whose size the code did not change. A line that says the size stays is a normal end.",
			When: "the task states no size, or the code showed a different one",
			Run:  []Line{sizeLine(a, "plan")},
		},
		{
			Text: "Report the task, whose block has the plan row; the hook closes the plan phase once the file is on disk.",
			Run:  []Line{line(cli("task", "report").A(id(a)))},
		},
	}
}

func brainstormStep(_ Facts, a Args) []Action {
	return []Action{
		{
			Text: "Before stating the settled shape, refresh every task it builds on or changes, since one may have finished.",
			Run:  []Line{line(cli("task", "ref").A("<id>..."))},
		},
		{
			Text: "Preview the task rewritten with the settled shape, on stdin; show the whole text it prints, then ask: " +
				"rewrite the task, post the shape as a comment, or keep it in chat. Exit 3: say this tracker takes no " +
				"rewrite, and offer the comment.",
			When: "a shape is settled and the run's task is on the tracker",
			Run:  []Line{line(cli("task", "rewrite").A(id(a)).F("preview", ""))},
		},
		{
			Text: "Write the text just shown, with the same stdin and the token the preview printed.",
			When: "the user chose to rewrite the task",
			Run:  []Line{line(cli("task", "rewrite").A(id(a)).F("approved", "<token>"))},
		},
		{
			Text: "Post the settled shape as a comment, on stdin.",
			When: "the task is a transient one, or the user chose the comment",
			Run:  []Line{line(cli("task", "comment").A(id(a)))},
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

// sizeLine sets the run's task's size as a skill judged it.
func sizeLine(a Args, by string) Line {
	return line(cli("task", "update").A(id(a)).F("size", "<small|medium|large|very-large>").F("size-by", by).
		F("size-why", `"<the reason, in a clause>"`))
}
