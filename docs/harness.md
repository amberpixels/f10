# What f10 needs from the harness

The **harness** is the program that runs the model and loads f10's skills.
Today that is Claude Code, and only Claude Code.
This page lists every place where f10 depends on something Claude Code does, so that a port to another harness starts from one list.

f10 has two other seams, and they are not on this page.
The tracker is reached through a driver ([the driver contract](driver-contract.md)).
The terminal that hosts the agents is reached through `cli/internal/agenthost`, which is Herdr today.

## Keeping it current

A change that makes f10 depend on a new harness feature adds a row here in the same PR.
A change that removes a dependency removes its row.
A row names the feature, where f10 uses it, and what another harness would have to offer in its place.

## How a skill is loaded

| Claude Code feature | Where f10 uses it | What another harness must offer |
|---|---|---|
| A skill is a `SKILL.md` with `name`, `description`, `allowed-tools` and `argument-hint` frontmatter, invoked as `/<plugin>:<name>` | Every file under `skills/`, and the edition build, which rewrites the `/f10:` prefix | A way to register a named prompt with a description the model routes on, or a build target that writes its format |
| A `` !`command` `` line runs when the skill is invoked, and its output replaces the line before the model's first turn | The facts line of every skill, which runs `f10 preamble`. `status` runs a second one. | A command run at invocation whose output enters the prompt. Without it the model runs `f10 preamble` as its first call, which costs a turn. |
| `${CLAUDE_PLUGIN_ROOT}` expands to the plugin's directory | 23 prose files, `hooks/hooks.json`, and the `preamble`, `hook`, `config`, `lab` and `edition` code | The plugin's install path, by any name. `~/.claude/<edition>/plugin-root` already records it for processes with no such variable. |
| The plugin's `bin/` is on the Bash tool's `PATH` | Step prose types `f10` bare, run state included (`f10 state`). `f10-state.sh` needs no place there, because only the status-line link runs it. | The same, or prose that names the full path |
| Command output over about 30,000 characters is written to a file the model must read | `preamble.InlineLimit` (29,000) and `edition.MaxEntryChars` (26,000) are sized to stay under it | Its own limit, which those two constants would follow |
| After a compaction only the start of an invoked skill is kept | `bin/f10-inject.sh`, the SessionStart hook that tells the model to read the built skill again | Its own compaction behaviour, which decides whether this hook is needed at all |

## Hooks

| Claude Code feature | Where f10 uses it | What another harness must offer |
|---|---|---|
| Hook events: `SessionStart`, `UserPromptSubmit`, `UserPromptExpansion`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PermissionRequest`, `Stop`, `StopFailure` | `hooks/hooks.json`, all handled by `f10 hook` | Events at session start, at prompt submit, around a tool call and at the end of a turn, `StopFailure` when it ends on an API error |
| A hook sees the skill's arguments before the skill's command line runs | `f10 hook` records them in `<session>.args`, which `f10 preamble` reads. The arguments never pass through a shell line. | A way to hand the arguments to the invocation command without shell interpolation |
| A session id, stable for the session and new after `/clear` | The run state, the inbox and the status line are keyed by it | A session identifier with the same lifetime |

## Tools the prose names

| Claude Code feature | Where f10 uses it | What another harness must offer |
|---|---|---|
| `AskUserQuestion`, a questionnaire with options | 28 prose files, and the `hook`, `observe`, `preamble` and `workbook` code. Gaps, asks and the inbox are built on it. | A structured question to the user. Plain text questions would change how the daemon detects an ask. |
| The `Agent` tool, with a `model` and an `effort` | The audit, judge, review-local and cleanup-rules subagents, and the agent profile's `Agent tool:` part | A subagent with its own context, and a way to choose its model |
| The `Skill` tool | A chained skill (`&& /f10:<skill>`) is invoked with it | A way for a run to start another skill |
| `Bash`, `Read`, `Write`, `Edit`, `Grep`, `Glob` | The start skill runs `f10 start` in the foreground. Under `reports: pane` the daemon prompts the pane with the batch's reports. Every skill lists the others in `allowed-tools`. | A shell, file tools, and, for `reports: pane`, a pane the host can prompt |

## Outside a run

| Claude Code feature | Where f10 uses it | What another harness must offer |
|---|---|---|
| A plugin is described by `.claude-plugin/plugin.json` and installed from a marketplace (`marketplace.json`) | The shim reads the version from it. `f10 edition publish` writes a marketplace. `docs/editions.md` gives the install commands. | Its own packaging and install, as another publish target |
| The user's `statusLine` command and its `refreshInterval`. A plugin cannot ship a `statusLine`. | `f10-state.sh render`, through the `~/.claude/<edition>/statusline` link ([the status line](statusline.md)) | A status area that runs a command, or none, since `f10 status` holds the same facts |
| The per-user directory `~/.claude/` | f10 keeps `state/`, `inbox/`, `bin/` and the status line link under `~/.claude/<edition>/` | Nothing. The location is f10's choice and can move. |
| The `claude` command line, with its model and effort flags | `f10 start` opens a `claude` agent per task. An agent profile is `kind:model:effort`, and `claude` is the only kind. | An agent that starts from a command and takes a typed prompt. The profile's `kind` already leaves room for a second one. |

## Not checked yet

These were seen by name only, and each needs a row or a line saying it is not a dependency.

- The session transcripts. The `transcript`, `observe`, `ledger`, `lab` and `state` packages read them, and their file format is Claude Code's.
- The eval runner (`cli/cmd/f10eval`), which runs Claude Code and reads `CLAUDE_*` variables.
- The other `CLAUDE_*` environment variables the `daemon`, `api`, `runplan`, `ref` and `doctor` packages read.
- A managed setting that turns off shell execution in skills, under which every facts line prints a notice instead of its output.
