# The status line

f10's segment in Claude Code's [status line](https://code.claude.com/docs/en/statusline) shows seven things.
An F10 keycap says f10 is on for the session's project.
The inbox part says a driven agent is waiting on you.
The notice part says a batch ended or a task halted.
The step part says where the session's own run is.
The clock part says what the daemon does with the task of the session's own checkout.
The commit part says a PR's head holds commits newer than its title and body.
The refresh part says the daemon is handing its batches over to a newer f10.
Every other run, and the whole flow of this one, is in `f10 status`.

## Wiring

Claude Code applies only `agent` and `subagentStatusLine` from a plugin's settings, so a plugin cannot ship a `statusLine`.
The edit below to your own status-line script is yours to make.
f10 re-points `~/.claude/f10/statusline` at its current install on every session start, so the path survives plugin updates.
Another edition keeps its own link, `~/.claude/<edition>/statusline`, so the snippet below names that path instead, and the segment reads that edition's state.
Its plugin also names the script after itself, `<edition>-state.sh`, so two editions enabled in one session each render their own segment.

```sh
input=$(cat)
f10=$(printf '%s' "$input" | "$HOME/.claude/f10/statusline" 2>/dev/null)
printf '%s@%s%s %s' "$user" "$host" "$f10" "$dir"
```

The segment brings its own leading space and is empty outside an f10 project with no open asks, no batch notices and no pending refresh, so it concatenates unconditionally.
Set `"refreshInterval": 2` on `statusLine` in `~/.claude/settings.json` as well: without it the line re-renders only when an assistant message arrives, and a new ask waits unseen until then.

```bash
f10 doctor            # is the statusLine wired and the symlink in place, beside the rest of the install
f10-state.sh doctor   # where state lives, whether the symlink is in place, what renders now
```

## Reading it

The keycap is md-keyboard_f10 (U+F12B4), a Nerd Font icon that draws a whole keycap in one cell.
It shows when the session start hook recorded the session's project, and beside any open ask.
In a font without it, it shows as one empty box, and GitHub shows it that way too, so the README draws it in `statusline.svg`.
Another edition has no keycap of its own, so its badge is its name, dimmed the same way: ` acme 󰚇 FT-12`.
The renderer reads the name from the plugin manifest beside it, through the statusline symlink.

Open asks of this session's project add the first asking task's id, in file name order, and a count of the rest.
It reads ` 󱊴 󰚇 FT-12` for one ask and ` 󱊴 󰚇 FT-12 +2` for three, with or without a run.
The id links to its ask's file, and `+2` links to the inbox directory.
In a terminal that supports OSC 8 links, Ctrl+click opens the question, or a picker over the open asks.
Any other terminal shows plain text.
The segment means a driven agent is waiting on you: answer in its pane, with `f10 inbox` or `/f10:inbox`.
Its icon is md-inbox (U+F0687).
The session start hook writes the project to `<session>.project` beside the run state, as the hash every ask's file name starts with.
A session with no such record, such as one outside git, shows every project's asks.
The rest, the task, the reason, what unblocks it, and the question a driven agent is waiting on (`ask`), is `f10 status`; `f10 status <task-id>` reads the same for a task running in its own worktree, from the task's own run only; when the agent there has moved on to another task, it names that task and falls back to the task's plan file and PR.
For a finished task, its worktree gone, it prints the same block from what `f10 finish` archived.
Bare `f10 status` in a checkout whose branch names no task prints a `launched here` tree, a row per live task this session started.
Otherwise it is `f10 status <task-id>` for the task this session's run records, else the one the branch or worktree name carries; with neither, it prints the session's run, or this repo's live runs.

The batches that ended and the tasks that halted add one count per outcome, over everything that waits to be seen ([cli](cli.md#delivery)):

| Shown | Meaning |
| --- | --- |
| ` 󱊴 ✓ 4 tasks done` | four tasks finished, in one batch or several |
| ` 󱊴 ✓ FT-12 done` | a single task keeps its id |
| ` 󱊴 ✓ 3 tasks done, 2 tasks planned` | some batches only planned |
| ` 󱊴 ✗ FT-12 stopped ✓ 3 tasks done` | a task halted, and shows first because it needs you |
| ` 󱊴 ✓ FT-12 cancelled` | you stopped the batch with `f10 stop` |
| ` 󱊴 ✓ FT-90 closed` | a parent closed by itself with its last subtask |

A bundle counts as each of its tasks.
A batch that ends with a halt shows its halted tasks alone, so its finished ones are not in the count.
Nothing is typed into a conversation for a batch's end or a halt, unless the project sets `reports: pane`.
`f10 status` or `/f10:status` in the main checkout gives the details and clears the `✓` notices.
A halt stays until the task is finished or runs again, in its batch or outside it.
The daemon writes one small file per notice under `notices` in the inbox directory, and the renderer adds those files up, so it never calls the daemon.

The session's own run adds what it does and where that is in its flow: ` 󱊴 building (3 of 9)`.
The words and the count are the ones `f10 status`, the board and f10 web print ([board](board.md#the-words)).
It shows while a phase runs, and goes once the run stops, asks or ends.
It is also absent while the daemon's own step shows, because the agent is idle then.
The binary writes the line to `<session>.step` in the state dir each time it writes the run's state.
The renderer ignores a line older than `F10_STATE_TTL`.

A task the daemon works on adds what it does and for how long: ` 󱊴 󰥔 testing before the push, 2m`.
It shows only in the sessions of that task's own checkout, whose agent is idle meanwhile.
It also shows a wait: for CI, for a base, for a person's sign-off or for a free slot.
A step that takes longer than such steps do turns yellow and ends in `, slow` ([cli](cli.md#steps-the-daemon-takes)).
While the agent itself works, the part is absent.
The batch writes the line to `<checkout hash>.work` in the state dir, and the session start hook writes that hash to `<session>.project`, after the project's.
So a session started before f10 had this part shows none until it starts again.
The file holds the batch's process id, and the renderer shows nothing once that process is gone.
Its icon is md-clock_outline (U+F0954).

A PR whose description is behind its head adds the task's id and a count of the rest: ` 󰜘 FT-12 +1`.
It means commits were pushed to FT-12's PR after its title and body were last written, so they describe an older head.
Merges of the base do not count.
The watcher writes the list each pass ([cli](cli.md#daemon)), as `<project hash>.behind` in the state dir.
The file holds one task id a line, and the renderer only reads it.
So the part shows only while the daemon watches the project, and never for a task whose run is under way.
A list a stopped watcher left is removed with the dead state at the next session start, once it is 15 minutes old.
`f10 status` and `f10 board` say the same without the watcher.
Its icon is md-source_commit (U+F0718).

A daemon handover adds ` 󰚰 0.82.0 after 2` ([cli](cli.md#daemon)).
It means f10 0.82.0 is installed, and the daemon is moving its 2 batches to it, each at its next tick.
It shows in every session, with or without a project, until the daemon exits, which takes seconds.
It reads the run dir's `refresh` file, which the daemon writes, so the renderer never calls the daemon.
Its icon is md-update (U+F06B0).

## Environment

| variable | effect |
|---|---|
| `NO_COLOR` or `F10_STATE_COLOR=0` | drop the color, keep the segment |
| `F10_STATE_LINK` | `0` drops the hyperlinks on the asks' task id and count |
| `F10_STATUS_GLYPHS` | replace the four icons in `f10 status` trees: open PR, merged PR, review and judge ([cli](cli.md#status)) |
| `F10_STATE_DIR` | where state files live, default `~/.claude/f10/state`, or `~/.claude/<edition>/state` |
| `F10_STATE_TTL` | seconds before a run reads as stale to `f10 status` and the daemon, default one day |
| `F10_INBOX_DIR` | where open asks are counted from, and batch notices read from its `notices`, default `~/.claude/f10/inbox`, or `~/.claude/<edition>/inbox` |
| `F10_RUN_DIR` | the daemon's run dir, where a pending refresh is read from; default `$XDG_RUNTIME_DIR/f10`, else `run` in `F10_USER_DIR` or `~/.f10` |

State is one small file per session, outside every repo, so stealth mode keeps nothing f10-shaped inside a project.
`/clear` starts a new session and retires the old session's run state.

## `/f10:status` and driven agents

`/f10:status` and `/f10:status <id>` are answered by the plugin's hook before a model runs, so they cost no tokens.
Three cases go to the model instead:

- a status that prints a question a driven agent waits on
- an argument that names no task
- a task whose read takes longer than 3 seconds

Inside a session, `! f10 status` already has the session id.

An agent in another worktree runs **driven** ([modes/driven.md](../modes/driven.md)).
Nobody watches its pane, so it writes its questions to run state as one `ask` row and stops blocked.
`/f10:status <id>` puts those questions to you, and writes your answers through `f10 inbox answer`, which sends them to that agent.

## How the run state stays current

The segment draws none of the run state, which the daemon, stall detection, `f10 stats`, `f10 status` and the ledger read.
Two writers keep it current.
Steps report precisely, and hooks report reliably.

- **Hooks** (`hooks/hooks.json`): every state hook runs `f10 hook`, which reads the payload once.
  - `UserPromptExpansion` and `PreToolUse` catch a skill starting, whether you typed it or the model invoked it.
    They read its argument to tell a description, which is routed through capture, from a task id.
  - `UserPromptExpansion` also answers `/f10:status [id]`: it writes a blocking verdict on stdout, which ends the turn.
  - The same two events leave the skill's arguments in `<session>.args`, for the skill's facts line (`f10 preamble`).
    `SessionStart` after a compaction runs `f10-inject.sh`, which names the running skill's built file for the model to read again.
    It does so because Claude Code keeps at most the start of an invoked skill through a compaction.
  - `PostToolUse` also keeps the task `/f10:read` loaded in `<session>.read`, apart from the run, for a brainstorm that follows.
  - `PostToolUse` turns what a run produces into typed observations: an issue or PR created, a commit, a push, a step loaded, `f10 finish`, a plan or findings file written.
    A plan file written sets "plan done" and the task id.
    A ship step loaded by hand sets that step running.
    Ship carries every step it can run, so its own badge calls set each entry.
    The issue capture creates names the task.
  - `PreToolUse` on `Bash`, `Monitor` and `Agent` runs async and records background work a turn launches.
    The turn's `Stop` keeps the record.
    The daemon reads an agent whose turn ended on that work as working, not stalled, until a later turn clears the record.
  - `Stop` closes out whatever is still running, such as a run whose last badge call the agent dropped.
  - `SessionStart` prunes dead state and refreshes the symlink.
- **Steps**: each step makes one `f10 state set` call as each phase opens and closes.
  The binary writes the file, and `f10-state.sh` only reads it for the status line.
  A call that cannot write fails like any other `f10` command, so a lost `done catchup`, `wait` or `stop guard` signal shows in the run instead of leaving the daemon waiting.

A phase left `upcoming` means that nobody reported on it.

Both writers also append to a local [ledger](ledger.md), `~/.f10/f10.db`, a SQLite file outside every repo.
It records what the hooks observed, what the artifacts hold, every badge call as the model claimed it, and every halt and finish the daemon made itself.
Each row is tagged with its source.
A write that fails goes to `~/.f10/ledger.spool`, and the next write replays it.
`f10 ledger dump` prints the rows.

## Task ids as links

Claude Code's [`footerLinksRegexes`](https://code.claude.com/docs/en/settings#footer-link-badges) setting is not part of f10, but it pairs well with it.
It turns a task id in a reply into a clickable badge in the footer, with one regex per tracker and no script.
