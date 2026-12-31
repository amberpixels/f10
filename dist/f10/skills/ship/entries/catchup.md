
Each `=== <path> ===` line below opens a section carried in this text. None of those paths is a file to read from disk.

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
