---
name: standup
description: "f10 standup skill - a status report of what you did since your last standup, built from your commits and PRs grouped by task: a section per day, upkeep folded into one line, reviews of others' work, and a Next section from one questionnaire, drafted through the adapter your settings or the project's overlay names. Use when the user says \"/f10:standup\", asks for a standup, a status report or a daily update, or what they did yesterday or last week."
argument-hint: "[--since <date> | --week] [--group <name>]"
# no allowed-tools on purpose: the Deliver adapter is whatever ~/.f10/standup.md or a project's standup overlay binds (an MCP tool, a skill, a command), and a fixed list would disable it
---

# f10 · standup

**Arguments**
- `--help`: follow `${CLAUDE_PLUGIN_ROOT}/modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `${CLAUDE_PLUGIN_ROOT}/modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--driven`: follow `${CLAUDE_PLUGIN_ROOT}/modes/driven.md`; everything below still runs.
- `--since <date>`: the period starts at that date (`YYYY-MM-DD`, local midnight) or RFC 3339 time.
- `--week`: the period starts at last week's Monday, the summary for a Monday.
- `--other`: also show the activity that carries no task id.
- `-C <checkout>`, `--group <name>`, `--all`: the scope, passed to `f10 standup` as given: checkouts by path or name, a group from `~/.f10/standup.md` (whose own section there applies when that group alone is the scope), or every checkout under `F10_ROOTS`.
  Without them, this checkout.
- `<group>`: any other bare word is a group name, read as `--group <word>`.
- No argument: the period since the last standup you reported.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" standup`

**Run**
1. The preamble above ran `f10-load-project.sh standup`, with the conventions and modes this session lacked.
   Follow what it printed: a failure block ends the run, and a list of files is read first, all in one message.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **standup** step it prints.

**Exit**
- Stop at the printed report, its draft where a Deliver adapter applies, and the marked period.
