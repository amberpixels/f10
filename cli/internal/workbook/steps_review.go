package workbook

// The steps that review a change and settle what the review found, plus the
// standalone readers: standup, now, explain and audit.

const (
	sReview     = "steps/review.md"
	sReviewHost = "steps/review-host.md"
	sReviewCI   = "steps/review-ci.md"
	sResolve    = "steps/resolve.md"
	sStandup    = "steps/standup.md"
	sExplain    = "steps/explain.md"
	sAudit      = "steps/audit.md"
)

func init() {
	step("review", "a blind local review of a change into a findings file", reviewStep)
	step("review-host", "the local review on the host's own code review", reviewHostStep)
	step("review-ci", "the remote review on the PR read into a findings file", reviewCIStep)
	step("resolve", "a verdict per finding, fixes made and verified", resolveStep)
	step("standup", "the status report since the last standup", standupStep)
	step("now", "Now proposed from the board, saved and opened", nowStep)
	step("explain", "a change or a concept explained to a peer", explainStep)
	step("audit", "a big-picture review of what shipped over a window", auditStep)
}

func reviewStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Find this round's file: round, path, latest, dir, archive and pr, and the reviewed: and snapshot: header lines of the tree it keeps. Exit 3 is a decline: nothing to review, round one still open, or round two exists.",
			Run:  []Line{line(cli("review", "round").A(id(a)).F("snapshot", ""))},
		},
		{
			Text: "Gather the blind reviewer's facts: the task, the base, the diff with untracked files, and whose change it is.",
			Run: []Line{
				line(cli("task", "read").A(id(a))),
				line(cli("pr", "base")),
				line(cli("pr", "diff")),
				line(cli("pr", "view")),
				line(shell("git ls-files --others --exclude-standard")),
			},
		},
		{
			Text: "A paired round: spawn both blind reviewers in one message, each writing its part to " +
				"parts/<round>.<a|b>.md under the round's directory and no lore; then merge the parts into the round's file.",
			When: "the entry carries a reviewers 2 dial, or the argument says pair",
		},
		{
			Text: "Write each finding to lore once, after the round; each id printed becomes the block's lore: line. A failure is one line in the report.",
			Run: []Line{
				line(cli("lore", "change").A(id(a))),
				line(
					cli(
						"lore",
						"add",
					).A("finding").
						F("change", "<change>").
						F("source", "<local|remote>").
						F("severity", "<the block's severity>").
						F("status", "open").
						F("anchor", "<where>").
						F("m", "<summary>"),
				),
			},
		},
	}

	if f.Traces {
		out = append(out, Action{
			Text: "Write the state block when a PR is open; a non-zero exit marks the run partial.",
			When: "a PR or MR is open",
			Run:  []Line{line(cli("trace", "state").F("step", "review").F("round", "<n>").F("open", "<count>"))},
		})
	}

	return out
}

func reviewHostStep(_ Facts, a Args) []Action {
	return []Action{
		{
			Text: "Invoke the host's code-review skill from the main agent: level high unless Review names a Host level, --max-findings all, the target the pr: line names, else the branch. Never --fix, --comment or ultra.",
			Run:  []Line{line(cli("review", "round").A(id(a)).F("snapshot", ""))},
		},
	}
}

func reviewCIStep(_ Facts, _ Args) []Action {
	return []Action{
		{
			Text: "Pick the latest unhandled review by the declared reviewer; when it says to trigger, trigger now and keep the time.",
			Run: []Line{
				line(cli("review", "pick").F("json", "")),
				line(cli("review", "trigger")),
			},
		},
		{
			Text: "Wait within a budget, once more if it expires, then fail.",
			Run:  []Line{line(cli("review", "wait").F("budget", "8m"))},
		},
		{
			Text: "Write the findings and their lore with --source remote, then mark the review handled.",
			Run:  []Line{line(cli("review", "ack").F("id", "<id>"))},
		},
	}
}

func resolveStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Find the findings: the latest file, then the findings already settled without a fix on the files it names.",
			Run: []Line{
				line(cli("review", "round").A(id(a))),
				line(cli("lore", "findings").A("<path>...")),
			},
		},
		{
			Text: "With ci: read the latest CI review in first.",
			When: "the argument says ci",
			Run:  []Line{line(cli("review", "pick").F("latest", "").F("json", ""))},
		},
		{
			Text: "Reply to a remote block on the PR, the reply on stdin; " + stealthNote(f) + ".",
			When: "a finding came from the remote review",
			Run: []Line{
				line(
					cli("pr", "comment").F("reply-to", "<the block's review: url>").F("quote", "<the finding's title>"),
				),
			},
		},
		{
			Text: "Write each block's `verdict:` with its `changed:`, `reason:`, `question:` or `answer:` lines, then settle its lore entry.",
			Run: []Line{line(cli("lore", "add").A("finding").F("change", "<change>").F("supersedes", "<id>").
				F("status", "<fixed|wontfix|duplicate>").
				F("resolution", "<sha, or \"working tree\">").F("m", "<what the fix changed>"))},
		},
		verifyAction(f),
		additionAction(
			a,
			"<review|user>",
			"verify is green and a fix changed code the task did not cover, or the user asked for more in the questionnaire",
		),
		// the questionnaire comes before landing, because an interactive run
		// asks there whether to commit and push, commit only, or leave the fixes
		withWhen(askAction(a, "ship", "resolve", "every ask verdict together, and, outside a driven or ship run "+
			"with fixes for an open PR, commit and push, commit only, or leave uncommitted"),
			"an ask verdict waits, or fixes for an open PR outside a driven or ship run"),
		commitAction(stealthNote(f), "resolve", "a fix changed code, the branch has an open PR, "+
			"and the run is driven or a ship run, or the user chose to commit",
			Flag{Name: "round", Value: "<n>"}, Flag{Name: "fixed", Value: "<n>"}, Flag{Name: "skipped", Value: "<n>"}),
		{
			Text: "Push the fix commit to the PR's branch, never forcing, so the PR carries the fixes.",
			When: "a fix commit was made for an open PR, and the run is driven or a ship run, or the user chose commit and push",
			Run:  []Line{line(shell("git push origin <branch>"))},
		},
	}

	if f.Traces {
		out = append(out, Action{
			Text: "Leave the trace: the local review status on the pushed sha, a comment when the entry found anything and no ask waits, then the state block; " + stealthNote(
				f,
			) + ".",
			When: "the branch has an open PR",
			Run: []Line{
				line(
					cli(
						"pr",
						"status",
					).F("name", "'review (local)'").
						F("state", "<success|failure>").
						F("sha", "<sha>").
						F("m", "'<counts>'"),
				),
				line(cli("pr", "comment")),
				line(cli("trace", "state").F("step", "resolve").F("round", "<n>").F("open", "<n>").F("asks", "<n>")),
			},
		})
	}

	out = append(out, Action{
		Text: "With ci: mark the CI review settled with pick's id and revision.",
		When: "the argument says ci",
		Run:  []Line{line(cli("review", "settle").F("id", "<id>").F("revision", "<revision>"))},
	})

	return out
}

func standupStep(_ Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Build the report with the binary and only render it; its grouping, states and days come from the JSON.",
			Run:  []Line{line(cli("standup").F("json", ""))},
		},
		{
			Text: "Each task's url, and the title of a task the report left empty, from that project's checkout.",
			Run: []Line{
				line(cli("task", "open").F("link", "").A("<id>")),
				line(cli("task", "read").F("no-images", "").A("<id>")),
			},
		},
	}

	// a driven run asks nothing, so it opens no pick
	if a.Driven {
		return out
	}

	const page = "the run has no --chat"

	return append(out,
		Action{
			Text: "Ask what is next on the page: read each repo's board and Now, with -C <its checkout>, " +
				"for the offer's reasons.",
			When: page,
			Run:  []Line{line(cli("now", "inputs").F("json", ""))},
		},
		Action{
			Text: "Open the pick from the offer's file. `page: none`, or a refused offer, means the questionnaire, " +
				"with the reason under the report; `answered: <id>` means an answer already stands, so wait on that id " +
				"in the foreground and ask nothing.",
			When: page,
			Run:  []Line{line(cli("now", "pick", "open").A("<file>"))},
		},
		Action{
			Text: "Print the link and the offer as a numbered list, start the wait in the background and end the turn. " +
				"Its output is the answer; one whose way is chat is the answer this run already sent, so do nothing for it.",
			When: "a pick was opened",
			Run:  []Line{line(cli("now", "pick", "wait").A("<id>"))},
		},
		Action{
			Text: "A reply in the chat that chooses: stop the background wait first, then send the choice. " +
				"`won: false` means the page answered first, and its answer stands.",
			When: "a pick is open and the person answered in the chat",
			Run:  []Line{line(cli("now", "pick", "answer").A("<id>").A("<file>"))},
		},
		Action{
			Text: "Once the report is delivered, propose Now for each repo that had a task ticked, as the " +
				"now step's points 1 to 8 say, with -C <its checkout>; then each one's link.",
			When: "a pick was answered, on the page or in the chat",
			Run: []Line{
				line(cli("now", "propose").A("<file>")),
				line(cli("web").F("now", "").F("link", "")),
			},
		},
	)
}

func nowStep(_ Facts, a Args) []Action {
	open := cli("web").F("now", "")
	if a.Driven {
		open = open.F("link", "")
	}

	return []Action{
		{
			Text: "Read what a proposal is made from: the board's rows with their requests and handoffs, and Now as it stands.",
			Run:  []Line{line(cli("now", "inputs").F("json", ""))},
		},
		{
			Text: "Save the proposal from a file; the binary takes nothing off, keeps what the person changed and prints Now as saved.",
			Run:  []Line{line(cli("now", "propose").A("<file>"))},
		},
		{
			Text: "Open the page; a driven run prints the link and opens nothing.",
			Run:  []Line{line(open)},
		},
	}
}

func explainStep(_ Facts, a Args) []Action {
	return []Action{
		{
			Text: "Gather the subject: the branch, a PR, or a task with its plan, through the diff and the comments.",
			Run: []Line{
				line(cli("pr", "base")),
				line(cli("pr", "diff").A("[<PR | id>]")),
				line(cli("pr", "view").F("comments", "").A("[<PR | id>]")),
				line(cli("task", "read").A(id(a))),
			},
		},
		{
			Text: "Save the explanation before printing it: the text on stdin, each part under ## 1, ## 2 and so on. " +
				"--path is the file or folder explained, once per path; --change is a PR or a task other than the branch here.",
			When: "the run is not --paced",
			Run:  []Line{explainLine("save")},
		},
		{
			Text: "Write the paced draft the same way, then open the path it prints as a background command.",
			When: "the run is --paced",
			Run:  []Line{explainLine("draft"), line(cli("explain", "open").F("wait", "").A("<draft>"))},
		},
		{
			Text: "End a paced run read in chat, with the number of beats printed.",
			When: "explain open exited 3 and the chat read ended",
			Run:  []Line{line(cli("explain", "save").F("draft", "<draft>").F("read", "<n>"))},
		},
	}
}

// explainLine is the call that takes a whole explanation on stdin.
func explainLine(verb string) Line {
	return line(cli("explain", verb).F("subject", "<subject>").F("asked", "<framing words>").
		F("task", "<id>").F("path", "<path>").F("change", "<PR | id>"))
}

// auditStep's driven run says which part it is at, since an audit has no
// phase and a run that stopped has to say where. Its asks travel as asks, and
// it applies no proposal: a yes edits files every later agent follows.
func auditStep(f Facts, a Args) []Action {
	begin := func(part string, run ...Line) []Line {
		if !a.Driven {
			return run
		}

		return append([]Line{line(state("step", part))}, run...)
	}

	out := []Action{
		{
			Text: "Find the window: where it starts, from the newest report under " + f.root("audits/") +
				", else the last tag, or as given. Its range line is what audit map takes.",
			Run:      begin("window", line(cli("audit", "window").A("[since <ref | yyyy-mm-dd> | all]"))),
			Replaces: at(sAudit, "`f10 audit window` finds where it starts"),
		},
		{
			Text: "Map churn, tasks, pain and the process proposals over the range in one call; per task, its files, plan and lore.",
			Run: begin("map",
				line(cli("audit", "map").A("<range | all>").F("json", "")),
				line(cli("lore", "show").A("<id>")),
			),
		},
		{
			Text: "Read the process changes accepted before, each with its regression rate before and after; " +
				"the report's proposals section opens with them.",
			Run: []Line{line(cli("audit", "changes"))},
		},
	}

	if a.Driven {
		out = append(
			out,
			Action{
				Text: "Before the partition is drawn.",
				Run:  []Line{line(state("step", "partition"))},
			},
			askAction(
				a,
				"",
				"reviewers",
				"for the scale: go, go with fewer reviewers (naming the smaller partition), or stop",
			),
			Action{
				Text: "Once every reviewer has returned. Until then the turn stays open: wait for them in it.",
				Run:  []Line{line(state("step", "merge"))},
			},
			Action{
				Text: "Draft each proposal the map lists and record it in the report as undecided: apply nothing, ask nothing.",
				When: "the map's proposals block lists a candidate",
			},
		)
	} else {
		out = append(out, Action{
			Text: "Draft each proposal the map lists as an edit to one instruction file (review.md, plan.md or project.md), " +
				"ask once, and apply only what was accepted; after a frontmatter edit, check it still parses. " +
				"Then record each accepted edit, with the range the map took.",
			When: "the map's proposals block lists a candidate",
			Run: []Line{
				line(cli("config")),
				line(
					cli("audit", "accept").A("<range | all>").F("key", "<key>").F("file", "<path>").
						F("instruction", "<the text added>").F("report", "<the report's file name>"),
				),
			},
		})
	}

	report := "; an accepted proposal's instruction file is the one other write."
	if a.Driven {
		report = ", its `branch:` line the branch checked out, because the run is tied to its report by it."
	}

	out = append(out, Action{
		Text:     "Write the report to " + f.root("audits/<YYYY-MM-DD-HHMM>-<sha7>.md") + report,
		Run:      begin("report"),
		Replaces: at(sAudit, "Output: the **audit report** at `<storage root>/audits/<YYYY-MM-DD-HHMM>-<sha7>.md`"),
	})

	if a.Driven {
		out = append(out, withWhen(
			askAction(a, "", "capture", "whether to capture the findings (sized as the Capture section says)"),
			"the report holds a finding",
		))
	}

	return append(out, Action{
		Text: "Tie each task the capture made to the findings it holds, once per task; a failure is one line in the report.",
		When: "the capture created a task",
		Run: []Line{
			line(
				cli("audit", "link").A("<the report's file name>").
					F("task", "<id>").
					F("finding", "<bug number or id>"),
			),
		},
		Replaces: at(sAudit, "Run `f10 audit link <report> --task <id> --finding <id>` once per task"),
	})
}
