---
name: handoff
description: "f10 handoff skill - what a change leaves for whoever ships it: schema changes and backfills, jobs to run by hand, settings and when to set them, deploy order, breaks for consumers and accepted debt, written to a file and rewritten only when the branch head moves. Use when the user says \"/f10:handoff [<task-id | PR | this branch>]\", or asks what to run, set or warn about after a merge or deploy."
allowed-tools: Bash, Read, Write, Grep, Glob
argument-hint: "[<task-id | PR | this branch>]"
---

# f10 · handoff

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`).
  Nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `<subject>`: a task id, a PR / MR, or "this branch".
  The step reads it.
- No argument: the current branch against its base.
  Say in one line which branch and base you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" handoff`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the handoff step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **handoff** step.

**Exit**
- Stop at the written or reused handoff file.
- Next: `/f10:finish <id>`.

<!-- edition: include conventions/core.md -->

<!-- edition: include steps/handoff.md -->
