---
name: plan
description: "f10 plan skill - produce a senior-architect implementation plan for a task: reads or creates the task, investigates the code, writes a plan sized to the task (small, normal or large), then stops before implementing. Use when the user says \"/f10:plan [<task-id | description>]\"."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ExitPlanMode
argument-hint: "[<task-id | free-text description>]"
---

# f10 · plan

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `<task-id>`, such as `ABC-1234`, `#123` or a url.
  A bundle joins ids with `+` (`ABC-1+ABC-2`), and its plan goes in the lead's file.
  When some members already have plans of their own, the preamble prints an `f10 plans (bundle)` section, and the plan step's **Bundle** rule says how to plan the members it names.
  The preamble runs the forward check (`modes/forward.md`): when it forwarded the task, print its report and stop.
  Otherwise it reads the task and prints its facts.
  They are the lead and its riders, the base task, the kind, and whether the task is ready to plan.
  A task that is **not ready** gets one command in place of everything else: run it with the Skill tool, and follow nothing else here.
  An old task goes to the judge first under `stale_after`, and a bug with no debug brief goes to debug first, and each command ends with this skill again.
  `anyway` in the steering plans an old task with no judge.
  A ready task runs the **investigate** and **plan** steps.
- `<description>`: free text, which the preamble keeps as a **transient task**.
  That is a task on this machine only, with an id such as `FT-T12`, which the tracker never hears of.
  The preamble reads it as it would read a `<task-id>`, so the run goes on as for one.
  The plan file, its verdicts and its lore are keyed by that id.
  If the text describes no task ("let's plan something"), close the transient with `f10 task update <id> --status closed`, then run as with no argument.
  `/f10:capture <id>` later puts it on the tracker, and so does the first ship or start that needs a branch.
- No argument (an argument that names no task, like "let's plan something", counts as none):
  - A task already in this conversation (e.g. the user just fetched and discussed it): the task and the design agreed in chat are settled.
    Skip the **investigate** step's reading.
    Go to the **plan** step with at most a few targeted reads of the code you'll mirror or touch.
    The **investigate** step's points 1 and 2 still run for the kind: settle it, and hand a bug with no debug brief to debug as point 2 says.
  - No task in the conversation, and `f10 task current` prints an id (the branch's task): run it as a `<task-id>`.
    Say in one line which task you took and where from.
    Then run `f10 preamble --facts plan -- <id>` as the next call and follow its text.
  - `f10 task current` exits non-zero: ask for a task in one line and wait.
- Extra text beside a task id is steering for the run.
  `as a bug`, `as a feature`, `as a refactor` or `as a spike` sets the kind, whatever the task's issue type or labels say.
  `as a feature` on a task labelled a bug plans it with no debug pass.
  `no repro` and `with repro` go to debug with the task.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" plan`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then come the steps a plan run follows.
   The block above also holds the forward check, the task and its facts.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the steps in the order the Arguments item gives.

**Exit**
- Stop at the saved plan, unless the argument chains a skill: then run it.
- Next: `/f10:ship <id>`.

<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md modes/forward.md -->
<!-- edition: include steps/investigate.md steps/plan.md -->
