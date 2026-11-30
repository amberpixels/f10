---
name: ci
description: "f10 ci skill - triage a red CI run on the task's PR: read the first real failure's log, run verify, then make one fix round when the change broke it, rerun the failed jobs once when it flaked, and ask when the default branch is red too. Use when the user says \"/f10:ci [<task-id>]\", asks why CI is red on a PR, or wants a red run fixed or rerun."
allowed-tools: Bash, Read, Edit, Write, Grep, Glob, AskUserQuestion
argument-hint: "[<task-id>] [steering]"
---

# f10 · ci

Running this skill authorizes three actions, for this task's PR only:
- the fix round's commit and its push, which is never forced
- rerunning the PR's failed jobs
- the push of a catchup the step's guard integrates

**Arguments**
- `--help`: follow `${CLAUDE_PLUGIN_ROOT}/modes/help.md` and stop.
  Nothing below applies.
- `--dry-run`: follow `${CLAUDE_PLUGIN_ROOT}/modes/dry-run.md` instead of running anything, and stop.
- `--driven`: follow `${CLAUDE_PLUGIN_ROOT}/modes/driven.md`.
  Everything below still runs.
  The daemon and the watcher send it this way.
- `<task-id>`: the preamble runs the forward check (`${CLAUDE_PLUGIN_ROOT}/modes/forward.md`); when it forwarded the task, print its report and stop.
  Otherwise the subject is the PR of the branch checked out here.
- No argument: the PR of the branch checked out here.
- Extra text is steering ("rerun only", "the lint job is known to flake").

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" ci`

**Run**
1. The preamble above ran the forward check, `f10-load-project.sh ci` and `f10-load-project.sh catchup`, with the conventions and modes this session lacked.
   Follow what it printed: a failure block ends the run, and a list of files is read first, all in one message.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **ci** step they print.

**Exit**
- Stop at the step's report.
  The report shows a fix pushed, jobs rerun, an ask, or checks no longer red.
  Unless the step asked, run `f10-state.sh done ci` before the report, because the daemon and the watcher read it as the end of the turn they sent.
