---
name: resume
description: "f10 resume skill - hand the task in this worktree back to the f10 daemon, which runs it from where its branch stands through the project's default flow (or a named one) to the end, finish included, prompting this same agent. Use when the user says \"/f10:resume [<flow>]\" in a task's own pane, or asks to hand this task back, let the daemon take it from here, or have the daemon go on with it after a discussion, a --local run, a halt or skills run by hand."
allowed-tools: Bash
argument-hint: "[<flow>]"
---

# f10 · resume

Hand this worktree's task back to the daemon: `f10 resume`, bare in a task's own worktree, gives the task to the daemon, which prompts this agent once this turn ends.
This skill runs the command and relays its output (`modes/binary.md`); it runs no step.

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `<flow>`, a word naming a flow `project.md` declares, such as `prose`: run that flow instead of the default.
- No argument: the project's default flow.

The task is the branch's, never typed, and the daemon reads where the branch stands, so the user never names an entry.

1. Run `f10 resume`, or `f10 resume --flow <flow>` with a word, in one Bash call.
2. **Relay its output verbatim** in a code fence, and end the turn at once.
   The daemon sends this agent its next prompt only once this turn ends, so run nothing after the command and ask nothing.
   A line that says a batch runs the task already, or waits on its ask, is a normal end: nothing changed.
3. A refusal is final (`modes/binary.md`): print the message verbatim and stop.
   That includes an undeclared flow, whose message lists the declared ones.
4. Outside a task's own worktree, such as the main checkout, there is no task to hand back, so the bare command goes on with the project's one stopped batch instead, and `--flow` is refused.


=== modes/help.md ===

# Mode · help - the skill's full argument list

A skill's `argument-hint` shows only the common call.
The `--help` token shows every argument the skill takes.

## Activation

The token **`--help`** anywhere in the argument turns help mode on.
In help mode, load nothing, run no step and write nothing.
Do not call `f10-state.sh` either.

## What to print

Print the list in a plain fenced block:

```
/f10:<skill> <the argument-hint>

<token or case>   <what it does, in the reader's terms>
...
```

Give one row to each item of the skill's **Arguments** list, in the list's order.
Each row says what the item does for the user, not how the skill does it.
For example, write "report what would run, change nothing", never "follow `modes/dry-run.md`".
Some flags are only ever sent by another session, such as `--driven`.
Mark each of them `(sent by f10 start)`.
Then stop.

## Skills that only run the binary

A skill that only runs the `f10` binary (start, finish and board, as `modes/binary.md` describes) prints no list.
It runs `f10 <command> --help` in the foreground instead, and prints the output verbatim.
For the read skill, the command is `f10 task read --help`.

=== modes/binary.md ===

# Mode · binary - a skill that only runs the f10 binary

Some skills do all their work through one `f10` command: board, finish, inbox, read, resume, start and status.
The procedure of each is to run that command and relay its output.
Such a skill runs no step and loads no conventions.
The one exception is `/f10:start --propose`, which runs the **propose** step, so the start skill loads the conventions for that path alone.
Its `--help` runs the command's own help (`modes/help.md`).

## Relaying the output

- A line that starts with `!!!` goes first, verbatim, above everything else the command printed.
- A refusal is final, unless the skill names it as a question to put to the user.
  Print the message verbatim and stop, because the message already names the cause and what to do about it.
- The error `flag provided but not defined`, or an unknown command, means an older `f10` earlier on `PATH` shadows the plugin's own.
  Say so, quote the output of `f10 --version`, and point the user at `f10 doctor`.
- When the binary is missing, the plugin's `f10` fails with a one-line message of its own.
  Relay that message.
