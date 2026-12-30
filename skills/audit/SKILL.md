---
name: audit
description: "f10 audit skill - a big-picture review of what shipped over a window (since the last audit, a ref, a date, or the whole codebase): reviewer agents split by area plus cross-cutting and history lenses, every claimed bug verified in the code, one report under the storage root, and an offer to capture it sized to the findings: nothing when it found nothing, one task with a short checklist when everything is minor, a parent with subtasks only for heavy clusters; it also proposes edits to the project's instruction files where enough recorded regressions support one, each applied only on a yes. Use when the user says \"/f10:audit [since <ref | date> | all]\", asks for an audit, a codebase health check, how recent work fits together, or what to refactor after a run of features."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill
argument-hint: "[since <ref | date> | all] [--driven]"
---

# f10 · audit

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`).
  Nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `since <ref | date>`: the window starts at that ref, or at the last commit before that date.
- `all`: the whole codebase at HEAD.
- No argument: the window starts where the last audit ran, else at the last tag.
  Say in one line which start you took, then begin.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" audit`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then come the audit, capture and capture-adapter steps.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **audit** step, and its **Capture** section after the report.

**Exit**
- Stop at the report, or once the capture it offered has created the tasks.
  An accepted process proposal has by then edited its instruction file and been recorded on the ledger.
- Next: `/f10:start <task>` for one task, or `/f10:start <parent>` once a parent and its subtasks exist.

<!-- edition: include conventions/core.md -->

<!-- edition: include modes/driven.md -->

<!-- edition: include steps/audit.md steps/capture.md steps/capture-adapter.md -->
