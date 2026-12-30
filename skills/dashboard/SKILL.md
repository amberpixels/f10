---
name: dashboard
description: "f10 dashboard skill - Now: the few tasks on the project's table, proposed from the board, the PRs and the handoffs, saved as data and opened as f10 web's Today page with a timeline, the tasks ordered by what is closest to done, what must land first and the candidates to add; run again it refreshes the list, takes nothing off and keeps what you changed. Use when the user says \"/f10:dashboard\", asks for today's plan, what to merge today and in what order, a dashboard of the day's merges, what to work on now, or to update the list."
allowed-tools: Bash, Read
argument-hint: "[<steering>]"
---

# f10 · dashboard

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `-C <checkout>`: another project's list, by path, or by name once `F10_ROOTS` is set.
  It is passed to every `f10` call of the run.
- Any other text is steering for the proposal, in the user's words, such as "nothing touching billing today" or "FT-12 first".
  It wins over the step's own defaults, and never over a change the person made on the page.
- No argument: Now for this checkout's project.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" dashboard`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the dashboard step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **dashboard** step.

**Exit**
- Stop at Now as saved, printed, and opened in f10 web.

<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md -->
<!-- edition: include steps/dashboard.md -->
