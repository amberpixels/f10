---
name: debug
description: "f10 debug skill - investigate a report (an error, a stack trace, log lines, a screenshot of a user complaint, or a description) down to its cause in the code, reproducing it only when that is the cheapest proof; each confirmed bug becomes a task and a plan, and a report that holds no bug gets an answer. Use when the user says \"/f10:debug <report>\", pastes an error, a trace, logs or a screenshot of a complaint to chase, asks why something happened or did not, or says something broke (\"works on staging, not prod\") and no task exists yet."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ExitPlanMode
argument-hint: "<error | trace | logs | screenshot | description>"
---

# f10 · debug

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `<report>`: an error, a stack trace, log lines, a screenshot or a complaint in plain words, run through the **debug** step.
  Each bug with a confirmed cause takes the path the debug step chooses (its point 6).
  The usual path runs **capture** with its debug brief, then **fetch**, **investigate** and **plan** on the new task id, one bug after another.
  For an urgent bug with a small fix, a quicker flow the project declares may be suggested, and it runs only when the user picks it.
  An argument that reports nothing ("let's debug something") counts as none.
  A bug that already is a task needs no call here: investigate runs the same step file on it before planning.
- No argument:
  - An error, a trace, logs or a screenshot already in this conversation: that is the report.
    Say in one line which one you took, then start.
  - Nothing in the conversation: ask for the report in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" debug`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then comes the debug step, then every step its paths run.
   Each included file opens with a `=== <path> ===` line.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **debug** step.
   For each bug with a confirmed cause, run the path it chose.
   The usual path runs **capture**, then **fetch**, **investigate** and **plan**.
   The other is the quicker flow the user picked.

**Exit**
- Stop at the saved plans, unless the argument chains a skill: then run it.
  A quicker flow the user picked ends where `/f10:ship` ends.
  Stop at debug's report when the report holds no bug, or when its cause stays unsettled.
- Next: `/f10:ship <id>`, once a plan is saved.

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include modes/help.md modes/dry-run.md modes/driven.md -->
<!-- edition: include steps/debug.md steps/capture.md steps/capture-adapter.md steps/fetch.md steps/investigate.md steps/stale.md steps/judge.md steps/plan.md -->
