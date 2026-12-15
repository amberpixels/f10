---
name: capture
description: "f10 capture skill - turn a freely written idea into a tracker task. Use when the user says \"/f10:capture <description>\" or wants to create a task from a description without planning or building it yet."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill
argument-hint: "<free-text task description>"
---

# f10 · capture

Runs the **capture** step only: no plan, no code.

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `<transient id>`, such as `ABC-T12`: a task kept on this machine only.
  Plan, ship, brainstorm or a judge made it from an idea.
  Capture drafts the tracker task from it, and from its plan when one is saved.
  Then it promotes the transient: the tracker task is created, and the transient's plan, verdicts and lore move to the new id.
  The old id keeps reading the new task.
- `<description>`: the task to create, at once, on the tracker.
  The path of a debug brief is a description too, such as `<storage root>/debug/<slug>.md` from `/f10:debug`.
  Read the file, and draft the task from it.
  An argument that describes no task ("let's capture something") counts as none.
- No argument:
  - A shape this conversation settled (a brainstorm's closing statement): that is the description.
  - Nothing settled: ask for the description in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" capture`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then come the capture and capture-adapter steps.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **capture** step.

**Exit**
- Stop once the task is created, unless the argument chains a skill: then run it.
  A chained `/f10:plan` with no id plans the task just created, so pass it the new id.
- Next: `/f10:plan <id>`.

<!-- edition: include conventions/core.md -->

<!-- edition: include steps/capture.md steps/capture-adapter.md -->
