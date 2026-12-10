---
name: demo
description: "f10 demo skill - see what a shipped change does, before you merge it. Use when the user says \"/f10:demo <PR | task-id | this branch>\", asks to be shown what a feature does, wants screenshots or a before/after of a change, or wants a short scenario to click through themselves. --hands-on hands over the script and a running app instead of screenshots; --publish or --local override where the report goes."
argument-hint: "<PR | task-id | this branch> [--hands-on]"
# no allowed-tools on purpose: the executor is whatever the demo overlay binds (a browser MCP server, a project skill, a plain command), and a fixed list would disable it
---

# f10 · demo

Evidence of what a change does: not a verdict (`/f10:judge`), not a bug hunt (`/f10:review`).

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--hands-on`: strip it and run the step's hands-on execution.
- `--publish` / `--local`: strip it; the step's point 10 acts on it.
- `<subject>`: a PR / MR, "this branch", or a task id; the step reads it.
- No argument: the current branch against its base.
  Say in one line which branch and base you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" demo`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the demo step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **demo** step.

**Exit**
- Stop once the report is written; a hands-on run leaves the app running.

<!-- edition: include conventions/core.md -->

<!-- edition: include steps/demo.md -->
