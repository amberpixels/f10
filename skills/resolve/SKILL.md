---
name: resolve
description: "f10 resolve skill - settle the findings a review wrote: a verdict per finding (fix, skip or ask), fixes made and verified, every ask batched into one questionnaire; with ci, reads in the latest CI review first and marks it settled. Use when the user says \"/f10:resolve <task-id | PR | this branch> [ci]\", asks to go through review findings, or wants a review's findings, or the CI review on the PR, fixed or answered. Producing the findings is /f10:review."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, AskUserQuestion, Skill
argument-hint: "<task-id | PR | this branch> [ci]"
---

# f10 · resolve

This skill does not authorize a remote `+reply` (`f10 pr comment`): ask once before the first post.
Landing fixes on an open PR or MR (the step's point 9): a `--driven` run commits and pushes, since the user started its chain; otherwise ask once, inside the step's questionnaire, **commit and push**, **commit only**, or **leave uncommitted**.
With `traces: on`, the step's point 10 status and comment need no confirmation of their own, since the project declared them; they are withheld only when fixes exist and were not pushed.
Running `/f10:resolve ci` authorizes the `f10 review ack` and `f10 review settle` its **CI review** section makes.

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `ci`: strip it and run the step's **CI review** section around the rest.
- `<subject>`: a task id, PR or branch; the step's point 1 reads it.
- No argument: the current branch.
  Say in one line which findings file you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" resolve`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then come the review, review-host, review-ci and resolve steps.
   Each included file opens with a `=== <path> ===` line.
   The review step holds the findings file's shape.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **resolve** step.

**Exit**
- Stop once the verdicts are written, verify is green, and the fixes are landed or left as point 9 says.
- Next: `/f10:finish <id>` when nothing is left to settle and a PR is open; `/f10:review` only when the review step's **Rounds** calls for round two.

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include modes/help.md modes/dry-run.md modes/driven.md -->
<!-- edition: include steps/review.md steps/review-host.md steps/review-ci.md steps/resolve.md -->
