---
name: catchup
description: "f10 catchup skill - bring the current branch up to date with its base (the branch `f10 start --after` recorded, else the default branch), conflicts settled keeping both sides' intent, verify run after. Use when the user says \"/f10:catchup\", asks to catch up with main, rebase or merge the base in, or is mid-merge or mid-rebase with conflicts to settle. Nothing is pushed."
allowed-tools: Bash, Read, Edit, Grep, Glob, AskUserQuestion
argument-hint: "[steering]"
---

# f10 · catchup

Running this skill authorizes the merge commit or rebased commits it produces, nothing else.

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs, and the step settles every conflict itself instead of asking (its Driven paragraph).
- `<steering>`: how to settle the run ("take theirs for the lockfile", "ask me before touching the migration").
  The subject is always the branch checked out here.
- No argument: catch the branch checked out here up with its base; a merge or rebase already in progress is settled in place instead, nothing fetched, its other side the base.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" catchup`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the catchup step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **catchup** step.

**Exit**
- Stop once the branch is on its base and verify is green; nothing is pushed.
- Next: `/f10:ship <id>`, when the run came from ship's failure report.

<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md -->
<!-- edition: include steps/catchup.md -->
