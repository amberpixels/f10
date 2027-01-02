---
name: finish
description: "f10 finish skill - close a task without leaving this session: merge its PR or MR (a branch never pushed merges into the local default branch), archive the plan, close the task's workspace in the agent host, remove the worktree and its branch, pull main; a spike with no PR closes without a merge, its report archived and its experiment discarded or, with --keep, kept on a branch. Use when the user says \"/f10:finish [<task-id>] [--yes] [--merge | --local | --keep | --wont-do] [--ignore-checks]\" or asks to finish, close out or clean up a merged task, to close a task, started or not, as won't do, a duplicate or superseded, or to clean up after reviewing someone else's PR."
allowed-tools: Bash, Monitor, AskUserQuestion
argument-hint: "[<task-id>] [--yes] [--merge | --local | --keep | --discard | --wont-do [duplicate|superseded <id>]] [--close <ids|all|none>] [--ignore-checks] [--ignore-text]"
---

# f10 · finish

Finish a task: `f10 finish` merges its PR or MR, or a branch never pushed into the local default branch, archives its plan, closes its workspace and removes its worktree and branch; a spike with no PR is closed without a merge, its report archived beside the plan.
This skill only runs the command and relays its output (`modes/binary.md`); it runs no step.

**Arguments**
- `--help`: run the command's own `--help` and print it verbatim (`modes/binary.md`), then stop, and nothing below applies.
- `<task-id>`: the task to finish.
  Without it, the command finishes the branch's task and its report names it; off a task branch it refuses.
- `--merge` / `--local`: for someone else's PR, merge it, or clean up locally and leave it open (point 2 asks when neither is given).
- `--keep`: keep a spike's experiment, committed on a `kept/` branch, instead of discarding it.
- `--discard`: drop the branch of a task closed on the tracker that was never pushed, landing nothing (point 3).
- `--wont-do [duplicate|superseded <other-id>]`: close the task without landing it.
  Its open PR closes with a comment naming the reason.
  The task closes on the tracker, as Not planned on GitHub, and the worktree, branch and workspace go.
  It also closes a task nobody started, which has no branch to remove.
  A duplicate or superseded close takes the other task's id last: `--wont-do duplicate <other-id>`.
  Pass it only when the user asks to abandon the task, never to get past a refusal on their behalf.
  `--drop` is now a plain `--wont-do`.
- `--ignore-checks`: merge even when the PR head's checks failed or are still running.
  Pass it only when the user asks for it, never to get past a refusal on their behalf.
- `--ignore-text`: merge even when the PR's head holds commits newer than its title and body.
  Pass it only when the user chooses it, never to get past the question on their behalf.
- Everything else goes to `f10 finish` verbatim.

```
f10 finish <arguments>
```

Run it in the background and wait on its exit with a Monitor until-loop, then read its output.
A finish on a PR whose checks are still running waits up to 20 minutes, which is longer than the Bash tool's 10-minute limit.

1. Once it exits, print the command's report block in a fenced `yaml` block (the facts block) and any line beneath it, and stop.
   After a merge the lines end in the change's handoff, which is markdown: relay it verbatim beneath the block, outside the fence.
2. **Exit 10 is a sign-off somebody still owes**, and no question.
   The message names each task and the person who has to accept it, and nothing has changed.
   Print it and stop. The user records the acceptance with `f10 bundle signoff <task> --given`, or on the task's card, and runs finish again.
   A sign-off is that person's word, so never record one yourself to get past the refusal: run `--given` only when the user says the person accepted the task.
   Pass `--ignore-signoffs` only when the user says to merge without it.
3. **A task its own PR merged into another task's branch is not finished.**
   Finish cleans up and its report says which task it now ships with. The tracker's task stays open until that task's PR merges, so say that and offer nothing more.
4. **Exit 3, 7 or 9 is a question**, asked once.
   Finish asks only after every refusal has passed, so nothing has changed yet.
   Exit 3 is someone else's PR alone, and 7 the bundle's riders alone.
   Exit 9 is the own-workspace question, the parent question, a description behind the PR's head, or several choices at once, each numbered in the message.
   Ask every choice the message lists in one `AskUserQuestion`, a question per choice:
   - **Someone else's PR**, whose author, `--merge` and `--local` the message names: clean up locally and leave the PR open (`--local`), merge it (`--merge`), or stop.
   - **The riders**, which the message names with `--close` and the ones the PR body closes: a multi-select of which riders the PR delivers.
     It has one option per rider, and the ones the body closes are recommended.
     The lead and the chosen riders close on merge, the rest stay open.
   - **A description behind the head**, where the message says how many commits are newer than the PR's title and body and names `--ignore-text`.
     The default is to stop so the PR is refreshed first, because a squash writes that body into history.
     The other option merges it as described (`--ignore-text`).
   - **Its own workspace**: finish and close this workspace (`--yes`), or stop.
     The message names the workspace, and a bare call inside the task's workspace asks it too.
     An already merged PR, or a `--wont-do`, asks it only when no workspace in the agent host shows the worktree, because a workspace otherwise closes without asking.
     The message then says it would remove the worktree this shell is in, and the options are finish and remove the worktree and branch, or stop.
   - **The parent**, when the task is its parent's last open subtask, which the message names with `--close-parent`: close the parent too (`--close-parent`, recommended), or leave it open (`--keep-parent`).
     Neither answer stops the run, because the parent is closed or left open after the task itself finishes.
   Any stop answer stops the run.
   Otherwise rerun the same command once with every answer appended (`--merge` or `--local`, `--close <the chosen ids, comma-separated>` or `--close none`, `--yes`, `--close-parent` or `--keep-parent`) and relay its report.
   With `--yes`, a workspace then closes, ending this session, and with no workspace the shell is left in a removed directory.
5. **A task closed on the tracker** whose branch still holds its own commits is a refusal naming `--discard`.
   Pass `--discard` only when the user asks to drop that work, never to get past the refusal on their behalf.
6. A refusal that names `git rebase --onto` is the user's to run, so relay it.
   It comes from a branch built on an earlier attempt's commits after that attempt landed.
   Never run `/f10:catchup` for it, because a catchup would merge the old commits back in.
7. Every other refusal is final: print the message verbatim and stop.
   That includes red or still-running checks, whose message names the failed jobs.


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
