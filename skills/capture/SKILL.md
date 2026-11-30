---
name: capture
description: "f10 capture skill - turn a freely written idea into a tracker task. Use when the user says \"/f10:capture <description>\" or wants to create a task from a description without planning or building it yet."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill
argument-hint: "<free-text task description>"
---

# f10 · capture

Runs the **capture** step only: no plan, no code.

**Arguments**
- `--help`: follow `${CLAUDE_PLUGIN_ROOT}/modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `${CLAUDE_PLUGIN_ROOT}/modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `<description>`: the task to create.
  An argument that describes no task ("let's capture something") counts as none.
- No argument:
  - A shape this conversation settled (a brainstorm's closing statement): that is the description.
  - Nothing settled: ask for the description in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" capture`

**Run**
1. The preamble above ran `f10-load-project.sh capture`, with the conventions this session lacked.
   Follow what it printed: a failure block ends the run, and a list of files is read first, all in one message.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **capture** step it prints.

**Exit**
- Stop once the task is created.
- Next: `/f10:plan <id>`.
