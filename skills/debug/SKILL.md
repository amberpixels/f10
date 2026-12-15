---
name: debug
description: "f10 debug skill - investigate a report (an error, a stack trace, log lines, a screenshot of a user complaint, a description, or a bug task) down to its cause in the code, reproducing it only when that is the cheapest proof; each confirmed bug gets a saved debug brief and the command that turns it into a task and a plan, and a report that holds no bug gets an answer. Use when the user says \"/f10:debug <report | task-id>\", pastes an error, a trace, logs or a screenshot of a complaint to chase, asks why something happened or did not, or says something broke (\"works on staging, not prod\")."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ExitPlanMode
argument-hint: "<error | trace | logs | screenshot | description | task-id>"
---

# f10 · debug

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `<report>`: an error, a stack trace, log lines, a screenshot or a complaint in plain words, run through the **debug** step.
  Each bug with a confirmed cause gets a debug brief, saved as a file, and the command that makes a task from it and plans it (the step's point 6).
  For an urgent bug with a small fix, a quicker flow the project declares may be suggested, and it runs only when the user picks it.
  An argument that reports nothing ("let's debug something") counts as none.
- `<task-id>`: a bug that already is a task, named by an id with the project's prefix.
  Any other first word, an error code such as `ERR-500` included, opens a report.
  The preamble reads it and prints its facts, and the brief is saved under its id.
  The plan and ship skills send a bug task here first, with themselves chained after (`/f10:debug <id> && /f10:plan <id>`).
  Text beside the id is steering: `no repro` skips the reproduction, and `with repro` runs it in full.
- No argument:
  - An error, a trace, logs or a screenshot already in this conversation: that is the report.
    Say in one line which one you took, then start.
  - Nothing in the conversation: ask for the report in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" debug`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the debug step.
   For a task id, the block above also holds the task and its facts.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **debug** step.

**Exit**
- Stop at the saved briefs and the command the step's point 6 names, unless that point runs it.
  A skill chained to the argument runs after a brief that names a bug, and never after a `not a bug` brief.
  A quicker flow the user picked ends where `/f10:ship` ends.
  Stop at debug's report when the report holds no bug, or when its cause stays unsettled.
- Next: `/f10:plan <id>` for a task, once its brief is saved.

<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md -->
<!-- edition: include steps/debug.md -->
