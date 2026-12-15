---
name: judge
description: "f10 judge skill - a senior architect's verdict on an idea, a task, a plan or a PR: proceed (green), proceed with changes (yellow), rethink (orange), or stop (red). Use when the user says \"/f10:judge [<idea | task-id | PR>]\", asks to roast, sanity-check or challenge something, or doubts whether a change treats the cause or a symptom. Add --blind to judge in a fresh agent with no conversation context."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, WebSearch, WebFetch
argument-hint: "[<idea | task-id | PR | this branch>] [--blind]"
---

# f10 · judge

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `--blind`: strip it and follow the step's **Blind** paragraph.
- `<subject>`: an idea, task id, PR, branch, sha or range; the step's point 1 reads it.
  For `task <id>` or a bare task id, the preamble reads the task and prints its facts.
  A `before planning:` line there makes this the step's **Before planning** run.
  An argument that names no subject ("let's judge something") counts as none.
- No argument:
  - A subject in this conversation: judge that.
    Say in one line which subject you took, then start.
  - Nothing open, on a branch other than the default branch: that branch against its base, as `f10 pr base` prints it, when it has commits or uncommitted changes past it.
    No change yet: the task `f10 task current` prints, judged as `task <id>`.
    Say in one line which subject you took, then start.
  - Otherwise: ask for the subject in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" judge`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the judge step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **judge** step.
   Every run writes its verdict file (point 8).
   On a PR nothing else leaves chat: pushing changes and posting a status or comment happen only in a judge entry of `/f10:ship`.

**Exit**
- Stay in the discussion until the user closes it, talking normally while they argue.
- A skill chained to the argument (`/f10:judge task <id> && /f10:plan <id>`) runs after a **proceed**, and only then.
  Any other verdict ends the run at its report, as the step's **Before planning** says.
- Next: `/f10:plan <id>` or `/f10:capture <id>` on the idea's transient id after **proceed** on a raw idea, `/f10:plan` after **rethink** on a task.

<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md -->
<!-- edition: include steps/judge.md -->
