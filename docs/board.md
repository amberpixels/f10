# The board, version 6

What changed in a project over a calendar window (**the feed**, `view: feed`, the default), or where every task of it stands: done lately, in progress at which stage and who owes the next move, and what comes next (**the state**, `view: state`, `f10 board --state`).
`f10 board` prints it; `--json` prints the **Board JSON** this file specifies, `docs/board.schema.json` is its JSON Schema, and `cli/internal/lookaround` the one implementation.
A renderer (the terminal, the HTML report) draws the JSON and decides no group or stage; the board skill prints the terminal's drawing.

## Shape

The state view:

```json
{
  "version": 6,
  "generated_at": "2026-10-23T12:00:00Z",
  "view": "state",
  "project": { "id": "github.com/acme/widgets", "name": "widgets", "host": "gh", "checkout": "/code/widgets", "remote": false },
  "window": { "since": "2026-10-16T12:00:00Z" },
  "sources": [
    { "name": "host", "ok": true, "took_ms": 840 },
    { "name": "tracker", "ok": false, "error": "gh: To get started with GitHub CLI, please run:  gh auth login", "took_ms": 12 },
    { "name": "local", "ok": true, "took_ms": 30 }
  ],
  "rows": [
    {
      "key": "FT-71",
      "task": { "id": "FT-71", "title": "Rate limit the public API", "url": "https://…/issues/71", "status": "OPEN", "priority": "high" },
      "stage": "in-review",
      "stage_from": "trace",
      "who": { "agent": "ft-71-3f0312", "agent_status": "idle", "model": "opus", "author": "ann", "reviewers": ["bob"] },
      "where": { "pr": { "number": 80, "url": "https://…/pull/80", "state": "open", "head": "FT-71/rate-limit", "base": "main", "mergeable": "clean", "checks": "green" },
                 "branch": "FT-71/rate-limit", "worktree": "/code/widgets.FT-71-rate-limit", "workspace": "FT-71" },
      "review": { "step": "resolve", "round": 1, "open": 2 },
      "last_activity": "2026-10-22T09:12:00Z",
      "next": { "command": "/f10:resolve FT-71" }
    }
  ]
}
```

| field | meaning |
|---|---|
| `version` | `5`, this version of the spec |
| `generated_at` | when the board was read: for a board answered from the saved snapshot, the time of the read it was saved from |
| `view` | `feed` or `state` |
| `project` | `id` is the normalised remote (`github.com/org/repo`); `name` the main checkout's basename; `host` `gh` or `glab`; `checkout` the main checkout, absent with `--remote`; `remote` true when the local collector was skipped; `local_only` true for a checkout with no origin remote |
| `window` | `since`, the start of the feed's span or of the period the state's `done` rows cover; for the feed, `end` (exclusive; absent for a span from a time until now), `chosen` (the window named, `since <time>` for a time, or the default's pick: `today` or `last-workday`) and `fallback` (true when the default fell back because today has no activity yet) |
| `sources` | one entry per collector, in order `host`, `tracker`, `local`: `ok`, `skipped` (on purpose), `error` (why it failed), `notes` (what it could not read, the rest kept; `local only` on a local-only checkout's skipped host), `took_ms`; a failed source showing what it read earlier also has `stale` true and `read_at`, the time of that data |
| `rows` | the state's rows, by group (below) then stage order (below), `next` rows by priority then the tracker's order, the rest by last activity; empty in the feed |
| `feed` | the feed's rows and quiet line (below); absent in the state |

**A row** is one task, or one request naming no task.

**Several projects** (`f10 board --all`, `--group`, more than one `-C`) print a JSON array of these documents, one per project in scope order; a project nothing could read is a document with every source failed and no rows.

**People.** `who.person` is the one name a row groups under: the tracker assignee, else the request's author, else the first committer, each mapped through the user's people map (`~/.f10/board.md`, `docs/cli.md`) where one person claims that identity.
With no map, or none claiming it, `person` is that identity as its source spelled it, in the same order: a tracker name on a task-only row, a host login on a request's row, an email on a row with only commits, so one person can sit under two headings until the map joins them. Your own rows are known without it ([cli.md](cli.md), **Your tracker name**), and this grouping does not change.

| field | meaning |
|---|---|
| `key` | the task id in the project's format; `#<number>` for a request naming no task |
| `task` | the tracker's row: `id`, `title`, `url`, `status`, `priority` (`urgent`, `high`, `medium`, `low`), `size` (the task's own: `small`, `medium`, `large`, `very large`), `assignee` (the first, where the tracker gives one), `after` (the base its body names), `created` (when the tracker created it, where it says); absent for a request naming no task |
| `size` | how big the row's work is, in the same words; `very large` for a bundle, absent when not known |
| `stage`, `stage_from` | below |
| `who` | `agent` and `agent_status` (the Herdr agent in the task's worktree: `idle`, `working`, `done`), `model` (the one `f10 start --model` recorded on the branch), `author` (the request's), `assignees` (the tracker's first, then the request's), `reviewers` (requested and not yet heard from), `committers` (the distinct author emails on the row's commits, where they were read), `person` (below) |
| `where` | `pr` (`number`, `title`, `url`, `state` `open`, `merged` or `closed`, `draft`, `head`, `base`, `mergeable` `clean`, `conflicts`, `blocked` or `behind`, on an open request only, `checks` `green`, `red` or `pending`, `text` when the request's description is behind its head, such as `2 commits behind`, or `head moved` where this clone cannot count without a fetch, `held_by` or `landed_on` on a merged one ([Where a merged request stands](#bundles))), `branch`, `worktree`, `workspace`, `branch_left` (a merged row whose branch outlived its worktree) |
| `review` | `step` (the step the state block names), `round`, `open` (findings awaiting a verdict), `asks` (questions waiting on a person), `approvals`, `changes_requested`, `remote_open` (the declared remote reviewer left one unhandled); absent with nothing to say |
| `blocked_by` | the base task holding the row, when `stage` is `blocked` for that reason |
| `last_activity` | the latest the sources saw: the request's update or merge, a run's report, a findings file's write |
| `next` | `command`, a command to run as written (`f10 finish FT-71`, `/f10:resolve FT-71`), else `text`, one sentence (`waiting on review`) |
| `progress` | how far the task is and whose move it is ([Progress](#progress), below) |

## Stages

Rows are listed in this order:

| stage | meaning |
|---|---|
| `asks-waiting` | a question waits on a person: an ask the inbox holds open, or `asks` above zero in the state block |
| `blocked` | a run stopped (failed or blocked), a judge said rethink or stop, or the base task is not done |
| `ready` | an open request with nothing left: reviewed with no finding open, checks not red, mergeable; or a parent whose subtasks all finished |
| `in-review` | reviewed or being reviewed, something still open |
| `pr-open` | an open request nobody has reviewed |
| `implementing` | code being written: a live run before `pr`, or a draft request |
| `planning` | a live run writing its plan |
| `planned` | started, no code yet: a plan saved, a worktree with nothing ahead, or a live run at the plan judge |
| `merged-unfinished` | merged in the window, its worktree still on disk; releases its dependents like `done` |
| `next` | open on the tracker, not started |
| `done` | merged in the window, nothing left behind |

**Where the evidence came from**, `stage_from`:

- `local`: this machine's state: a live run, a worktree or branch, a plan, findings or verdict file, the ledger.
- `trace`: what the project's traces left on the host (`docs/traces.md`): the state block in the request's body, the trailers on its commits.
- `tracker`: the tracker's list alone: a `next` row, an open task with nothing started.
- `guessed`: the host's own facts alone: the request's state, draft flag, reviews, review decision, checks, mergeable state, whether its branch still exists.

On a repository nothing ever traced, read with `--remote`, every in-progress row is `guessed`.
Traces upgrade a row to `trace`; local state to `local`.

## The rules

One row at a time, in this order; the first rule that matches decides the stage, and the rule's evidence decides `stage_from`.
A request is the row's **current** one: its open request, else the one merged latest in the window.
A request merged before the window, or closed unmerged, is no request.

Rules 2 and 3 lie over the row's **place**, which is what rule 1 and rules 4 to 11 alone would decide.
The stage is the ask or the stop, and the place is what [Progress](#progress) reads the step from.

1. **Merged** in the window: `merged-unfinished` when its worktree is still here (`local`), unless the ledger holds the task finished; else `done` (`local` when the local collector ran, `guessed` otherwise).
   Two merged requests do not end the row here, and the later rules decide it:
   - one with **a later part in flight** after it. That is a run that reported after the merge, or a worktree with work newer than the task's last finish in the ledger. The work is a commit or a live plan, and the finish must not be older than the merge. A worktree on a merged request with no finish after it is the request's own leftover, and stays `merged-unfinished`.
   - one that **declared a part** ([Parts](#parts), below) of a task the tracker still lists, once its worktree is gone or the ledger holds it finished. The task goes on, so the row is usually `next`.
   - one **merged into a branch that has not landed** ([Bundles](#bundles), below). Its work ships with that branch's request, so the row is `in-review` (`guessed`) until that request merges, whatever the window.
   A done row whose local branch or host head branch is still there carries `where.branch_left`, drawn as a faint `branch left` on the row: a note, not a stage, and no next action.
2. **Asks**: the inbox holds an open ask of the task (`local`), or the state block's `asks` is above zero (`trace`).
   The block does not count while an agent is at work or its question was answered since, because only a full read renews it.
   A run's own copy of its question decides nothing, because the run keeps it until its turn reports, after the answer.
   A run that stopped on a question answered since is not stopped: the row keeps the place its work reached.
3. **Stopped**: a live run failed or blocked (`local`); the latest verdict file says rethink or stop, no run is live, and the task is still open or has a request (`local`).
4. **Ready**: an open request, not a draft, mergeable, checks not red, and the state block says a review round ran with nothing open (`trace`), or, with no block, the host's review decision is approved (`guessed`).
   A request that reads so is `in-review` (`local`) while somebody still has to accept a task it delivers.
   No finish is then offered ([Bundles](#bundles), below).
5. **In review**: a live ship run at `review`, `resolve` or a `judge` after `implement` (`local`), but `planned` at a `judge` before `implement`, the plan judge (`local`); the latest findings file has open findings and the request is open (`local`); the block's step is one of those with `open` above zero (`trace`); a review submitted, a reviewer requested, changes requested, or the declared remote reviewer's review unhandled (`guessed`).
6. **Open**: an open request, not a draft: `trace` with a state block, `guessed` without.
7. **Implementing**: a live run in `ship` (`local`); a draft request (`guessed`); a worktree with commits past the default branch, for a task the tracker lists as open (`local`).
   A worktree whose newest commit is newer than the task's last finish counts whatever the tracker says (`local`): finish removes the worktree, so this one is a follow-up's.
8. **Planning**: a live run in `plan`, the judge an old task gets before planning included (`local`).
9. **Planned**: a plan file or a worktree with no commits past the default branch, for a task the tracker lists as open (`local`).
   So is a worktree with a live plan or a run, made after the task's last finish (`local`).
10. **Delivered parent**: a parent the tracker lists as open is `ready` (`local`) when a finish left it open with every subtask closed.
   Something still held it, such as a box not ticked, or a person had closed only the parent below it.
   The ledger's `parent_delivered` row records that.
   It stands until a finish of the parent, or a newer row that says the parent was closed or kept open.
   Its next action is `f10 finish <id>`.
   Only a parent some finish recognised shows, because a tracker with no parent link records none outside a batch.
11. **Next**: a task the tracker lists as open (`tracker`).
12. Nothing above: not a row.

**The base rule** runs after, in dependency order: a row whose base task (the `f10-after` the branch records, else the block's `after`, else the task body's `After:`) has a row whose part has not landed is `blocked` with that base in `blocked_by`, unless a run is working on it or it is already done, merged or asking; `stage_from` is the base link's source.
A base's part has landed when its row is `done` or `merged-unfinished`.
It has also landed when a request of it merged and it has no open request, no run and no worktree.
So a base held open by a declared part still releases what was built on the part that merged.
Merging releases a dependent; the base's leftover worktree or branch is its own chore.
A base with no row on the board counts as done, so a reader with the checkout and one without agree.

**The groups.** A state row draws under `in progress`, `next` or `done`, listed in that order: `next` and `done` rows under their own, and a `blocked` row held only by its base, with no worktree, branch or request of its own, under `next`, after the rows that can start now; every other row under `in progress`.

## Progress

`progress` says how far a task is and whose move it is.
It is one value that Now, the home, the task card and `f10 now` each draw as a bar.
The stage stays beside it, because it orders and groups the board.

| field | meaning |
|---|---|
| `step` | `idea`, `planned`, `built`, `reviewed`, `ready` or `done`: the step the task is in. Every step before it counts as passed, whether the task took it or skipped it |
| `word` | what is true now of the step, such as `Building` or `Built` ([The words](#the-words), below) |
| `guessed` | true for a `reviewed` step this clone could not compare with the request's head, so commits after the review may be unseen |
| `round` | the review round, from the second on |
| `mover` | `person`, `agent`, `daemon` or `blocked`; absent where nothing is owed. `daemon` is f10 itself, at a step of its own |
| `who` | the person a `person` move waits on: the row's `who.person`, or the reader where the request waits on their review |
| `viewer` | true where that person is the board's reader |
| `move` | a short line on what the move is. It names no command: that stays in `next.command` |
| `part`, `parts` | the current part's number where the task has earlier parts, and those: `number`, `url`, `merged_at`, oldest first |
| `left` | what a declared part leaves of the task, where it said |
| `declared` | true where the task's open request is declared a part |
| `holds` | the facts that keep the current part from merging ([Holds](#holds), below); absent with none |
| `since`, `slow_at`, `look` | when the step the move names began, from when on it is slow, and what to look at then; absent for a move that is no step on a batch's record |

**The step** is read from the row's place, never from an ask or a block over it, so a blocked task keeps the step it reached:

| place | step |
|---|---|
| `next` | `idea` |
| `planning`, `planned` | `planned` |
| `implementing`, `pr-open` | `built` |
| `in-review` | `reviewed` |
| `ready` | `ready` |
| `merged-unfinished`, `done` | `done` |

Repeated work stays inside its step.
A row in `implementing` or `pr-open` is `reviewed` once a review round exists.
The round is the state block's on an open request, else the findings file's.
The row is also `reviewed` while a run stands at `review`, `resolve`, `cleanup` or the judge of the change.
So the rounds, their fixes, the judge and the cleanup are all in the `reviewed` step.

**A build that runs again** over a reviewed task returns it to `built`.

**Commits after a review** return a `reviewed` or `ready` task to `built`.
They are counted in this clone, on first parents, between the commit the latest findings file reviewed and the branch's head.
A merge of the base is not new work.
Neither is a commit whose `Step:` trailer names `review`, `resolve`, `judge`, `cleanup` or `catchup`.
A round that read uncommitted work (`reviewed: <sha> dirty`) reviewed the tree its `snapshot:` commit keeps, so new work starts after the commit that carries that tree.
Where the clone cannot count, the step stays and `guessed` is set.
That happens in four cases:

- the clone lacks the commit
- the branch was rebased since and no longer holds it
- a dirty round kept no snapshot, or its tree is in no commit yet
- the local collector did not run

### The words

The keys above stay as they are in `--json` and in the API.
A person reads `word`, which says whether the step goes on or is over:

| step | goes on | over | still ahead |
|---|---|---|---|
| `idea` | | Idea | |
| `planned` | Planning | Planned | Plan |
| `built` | Building | Built | Build |
| `reviewed` | In review | Reviewed | Review |
| `ready` | | Ready | Ready |
| `done` | | Done | Done |

The last column is only on a task's own page, where the strip names every step.

- **Planning** while the plan phase runs. A saved plan is Planned, also while it is judged.
- **Started** is a `planned` task with a worktree, no plan and nothing built.
- **Building** while implement runs, and for a build that stopped or has no request yet. The move beside it says that it stopped.
- **Built** once the request is open, or once ship is past implement and before the review. New commits after a review also make a task Built again.
- **In review** while a run is at the review, its fixes, the judge of the change or the cleanup. It is also In review while findings are open, changes are requested or a requested review has not come.
- **Reviewed** once none of that is left. Conflicts and red checks do not reopen it.

The state board prints the word in place of the stage wherever the stage is a step of this road.
A `blocked` or `asks-waiting` row keeps its stage, because that says more.

**Where a run is** has words of its own, one per entry of its flow, and a count.
`f10 status`, the board, the status line and every page of f10 web print the same, such as `building (3 of 9)`:

| entry | its name | while it runs |
|---|---|---|
| `plan` | Plan | Planning |
| `judge` before `implement` | Judge the plan | Judging the plan |
| `implement` | Build | Building |
| `review` | Review | Reviewing |
| a review's `resolve` | Settle the findings | Settling the findings |
| `judge` after `implement` | Judge the change | Judging the change |
| `pr`, and a later one | Open the PR, Update the PR | Opening the PR, Updating the PR |
| red checks, a catchup | Fix the checks, Catch up | Fixing the checks, Catching up with the base |
| `cleanup`, `commit`, `push` | Clean up, Commit, Push | Cleaning up, Committing, Pushing |
| `demo`, `handoff`, `deploy` | Demo, Handoff, Deploy | Making the demo, Writing the handoff, Deploying |
| `finish` | Finish | Finishing |
| an entry with a label | the label | At <label> |
| a project's own step | the step | At <step> |

- **The count is of the whole flow**, its plan and finish included, and each entry counts every time the flow names it.
- An entry that does not run is neither listed nor counted: one the pace skips, a CI review that is dropped, what a spike cuts.
- A run resumed in the middle counts the entries before it as done.
- A part of an entry, such as a review's fixes, has the place of its entry.
- The count is read from the flow the run recorded as `road`. A run that recorded none shows its step with no count.
- While the batch works by itself, its own words show, with no count ([Steps the daemon takes](cli.md#steps-the-daemon-takes)).

**The mover and the move** are read by the cases the next action is read by:

| the row | mover | move |
|---|---|---|
| a running batch has a step or a wait on record for it | `daemon`, `agent` or `blocked` | the step in words, such as `testing before the push` ([Steps the daemon takes](cli.md#steps-the-daemon-takes)) |
| a batch holds its finish | `agent` | `its batch finishes it`, or the batch's own word |
| `merged-unfinished` | `person` | `clean up the worktree` |
| `asks-waiting`, an ask in the inbox | `person` | `answer the question` |
| `asks-waiting`, from the state block | `person` | `answer the review's <n> questions` |
| its question is answered and its agent not on yet | `agent` | `takes your answer` |
| the same, with its batch stopped | `person` | `resume its batch: it stopped before it took your answer` |
| `blocked` by its base | `blocked` | `waiting on <base>` |
| `blocked` by a stopped run | `person` | the run's phase, status, step and note |
| `blocked` by a verdict | `person` after rethink, `blocked` after stop | `plan it again: judged rethink`; `judged stop` |
| a run is running | `agent` | what it does and where, such as `building (3 of 9)` |
| `idea` | `person` | `start it`; a declared part's `left` line; `part <n> is not started` |
| `planned` | `person` | `start the build` with a worktree, else `start it` |
| `built` | `person`, or as a review below | `review it again: <n> commits after the review`; `review it`; `go on with the build`; `in progress` |
| `reviewed` | `person` | `settle the remote review`; `settle <n> open findings`; `changes requested`; `settle the conflicts with the base`; `bring the base in`; `fix the red checks` |
| `reviewed`, checks running or the host's merge rules unmet | `blocked` | `waiting on the checks`; `waiting on the host's merge rules` |
| `ready` | `person` | `sanity check and merge`; `refresh the description, then merge`; `finish it: every subtask is done` |

A step on record comes before every other row but an open question and a finished task.
Its row names no command, and the task's card offers no action while the mover is `daemon`.

A request waiting on a review is the reader's own move where they are among its requested reviewers.
It is then `person` with `who` the reader, `viewer` true and the move `review it`.
Where only others are asked, it is `blocked` with `waiting on a review by <logins>`.
Otherwise the move is the row's person's.

### Holds

`holds` lists what keeps the current part from merging, read from the row's facts alone.
So a row an agent is working on and one not yet reviewed have theirs too, though the move line names something else.
They are in the order a move names them, and a reviewed part's move is the first of them that has one.

| hold | when | who clears it |
|---|---|---|
| `base` | the row waits on another task (`blocked_by`) | another person or a date |
| `verdict` | a judge's verdict other than rethink blocks it | another person |
| `findings` | open findings, or the remote review unhandled | an agent settles it |
| `changes-requested` | a reviewer asked for changes | an agent settles it |
| `review` | reviewers are requested who are not the reader, and no local round stands in for them | another person |
| `conflict`, `behind` | the request conflicts with its base, or is behind it | an agent settles it |
| `checks-red` | the checks failed | an agent settles it |
| `checks-running` | the checks are still running | it passes by itself |
| `member` | a member of the bundle has a request of its own still open | another person |
| `sign-off` | somebody still has to accept the task, or a task of its bundle | another person |
| `merge-rules` | the host's merge rules are unmet with nothing above to explain it | another person |
| `description` | the request's text is behind its head | an agent settles it |

Now orders its tasks by these ([cli.md](cli.md#now)): a part that waits for another person or a date is waiting, and one an agent can settle is not.
The field is an optional addition, so the board's version does not move for it.

A saved board is derived with this machine's facts as they are now ([Sources](#sources), below).
So its moves are as fresh as the runs, the questions and the verdicts here.

### Parts

Each merged or open request of a task is a **part**. A request closed unmerged is replaced work and is no part.
The parts are the row's requests in the window, and the requests the task's archived review series ended.
The archive is how a request merged before the window is still counted, on the machine that holds it.
A series' end records how its request ended (`outcome: merged` or `closed`), and one that closed unmerged is not counted. An end older than that line is read as merged, unless the host lists its request as closed.

The **current part** is the open request, else work in flight after a merged one, else the newest merged request.
Every rule above reads the current part alone, so a small follow-up to a large merged request is as far as the follow-up is.
`part` is its number and `parts` the merged ones before it.

**A merged request means the task is done.** There are three exceptions.
A request merged into another task's branch is one, and it is never a part by itself ([Bundles](#bundles), below).
A declared part and a follow-up are the others:

- **A declared part.** A request says in its state block that it delivers part of its task: `part`, with `left` for the line on what the task still owes.
  On a host that closes issues by keyword, a `Part of #<n>` body with no closing keyword says the same.
  `f10 pr part` and the task card's tick write both, before the merge.
  `f10 pr edit` turns the keyword again in a description drafted afresh for a declared request.
  The task then stays open, and finish does not close it.
  Finish writes the declaration into the review series' end, where the board reads it once the request has left the window.
- **A follow-up.** A request opened on a finished task makes a row by itself, as any open request does, with the merged parts before it. The task is done again when it merges. The tracker's task is not reopened.

### Bundles

A **bundle** is the tasks one request delivers: a lead and its members.
The members come from three places and are never read from the request's text:

- The riders the branch's record lists, which `f10 start A+B` and `f10 bundle add` write.
- The riders the request's state block lists, which is how the record reaches another machine.
- The tasks of the requests **merged into the bundle's branch**, read from the host whatever their age.

Every member keeps a row of its own.
A member's row carries `in`, its lead's id.
The lead's row carries `bundle`, which lists the members in that order with the lead first, each once.

**Absorbed.** A request is absorbed when it merged into a base that is not the default branch and that base has not landed.
A base that has not landed is one of two things.
It is a task's branch with an open request.
Or it is the branch, on this machine, of a task that is not finished and has no merged request of its own.
A task's branch is one whose name spells a task id or whose record links one.
A request merged into any other branch, such as a release branch, landed as before, whether that branch has an open request of its own or not.
The task of an absorbed request is read from its head branch, its state block or a title that opens with the id.
An id that request's title only mentions names no task.
The board, `f10 finish` and the janitor ask the same test, so they agree on when a merged request is done.
With no default branch known, nothing is absorbed.

**Where a merged request stands** is said on the request itself, wherever it shows:

- `landed_on` is the branch it was delivered to: the default branch, reached directly or through a later merge of its base. A base merged up to a minute before it counts too, because a host stamps the two apart.
- `held_by` is the task whose branch it merged into, until that branch lands. A base closed without a merge still holds it.
- A base no task owns, such as a release branch, holds it under the branch's own name while it has an open request, and otherwise counts as delivery.
- Neither is set where the default branch is not known, or where the feed could not read the base's requests.

This names the request alone. When a task is done still follows **Absorbed**, so a task can be `done` while its request is held by a base that was closed.

**A member's own bar** is `bundle.members[].progress`:

- One whose own request merged into the branch is `reviewed` while its sign-off is owed, and `ready` otherwise.
- The lead and a member built in the branch take the shared request's step.
  While their own sign-off is owed, `ready` is lowered to `reviewed`.
- Every member is `done` once the bundle's request merged. A rider that request left open under `Part of` is a task of its own again.

A member with nothing of its own to do has no mover, and its move is `ships with <lead>`.

**The bundle's bar** is the lead row's `progress`: its least advanced member's step.
A member whose own request is still open reads that request on its own bar, and holds the bundle (`member`).
That holds whether the request goes into the bundle's branch or elsewhere.
The lead is then no further than that member, and its move is `waiting for the open request of FT-4`.
So a bundle is `ready` only when every sign-off is given, the request is green and clean, and what must land first has landed.

**A sign-off** is one person's acceptance of a task: `who` has to give it, `given` says they did, and `viewer` says the person asked is the board's reader.
It belongs to the task, not to the bundle, and a task shipped alone can carry one too, as its row's `sign_off`.
Not every task needs one: none is owed until someone names the person.
The move names each task and its person, up to two and then a count: `waiting for Bo to sign off FT-12`, or `waiting for 2 sign-offs: FT-12 (Ann), FT-15 (Bo)`.
Where every one of them is the reader's to give, it is their own move: `sign off FT-12`.

Sign-offs are this machine's ([ledger.md](ledger.md)), so a board read on another machine shows the same bundle with none.

## Next actions

| stage | next |
|---|---|
| `done` | none |
| `merged-unfinished`, `ready` | `f10 finish <id>` |
| `asks-waiting` | `/f10:status <id>` for a local ask; `answer the review's <n> questions` for a traced one; once it is answered, the move's own words |
| `blocked` | `waiting on <base>`; the run's phase, status, step and note; `/f10:plan <id>` after rethink; `judged stop` |
| `in-review` | `/f10:resolve <id> ci` with a remote review unhandled; `/f10:resolve <id>` with findings open; `changes requested`; what a live run does, such as `reviewing (5 of 9)`; else `waiting on review` |
| `pr-open` | `/f10:review <id>` |
| `implementing` | what a live run does, such as `building (3 of 9)`; `/f10:ship <id>` for a worktree; `in progress` for a draft |
| `planning` | `/f10:status <id>` |
| `planned` | `/f10:status <id>` while a run is at the plan judge; `/f10:ship <id>` with a worktree; else `f10 start <id>` |
| `next` | `f10 start <id>` |

A row with no task id gets a sentence where a command would need one.

## The feed

```json
"feed": {
  "rows": [
    {
      "group": "started", "key": "FT-71", "task": { "id": "FT-71", "title": "Rate limit the public API" },
      "pr": { "number": 84, "url": "https://…/pull/84", "state": "open", "head": "FT-71/again", "base": "main" },
      "from": "host", "who": { "author": "ann", "person": "ann" }, "owes": "bob",
      "related": [{ "number": 80, "url": "https://…/pull/80", "state": "merged", "relation": "follow-up" }],
      "summary": "opened, follow-up to #80", "at": "2026-10-26T09:00:00Z"
    }
  ],
  "quiet": { "count": 12, "oldest": "2026-06-01T00:00:00Z" }
}
```

| field | meaning |
|---|---|
| `group` | `started`, `updated`, `reviewed`, `finished` or `new-tasks`; rows list in that order, the latest first within a group |
| `key` | the task id the request names, as a state row's; `#<number>` for a request naming none; a branch name for a local-only checkout's row naming none |
| `task`, `pr` | the tracker's row where the tracker lists the task; the request the row leads with, as `where.pr` |
| `from` | where the group came from: `host` (a merge, a close, an opening), `trace` (a `Step:` trailer on a commit in the window), `tracker` (a new task), `local` (a local-only checkout's branch), `guessed` (the host's other facts) |
| `who` | `author`, `assignees`, `person` as a state row's |
| `owes` | who the next move waits on: the author after a review's verdict, a reviewer requested in the window and not heard from since |
| `abandoned` | closed without merging, and the task has no request after it |
| `related` | the task's other requests opened before `pr`, in the order they opened: `number`, `url`, `state`, and `relation`, `part`, `follow-up` or `replaced` (below) |
| `summary` | what happened, one sentence |
| `at` | the latest event in the window |
| `quiet` | `count`, the open requests with no row in the window (no commits, reviews or status changes there; a comment, a label or a commit dated before the window may still have touched them), and `oldest`, the earliest creation among them |

**The window.** The default is `today`, or the last working day while nothing happened today; every span is cut by [years](https://github.com/amberpixels/years), never by date code of f10's own.
Over a scope every project shares the span.

**The groups.** One task is one row, and a request naming no task is a row of its own; each request is read for the first group whose rule matches, its events read only where they fall in the window:

1. **Finished**: merged in the window (`merged`, `merged by <login>` when another merged it), or closed unmerged there (`abandoned`); `host`.
2. **Started**: opened in the window, or out of draft there; `host`.
3. **Reviewed**: a review approving or requesting changes submitted in the window, naming the reviewer, the author owing the next move (`guessed`); or a commit there whose `Step:` trailer names `review`, `resolve` or `judge` (`trace`).
4. **Updated**: commits, merges from the base (a commit with more than one parent) or force pushes in the window, counted, or a review requested there; `trace` when a commit's `Step:` trailer names the step, else `guessed`.
5. Nothing in the window (a comment, a label, activity outside it): no row; an open request counts in `quiet`.

**A bundle.** A request naming several tasks is a row for each of them, the lead and every rider, as in the state view.

**A task's requests.** A task whose requests had activity in the window gets one row: the latest-opened of them leads, giving the row its group, `pr`, `who`, `owes` and summary, and `at` is the latest across them.
Every other request of the task opened before it, touched in the window or found by the earlier search, goes in `related` by one rule, whether it ended before the later one opened:

- **replaced** - it closed unmerged: `merged (replaced #175)`. The closed request has no `abandoned` row.
- **follow-up** - it merged before the later one opened: `merged, follow-up to #80`, naming the latest such request.
- **part** - the two overlapped (it is open, or merged after the later one opened): `merged in 2 PRs` when the lead merged in the window and every part merged, else the lead's own summary with each part merged in the window named, `2 commits, #176 merged`; the PR column lists the parts, `#176 + #180`.

Only a request closed unmerged with no request of its task opened after it or still open keeps `abandoned`; one with such a request reads `closed`, `closed, replaced by #176` where the other opened later.

**New tasks** are the tracker's open tasks whose `created` falls in the window: the host's issues' creation time, or a driver row's optional `created` (`docs/driver-contract.md`).
A task with a row from a request in the window is not listed again here.
`merged-unfinished` never appears in the feed: its author sees it in `--state` and `f10 status`.

## Sources

Each collector fetches and interprets nothing, and fails on its own: a failed source carries its error and every other row still renders.
The three run at the same time, and the board lists them in the same order whichever ends first.
In the state view, the host collector reads four things:
- every open request, and every one merged since the window
- the commits of a request nothing else names a task for, for the trailers' task
- every branch the host has, for whether each merged head is still there
- the declared remote reviewer's unhandled review

No host call is made per request, but for a GitLab check reviewer's jobs.
On GitHub each list is read in parts that run at once and are joined by request number.
The parts are the plain fields, the checks, and for open requests the mergeability, which a merged request is not asked for.
The commits and the reviews are read with one GraphQL query for every 10 to 50 requests.
Those queries start as soon as a list's plain fields name its requests.
A request with more than 100 commits has the rest read in further pages.
A request whose comments or reviews do not fit a page of that query is read alone, as before.
On GitLab the two lists run at once, and the commits and the reviews are read with one GraphQL query for every 10 merge requests.
A check reviewer's jobs are read per request, eight at a time, because a job's text is its log.
A batch that fails is read once more in two halves.
A GitLab batch that still fails reads its requests alone, and a GitHub one is a note naming its requests.

**The saved board.** Both views of a checkout, where its tasks stand and what changed, are saved after every read over their default window, as the collectors' facts.
It is saved in `cache/boards/` under the user's f10 dir (`~/.f10`, or `F10_USER_DIR`).
There is one file per view, project, main checkout and edition, readable by the user alone.
A source that fails in a later read keeps the data it last read.
Its entry stays `ok: false` with the error, and gains `stale: true` and `read_at`.
With nothing saved for it, it contributes nothing.
So a reader looks at `stale` before acting on a row's next move.
This machine's own facts are read again each time a saved state board is derived: the open questions, the live runs, the plans, the verdicts, the review rounds, the sign-offs and the bundles.
A worktree a run stands in is added when the snapshot does not know it.
What only a full read knows waits for one: a request's state block, an open remote review, and commits made after a review round that did not change.
A named window, `--remote` and a repository with no checkout are read as before and save nothing.
Two reads of one project asked for at the same time share one read, so `generated_at` may be a few seconds before the call.
In the feed, on GitHub, it reads the requests updated since the window's start with their newest 100 timeline events since then in one paged query, the count of open requests nobody touched, and, for the tasks a request was opened, merged or closed for there, their other requests by title and head branch, a query for every five tasks, six at a time; nothing per request.
On GitLab, it lists the merge requests updated since the window's start and the open ones nobody touched, then reads each touched one's commits, notes and versions, eight at a time, and lists each task's other requests, one call per task opened, merged or closed there; the version whose head is among the request's commits while the previous one's is not is a force push, so only the latest rewrite counts.
Its search for a task's earlier requests reads titles only.
GitLab's notes give no ready-for-review or review-requested event, so there a request out of draft is not `started` by that alone and `owes` never names a requested reviewer; its commits are dated by their author date.
On GitHub a commit counts by its committer date, since GitHub records no push time for a plain push: commits made before the window and pushed inside it do not count, and their request is quiet unless something else happened to it.
The tracker collector reads open tasks through the driver's `list`, else the host's issues.
Beside the list it reads the pool: the tracker's open tasks past the first page, which the candidates are drawn from ([cli.md](cli.md#now)).
On the host that is every open issue with its issue status and its parent, read a hundred at a time up to a thousand.
Through a driver it is the tasks in the backlog statuses, read by its `in-status` verb.
The pool is kept with the board's saved facts and makes no row, so the board's rows are the list's as before.
Where the pool gives a listed task a fuller status word, the row's `status` takes it. So on a GitHub repository with issue statuses a row's `status` is the status's name, such as `Todo`, and not `OPEN`.
The name is used only for an open issue whose status is in an open category and does not read as closed.
So an open status named "Resolved" leaves the row's `status` as its state.
A pool that fails to read is a note on the tracker source, and the list still counts.
The local collector, in the state view, reads the worktrees and branches with what `f10 start` recorded on them, the live runs in them, plan, findings and verdict files under the storage root, what the ledger closed, and Herdr's workspaces; the feed skips it, but on a local-only checkout, where it reads each branch's last commit time.
A local-only checkout skips the host, and the tracker unless a driver answers it.
Nothing is ever written to the host.

## Conformance

`cli/internal/lookaround/testdata/derive/<name>.facts.json` is one collector result; `<name>.board.json` the board it derives to at a fixed clock.
`cli/internal/lookaround/testdata/feed/<name>.board.json` is a feed derived from facts the test builds.
`cli/internal/command/board/testdata/board/<name>.json` is a recorded run.
It holds the git and host calls with their answers, tracker rows and local state, beside the board out.
A `feed` one names its window, cut by years at the fixture's clock.
A `feed` one also fails on any call it does not record.

## Changing this spec

A stage rule, a field's meaning or the next-action table changes here and in the fixtures first, with a version bump at the top, then in the implementation.
An optional field added with its meaning (`who.committers`, `who.person`) is written here and in the schema, the version kept.
Nothing in a board names a plan, a findings file or a storage path except `where.worktree`, which is the reader's own machine.
