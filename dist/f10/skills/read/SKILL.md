---
name: read
description: "f10 read skill - load a task into this session and stop: its text, its comments and every image it links, opened and looked at, with no planning or work started. Use when the user says \"/f10:read <task-id>\", or asks to read, fetch, load or pull in a task, or to see what a task says, without doing anything about it yet."
allowed-tools: Bash, Read
argument-hint: "[<task-id> | <id>+<id>]"
---

# f10 · read

Read a task into the conversation: `f10 task read` writes it as markdown, downloads the images it links and names their local paths at the end.
This skill runs the command, opens every image, and stops (`modes/binary.md`); it runs no step.

**Arguments**
- `--help`: run the command's own `--help` and print it verbatim (`modes/binary.md`), then stop, and nothing below applies.
- `<task-id>`, or a bundle `ABC-1+ABC-2`: goes to `f10 task read` verbatim.
- A `&& /f10:<skill> ...` tail is a chain: cut it from the command, and invoke that skill with the Skill tool after the report, its arguments verbatim (`--driven` kept).
- No argument: `f10 task read` reads the task out of the current branch.

1. `f10 task read <arguments>` in one Bash call.
2. **Open every image** each `Images:` line names (a bundle has one per member), with `Read`, all in one message.
   Images are part of the task: never leave one downloaded and unopened.
   Each `Images not downloaded:` line names the ones that could not be read; say so, one line each.
3. **Report** in a fenced `yaml` block, labels padded to one column.
   One task: `task:`, `title:` and `url:` rows (the id, the title as the tracker holds it, the bare url after `↗ `).
   A bundle: one row per member, the id as the label and `↗ <url>` as the value, titles in the lines beneath.
   Then what the task asks in two to four lines, folding in what the images show.
4. **Stop and wait**, unless a chain follows.
   Do not plan, judge, implement or offer a next skill: the user reads the task to talk about it, and says what comes next.


Each `=== <path> ===` line below opens a section carried in this text; none of those paths is a file to read from disk.

=== modes/binary.md ===

# Mode · binary - a skill that only runs the f10 binary

Some skills do all their work through one `f10` command: board, finish, inbox, read, resume, start and status.
The procedure of each is to run that command and relay its output.
Such a skill runs no step and loads no conventions.
The one exception is `/f10:start --propose`, which runs the **propose** step, so the start skill also carries the core convention, for that path alone.
Its `--help` runs `f10 <command> --help` in the foreground and prints the output verbatim.
For read the command is `f10 task read --help`.

## Relaying the output

- A line that starts with `!!!` goes first, verbatim, above everything else the command printed.
- A refusal is final, unless the skill names it as a question to put to the user.
  Print the message verbatim and stop, because the message already names the cause and what to do about it.
- The error `flag provided but not defined`, or an unknown command, means an older `f10` earlier on `PATH` shadows the plugin's own.
  Say so, quote the output of `f10 --version`, and point the user at `f10 doctor`.
- When the binary is missing, the plugin's `f10` fails with a one-line message of its own.
  Relay that message.
