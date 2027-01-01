package workbook

// The steps that take a plan to verified code and out to a PR or a branch.

const (
	sImplement = "steps/implement.md"
	sCatchup   = "steps/catchup.md"
	sCI        = "steps/ci.md"
	sCleanup   = "steps/cleanup.md"
	sCommit    = "steps/commit.md"
	sPush      = "steps/push.md"
	sPR        = "steps/pr.md"
	sHandoff   = "steps/handoff.md"
	sDemo      = "steps/demo.md"
	sDeploy    = "steps/deploy.md"
)

func init() {
	step("implement", "from a plan to verified code", implementStep)
	step("catchup", "the branch brought up to date with its base", catchupStep)
	step("ci", "a red CI run triaged: one fix, one rerun, or an ask", ciStep)
	step("cleanup", "comments, prose and leftovers tightened, scope proved", cleanupStep)
	step("commit", "verified code committed locally, nothing pushed", commitStep)
	step("push", "verified code committed and pushed with no PR", pushStep)
	step("pr", "verified code to an open PR, opened or refreshed", prStep)
	step("handoff", "what the change leaves for whoever ships it", handoffStep)
	step("demo", "what a change does, shown or handed over", demoStep)
	step("deploy", "shipped code to a running environment", deployStep)
}

func implementStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Read the plan; a bundle planned member by member prints every plan in order, built in that order with one hand-off.",
			Run:  []Line{line(cli("plan", "read").A(id(a)))},
		},
		lessonsAction(),
	}

	if a.Kind == KindSpike {
		out = append(out, Action{
			Text: "Save the spike report, the report on stdin; it prints the path. The experiment code stays uncommitted.",
			Run:  []Line{line(cli("spike", "save").A(id(a)))},
		})
	}

	out = append(out, verifyAction(f))

	// a spike's report holds what it did, so it records no addition
	if a.Kind != KindSpike {
		out = append(out, additionAction(a, "<implement|user>",
			"verify is green and the work went beyond the plan's stages, by your own call or at the user's request"),
			Action{
				Text: "Set the task's size again. A line that says the size stays is a normal end.",
				When: "the work turned out clearly bigger or smaller than the size the task has",
				Run:  []Line{sizeLine(a, "implement")},
			})
	}

	return append(out, failAction("ship"))
}

func catchupStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "With no merge or rebase in progress, a dirty tree stops the run: name the dirty files and touch nothing. Never stash.",
			Run:  []Line{line(shell("git status --porcelain"))},
		},
		{
			Text: "Find the base and the method; it fetches origin and prints branch, base, sha, found, how, method, why, mark and code.",
			Run:  []Line{line(cli("pr", "catchup"))},
		},
		{
			Text: "Integrate by the method line: merge goes through the binary, which adds the trailers; rebase and onto rewrite the branch.",
			Run: []Line{
				line(cli("commit").F("step", "catchup").F("merge", "<base>").F("m", `"<subject>"`)),
				line(shell("git rebase <base>")),
				line(shell("git rebase --onto <base> <upstream>")),
			},
		},
		{
			Text: "A settled merge conflict commits through the binary, never merge --continue; a rebase continues once per conflicting commit.",
			When: "the integration conflicted and every file is settled",
			Run: []Line{
				commitLine("catchup"),
				line(shell("git rebase --continue")),
			},
		},
		{
			Text: "A hunk settled by taking one side is a decision on the task.",
			When: "a conflict was settled by one side or a named reconciliation",
			Run: []Line{line(cli("lore", "add").A("decision").F("change", "<change>").F("anchor", "<path:line[-end]>").
				F("chosen", "<the side>").
				F("rejected", "'<the other side>: <why>'").F("m", `"catchup: <path> - <the intent both sides had>"`))},
		},
		verifyAction(f),
		{
			Text: "Once verify is green, clear the marks: unset each of f10-landed and f10-base-moved that is set, " +
				"then set f10-base-tip to the sha row when found is f10-after-branch, else unset it. " +
				"Then write the end signal, all before the report.",
			Run: []Line{
				then(
					shell("git config --unset branch.<branch>.f10-landed"),
					shell("git config --unset branch.<branch>.f10-base-moved"),
				),
				line(shell("git config branch.<branch>.f10-base-tip <sha>")),
				line(shell("git config --unset branch.<branch>.f10-base-tip")),
				line(state("done", "catchup")),
			},
		},
		{
			Text: "With a merge or rebase already in progress on entry, unset a mark only when the operation's other side " +
				"is the base it names (f10-landed: the default branch's tip; f10-base-moved: its sha or a commit holding it). " +
				"Any other mark stays set, because the daemon reads a cleared mark as that base brought in.",
			When: "a merge or rebase was already in progress on entry",
		},
		{
			Text: "As ship's guard: read the base with --guard; a conflict marks the branch through the command, aborts, then fails with the guard's stop.",
			When: "ship runs catchup as its guard before implement, pr or a change judge",
			Run: []Line{
				line(cli("pr", "catchup").F("guard", "<implement|pr|judge>")),
				line(cli("pr", "catchup").F("mark", "'<the mark row's value>'")),
				then(badge("ship", "failed", entryLeaf(a, "<entry>")), state("stop", "guard")),
			},
			Replaces: at(sCatchup,
				"**Base and method** come from `f10 pr catchup --guard <entry>`"),
		},
	}

	// a driven catchup settles every conflict by the task's intent and never asks
	if !a.Driven {
		out = append(out, withWhen(askAction(
			a,
			"",
			"",
			"every genuinely ambiguous file together: what ours and theirs wanted, keep ours, keep theirs or a named reconciliation",
		),
			"both sides changed the same logic in incompatible ways"))
	}

	return out
}

func ciStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Read what the decision needs in one call.",
			Run:  []Line{line(cli("pr", "checks").F("triage", ""))},
		},
		{
			Text: "Bring the base in first when the branch is behind or conflicts, as the catchup guard before pr.",
			Run:  []Line{line(cli("pr", "catchup").F("guard", "pr"))},
		},
		{
			Text: "Read the first failed job's log, never a cancelled job's.",
			Run:  []Line{line(cli("pr", "checks").F("log", ""))},
		},
		{
			Text: "A fix records itself first, then commits with the ci step's trailers; a flake reruns once.",
			Run: []Line{
				line(cli("pr", "checks").F("record", "fix")),
				commitLine("ci"),
				line(cli("pr", "checks").F("rerun", "")),
			},
			Replaces: at(
				sCI,
				"a flake or the host's trouble: `f10 pr checks --rerun`, once",
			),
		},
		{
			Text: "Leaving it red is recorded, so no later read of this head asks again.",
			Run:  []Line{line(cli("pr", "checks").F("record", "left"))},
		},
	}

	out = append(out, ciAsk(a)...)

	return append(out, Action{
		Text: "Sent on its own, end with the signal.",
		When: "ci runs outside a ship run",
		Run:  []Line{line(state("done", "ci"))},
	})
}

// ciAsk is the triage's question. Inside a ship run it stops the entry's
// badge. Sent on its own it has no phase to stop, since ship is done, so
// the ask alone ends the turn and the done signal settles it.
func ciAsk(a Args) []Action {
	const what = "when the triage table says to"

	inShip := askAction(a, "ship", "ci", what)
	if !a.Driven || a.Entry != "" {
		return []Action{inShip}
	}

	return []Action{
		withWhen(inShip, "ci runs inside a ship run"),
		{
			Text: "Ask " + what + " as one driven ask: numbered questions, options in brackets with the default first; " +
				"no badge, because ship is done and the ask alone ends the turn; print the banner it prints, " +
				"verbatim, in a code fence, and end the turn. The answer needs no call: go on from the point it names, " +
				"and the signal below settles the ask.",
			When: "ci runs outside a ship run",
			Run:  []Line{line(state("ask", `"1. <question> [<default> | <other>]"`, `"<context>"`))},
		},
	}
}

func cleanupStep(f Facts, a Args) []Action {
	return []Action{
		{
			Text: "The scope with none given is the branch's change against its base, working tree and untracked files included.",
			Run: []Line{
				line(cli("pr", "diff").F("name-only", "")),
				line(shell("git ls-files --others --exclude-standard")),
			},
		},
		{
			Text: "Full pass: snapshot every file in scope before the first edit; every proof compares against it.",
			Run: []Line{
				line(
					shell(
						`SNAP=<scratchpad>/cleanup/snapshot; mkdir -p "$SNAP" && for f in <files>; do mkdir -p "$SNAP/$(dirname "$f")" && cp "$f" "$SNAP/$f"; done`,
					),
				),
			},
			Replaces: at(
				sCleanup,
				"Before the first edit, copy every file in scope into the scratchpad, keeping its relative path.",
			),
		},
		{
			Text: "Prove each target's scope with its check, and report its output.",
			Run: []Line{
				line(script("f10-cleanup-check.sh", "comments", `"$SNAP"`, "<changed files>")),
				line(script("f10-cleanup-check.sh", "literals", `"$SNAP"`, "<every changed file>")),
				line(script("f10-cleanup-check.sh", "prose", "<ref | --all>", "<files>")),
				line(cli("pr", "base").F("fork-point", "")),
			},
		},
		verifyAction(f),
	}
}

func commitStep(f Facts, a Args) []Action {
	return []Action{
		verifyAction(f),
		commitAction(stealthNote(f), "implement", "", transientTask(a)...),
		{
			Text: "Report the branch and each commit's sha; nothing is pushed.",
			Run:  []Line{line(cli("task", "report").A(id(a)).F("branch", "").F("commit", "<sha>"))},
		},
	}
}

func pushStep(f Facts, a Args) []Action {
	return []Action{
		{
			Text:     "Run only in a flow the user selected by name; a push reaches a shared branch with nobody reviewing it.",
			Replaces: at(sPush, "Run this step only in a flow the **user explicitly selected**"),
		},
		verifyAction(f),
		commitAction(stealthNote(f), "implement", "", transientTask(a)...),
		{
			Text: "Push to the branch the user intended, never forcing; a rejection leaves the commits local.",
			Run:  []Line{line(shell("git push origin <branch>"))},
		},
	}
}

func prStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "A branch this step creates for a task links back to it.",
			When: "this step creates the branch",
			Run:  []Line{line(shell("git config branch.<name>.f10-task " + id(a)))},
		},
		{
			Text: "Open or refresh: `no open PR` opens one, an open PR is refreshed, `no PR read` fails the step.",
			Run:  []Line{line(cli("pr", "view"))},
		},
		{
			Text: "Read the base the PR targets; a non-zero exit means the base is not on origin yet.",
			Run:  []Line{line(cli("pr", "base").F("origin", ""))},
		},
	}

	if a.Driven {
		out = append(out, Action{
			Text: "Driven, a base not on origin is a wait, not a failure.",
			When: "pr base --origin exits non-zero",
			Run: []Line{
				then(
					badge("ship", "blocked", "pr"),
					state("wait", "<base-id>"),
					state(
						"note",
						`"waiting on <base-id>: its branch is not on origin yet"`,
						`"rerun ship once <base-id> is pushed or finished; the daemon does it by itself"`,
					),
				),
			},
		})
	}

	// before the refresh, which agents reach in order: its edit refuses such text
	edited := askAction(a, "ship", "pr", "whether to keep or rewrite a title or body a person edited, keeping first,")
	edited.When = "a PR is open and pr view says text: edited by hand"
	edited.Text += " Keep leaves the title and body, and writes the state block with no --text."

	out = append(out,
		Action{
			Text: "Read the change's lore: its intent, its additions and its catchup decisions.",
			Run: []Line{
				line(cli("lore", "change").A(id(a))),
				line(cli("lore", "show").A("<change>").F("json", "")),
			},
		},
		Action{
			Text: "Bring the intent up to date: when it no longer describes what ships, supersede it. " +
				"Nothing to add writes nothing; a failure is one line in the report.",
			When: "the unit's header names this as the flow's last pr entry",
			Run: []Line{
				line(
					cli(
						"lore",
						"add",
					).A("intent").
						F("change", "<change>").
						F("supersedes", "<the standing intent's id>").
						F("m", `"<what the change does now, and why>"`),
				),
			},
		},
		Action{
			Text: "Opening: read the whole change, which the title names; a refresh reads it after its push.",
			When: "no open PR",
			Run:  []Line{line(cli("pr", "diff"))},
		},
		Action{
			Text: "Draft the title (with no id: the command adds the id and riders) and the body in a temp file outside the repo; " + stealthNote(
				f,
			) + ". The description of the change follows the intent, less what the additions section lists. After it comes the additions section " +
				"when the change's lore holds additions (the pr step, point 5), then ## Handoff, then ## Catchup from lore when it has entries, then the closing keyword lines.",
			Run: []Line{
				line(cli("task", "ref").A("<id>...").F("md", "")),
			},
		},
		commitAction(stealthNote(f), "implement", "the tree holds uncommitted work"),
		Action{
			Text: "Run the handoff procedure after the commit and before the push, and put its body under ## Handoff.",
			Run:  []Line{line(stepCall(a, "handoff"))},
		},
		Action{
			Text: "Open: push, then create; it prints the url, or an open PR's url instead of a second one.",
			When: "no open PR",
			Run: []Line{
				line(shell("git push -u origin <branch>")),
				line(cli("pr", "create").F("title", `"<title>"`).F("body-file", "<file>")),
			},
		},
		edited,
		Action{
			Text: "Refresh: push first, never forcing; rewrite the title and the body from scratch from the task, the plan, the intent, the additions and the diff, links fresh. Someone else's PR stops after the push. " +
				"The edit refuses a title or body a person changed: --over-edits writes over it, and only after a yes.",
			When: "a PR is open",
			Run: []Line{
				line(shell("git push")),
				line(cli("pr", "diff")),
				line(cli("task", "ref").A("<id>...").F("fresh", "").F("md", "")),
				line(cli("pr", "edit").F("title", `"<title>"`).F("body-file", "<file>")),
			},
		},
	)

	if f.Traces {
		out = append(out, Action{
			Text: "Write the hidden state block, which records the head the text covers: after opening, on the open PR with --text; " +
				"on a refresh, on the draft before the edit; after a keep answer, on the open PR with no --text, so the text still reads as edited. " +
				"After a skill wrote the body, --text takes --over-edits. A non-zero exit marks the run partial.",
			Run: []Line{
				line(cli("trace", "state").F("step", "pr").F("text", "")),
				line(cli("trace", "state").F("step", "pr").F("body-file", "<file>")),
				line(cli("trace", "state").F("step", "pr")),
			},
		})
	}

	return append(
		out,
		Action{
			Text: "Never merge. Report the branch, pr and handoff rows, and whether the PR was opened, refreshed or only pushed to. " +
				"On the flow's last pr entry, name each addition that is large and unrelated to the task and propose a task for it; never split the change.",
		},
		failAction("ship"),
	)
}

func handoffStep(f Facts, a Args) []Action {
	file := f.root("handoffs/" + id(a) + ".md")

	return []Action{
		{
			Text: "Gather the subject: branch, base and task; the key is the task id, else the branch with / as -.",
			Run: []Line{
				line(cli("pr", "view").A("[<subject>]")),
				line(shell("git rev-parse HEAD")),
			},
		},
		{
			Text:     "Reuse " + file + " when its head is this head, the tree is clean, and no findings or verdict changed since it was written.",
			Replaces: at(sHandoff, "Reuse `<storage root>/handoffs/<key>.md` when all of these hold"),
		},
		{
			Text: "Read the full diff, the findings under " + f.root(
				"reviews/"+id(a)+"/",
			) + ", and the verdicts newer than the merge base.",
			Run: []Line{
				line(cli("pr", "diff").A("[<subject>]")),
				line(shell("git merge-base <head> <base>")),
			},
		},
		{
			Text: "Write " + file + ": frontmatter task, head and written as plain key: value lines, then a ## heading per group with items.",
		},
	}
}

func demoStep(f Facts, a Args) []Action {
	dir := f.root("demo/" + id(a) + "/")

	return []Action{
		{
			Text: "Gather the change.",
			Run: []Line{
				line(cli("pr", "diff").A("[<subject>]")),
				line(cli("pr", "view").A("[<subject>]")),
			},
		},
		{
			Text: "Write the script to " + dir + "script.md, then open it beside this pane.",
			Run:  []Line{line(cli("demo", "script").A(id(a)))},
		},
		{
			Text: "Write the report to " + dir + "report.html in both modes: a static run's shots under their claims, " +
				"a hands-on run's script as a checklist, rewritten whenever script.md changes.",
		},
		{
			Text: "Link every task id in the report, then publish it where the project says and open it. " +
				"A published page writes its url to report.url, and a published-only run deletes report.html once the page is up.",
			Run: []Line{
				line(cli("refs", "link").A(dir + "report.html")),
				line(cli("demo", "open").A(id(a))),
			},
		},
	}
}

func deployStep(_ Facts, a Args) []Action {
	confirm := askAction(
		a,
		"ship",
		"deploy",
		"for the go-ahead right before deploying, unless project.md explicitly grants this target auto-deploy",
	)
	confirm.Replaces = append(confirm.Replaces, at(sDeploy, "Confirm with the user right before deploying")...)

	return []Action{
		confirm,
		{
			Text:     "Run the deploy overlay's commands, then verify the deploy as the project prescribes. There is no default deploy.",
			Replaces: at(sDeploy, "2. **Verify** the deploy as the project prescribes"),
		},
	}
}
