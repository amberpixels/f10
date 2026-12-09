package workbook

// The steps that review a change and settle what the review found, plus the
// standalone readers: standup, explain and audit.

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
	step("explain", "a change or a concept explained to a peer", explainStep)
	step("audit", "a big-picture review of what shipped over a window", auditStep)
}

func reviewStep(f Facts, a Args) []Action {
	out := []Action{
		{
			Text: "Find this round's file: round, path, latest, dir, archive and pr. Exit 3 is a decline: nothing to review, round one still open, or round two exists.",
			Run:  []Line{line(cli("review", "round").A(id(a)))},
			Replaces: at(sReview,
				"The file is `<storage root>/reviews/<TASK-ID>/<round>.md`, and `f10 review round` prints its parts:",
				"When `f10 review round` exits 3, that is a **decline**"),
		},
		{
			Text: "Gather the blind reviewer's facts: the task, the base, the diff with untracked files.",
			Run: []Line{
				line(cli("task", "read").A(id(a))),
				line(cli("pr", "base")),
				line(cli("pr", "diff")),
				line(shell("git ls-files --others --exclude-standard")),
			},
			Replaces: at(sReview,
				"The base is what `f10 pr base` prints:",
				"The diff is `f10 pr diff`, plus every file `git ls-files --others --exclude-standard` lists."),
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
						F("severity", "<blocker|major|minor|nit>").
						F("status", "open").
						F("anchor", "<where>").
						F("m", "<summary>"),
				),
			},
			Replaces: at(sReview,
				"Run `f10 lore change` once after `f10 review round`.",
				"Each finding this round adds gets `f10 lore add finding --change <change>"),
		},
	}

	if f.Traces {
		out = append(out, Action{
			Text: "Write the state block when a PR is open; a non-zero exit marks the run partial.",
			When: "a PR or MR is open",
			Run:  []Line{line(cli("trace", "state").F("step", "review").F("round", "<n>").F("open", "<count>"))},
			Replaces: at(
				sReview,
				"**The state block** (`docs/traces.md`) is `f10 trace state --step review --round <n> --open <count>`.",
			),
		})
	}

	return out
}

func reviewHostStep(_ Facts, a Args) []Action {
	return []Action{
		{
			Text: "Invoke the host's code-review skill from the main agent: level high unless Review names a Host level, --max-findings all, the target the pr: line names, else the branch. Never --fix, --comment or ultra.",
			Run:  []Line{line(cli("review", "round").A(id(a)))},
			Replaces: at(sReviewHost,
				"**Target**: the PR number when `f10 review round` prints one on `pr:`"),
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
			Replaces: at(sReviewCI, "1. **Pick** with `f10 review pick --json`"),
		},
		{
			Text:     "Wait within a budget, once more if it expires, then fail.",
			Run:      []Line{line(cli("review", "wait").F("budget", "8m"))},
			Replaces: at(sReviewCI, "**Wait** is `f10 review wait --budget 8m`"),
		},
		{
			Text:     "Write the findings and their lore with --source remote, then mark the review handled.",
			Run:      []Line{line(cli("review", "ack").F("id", "<id>"))},
			Replaces: at(sReviewCI, "then run `f10 review ack --id <id>` with pick's id."),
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
			Replaces: at(
				sResolve,
				"Otherwise run `f10 review round [<task-id>]`, which prints the latest findings file on its `latest:` line.",
				"Then run `f10 lore findings` once, over every file the unsettled findings name.",
			),
		},
		{
			Text:     "With ci: read the latest CI review in first.",
			When:     "the argument says ci",
			Run:      []Line{line(cli("review", "pick").F("latest", "").F("json", ""))},
			Replaces: at(sResolve, "Run `f10 review pick --latest --json`."),
		},
		{
			Text: "Reply to a remote block on the PR, the reply on stdin.",
			When: "a finding came from the remote review",
			Run: []Line{
				line(
					cli("pr", "comment").F("reply-to", "<the block's review: url>").F("quote", "<the finding's title>"),
				),
			},
			Replaces: at(
				sResolve,
				"post it on the PR or MR with `f10 pr comment --reply-to <the block's review: url> --quote <the finding's title>`",
			),
		},
		{
			Text: "Settle each block's lore entry.",
			Run: []Line{line(cli("lore", "add").A("finding").F("change", "<change>").F("supersedes", "<id>").
				F("status", "<fixed|wontfix|duplicate>").
				F("resolution", "<sha, or \"working tree\">").F("m", "<what the fix changed>"))},
			Replaces: at(
				sResolve,
				"For a `fix`: `f10 lore add finding --change <change> --supersedes <id> --status fixed",
			),
		},
		verifyAction(f),
		commitAction(f.Traces, "resolve", "a fix changed code and the branch has an open PR",
			Flag{Name: "round", Value: "<n>"}, Flag{Name: "fixed", Value: "<n>"}, Flag{Name: "skipped", Value: "<n>"}),
	}

	if f.Traces {
		out = append(out, Action{
			Text: "Leave the trace: the local review status on the pushed sha, a comment when the entry found anything and no ask waits, then the state block.",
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
			Replaces: at(
				sResolve,
				"Set it with `f10 pr status --name 'review (local)' --state <success|failure> --sha <sha> -m '<counts>'`.",
				"Run `f10 trace state --step resolve --round <n> --open <n> --asks <n>`.",
			),
		})
	}

	out = append(out, Action{
		Text:     "With ci: mark the CI review settled with pick's id and revision.",
		When:     "the argument says ci",
		Run:      []Line{line(cli("review", "settle").F("id", "<id>").F("revision", "<revision>"))},
		Replaces: at(sResolve, "Run `f10 review settle --id <id> --revision <revision>`"),
	})

	return append(out, askAction(a, "ship", "resolve", "every ask verdict together"))
}

func standupStep(_ Facts, _ Args) []Action {
	return []Action{
		{
			Text:     "Build the report with the binary and only render it; its grouping, states and days come from the JSON.",
			Run:      []Line{line(cli("standup").F("json", ""))},
			Replaces: at(sStandup, "**`f10 standup` builds the report, and this step only renders it.**"),
		},
		{
			Text: "Each task's url, and the title of a task the report left empty, from that project's checkout.",
			Run: []Line{
				line(cli("task", "open").F("link", "").A("<id>")),
				line(cli("task", "read").F("no-images", "").A("<id>")),
			},
			Replaces: at(
				sStandup,
				"every task's url, with `f10 -C <its project's first repos[].checkout> task open --link <id>`",
			),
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
			Replaces: at(sExplain,
				"- **A PR/MR**: `f10 pr diff` and `f10 pr view --comments` with its number or url."),
		},
	}
}

func auditStep(f Facts, _ Args) []Action {
	return []Action{
		{
			Text: "Find the window: the newest report's head under " + f.root(
				"audits/",
			) + ", else the last tag; check it is an ancestor.",
			Run: []Line{
				line(shell("git describe --tags --abbrev=0")),
				line(shell("git merge-base --is-ancestor <head> HEAD")),
			},
			Replaces: at(sAudit, "With no report there, it starts at the last tag reachable from HEAD"),
		},
		{
			Text: "Map churn, tasks and pain over the range in one call; per task, its files, plan and lore.",
			Run: []Line{
				line(cli("audit", "map").A("<range | all>").F("json", "")),
				line(cli("lore", "show").A("<id>")),
			},
			Replaces: at(sAudit, "`f10 audit map <range>` (`all` under `all`) prints three parts in one call"),
		},
		{
			Text:     "Write the report to " + f.root("audits/<YYYY-MM-DD-HHMM>-<sha7>.md") + ", and nothing else.",
			Replaces: at(sAudit, "Output: the **audit report** at `<storage root>/audits/<YYYY-MM-DD-HHMM>-<sha7>.md`"),
		},
	}
}
