---
name: finish
description: "f10 finish skill - close a task without leaving this session: merge its PR or MR (a branch never pushed merges into the local default branch), archive the plan, close the task's workspace in the agent host, remove the worktree and its branch, pull main; a spike with no PR closes without a merge, its report archived and its experiment discarded or, with --keep, kept on a branch. Use when the user says \"/f10:finish [<task-id>] [--yes] [--merge | --local | --keep] [--ignore-checks]\" or asks to finish, close out or clean up a merged task, or to clean up after reviewing someone else's PR."
allowed-tools: Bash, Monitor, AskUserQuestion
argument-hint: "[<task-id>] [--yes] [--merge | --local | --keep | --discard] [--close <ids|all|none>] [--ignore-checks]"
---

# f10 · finish

Finish a task: `f10 finish` merges its PR or MR, or a branch never pushed into the local default branch, archives its plan, closes its workspace and removes its worktree and branch; a spike with no PR is closed without a merge, its report archived beside the plan.
This skill only runs the command and relays its output (`modes/binary.md`); it runs no step.

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `<task-id>`: the task to finish.
  Without it, the command finishes the branch's task and its report names it; off a task branch it refuses.
- `--merge` / `--local`: for someone else's PR, merge it, or clean up locally and leave it open (point 3 asks when neither is given).
- `--keep`: keep a spike's experiment, committed on a `kept/` branch, instead of discarding it.
- `--discard`: drop the branch of a task closed on the tracker that was never pushed, landing nothing (point 3).
- `--ignore-checks`: merge even when the PR head's checks failed or are still running.
  Pass it only when the user asks for it, never to get past a refusal on their behalf.
- Everything else goes to `f10 finish` verbatim.

```
f10 finish <arguments>
```

Run it in the background and wait on its exit with a Monitor until-loop, then read its output.
A finish on a PR whose checks are still running waits up to 20 minutes, which is longer than the Bash tool's 10-minute limit.

1. Once it exits, print the command's report block in a fenced `yaml` block (`conventions/report.md`) and any line beneath it, and stop.
   After a merge the lines end in the change's handoff, which is markdown: relay it verbatim beneath the block, outside the fence.
2. **Exit 3, 7 or 9 is a question**, asked once.
   Finish asks only after every refusal has passed, so nothing has changed yet.
   Exit 3 is someone else's PR alone, and 7 the bundle's riders alone.
   Exit 9 is the own-workspace question, the parent question, or several choices at once, each numbered in the message.
   Ask every choice the message lists in one `AskUserQuestion`, a question per choice:
   - **Someone else's PR**, whose author, `--merge` and `--local` the message names: clean up locally and leave the PR open (`--local`), merge it (`--merge`), or stop.
   - **The riders**, which the message names with `--close` and the ones the PR body closes: a multi-select of which riders the PR delivers.
     It has one option per rider, and the ones the body closes are recommended.
     The lead and the chosen riders close on merge, the rest stay open.
   - **Its own workspace**: finish and close this workspace (`--yes`), or stop.
     The message names the workspace, and a bare call inside the task's workspace asks it too.
     An already merged PR asks it only when no workspace in the agent host shows the worktree, because a workspace otherwise closes without asking.
     The message then says it would remove the worktree this shell is in, and the options are finish and remove the worktree and branch, or stop.
   - **The parent**, when the task is its parent's last open subtask, which the message names with `--close-parent`: close the parent too (`--close-parent`, recommended), or leave it open (`--keep-parent`).
     Neither answer stops the run, because the parent is closed or left open after the task itself finishes.
   Any stop answer stops the run.
   Otherwise rerun the same command once with every answer appended (`--merge` or `--local`, `--close <the chosen ids, comma-separated>` or `--close none`, `--yes`, `--close-parent` or `--keep-parent`) and relay its report.
   With `--yes`, a workspace then closes, ending this session, and with no workspace the shell is left in a removed directory.
3. **A task closed on the tracker** whose branch still holds its own commits is a refusal naming `--discard`.
   Pass `--discard` only when the user asks to drop that work, never to get past the refusal on their behalf.
4. A refusal that names `git rebase --onto` is the user's to run, so relay it.
   It comes from a branch built on an earlier attempt's commits after that attempt landed.
   Never run `/f10:catchup` for it, because a catchup would merge the old commits back in.
5. Every other refusal is final: print the message verbatim and stop.
   That includes red or still-running checks, whose message names the failed jobs.


=== conventions/report.md ===

# Convention · report - a step succeeded

What a step or skill prints when it **works**.
`conventions/failure.md` and `modes/dry-run.md` set the other two shapes.
A report is read once, to copy one value out of it: a url, a sha or a path.

## The facts block

Every success report opens with one aligned block, fenced and tagged `yaml` so the terminal colors it:

```yaml
task:    GH-2
title:   Add rate limiting to the public API
url:   ↗ https://github.com/amberpixels/f10/issues/2
plan:    /work/app/.f10/plans/GH-2.md
```

Print it with `f10 task report <id>`, verbatim, adding a flag for each artifact the step produced, such as `--plan <path>`, `--branch`, `--commit <sha>` or `--pr <url>` (`f10 task report --help` lists them).
The command aligns the labels, orders the rows, makes paths absolute, marks urls and drops an empty flag.
A row no flag covers goes after the block's rows in the same shape: the label with its colon, padded to the block's widest label, then a marker cell (`↗` for a url, blank otherwise), then the value.

Nothing parses the block.
If a value would break the highlighting, print it untagged.

1. **Urls are bare.**
   Never `[text](url)`, `<url>`, backticks, or a trailing comma or period.
   **Paths are absolute**, as the storage root gives them, because upstream herdr and most terminals open only an absolute path on click.
   A relative path would resolve against the pane's directory, which may not be where f10 wrote the file.
2. **Facts in the block, prose beneath it.**
   Rows carry addressable values only: task id, url, plan path, branch, commit sha, environment.
   The one exception is a `title` row right under `task`: the task's title as the tracker holds it, so the reader recognises the id without opening it.
   What changed, how far the pipeline got and what the user does next are sentences under the block.
3. **Only rows the run produced.**
   No placeholders, no `n/a`, no empty values.
   A ship run prints the shipment rows its last step declares (`skills/ship/SKILL.md`).
   A pipeline ending in a project-defined `publish`, for example, prints its `report` url and no branch, PR or sha rows.
4. **Most identifying rows first**: the task, its title, its url, then this step's artifacts.
5. **The marker means "a url a browser opens"**, so it never marks a path, a sha or a branch.
   It is `↗` (U+2197), not the double-width `🔗`.

### Several tasks

Several tasks from one run take one row each, in place of the `task` and `url` rows.
Print them with `f10 task report <ids>`, verbatim, in the fenced `yaml` block.
Ids go in `After:` order, a task outside the chain last.
Titles go in the prose beneath.

A parent and its subtasks take one block, from `f10 task report --children <parent>`.
It draws the parent, then its open subtasks nested by `After:`, each url under its title:

```
FT-71        Rate limits
│            ↗ https://x/71
└─ FT-72     Count per key
   │         ↗ https://x/72
   └─ FT-73  Reject excess
             ↗ https://x/73
```

Titles break the highlighting, so it prints untagged.
Its rows carry the titles, so nothing goes beneath it.

Never draw the rows or the glyphs by hand, or turn them into a table.

### Other reports

A step that produces nothing addressable (`implement`) reports in prose.
A skill reports the whole run the same way.
Failure and dry-run reports use the same label column and bare urls, but their block is **plain-fenced and colonless**, with no marker cell, because their values are prose.

## The next skill

A skill's **Exit** block may name a `Next:` skill.
Offer it in one line under the report, with its condition if the Exit item gives one.
Leave the call to the user: never run it.

**A chained skill is not offered, it runs.**
When the argument goes on with `&& /f10:<skill> ...`, the user already made that call.
Invoke it with the Skill tool right after this skill's report, its arguments verbatim (`--driven` kept), without ending the turn.
A stop the steps call for (a `blocked` ask, a failure) still stops the chain.

## The badge

The badge is the run state: where a run is, per phase (capture, plan, ship).
f10 writes most of it itself, because a hook sees each skill start and end, each task created or read, and each plan file written.
That covers opening a phase, closing capture and plan, and recording the task and its url.
A step calls the badge only for what f10 cannot see, such as a stop, a leaf or a task a project adapter read:

```
f10-state.sh set <capture|plan|ship> <running|done|failed|partial|prior|skipped|blocked> [<leaf>]
f10-state.sh task <id> [<url>]
f10-state.sh note <reason> [<next>]
f10-state.sh pipeline <step>...
```

`bin/` is on the Bash tool's `PATH`, so the bare name is the command.
Each step's `Badge:` line says what it reports, and a step without one reports nothing.
Inside a pipeline, `/f10:ship` declares every step with `pipeline` and passes the current one as `<leaf>`.

- `prior`: the work exists from an earlier run, such as a reused plan.
- `partial`: the run stopped after producing something durable (`conventions/failure.md` rule 7).
- `blocked`: a decision ended the run, not breakage: a judge verdict or a driven ask.

`note` records why a run stopped and what unblocks it, for `f10 status`.
The daemon reads how a turn ended from it, stall detection reads it, and the ledger records every call.

**Never skip a badge call**, because `f10 stats` times each step from it.
A call that fails is ignored: never retry it, mention it or let it change the run.
Send it with the step's first real call (`conventions/latency.md`).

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
