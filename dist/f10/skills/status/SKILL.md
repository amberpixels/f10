---
name: status
description: "f10 status skill - where an f10 run is (this session's, a task's in its own worktree, each child's of a parent, or everything this session started), why it stopped, and the question a driven agent is waiting on, shown and answered when the user replies. Use when the user says \"/f10:status\" or \"/f10:status <task-id>\", asks where a run is, why it stopped, how a parent's subtasks are going, what the badge means, or what an agent in another workspace is asking."
allowed-tools: Bash
argument-hint: "[task-id]"
---

# f10 · status

Where a run is, in words: the task, the three phases, the step a stopped run stopped on, the reason, and what unblocks it.
This skill runs the command and relays its output (`modes/binary.md`); it runs no step.

**Relay the output verbatim, never redrawn.**
Never reorder it, summarise it, or turn it into a table, because the binary already aligned it and a redraw drops rows and colors.

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- No argument: the answer is below, already run: the current task's (the session's, else the branch's), as `f10 status <task-id>` prints it, or the session's run when no task is named.
  In a checkout whose branch names no task, the main one, a session that started tasks gets a `launched here` tree instead: a row per task still live, each start's and each running batch's, nested by `After:` as a parent's tree is.
  Print it as point 1 does, then follow points 2-4 with the task the output names; a `launched here` tree is followed as point 3 follows a parent's.
  The hook answers a bare call itself, with no model turn.
  The exception is output that holds a question, which is an `ask` row in a block or an `asking` row in a tree.
- A task id: another run, the one the task's agent reports from the checkout that has its branch, usually a worktree `f10 start` opened.
  The hook answers this form itself too, with no model turn, on the same rule.
  You see it only in three cases.
  The output holds a question, the argument names no task, or reading the task takes longer than 3 seconds.
  Follow the numbered points below.

!`command -v f10 >/dev/null 2>&1 && f10 status --plain || "${CLAUDE_PLUGIN_ROOT}/bin/f10-state.sh" show`

1. Run `f10 status <task-id> --plain`.
   Print the output verbatim in a fenced block, as the rule above says.
   Print nothing above the block, not even a summary line, because the block is the answer and a sentence over it only restates it.
   One task always prints a block, whether its run is live, `run none` or finished.
   A block opens with `task:`, so it goes in a ```` ```yaml ```` fence, which colors it as the ship report is colored.
   Several tasks (a parent's children, `launched here`) always print a tree.
   A tree goes in a plain fence, because its titles break the highlighting.
   A failure is printed as is and ends the turn.
2. **When the output carries an `ask` row**, the agent is driven (`modes/driven.md`) and stopped on that question.
   The block already shows the question.
   Add one line under it saying the user can answer by replying here, or in the agent's own pane.
   Never open an `AskUserQuestion` for it, because the user asked where the run is rather than to answer it now.
   It is also not asked here because the question may already be answered in the pane.
   Then stop.
   When the user's next message answers it, write the answers through the inbox.
   Number them as the ask was, and quote each answer as the option's text:

   ```
   f10 inbox answer <task-id> --by skill 1=<answer> 2=<answer>
   ```

   Print one line saying where the answer went, as the command printed it (sent to the agent, a batch resumed), and stop.
   An `already answered ...` refusal is a normal end: name who answered.
   The agent resumes in its own tab; this session's badge stays as it is.
3. **A parent, or the session's launches, prints a tree** instead of a block, with a row per child.
   Each row carries its task url and PR url on `url` and `pr` lines.
   A child's files are one call away: `f10 status <child-id>` prints its block.
   An `asking` child carries its question, whole, on an `ask` line under its row.
   Add the same one line as point 2 and stop, with no `AskUserQuestion`.
   When the user's reply answers them, answer each child's ask with its own answers (`f10 inbox answer <child-id> --by skill 1=<answer>`), one command per child in one Bash call.
   No `asking` child: the tree is the whole answer.
   Stop.
4. No `ask` row: the status is the whole answer.
   Stop.
   A task with no live run of its own prints the facts block, with its `plan` and `pr` rows where they exist.
   Then comes `run none for <id>`.
   After it come an `agent` row, saying what the agent in its checkout is on now, and a `pr state` row with the PR's state.
   The `pr state` row also shows under a live run once the task has a PR, and for an open PR it carries the head's checks (`#128 open · checks red (lint)`).
   Relay it as it reads.
   That block never carries an `ask` row.
   A finished task whose branch is gone prints the same block from what `f10 finish` archived.
   The plan, each findings round and verdict file, the handoff and the demo report get a row each.
   Then come `pr state` and its gates as step rows.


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

=== modes/driven.md ===

# Mode · driven - a run prompted from another session

A **driven** run is one that another session prompted, through `f10 start` or `f10 forward`.
Nobody is watching its pane.
A question asked in that pane stalls until someone happens to find it, so driven mode mostly changes **how questions travel.**
The steps, the plan, the pipeline and the reports stay the same.

## Activation

The token **`--driven`** anywhere in the argument turns driven mode on.
Strip the token, then read the rest of the argument as usual.

Driven mode holds for the whole run.
If a skill chains into another (`/f10:plan ... && /f10:ship ...`), it passes `--driven` on to the next one.

These skills take the token: catchup, ci, cleanup, debug, judge, plan, resolve, review, ship and standup.
Brainstorm, capture, demo and explain never see it, because nothing prompts them from another session.
A skill that only runs the binary (`modes/binary.md`) has no run for another session to prompt, so the token does not apply to it.

Some steps have a **Driven** paragraph of their own (judge, catchup).
That paragraph adds to this file for that step, so follow both.

## No interactive question, ever

In a driven run, never open `AskUserQuestion`.
Never end a turn on a question in chat.
Instead, every question the steps call for goes through run state.
Examples are a judge's rethink, a resolve `ask` and a deploy confirmation.

1. **Ask every question as one ask.**
   Run `f10-state.sh ask "<questions>" ["<context>"]`, each argument on one line.
   Number the questions, put each one's options in brackets, and list the default or recommended answer first: `1. Reuse the saved plan? [reuse | re-plan] 2. Deploy to staging? [yes | no]`.
   Choices go in the brackets, never as "Options: 1) ..." in the question, because the inbox offers only bracketed options as choices.
   Background the user needs, such as what failed, a log url or the shas involved, goes in the second argument.
   That way the banner and the inbox show it above the questions, one sentence per line.
   Still keep the one fact the answer turns on in the question itself, because the inbox walk asks each question on its own.
   Each option says what happens when it is chosen, such as `merge now - the app reads an empty volume until the copy runs`, because no layout can make a vague option clear.
   The context and the options name things as the user knows them, never by a shorthand you coined during the run.
   If the command warns that a question lists choices in its text, run the ask again with them in brackets, because the new ask replaces the first.
2. **Stop blocked, in the same call.**
   Append `; f10-state.sh set <phase> blocked [<leaf>]`.
   For ship, the leaf is the flow entry that stopped.
   The `Stop` hook leaves a `blocked` state alone.
3. **End the turn.**
   `f10-state.sh ask` prints the ask as a banner, rendered by f10.
   Print that banner verbatim as the final message, under a facts block that carries the task, inside a code fence.
   Claude Code collapses Bash output, so the banner shows only when you print it, and the fence keeps its rule and its indents as f10 drew them.
   Never type the banner by hand, because a hand-typed one drifts from the text the answers are read against.
   The banner ends with what to type and where, so add nothing after it.
   Never add a command meant for another session, such as `f10 forward`, `f10 status` or `f10 start --answer`.
   The session that started the task reads the ask through `f10 status <task-id>` and already knows its own way back.

When the turn ends, the `Stop` hook puts the ask in the user's inbox (`f10 inbox`).
Inside the agent host, it also shows this pane as blocked until the ask is answered.
The status line of this project's sessions then shows the asking task's id, and the inbox notifies the user.
They wait for the turn's end so that the banner is on screen before the user is told.
No other session is told the ask in its conversation, because the user answers it in this pane, or asks for it with `/f10:inbox`.
A batch's agents are never told another agent's ask, because they could only print it into their pane.

Six kinds of open question never become an ask:

- **A gap.** A driven run takes every gap on its default and lists the open ones in its report (`conventions/gaps.md`).
- **A conflict.** A driven catchup settles every conflict by the task's intent and writes each choice down (the **catchup** step's Driven paragraph).
- **A base with no code, or not on origin before `pr`.** Ship stops with `f10-state.sh wait <base-id>` and asks nothing.
  The daemon sends ship again once the base commits.
  For a stop at `pr`, it sends ship again once the base's branch is on origin or the base has finished (`skills/ship/SKILL.md` → the catchup guard, `steps/pr.md` point 4).
- **A stale task's verdict** (`steps/stale.md`).
  The run ends blocked and names the verdict file.
  The user decides either by sending `anyway`, as `f10 start <id> --answer anyway` or typed in this pane, or by closing the task.
- **A bug task that carries its own investigation** (`steps/debug.md`).
  It is trusted when the cited code still reads as the task says, and verified otherwise.
- **A bug that is costly to reproduce, under `debug_costly: skip` or `reproduce`** (`steps/debug.md`).
  The frontmatter's value decides, as the debug step says.
  The daemon's report names every task planned without a reproduction, so a skipped one is seen.

Three bug questions do become one ask each.
A report with more than three problems asks which to chase.
Under `debug_costly: ask`, a costly bug asks its three options.
A bug whose cause is not confirmed asks for the missing evidence, and then its plan is written marked `Reproduction: unconfirmed`, so the daemon goes on.

## A turn ends at its report, never before

The daemon and the watcher read an idle agent as a turn that has ended.
So a turn that ends before its report looks like one that stopped without reporting.
After a minute's grace the daemon reads where the task stands from git, the PR and the task's files, and a report that lands later is not read.
If the branch shows the step done, the daemon moves on.
Otherwise the task halts, because an idle agent on a running run may be waiting on a permission dialog that a new prompt could answer.

- Run verify, and every other long command, in the foreground.
  Raise the `timeout` where the default is too short.
- If a command must run in the background, wait for it in the same turn with a Monitor until-loop on its exit.
  Never end the turn expecting to be woken when it reports.
  If a turn ended on a background Bash command, a Monitor or a subagent, the daemon reads the agent as working for up to 30 minutes.
  So a turn that breaks this rule is not halted at once.
  The rule still holds, because a turn that waits reports sooner than one the daemon waits out.
  A background job that never notifies leaves the daemon waiting the full 30 minutes before it treats the agent as stalled.
- A driven turn ends in only three ways: the step's report, an ask or a failure.

## When a task halts

The daemon reads how far a turn got from the branch, the PR and the task's files, whoever prompted the turn.
A turn that stopped `failed` or `partial` is a failed attempt, and the daemon sends the step again.
A prompt held back by a draft in the agent's input box is not a failed attempt.
The daemon sends it again on a later poll once the box is empty, and `f10 status` shows the wait.
The task halts only in these cases:

- **An ask.** The task waits for the answer (**The answer**, below).
- **No progress.** The same action failed three times in a row, and git, the PR and the task's files did not change between the failures.
  The halt names the action and lists every attempt with its reason.
  A failure after which the state moved starts the count over.
- **A decision.** A run stopped `blocked` without an ask, such as a judge's stop or a stale task's verdict, halts at once, because sending the step again would roll the decision again.
- **A stall the branch does not explain** (**A turn ends at its report**, above), or a prompt the agent never took.
  The task halts, because typing into a pane that may hold a dialog could answer it.
- **Checks at finish.** A head whose checks failed is sent to the task's agent as `/f10:ci`, shown as `triaging checks`, and finish reads the checks again once the triage reports.
  It halts when the step asks, or when a triage leaves the same red head with no new fix or rerun recorded, naming the failed jobs.
  A head whose checks are still running holds the task as `waiting on checks`, and finish runs again each poll.
  It halts once the same head has been pending for 20 minutes.
  A push starts the wait over, because the new head has checks of its own.
- **The daemon's own environment fails**, because sending the step again cannot fix it.
  It covers a git read that fails, a workspace that is gone, a base task that halted, or a task another batch holds.

## The answer

An answer arrives as your **next prompt**, in plain text, numbered the way the ask was.
It may be typed in this pane, sent by the daemon, or sent from anywhere by `f10 inbox answer` or `/f10:inbox`.
A reply typed in this pane may pick options by letter, number or text, such as `b`, `1. a 2. b` or `1. b 2. 8080` for a free-text second question.
f10 then adds a context line on that prompt naming the options it chose (`f10: this reply answers your ask: 1. merge now`), and that line is the answer.
A reply with no such line is the user's own words.
The first answer to arrive closes the ask in the inbox, whichever way it came.

When the answer arrives:

1. Run `f10-state.sh set <phase> running [<leaf>]`, which clears the ask.
2. Fold the answers in as `conventions/gaps.md` does.
   Mark the gaps **Resolved** in the plan file, fold the decisions into the stages, and update Consequences where an answer changes a cost.
3. Resume from the step that stopped.

A prompt that arrives while no ask is recorded is not an answer.
Treat it as steering.

A **Claude Code permission dialog** cannot travel through run state.
The session that started the task sees only an idle agent.
So stay inside the session's existing permissions.
A dialog you cannot avoid is answered in this pane.

## When f10 finishes the task

Sometimes the ship prompt says that f10 finishes the task after ship.
The daemon does that when the run's flow ends in a `finish` entry that the pace does not turn off, read under the project's ceiling.
In that case, end the report with the line `f10 status --next <id> --pr <number>` prints, verbatim, and leave out `--pr` when there is no PR.
Never write that line yourself, because the batch may have halted or stopped since the prompt was sent.
The binary reads the batch records when the report is written.
While a running batch holds the task, it prints the promise: `Next: the daemon merges #204 and removes this worktree; nothing to do here.`
Otherwise it prints the command that lands the task, such as `f10 resume <id>` or `/f10:finish <id>`.

A driven run whose prompt does not say this adds no such line.

## Dry run

`--dry-run` together with `--driven` is a dry run that also lists which questions would become asks.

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
