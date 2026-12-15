---
name: inbox
description: "f10 inbox skill - the questions driven agents are waiting on in this project (every project with --all), put to the user in one questionnaire and answered: a batch's task resumes its batch, any other agent gets the answer as its next prompt. Use when the user says \"/f10:inbox\" (formerly /f10:asks), asks what agents are waiting on or asking, or wants to answer the open asks the status line shows."
allowed-tools: Bash, AskUserQuestion
argument-hint: "[task-id] [--all]"
---

# f10 · inbox

Driven agents' questions wait in one per-user inbox until the first answer from any way in (`docs/cli.md` → Inbox).
This skill reads the inbox, asks the user, and writes the answers (`modes/binary.md`); it runs no step.

**Arguments**
- `--help`: run the command's own `--help` and print it verbatim (`modes/binary.md`), then stop, and nothing below applies.
- A task id (or `<project>:<task>`): only that task's ask.
- `--all`: every project's open asks.
  Without it, the list holds this project's asks, or every project's outside a git checkout.
- No argument: every open ask of this project.

1. Run `f10 inbox list --json`, adding `--all` when the argument has it or names `<project>:<task>` for another project.
   `open` empty, or no ask for the task named: say so in one line, naming any `answered` row for that task (who answered, when), and stop.
2. **Ask once, in one `AskUserQuestion`**, a question per numbered question of each open ask, in the list's order.
   Header: the task id (`<project>:<task>` when two asks share an id).
   Question: the question's text, with the task and the skill it asked at.
   Options: the question's `options` as given, the first marked recommended; more than four shows the first four, the rest reachable through Other.
   A question with no options offers its text's evident default if it names one, else a single option `answer in Other`, and the user types the answer.
   Past four questions, ask the rest in a further `AskUserQuestion` of up to four.
3. **Write the answers**, every ask in one Bash call, one command per ask:

   ```
   f10 inbox answer <task> --by skill 1=<option or text> 2=<option or text>
   ```

   Pass each answer as the option's text, quoted; free text the user typed goes in as typed.
   An answer refused because another way in answered first (`already answered ...`) is a normal end for that ask: name who answered.
4. **Report** with a facts block: one row per task answered, the id as the label and what was sent as the value, plain-fenced if a value would break the highlighting.
   Under it, one line per task saying where the answer went, as the command printed it (sent to the agent, batch `<n>` resumed, or left to a batch still running).


Each `=== <path> ===` line below opens a section carried in this text. None of those paths is a file to read from disk.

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
