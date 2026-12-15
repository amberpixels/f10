---
name: brainstorm
description: "f10 brainstorm skill - think an idea through with a senior engineer before it becomes a task. Use when the user says \"/f10:brainstorm <idea>\" or wants to discuss what to build, whether to build it at all, and how, without creating a task or a plan yet."
allowed-tools: Bash, Read, Grep, Glob, Agent, AskUserQuestion, WebSearch, WebFetch
argument-hint: "<idea, problem, or half-formed proposal>"
---

# f10 · brainstorm

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `<idea>`: the idea to think through.
  The preamble keeps it as a transient task, a task on this machine only that the tracker never hears of, and prints its id.
  An argument that names no idea ("let's brainstorm") counts as none.
- No argument:
  - An open question in this conversation: that is the idea.
    Say in one line which question you took, then start.
  - Nothing open: ask for the idea in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" brainstorm`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the brainstorm step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **brainstorm** step.

**Exit**
- Stay in the discussion until the user closes it.
- Next: `/f10:plan <id>` or `/f10:capture <id>` on the transient id, once a shape is settled.

<!-- edition: include conventions/core.md -->

<!-- edition: include steps/brainstorm.md -->
