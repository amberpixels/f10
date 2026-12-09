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
			Text:     "Read the plan; a bundle planned member by member prints every plan in order, built in that order with one hand-off.",
			Run:      []Line{line(cli("plan", "read").A(id(a)))},
			Replaces: at(sImplement, "which `f10 plan read <lead>` prints in order"),
		},
		lessonsAction(),
	}

	if a.Kind == KindSpike {
		out = append(out, Action{
			Text:     "Save the spike report, the report on stdin; it prints the path. The experiment code stays uncommitted.",
			Run:      []Line{line(cli("spike", "save").A(id(a)))},
			Replaces: at(sImplement, "Save the **spike report** with `f10 spike save <TASK-ID>`"),
		})
	}

	return append(out, verifyAction(f), failAction("ship"))
}

func catchupStep(f Facts, a Args) []Action {
	merge := shell(`git merge --no-edit <base> -m "<subject>" -m "$trailers"`)
	if !f.Traces {
		merge = shell(`git merge --no-edit <base> -m "<subject>"`)
	}

	trailers := cli("trace", "trailers").F("step", "catchup")
	trailers.Capture = "trailers"

	mergeLine := line(merge)
	if f.Traces {
		mergeLine = and(trailers, merge)
	}

	return []Action{
		{
			Text: "With no merge or rebase in progress, a dirty tree stops the run: name the dirty files and touch nothing. Never stash.",
			Run:  []Line{line(shell("git status --porcelain"))},
		},
		{
			Text:     "Find the base and the method; it fetches origin and prints branch, base, sha, found, how, method, why, mark and code.",
			Run:      []Line{line(cli("pr", "catchup"))},
			Replaces: at(sCatchup, "2. **Find the base and the method** with `f10 pr catchup`."),
		},
		{
			Text: "Integrate by the method line: merge carries the trailers in one call; rebase and onto rewrite the branch.",
			Run: []Line{
				mergeLine,
				line(shell("git rebase <base>")),
				line(shell("git rebase --onto <base> <upstream>")),
			},
			Replaces: at(
				sCatchup,
				"- `merge`: in one call, `trailers=\"$(f10 trace trailers --step catchup)\" && git merge --no-edit <base>",
				"- `rebase`: `git rebase <base>`.",
				"- `onto`: `git rebase --onto <base> <upstream>`",
			),
		},
		{
			Text: "A settled merge conflict commits with the trailers, never merge --continue; a rebase continues once per conflicting commit.",
			When: "the integration conflicted and every file is settled",
			Run: []Line{
				commitLine(f.Traces, "catchup"),
				line(shell("git rebase --continue")),
			},
			Replaces: at(sCatchup, "Never use `git merge --continue`, because the commit must carry the trailers."),
		},
		{
			Text: "A hunk settled by taking one side is a decision on the task.",
			When: "a conflict was settled by one side or a named reconciliation",
			Run: []Line{line(cli("lore", "add").A("decision").F("change", "<change>").F("anchor", "<path:line[-end]>").
				F("chosen", "<the side>").
				F("rejected", "'<the other side>: <why>'").F("m", `"catchup: <path> - <the intent both sides had>"`))},
			Replaces: at(sCatchup, "Anchor it at the commit that now holds it: `f10 lore add decision"),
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
			Replaces: at(sCatchup,
				"To **clear the marks**, `git config --unset` each of",
				"Once verify is green, clear the marks, then run `f10-state.sh done catchup`, all before the report."),
		},
		{
			Text: "With a merge or rebase already in progress on entry, unset a mark only when the operation's other side " +
				"is the base it names (f10-landed: the default branch's tip; f10-base-moved: its sha or a commit holding it). " +
				"Any other mark stays set, because the daemon reads a cleared mark as that base brought in.",
			When: "a merge or rebase was already in progress on entry",
			Replaces: at(
				sCatchup,
				"An operation already in progress on entry is the exception: unset a mark only when",
			),
		},
		{
			Text: "As ship's guard: read the base with --guard; a conflict marks the branch through the command, aborts, then fails with the guard's stop.",
			When: "ship runs catchup as its guard before implement, pr or a change judge",
			Run: []Line{
				line(cli("pr", "catchup").F("guard", "<implement|pr|judge>")),
				line(cli("pr", "catchup").F("mark", "'<the mark row's value>'")),
				then(badge("ship", "failed", "<entry>"), state("stop", "guard")),
			},
			Replaces: at(sCatchup,
				"**Base and method** come from `f10 pr catchup --guard <entry>`",
				"Before failing, mark the branch with `f10 pr catchup --mark '<the mark row's value>'`",
				"Run `f10-state.sh stop guard` after the failing `set`"),
		},
	}
}

func ciStep(f Facts, a Args) []Action {
	return []Action{
		{
			Text:     "Read what the decision needs in one call.",
			Run:      []Line{line(cli("pr", "checks").F("triage", ""))},
			Replaces: at(sCI, "1. **Read what the decision needs**, in one call: `f10 pr checks --triage`."),
		},
		{
			Text:     "Bring the base in first when the branch is behind or conflicts, as the catchup guard before pr.",
			Run:      []Line{line(cli("pr", "catchup").F("guard", "pr"))},
			Replaces: at(sCI, "Run the **catchup** step's **As a guard** with `f10 pr catchup --guard pr`"),
		},
		{
			Text:     "Read the first failed job's log, never a cancelled job's.",
			Run:      []Line{line(cli("pr", "checks").F("log", ""))},
			Replaces: at(sCI, "Read the `first` job's log with `f10 pr checks --log`"),
		},
		{
			Text: "A fix records itself first, then commits with the ci step's trailers; a flake reruns once.",
			Run: []Line{
				line(cli("pr", "checks").F("record", "fix")),
				commitLine(f.Traces, "ci"),
				line(cli("pr", "checks").F("rerun", "")),
			},
			Replaces: at(
				sCI,
				"Run `f10 pr checks --record fix`, then commit as `conventions/context.md` → Commits says, with `--step ci`.",
				"a flake or the host's trouble: `f10 pr checks --rerun`, once",
			),
		},
		{
			Text:     "Leaving it red is recorded, so no later read of this head asks again.",
			Run:      []Line{line(cli("pr", "checks").F("record", "left"))},
			Replaces: at(sCI, "**Leave it red** is recorded the same way, `f10 pr checks --record left`"),
		},
		askAction(a, "ship", "ci", "when the triage table says to"),
		{
			Text:     "Sent on its own, end with the signal.",
			When:     "ci runs outside a ship run",
			Run:      []Line{line(state("done", "ci"))},
			Replaces: at(sCI, "Sent on its own by `/f10:ci`, the step ends with `f10-state.sh done ci`."),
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
			Replaces: at(sCleanup, "`f10 pr diff`, or `f10 pr diff --name-only` for the file list."),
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
			Replaces: at(sCleanup,
				"**Check:** `f10-cleanup-check.sh comments \"$SNAP\" <changed files>`.",
				"The check is `f10-cleanup-check.sh prose <ref | --all> <files>`."),
		},
		verifyAction(f),
	}
}

func commitStep(f Facts, _ Args) []Action {
	return []Action{
		verifyAction(f),
		commitAction(f.Traces, "implement", ""),
		{
			Text: "Report the branch and each commit's sha; nothing is pushed.",
			Run:  []Line{line(shell("git rev-parse --abbrev-ref HEAD && git log --format=%h <base>..HEAD"))},
			Replaces: at(
				sCommit,
				"The facts block holds a `branch` row and a `commit` row with the sha of each commit.",
			),
		},
	}
}

func pushStep(f Facts, _ Args) []Action {
	return []Action{
		{
			Text:     "Run only in a flow the user selected by name; a push reaches a shared branch with nobody reviewing it.",
			Replaces: at(sPush, "Run this step only in a flow the **user explicitly selected**"),
		},
		verifyAction(f),
		commitAction(f.Traces, "implement", ""),
		{
			Text:     "Push to the branch the user intended, never forcing; a rejection leaves the commits local.",
			Run:      []Line{line(shell("git push origin <branch>"))},
			Replaces: at(sPush, "4. **Push** to the branch the user intended."),
		},
	}
}

func prStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "A branch this step creates for a task links back to it.",
			When: "this step creates the branch",
			Run:  []Line{line(shell("git config branch.<name>.f10-task " + id(a)))},
			Replaces: at(sPR,
				"it links the branch to the task with `git config branch.<name>.f10-task <id>`."),
		},
		{
			Text:     "Open or refresh: `no open PR` opens one, an open PR is refreshed, `no PR read` fails the step.",
			Run:      []Line{line(cli("pr", "view"))},
			Replaces: at(sPR, "Run `f10 pr view` on the current branch."),
		},
		{
			Text:     "Read the base the PR targets; a non-zero exit means the base is not on origin yet.",
			Run:      []Line{line(cli("pr", "base").F("origin", ""))},
			Replaces: at(sPR, "`f10 pr base --origin` prints it"),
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
			Replaces: at(sPR, "Run `f10-state.sh set ship blocked pr; f10-state.sh wait <base-id>;"),
		})
	}

	out = append(out,
		Action{
			Text: "Draft the title (the task's title alone: the command adds the id and riders) and the body in a temp file outside the repo; " + stealthNote(
				f,
			) + ". The body ends with ## Handoff, then ## Catchup from lore when it has entries, then the closing keyword lines.",
			Run: []Line{
				line(cli("task", "ref").A("<id>...").F("md", "")),
				line(cli("lore", "show").A(id(a)).F("json", "")),
			},
			Replaces: at(sPR, "`f10 task ref <id>... --md` gives a link to write into a sentence"),
		},
		commitAction(f.Traces, "implement", "the tree holds uncommitted work"),
		Action{
			Text:     "Run the handoff procedure after the commit and before the push, and put its body under ## Handoff.",
			Run:      []Line{line(cli("workbook").A("handoff"))},
			Replaces: at(sPR, "Then run the **handoff** step and put its body into the draft."),
		},
		Action{
			Text: "Open: push, then create; it prints the url, or an open PR's url instead of a second one.",
			When: "no open PR",
			Run: []Line{
				line(shell("git push -u origin <branch>")),
				line(cli("pr", "create").F("title", `"<title>"`).F("body-file", "<file>")),
			},
			Replaces: at(
				sPR,
				"Then run `git push -u origin <branch>`, and last run `f10 pr create --title … --body-file <file>`.",
			),
		},
		Action{
			Text: "Refresh: push first, never forcing; rewrite the body from scratch from the task, the plan and the diff, links fresh. Someone else's PR stops after the push.",
			When: "a PR is open",
			Run: []Line{
				line(shell("git push")),
				line(cli("pr", "diff")),
				line(cli("task", "ref").A("<id>...").F("fresh", "").F("md", "")),
				line(cli("pr", "edit").F("title", `"<title>"`).F("body-file", "<file>")),
			},
			Replaces: at(sPR,
				"Links to other tasks come from `f10 task ref <id>... --fresh --md`",
				"With the plain commands, run `f10 pr edit --title … --body-file <file>`"),
		},
	)

	if f.Traces {
		out = append(out, Action{
			Text: "Write the hidden state block: after opening, on the open PR; on a refresh, on the draft before the edit. A non-zero exit marks the run partial.",
			Run: []Line{
				line(cli("trace", "state").F("step", "pr")),
				line(cli("trace", "state").F("step", "pr").F("body-file", "<file>")),
			},
			Replaces: at(
				sPR,
				"After opening a PR, run `f10 trace state --step pr` once the PR is open.",
				"On a refresh with the plain commands, run `f10 trace state --step pr --body-file <file>` on the draft",
			),
		})
	}

	return append(
		out,
		Action{
			Text: "Never merge. Report the branch, pr and handoff rows, and whether the PR was opened, refreshed or only pushed to.",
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
			Replaces: at(sHandoff, "Run `f10 pr view [<subject>]`, which gives the branch, the base and the task."),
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
			Replaces: at(sHandoff, "Read the full diff from `f10 pr diff [<subject>]`, never a summary of it."),
		},
		{
			Text:     "Write " + file + ": frontmatter task, head and written as plain key: value lines, then a ## heading per group with items.",
			Replaces: at(sHandoff, "5. **Write the file** to `<storage root>/handoffs/<key>.md`"),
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
			Replaces: at(sDemo, "Run `f10 pr diff [<subject>]` and `f10 pr view [<subject>]`."),
		},
		{
			Text:     "Write the script to " + dir + "script.md, then open it beside this pane.",
			Run:      []Line{line(cli("demo", "script").A(id(a)))},
			Replaces: at(sDemo, "Run `f10 demo script <TASK-ID>`, which opens the file in a pane beside yours."),
		},
		{
			Text: "A written report links every task id before it is published, and closes by opening it.",
			Run: []Line{
				line(cli("refs", "link").A(dir + "report.html")),
				line(cli("demo", "open").A(id(a))),
			},
			Replaces: at(sDemo,
				"Run `f10 refs link <report.html>` once the page is written",
				"When the run wrote `report.html` or `report.url`, close with `f10 demo open <TASK-ID>`."),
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
