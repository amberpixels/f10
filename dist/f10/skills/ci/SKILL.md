---
name: ci
description: "f10 ci skill - triage a red CI run on the task's PR: read the first real failure's log, run verify, then make one fix round when the change broke it, rerun the failed jobs once when it flaked, and ask when the default branch is red too. Use when the user says \"/f10:ci [<task-id>]\", asks why CI is red on a PR, or wants a red run fixed or rerun."
allowed-tools: Bash, Read, Edit, Write, Grep, Glob, AskUserQuestion
argument-hint: "[<task-id>] [steering]"
---

# f10 · ci

Running this skill authorizes three actions, for this task's PR only:
- the fix round's commit and its push, which is never forced
- rerunning the PR's failed jobs
- the push of a catchup the step's guard integrates

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`).
  Nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
- `--driven`: follow `modes/driven.md`.
  Everything below still runs.
  The daemon and the watcher send it this way.
- `<task-id>`: the preamble runs the forward check (`modes/forward.md`); when it forwarded the task, print its report and stop.
  Otherwise the subject is the PR of the branch checked out here.
- No argument: the PR of the branch checked out here.
- Extra text is steering ("rerun only", "the lint job is known to flake").

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" ci`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then come the ci and catchup steps.
   The block above also holds the forward check.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **ci** step.

**Exit**
- Stop at the step's report.
  The report shows a fix pushed, jobs rerun, an ask, or checks no longer red.
  Unless the step asked, run `f10 state done ci` before the report, because the daemon and the watcher read it as the end of the turn they sent.


Each `=== <path> ===` line below opens a section carried in this text. None of those paths is a file to read from disk.

=== conventions/core.md ===

# Convention · core - what every run keeps

A skill's preamble block holds the repo's facts, its overlays and the **procedure** for this run.
The procedure is the commands to run in order, filled in for this repo.
Follow the procedure for the mechanics, and the skill's and steps' text for the judgment.
`f10 workbook step:<name>` prints a step's procedure the block did not print, and `f10 <command> --help` gives a command's flags.
A command's `next:` line names the next move, and a refusal's `fix:` line names its fix.

- `--help`: print the skill's Arguments list in a plain fenced block, one row per item saying what it does for the user, and stop without loading or running anything.
- `--dry-run`: print `f10 config` and the procedure `f10 workbook <skill>` prints, then stop without running any of it.
  The workbook call takes `--task <id>` for a task id and `--driven` when given, and ship adds `--flow <name>` and `--pace <name>`.

## How a run talks

- Print what is true now and what the user does next, never a recap or a closing summary.
- Text f10 writes, such as a task, a plan or a PR, puts one rule in a sentence and gives the reason where one exists.
- Unless `project.md` says `visibility: public`, nothing that leaves the machine names f10, plans or `.f10/`.
- A transient task is a task kept on this machine only, with an id such as `ABC-T12`.
  Its id never goes into a branch name, a commit message, PR text or a tracker task, because nobody else can read it.
  Only f10's own metadata carries it, such as the `Task:` trailer and the PR's hidden state block.
- Independent calls go in one message, because a run's cost is its turns.
- A success report opens with the facts block `f10 task report <id>` prints, task files included.
  Flags add other rows (`--help` lists them).
  A row no flag covers follows its shape: the label padded to the block's widest, `↗` before a url, and an absolute path for a file.

## When a step fails

1. Stop at the failing step, and push, open or deploy nothing after it.
2. Retry once, and only when a retry could work.
3. Never stand in another tool for a declared adapter that is missing or erroring.
4. Mark the badge `failed`, or `partial` when the run left commits, a PR or a deploy, as the procedure says.
5. Print this block, with what the step produced, and stop:

```
f10 · <step> FAILED

what failed     <the action and the command, verbatim>
error           <the actual error text>
completed       <the steps that succeeded, and their artifacts>
state           <what exists now>
preserved       <what the step produced, if anything>
next            <the smallest thing that unblocks it>
```

A step that declines correctly, such as a judge's stop or a gap left on its default, reports an outcome, not a failure.

=== modes/driven.md ===

# Mode · driven - a run prompted from another session

A **driven** run is one that another session prompted, through `f10 start` or `f10 forward`.
Nobody is watching its pane, so a question asked there stalls until someone finds it.
Driven mode changes how questions travel, and the steps, plans and reports stay the same.

The token `--driven` anywhere in the argument turns it on, for the whole run.
A chained skill (`/f10:plan ... && /f10:ship ...`) passes `--driven` on.
A step's own **Driven** paragraph, such as judge's or catchup's, adds to this file for that step.

## Questions become one ask

Never open `AskUserQuestion`, and never end a turn on a question in chat.
Every question the steps call for goes into one ask, which the procedure prints as `f10 state ask` joined to a `blocked` badge.

- Number the questions, and put each one's options in brackets with the default first: `1. Reuse the saved plan? [reuse | re-plan]`.
  The inbox offers only bracketed options as choices.
- Each option says what happens when it is chosen, such as `merge now - the app reads an empty volume until the copy runs`.
- Keep the one fact the answer turns on in the question, because the inbox asks each question on its own.
  Other background, such as what failed or a log url, goes in the second argument.
- Name things as the user knows them, never by a shorthand coined during the run.
- Print the banner the command prints, verbatim, in a code fence under a facts block that carries the task, and end the turn.
  Add nothing after it, because the banner already says what to type and where.

These open questions never become an ask:

- **A gap** stays on its default, and the report lists it (the plan's **Gaps** section).
- **A conflict** is settled by the task's intent, and each choice is written down (the catchup step's Driven paragraph).
- **A base with no code, or not on origin before `pr`**, is a wait.
  The procedure stops with `f10 state wait <base-id>`, and the daemon sends ship again once the base moves.
- **A stale task's verdict** ends the run blocked and names the verdict file (the judge step's **Before planning**).
- **A bug task that carries its own investigation** is trusted when the cited code still reads as the task says, and verified otherwise.
- **A costly bug under `debug_costly: skip` or `reproduce`** follows the frontmatter's value.

Three bug questions do become one ask each: a report with more than three problems, a costly bug under `debug_costly: ask`, and a cause not confirmed.
The last one's plan is still written, marked `Reproduction: unconfirmed`, so the daemon goes on.

## A turn ends at its report

The daemon takes a turn that ends before its report as a failed attempt and sends the step again.
The third such turn with no progress halts.
A driven turn ends in only three ways: the step's report, an ask, or a failure.

- Run verify and other long commands in the foreground, with a raised `timeout`.
- Wait for a background command in the same turn, with a Monitor until-loop on its exit.
- Wait for a subagent by its own report. Never poll its output file, because that may never end.
- Stop every shell before the turn ends, a command moved to the background included, because the agent shows as working under it.
- Stay inside the session's existing permissions, because a permission dialog cannot travel through run state.

## The answer

An answer arrives as your next prompt, numbered the way the ask was.
A context line such as `f10: this reply answers your ask: 1. merge now` names the options chosen, and that line is the answer.
A prompt that arrives while no ask is recorded is steering, not an answer.

When the answer arrives, run the call the procedure prints beside the ask, `f10 state set <phase> running [<leaf>]`, which clears it.
In ship the leaf is the stop's flow entry.
An ask printed alone needs none.
Then mark each answered gap **Resolved** in the plan file and fold it into the stages.
Then resume from the step that stopped.

## When f10 finishes the task

When the ship prompt says that f10 finishes the task after ship, end the report with the line `f10 status --next <id> --pr <number>` prints, verbatim, leaving out `--pr` when there is no PR.
Never write that line yourself, because the batch may have halted or stopped since the prompt was sent.
A driven run whose prompt does not say this adds no such line.

=== modes/forward.md ===

# Mode · forward - a task another worktree holds

A task started with `f10 start` has a worktree and an agent of its own, and a task-id command run for it here would work on the wrong branch.
So `/f10:plan`, `/f10:ship` and `/f10:ci` hand the command to that agent first.
The preamble runs `f10 forward` before it prints anything else, and the model reads only the outcome:

- **Forwarded**: print the command's output in a fenced `yaml` block, then its note when there is one, and stop.
  The note says where the text landed, such as the open ask it answers.
- **The task is here**: the skill runs in this session.
- **Any other outcome** is a failure block, which the skill reports before it stops (`conventions/core.md`).

=== steps/ci.md ===

# Step · ci - triage a red CI run on the task's PR

It decides whether the change broke the build, the host flaked or the default branch is broken.
Input: the open PR of the branch checked out here, whose head reads red.
Output: one of a fix round pushed, the failed jobs rerun, or an ask.
Its commands are in the procedure (`f10 workbook step:ci`), which the skill prints or names.

Inside ship the step runs under the badge of the entry it runs before.
Sent on its own by `/f10:ci`, its `done ci` call is not a badge: it is the end signal that the daemon reads, like catchup's.

No flow names `ci`.
The step runs when one of three callers reads red checks on the PR:

- **Ship** reads the checks at each entry boundary once the PR is open (`skills/ship/SKILL.md` → Run), and at its Exit.
- **The daemon** reads them on its tick, and sends `/f10:ci --driven` to the task's agent.
- **The watcher** reports a red PR once, and sends `/f10:ci --driven` only under `watch_ci: on`.

**The `ci` overlay** (`.f10/instructions/ci.md`) is optional.
It may name jobs that are known to flake, which are always rerun and never fixed.
It may also name jobs never to fix, such as a deploy preview or a licence scan, which are always an ask.
A job the overlay names overrides the table in point 3.

**The triage record.**
f10 keeps what this step tried as a git config key on the branch, `branch.<branch>.f10-ci`, which never leaves the machine.
A fix round counts for the whole branch, because it pushes a new head, and a limit kept per head would let the next red head be fixed again.
A rerun counts for its head, because a rerun leaves the head where it was.
Any read that finds the head green clears the record, so the limits hold for one red spell.
The `f10 pr checks` record and rerun commands write it, and refuse an action already spent.
A `left` entry counts for its head, and marks a head the user chose to leave red.

1. **Read the triage.**
   - Green or pending means the head moved on since the caller looked.
     Say so in one line and end the step, because pending waits for no one but finish.
   - Red prints three fields:
     - `first`: the first failed job that was not cancelled, and its run
     - `default`: how that job last ended on the default branch
     - `tried`: this red spell's record
   - A `tried` line `left at <this head>` means the user, or ship's note on a red default branch, already chose to leave this head red.
     Say so in one line and end the step, so a later boundary or tick does not ask again.
2. **Bring the base in first** when the branch is behind or conflicts with it, as the **catchup** step's **As a guard** does before a `pr` entry.
   A guard that integrates pushes the result, never forcing, then ends this step, because the new head runs CI again on code that includes the base.
3. **Find the cause.**
   Read the `first` job's log, never a cancelled job's, because a cancelled job only stopped after another failed.
   Then run verify locally.
   The two facts decide:

   | local verify | `default` | what the step does |
   |---|---|---|
   | red | any | the change broke it: one fix round (point 4) |
   | green | green, or `none` | a flake or the host's trouble: `f10 pr checks --rerun`, once |
   | green | red | the default branch is broken: an ask, at every pace, and never a fix |

   `default: none` means the job has no finished run on the default branch, such as a new or renamed job.
   It counts as green, because a rerun costs little and a second red ends in an ask anyway.
   A log that shows a host failure (a timeout or a 5xx while downloading tools) while verify is red still follows the table: a red verify is the change's own.
4. **The fix round.**
   - If `tried` already holds a fix, this red spell has had its fix round, so go to point 5 instead.
   - Fix the cause the log and verify show, in the house style, then run verify until it is green.
   - Record the fix before committing.
     The commit message names the failing job and the cause in plain words.
   - Push, never forcing.
     When ship runs this step before a `pr` or `push` entry, leave the push to that entry, so the fix goes out with it.
     Every other entry pushes only on some outcomes, as a judge after `pr` does on yellow alone, so before one of those the step pushes its fix itself.
   - Red verify that cannot be fixed fails the step (`conventions/core.md`), with the work left uncommitted.
5. **Ask** when the table says so, or when the action it picks is already in `tried`.
   That is red after a fix round, or red again after a rerun of the same head.
   The question names the job and its log url.
   It also gives the local verify result, the default branch's result and what was tried.
   The options, recommended first, are:
   - after a spent fix or rerun: **fix again**, **rerun once more**, or **leave it red**.
   - with the default branch red: **leave it red**, **fix it in this PR** or **rerun once more**.
     **Leave it red** comes first because the default branch needs its own fix.

   An ask runs no `done ci`, because the run waits on the answer.
   Sent on its own, the step asks with no badge, because ship is done, and the `done ci` that ends the answered turn clears the ask.
   Ship mid-flow takes the default branch's case differently: it records `left`, notes it with `f10 state note` and goes on, and the question is asked at the end of the run.
   **Leave it red** is recorded as `left` too, so no later read of this head asks again.
   **Fix again** and **rerun once more** are the user's override of the record: the step runs `git config --unset branch.<branch>.f10-ci`, then the point the answer names.

**Report**: one line with the outcome and the job, or the ask.
For example, `ci: lint failed on the change - fixed in 3f2a1c9, pushed` or `ci: test flaked - reran run 77`.
It carries a `commit` row when the step committed.

**On failure:** an `f10 pr checks` error, a rejected push, or red verify that cannot be fixed (`conventions/core.md`).
A rejected push leaves the commit local, badge `partial` on `ci`.
Never force-push to clear it.

Overlay: a `--- overlay: ci.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/catchup.md ===

# Step · catchup - a branch brought up to date with its base, conflicts settled

Role: a **senior engineer and git expert** integrating someone else's changes into your branch, keeping both sides' intent.
Input: the current branch, in this checkout.
Output: the branch rebased onto its base or merged with it, every conflict settled and verify green.
It pushes nothing.
Its commands are in the procedure (`f10 workbook step:catchup`), which the skill prints or names.

This step writes no task, no plan and no tracker comment.
It never writes a phase, because the ship run it may run between owns that state.
Its `f10 state done catchup` call is not a badge: it is the end signal that the daemon reads.
A run that meets no conflict, or finds nothing to bring in, is a **correct run**.

**The branch marks.**
f10 records what a catchup needs as git config keys on the branch, `branch.<branch>.<key>`.

- `f10-after` and `f10-after-branch` are the base task and its branch, which `f10 start --after` records.
- `f10-landed` says the branch must take in the default branch.
  `f10 finish` sets it when the base task merged.
  The daemon sets it when the branch's pull request falls behind the default branch or conflicts with it.
  The watcher under `watch_catchup: on` sets it only when the branch conflicts with the default branch or the host will not merge it while behind.
  Ship's guard sets it when bringing the default branch in conflicts.
- `f10-base-moved` is set in the same ways, for an `f10-after-branch` base that moved past this branch.
  It names the base commit that the setter checked against origin before the branch is pushed.
- `f10-base-tip` is the base commit the branch was last built on.
  `f10 start --after` and `f10 finish` set it, and clearing the marks refreshes it.

`f10-landed` and `f10-base-moved` stay set until a catchup clears the marks.
Clearing them uses the `branch` row `f10 pr catchup` printed.
A run that skipped point 2 has no such row, so it reads the branch with `git branch --show-current`.
It reads it only once the merge or rebase has concluded, because HEAD is back on the branch then.

1. **Check the preconditions.**
   An **operation already in progress** is a merge or a rebase the user started by hand, or one the daemon started and stopped on a conflict.
   This step settles it in place.
   The project load prints an `in progress:` line among its facts when there is one.
   Without that line, look under `git rev-parse --git-dir`: a `MERGE_HEAD` there is a merge, and a `rebase-merge/` directory or a `rebase-apply/rebasing` file is a rebase.
   The operation's other side is the base, and ours and theirs follow point 4's rule for that operation.
   For an operation in progress, skip the fetch, points 2 and 3 and the dirty-tree stop.
   Name the operation and its other side in one line, then go to points 4 and 5.

   With no operation in progress, a dirty tree stops the run.
   **Never stash**, and never pass `--autostash`, because the stash is shared across worktrees.

2. **Find the base and the method** from `f10 pr catchup`, which prints these `key: value` lines:
   - `branch`, the branch being caught up.
   - `base`, the ref to integrate, and `sha`, its commit.
   - `upstream`, the base's old tip, printed only with `method: onto`.
   - `found` and `how`, what the base was found through and how.
   - `method`, one of `merge`, `rebase`, `onto` or `none`, and `why`, what set it.
   - `mark`, the key and value that a conflict sets.
   - `code`, printed only for an `f10-after-branch` base.
     It is `yes`, or `none` when the base branch has no commit of its own past its own base, merges not counted.

   The base is the first of these that applies:
   - the default branch, when `f10-landed` is set;
   - the `f10-after-branch` branch, at the commit `f10-base-moved` names when that mark is set, and otherwise with its local branch read first;
   - the default branch.

   When the branch holds `f10-base-tip` and the base no longer does, because the base was squash-merged or rebased, the method is `onto`, which replays only the branch's own commits.
   An `f10-base-moved` commit the base branch no longer holds fails and names the key to unset.
   A batch moves such a mark to the base's new head first when the base is one of its own tasks.
   `found: f10-after-branch gone` means the base task was finished.
   In that case `git config --unset` both `f10-after` and `f10-after-branch`, because the base printed is already the default branch.

   Print the `how` line before anything moves.

3. **Integrate** by the `method` line.
   `catchup: off` turns off only ship's guard (**As a guard**, below).
   A run asked for by name, or sent by the daemon, still integrates.
   `none` means the base is already in the branch: clear the marks and write the `done catchup` signal as point 5 does, then report and stop.
   A clean integration goes on to point 5, and a conflict goes to point 4.
   Never pass `-X ours`, `-X theirs` or `--skip`.

4. **Settle each conflict, keeping both sides.**
   Take one side only where it supersedes the other, and say so.
   - Under a merge, ours is the branch and theirs is the base.
     Under a rebase, `onto` included, the two are **swapped**.
     Say which applies once, before touching a file.
   - Triage with `git diff --name-status --diff-filter=U`.
     `UU` is a textual conflict.
     `AA`, `DU`, `UD`, `AU` and `UA` are structural conflicts, and each gets a decision.
   - Never hand-merge a generated file, such as a lock file, a schema dump or a compiled asset.
     Settle its source, then regenerate it with the project's command, and ask first if that command is slow or has side effects.
   - Read the whole file.
     Where a hunk is unclear, read each side's history since `git merge-base`, with `git log` and `git diff`.
   - A rename on one side and a change on the other keeps the rename and re-applies the change.
     A file both sides added becomes one implementation.
     A change on one side and a delete on the other is decided from context, and asked when context does not settle it.
   - **Never leave a marker** (`<<<<<<<`, `=======`, `>>>>>>>`).
     Never invent code beyond merge glue, such as a combined import list.
   - **Genuine ambiguity** is both sides changing the same business logic in incompatible ways.
     Collect every such file into **one** `AskUserQuestion`.
     For each file, say what ours and theirs wanted, and offer keep ours, keep theirs, or a named reconciliation.
   - `git add` each settled file, then confirm with `git grep` over the staged files that no conflict or marker remains.
     Then conclude the operation.
     Replayed rebase commits keep their own messages.
   - Once the operation is concluded, each hunk settled by taking one side or by a named reconciliation is a lore **decision** on the branch's task.
     It is anchored at the commit that now holds it.
     Its body opens with `catchup: <path>`, because the pr step renders the change's catchup decisions from it under the PR's `## Catchup` heading.
     No decision is written for both sides kept mechanically, for a branch with no task, or for a clean integration.
     A failing `lore add` is one line in the report, never a failed step.

5. **Verify** with the load's `verify:` line.
   Red verify with no textual conflict is a **semantic conflict**, such as a renamed function or a dropped column.
   Fix it by the branch's intent, then verify again.
   Under a merge, the fix goes in a fix-up commit with `--step catchup`.
   Under a rebase, fold it into the commit it fixes.

   Once verify is green, clear the marks and write the `done catchup` signal, all before the report.
   With an operation already in progress on entry, the report names each mark left set.
   The `done catchup` signal is how the daemon knows the turn ended.
   Git then tells the daemon whether the turn settled (see **Sent by the daemon or the watcher**).
   A settled turn has nothing in progress, no conflict marker, the base in the branch and verify green.
   Verify is green when the daemon's own run of it passes, or, where the turn ran verify itself, when the marks are cleared.
   Every run writes the signal, a run by hand included.

6. **Report** with `branch`, `base` and `commit` (the new HEAD) rows.
   For an operation that was already in progress, `base` is the other side the loader named.
   Under the block, list:
   - the commits brought in, which for an operation already in progress are the ones the user's merge or rebase brings;
   - each file's resolution: kept both, merged intent, took one side (and why), regenerated, or asked;
   - verify green;
   - after a rebase or `onto`, that the next push needs `--force-with-lease`, which this step does not run.
   - last, for a run the daemon or the watcher sent, what comes next and who does it.
     By default that is "f10 tests the branch and pushes it".
     When this run was told to run verify, it is "f10 pushes the branch".
     The pane goes idle after this line, so a report that ends at what was not pushed reads as stuck.
     A failed run ends with what is left instead.

   When `why` says the method was the default, name the frontmatter key that declares it: `catchup: merge | rebase | off`, or `catchup_stacked: merge | rebase` for a base found through `f10-after-branch`.

**As a guard**: `/f10:ship` runs this step before implement, before each `pr` entry and before a change judge, as the ship skill says.
It does so because the PR should carry the moved base, and a verdict should be on code that merges.
The guard differs from the run above in these ways:

- **Base and method** come from `f10 pr catchup --guard <entry>`, where the entry is `implement`, `pr` or `judge`.
  Before `pr` and before a change judge, it reads every base from origin, because origin holds what the PR targets.
  That way unpushed commits of another task never ride into this PR, and `f10-base-moved` changes nothing.
  Before implement, point 2's order stays, and a branch with no recorded base has nothing to do.
  Once this branch is on origin, the guard merges, whatever `catchup:` or `catchup_stacked:` says, so the push after it never forces.
  `found: f10-after-branch gone` unsets both keys, as point 2 says.
- **Nothing to do** puts nothing in the report.
  `method: skip` covers `catchup: off`, the default branch itself, no recorded base before implement, and a base not yet on origin before `pr`.
  `method: none` means the base is already an ancestor, and the guard still clears the marks.
- **A clean tree** is the ship skill's job: it commits the tree first where it has to, and the guard never stashes.
- **An operation already in progress** on entry belongs to the user, not to the guard.
  Fail the run before anything moves, and never abort the operation.
  Put the operation and its other side in the `state` row, and `/f10:catchup` in `next`.
- **A conflict fails the run.**
  The guard settles no conflict and asks nothing.
  Before failing, it marks the branch through `f10 pr catchup --mark`, so point 2 finds the same base later.
  Never write the mark with `git config` by hand, because a stopped rebase detaches HEAD and the branch name then reads as empty.
  Then run `git merge --abort` or `git rebase --abort`, so the branch is as it was, with any mark kept.
  Put `/f10:catchup` in the `next` row.
  The daemon reads the mark and the `stop guard` kind, never the note or the `next` row, to decide to send a catchup.
- **Verify** runs when commits came in, except before implement, because implement runs its own verify next.
  Red verify is a semantic conflict that the guard leaves to `/f10:catchup`.
  Run `git reset --hard` to the sha read before integrating, which is safe because the tree was clean, then mark and fail as for a conflict, the `stop guard` call included.
- **Marks** are cleared once the integration is clean and verify, where it ran, is green.
  The guard writes no `done catchup` signal, because ship's phase reports for it.
- **The report** is one line in the ship run, naming the base, the commits brought in and the method.

**Driven** (`modes/driven.md`): a driven run is one sent by the daemon, or by the watcher under `watch_catchup: on`.
The method is point 3's.
The sender pushes the branch itself once this run ends clean.

**Sent by the daemon or the watcher** with steering: the sender integrated the branch itself and prompts this step only for what git or verify could not settle.
The steering says which of four cases it is:

- **A merge or rebase is in progress**, with its conflicted files named.
  Point 1's operation-in-progress path settles it in place, and a rebase continues through its remaining commits.
- **The base came in cleanly and verify is red**, with the failing command and a log of its output named.
  Skip points 1 to 4, and fix it as point 5's semantic conflict.
- **The last turn left it unsettled**, naming what is left.
  That is conflict markers, uncommitted paths or the base missing from the branch.
  Settle that in place and commit it.
- **The base came in cleanly and the sender cannot run verify**: the project's Verify heading is prose, or the watcher sent it, since a watcher pass stays short.
  Skip points 1 to 4, and run point 5 whole, its marks included.
  That means verify, fix a red by the branch's intent, and clear the marks once green.

When the steering also says to run verify and clear the catchup marks (the sender cannot run verify), do so after settling, as point 5 says.
Otherwise leave the marks as they are, because the daemon clears them once its own verify is green.
Never abort the operation or reset the branch on a failure, because the daemon reads the state the run leaves and prompts again naming what is left.
After the turn, the daemon checks the branch from git, runs verify itself where it can, clears the marks and pushes.
A mark still set after a turn that was told to clear it reads as verify not green.
The run never asks: no `AskUserQuestion` and no `f10 state ask`.
Verify runs in the foreground, or is waited on in the same turn, and the turn ends only at the report (`modes/driven.md`).
The daemon reads point 5's `done catchup` signal as the run's end.
The watcher reads only git: the mark, the tree, the base in the branch and no conflict marker.

Every question point 4 would put to the user is decided instead by the task's intent.
Read that intent once, from the plan file (`<storage root>/plans/<id>.md`, the id from `f10 task current`) and from the task body (`f10 task read <id>`).

- **Genuine ambiguity**: reconcile the two sides where they can be reconciled, as point 4 says.
  Where they truly clash, keep the side that serves the task, and name it in the report as `decided by the task's intent`.
- **A change against a delete** is decided the same way, and never asked.
- **A generated file**: settle its source and regenerate it with the project's command, without asking.
  A regenerate that fails is a failure, as below.

Each choice is written down, one per file, so the reviewer and the change judge see what was chosen:

- Point 4 writes a lore `decision` for a hunk settled by taking one side.
  A driven run writes one for every file decided by the task's intent, a change against a delete and a regenerate included.
- When the branch has an open PR, add a line to its body under a `## Catchup` heading: `<path>: kept <side>, <why>`.
  Read the body with `f10 pr view`.
  Add the line to the heading's existing lines, or under a new heading at the end of the body.
  Write it with `f10 pr edit --body-file <file> --patch`, with the draft in a temp file outside the repo.
  `--patch` says the draft is the body as read with a line added, so text a person edited is written with their edits in it and still reads as edited.
  With no PR, no line is written: lore and the report carry the choice, and the pr step renders the heading from lore when it opens the PR.

Any failure is `f10 state note "<what failed>" "<what is left>"` and then `f10 state done catchup`, never an ask.
The signal ends the turn, and git tells the daemon that it did not settle.
That covers the **On failure** cases below and a conflict the step cannot settle at all, such as a binary file both sides changed or a regenerate that fails.

**Sent by the watcher**: the prompt says so, and names the sha the branch stood at before the watcher integrated.
A failure then puts the branch back at that sha, with its marks kept, because nobody follows up in this pane.
For an operation still in progress, run `git merge --abort` or `git rebase --abort`, whatever was settled.
Otherwise, when verify is red after the integration concluded, run `git reset --hard <that sha>`.
The report says which of the two ran.
The watcher reads a mark that is still set as a catchup that did not end, and it reports it once.

Run by hand, without `--driven`, point 4 asks exactly as written.

**On failure:** the base has no ref, the operation cannot start, or verify stays red.
Abort with `git merge --abort` or `git rebase --abort` only if nothing is settled yet.
Otherwise keep the resolutions, and report which operation is in progress and which files are settled and staged.
An operation already in progress on entry is the user's, so never abort it.
It stays in progress, what was settled stays staged, and the report names it.

Overlay: a `--- overlay: catchup.md ---` section, printed apart from this text, extends this step and wins where the two differ.
