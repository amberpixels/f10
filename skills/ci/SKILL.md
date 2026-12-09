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
- `--help`: follow `modes/help.md` and stop.
  Nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
- `--driven`: follow `modes/driven.md`.
  Everything below still runs.
  The daemon and the watcher send it this way.
- `<task-id>`: the preamble runs the forward check (`modes/forward.md`); when it forwarded the task, print its report and stop.
  Otherwise the subject is the PR of the branch checked out here.
- No argument: the PR of the branch checked out here.
- Extra text is steering ("rerun only", "the lint job is known to flake").

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" ci`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then come the ci and catchup steps.
   Each included file opens with a `=== <path> ===` line.
   The block above also holds the forward check.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **ci** step.

**Exit**
- Stop at the step's report.
  The report shows a fix pushed, jobs rerun, an ask, or checks no longer red.
  Unless the step asked, run `f10-state.sh done ci` before the report, because the daemon and the watcher read it as the end of the turn they sent.

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include modes/help.md modes/dry-run.md modes/driven.md modes/forward.md -->
<!-- edition: include steps/ci.md steps/catchup.md -->
