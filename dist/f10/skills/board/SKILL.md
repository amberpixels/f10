---
name: board
description: "f10 board skill - what changed in this project today (else the last working day): started, updated, reviewed, finished, new tasks; or, with --state, where every task stands and who owes the next move, with your own next moves offered one per line. Use when the user says \"/f10:board\", asks what changed, what happened yesterday or this week, for the board, where every task is, what is in flight, what is blocked or waiting on them, or what to pick up next."
allowed-tools: Bash
argument-hint: "[today | yesterday | <date>] [--state]"
---

# f10 · board

The board, in a session: `f10 board` reads the host, the tracker and this machine, and draws what changed in a window (the feed), or with `--state` one line per task with its stage and next action.
This skill only runs the command and relays its output (`modes/binary.md`); it runs no step.

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--json`: print the Board JSON the command emits verbatim in a fenced block, offer nothing, and stop.
- A window, as the argument or `--since <window>`: `today`, `yesterday`, `last-workday`, `this-week`, `last-week`, a `YYYY-MM-DD` date, or an RFC 3339 time.
  The user's words map onto these ("what happened yesterday" is `yesterday`, "this week" is `this-week`).
- `--state`: where every task stands instead of what changed; a window with it sets where `done` rows start, seven days back without one.
  The user asking where tasks are, what is in flight, blocked or next means `--state`.
- `--remote`: the host and the tracker only, what a viewer without the checkout sees.
- `-C <checkout>`, `--all`, `--group <name>`: other checkouts, by path, or by name once `F10_ROOTS` is set.
- No argument: this checkout's feed for today, or the last working day while today has no activity yet.

Everything goes to `f10 board` verbatim:

```
f10 board <arguments>
```

1. Print the command's output verbatim in a fenced block.
   Into the session it is plain text.
   The feed: a header naming the span (`today · <date>`, or `last-workday · <date> (no activity today)`), a `<source>  failed  <error>` line per source that did not read, `local only` for a checkout with no origin remote, then one line per row under `started`, `updated`, `reviewed`, `finished` and `new tasks`, each ending in what happened and who owes the next move, and a closing line counting the open requests with no commits, reviews or status changes in the window; or `no activity in the window`.
   The state: the source lines, then one line per row under `in progress`, `next` and `done`, or `nothing in flight, nothing next, nothing done since <date>`.
   None of those is a failure; a failure is printed as is and ends the turn.
2. **The feed offers nothing**: it reports what happened.
   Under it, say in one line that `/f10:board --state` shows the moves.
3. **The state offers your moves**, one line each under the block, in the board's order.
   A row ends in a tail of up to three fields: `#<n>` for its request, who (an agent name and its status, an assignee, or the author), and its next action where it has one; `done` rows have none.
   The next action is a command (`f10 finish FT-71`, `/f10:resolve FT-71`) or a sentence (`waiting on review`, `at implement`).
   Offer a line only for a row whose tail ends in a command starting with `f10 ` or `/f10:`: the command as written, then the row's title.
   A sentence means someone else owes the move; a row with no next action offers nothing.
   The `next` group is folded: one line, the command of its first row that has one, with `and <N> more` when it has more rows, since the board ranks them by priority; a group whose rows all wait on a base offers nothing.
   Run none of them; the call is the user's.
4. Nothing else: no group, stage or reason the board did not print, no summary of the block.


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
