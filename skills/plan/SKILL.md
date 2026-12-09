---
name: plan
description: "f10 plan skill - produce a senior-architect implementation plan for a task: fetches or creates the task, investigates the code, writes a plan sized to the task (small, normal or large), then stops before implementing. Use when the user says \"/f10:plan [<task-id | description>]\"."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ExitPlanMode
argument-hint: "[<task-id | free-text description>]"
---

# f10 · plan

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `<task-id>`, such as `ABC-1234`, `#123` or a url.
  A bundle joins ids with `+` (`ABC-1+ABC-2`), and its plan goes in the lead's file.
  When some members already have plans of their own, the preamble prints an `f10 plans (bundle)` section, and the plan step's **Bundle** rule says how to plan the members it names.
  The preamble runs the forward check (`modes/forward.md`): when it forwarded the task, print its report and stop.
  Otherwise run the **fetch**, **investigate** and **plan** steps.
  Under `stale_after`, investigate judges an old task first and may end the run blocked before any plan.
  `anyway` in the steering skips that judge.
- `<description>`: free text, which the **capture** step makes a task.
  Then run **fetch**, **investigate** and **plan**.
- No argument (an argument that names no task, like "let's plan something", counts as none):
  - A task already in this conversation (e.g. the user just fetched and discussed it): the task and the design agreed in chat are settled.
    Skip `capture` and the **investigate** step's reading.
    Go to the **plan** step with at most a few targeted reads of the code you'll mirror or touch.
    The **investigate** step's points 1 and 2 still run for the kind: settle it, and for a bug confirm the cause or ask.
  - No task in the conversation, and `f10 task current` prints an id (the branch's task): run it as a `<task-id>`.
    Say in one line which task you took and where from.
  - `f10 task current` exits non-zero: ask for a task in one line and wait.
- Extra text beside a task id is steering for the run.
  For a bug, `no repro` skips the reproduction and `with repro` runs it in full.
  `as a feature` plans the task as a feature, with no debug pass (`steps/debug.md`).

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" plan`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then comes every step a plan run can reach.
   Each included file opens with a `=== <path> ===` line.
   The block above also holds the forward check and the task.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the steps in the order the Arguments item gives.

**Exit**
- Stop at the saved plan, unless the argument chains a skill: then run it.
- Next: `/f10:ship <id>`.

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include modes/help.md modes/dry-run.md modes/driven.md modes/forward.md -->
<!-- edition: include steps/capture.md steps/capture-adapter.md steps/fetch.md steps/investigate.md steps/stale.md steps/judge.md steps/debug.md steps/plan.md -->
