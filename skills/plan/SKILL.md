---
name: plan
description: "f10 plan skill - produce a senior-architect implementation plan for a task: fetches or creates the task, investigates the code, writes a plan sized to the task (small, normal or large), then stops before implementing. Use when the user says \"/f10:plan [<task-id | description>]\"."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ExitPlanMode
argument-hint: "[<task-id | free-text description>]"
---

# f10 · plan

**Arguments**
- `--help`: follow `${CLAUDE_PLUGIN_ROOT}/modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `${CLAUDE_PLUGIN_ROOT}/modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--driven`: follow `${CLAUDE_PLUGIN_ROOT}/modes/driven.md`; everything below still runs.
- `<task-id>`, such as `ABC-1234`, `#123` or a url.
  A bundle joins ids with `+` (`ABC-1+ABC-2`), and its plan goes in the lead's file.
  When the lead already has a plan of its own, the preamble prints an `f10 plans (bundle)` section naming the riders with none.
  Plan only those riders, each into its own file, and leave the lead's plan as it is.
  Each rider's lore intent goes to `--change <rider id>`, so the lead's intent is neither replaced nor superseded.
  The preamble runs the forward check (`${CLAUDE_PLUGIN_ROOT}/modes/forward.md`): when it forwarded the task, print its report and stop.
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
1. The preamble above ran the forward check, read the task, and ran `f10-load-project.sh fetch investigate plan`, with the conventions and modes this session lacked.
   A free-text argument loads the capture, fetch, investigate and plan steps instead, and no task is read before capture.
   That one load prints the text of `f10-load-project.sh capture fetch` and `f10-load-project.sh investigate plan`.
   Follow what it printed: a failure block ends the run, and a list of files is read first, all in one message.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow each step they print, in the order the Arguments item gives.

**Exit**
- Stop at the saved plan, unless the argument chains a skill: then run it.
- Next: `/f10:ship <id>`.
