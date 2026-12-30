---
name: standup
description: "f10 standup skill - a status report of what you did since your last standup, built from your commits and PRs grouped by task: a section per day, upkeep folded into one line, reviews of others' work, and a Next section picked once, on f10 web's page or in the chat, which also puts the picked tasks into Now, drafted through the adapter your settings or the project's overlay names. Use when the user says \"/f10:standup\", asks for a standup, a status report or a daily update, or what they did yesterday or last week."
argument-hint: "[--since <date> | --week] [--group <name>] [--chat]"
# no allowed-tools on purpose: the Deliver adapter is whatever ~/.f10/standup.md or a project's standup overlay binds (an MCP tool, a skill, a command), and a fixed list would disable it
---

# f10 · standup

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `--since <date>`: the period starts at that date (`YYYY-MM-DD`, local midnight) or RFC 3339 time.
- `--week`: the period starts at last week's Monday, the summary for a Monday.
- `--other`: also show the activity that carries no task id.
- `--chat`: ask what is next in the chat, with the questionnaire, and open no page.
- `-C <checkout>`, `--group <name>`, `--all`: the scope, passed to `f10 standup` as given: checkouts by path or name, a group from `~/.f10/standup.md` (whose own section there applies when that group alone is the scope), or every checkout under `F10_ROOTS`.
  Without them, this checkout.
- `<group>`: any other bare word is a group name, read as `--group <word>`.
- No argument: the period since the last standup you reported.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" standup`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the standup step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **standup** step.

**Exit**
- Stop at the printed report, its draft where a Deliver adapter applies, Now where a pick was answered, and the marked period.
- A run that opened a pick ends its first turn at the printed link and offer, and goes on when the answer arrives.

<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md -->
<!-- edition: include steps/standup.md -->
<!-- edition: include steps/dashboard.md -->
