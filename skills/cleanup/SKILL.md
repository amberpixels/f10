---
name: cleanup
description: "f10 cleanup skill - tighten a change before review: comments cut to the why, markdown prose rewritten for clarity, development leftovers removed from code, each target proving its diff stayed in scope (a light pass without scope proofs on a small diff) and verify green after. Use when the user says \"/f10:cleanup [comments|prose|code] [<path>]\", asks to clean up or tighten comments, de-slop a skill or prompt or rewrite it for clarity, or strip dead code and debug leftovers before a commit. Bug hunting is /f10:review."
allowed-tools: Bash, Read, Edit, Grep, Glob, Agent, AskUserQuestion
argument-hint: "[comments|prose|code] [<path>...]"
---

# f10 · cleanup

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `comments`, `prose`, `code`: the targets to run, one or more; none named runs the ones that apply.
- `<path>`: a path, glob or file list, cleaned in full.
- No path: the current branch's change against its base.
  Say in one line which branch, base and targets you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" cleanup`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then comes the cleanup step.
   Each included file opens with a `=== <path> ===` line.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **cleanup** step.

**Exit**
- Stop at the step's report, nothing committed.
- Next: `/f10:review`.

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include modes/help.md modes/dry-run.md modes/driven.md -->
<!-- edition: include steps/cleanup.md -->
