---
name: resume
description: "f10 resume skill - hand the task in this worktree back to the f10 daemon, which runs it from where its branch stands through the project's default flow (or a named one) to the end, finish included, prompting this same agent. Use when the user says \"/f10:resume [<flow>]\" in a task's own pane, or asks to hand this task back, let the daemon take it from here, or have the daemon go on with it after a discussion, a --local run, a halt or skills run by hand."
allowed-tools: Bash
argument-hint: "[<flow>]"
---

# f10 · resume

`f10 resume`, run bare in a task's own worktree, gives the task back to the daemon.
The daemon then prompts this agent once this turn ends.
This skill runs the command and relays its output (`modes/binary.md`); it runs no step.

**Arguments**
- `--help`: run the command's own `--help` and print it verbatim (`modes/binary.md`), then stop, and nothing below applies.
- `<flow>`, a word naming a flow `project.md` declares, such as `prose`: run that flow instead of the default.
- No argument: the project's default flow.

The task is the branch's, never typed, and the daemon reads where the branch stands, so the user never names an entry.

1. Run `f10 resume`, or `f10 resume --flow <flow>` with a word, in one Bash call.
2. **Relay its output verbatim** in a code fence, and end the turn at once.
   The daemon sends this agent its next prompt only once this turn ends, so run nothing after the command and ask nothing.
   A line that says a batch runs the task already, or waits on its ask, is a normal end: nothing changed.
   So is a line that says the task is halted on its base, which names the base to resume.
   A line that says a batch takes the task back means the running batch that halted it goes on with it, and with the tasks halted on it.
3. A refusal is final (`modes/binary.md`): print the message verbatim and stop.
   That includes an undeclared flow, whose message lists the declared ones.
4. Outside a task's own worktree, such as the main checkout, there is no task to hand back.
   There the bare command goes on with the project's one stopped batch instead, and `--flow` is refused.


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
