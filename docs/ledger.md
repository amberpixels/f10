# The ledger

The ledger is `~/.f10/f10.db`, a SQLite database outside every repo.
Its `events` table records what runs did, one row per event, and rows are never changed or deleted.
`f10 ledger dump` prints them, and `f10 ledger schema` prints the schema of their payloads, which is checked in as [ledger.schema.json](ledger.schema.json).

## A row

The columns hold what every event has: `id`, `machine`, `at`, `project`, `project_local`, `checkout`, `branch`, `session`, `task`, `kind` and `source`.
`payload` holds the rest, a JSON object whose shape depends on `kind`.
Each kind's payload is a message in [`proto/f10/v1/events.proto`](../proto/f10/v1/events.proto) (the asks' in `proto/agents/v1/asks.proto`), the same message the API streams in `f10.v1.Event`.
It is stored as protojson under the proto field names.
Every scalar, list and map key is written even when empty, so `json_extract` reads a count as a number and an empty value as `""`.
The schema is generated from those messages.
In it, `$defs/<kind>` lists the kind's payload versions, oldest first.
`$defs/<kind>.v<n>` is version `n`.

## Regressions

Two kinds record where a bug came from, both on the bug task's row and both written by `f10 task regression` ([cli.md](cli.md#regression)).
`regression_found` is what the debug step established.
It names the origin task, the commit and the faulty lines.
It also records how review let the fault through, and the reproduction outcome.
From version 2 it also carries the fault's pattern ([cli.md](cli.md#the-fault-pattern)).
`fault_type`, `fault_qualifier` and `fault_trigger` each take a word from a fixed list that comes from Orthogonal Defect Classification.
`reviewer_question` is the question a reviewer would have had to ask to catch the fault.
A version 1 row was written before the pattern existed, so it counts as not asked, where a version 2 row with empty fields was asked and given none.
From version 3 an `unreviewed` row carries `unreviewed_reason`, which says why no review saw the lines ([cli.md](cli.md#why-a-fault-was-unreviewed)).
It is `no-review-step`, `changed-after-review`, `review-not-run` or `no-flow`.
It is empty when the evidence could not tell.
A bug task can have several `regression_found` rows, and its newest one is the one read.
A row backfilled onto an older bug ([cli.md](cli.md#backfilling-older-rows)) is such a newer row.
It is version 3 and copies the old row's facts, and its `note` carries `pattern read from the debug brief`.
`regression_claimed` is the origin the task's own text named when it was captured.
The two can disagree, and both stand.
`f10 history` ([cli.md](cli.md#history)) reads `regression_found` to count the bugs traced to the files it is asked about, or to the tasks that touched them.
`f10 audit map` ([cli.md](cli.md#audit)) reads it for each area's regressions and lineages, and reads the fault trigger, the reviewer question and the unreviewed reason for its process proposals ([cli.md](cli.md#proposals)).

## Process changes

`process_changed` is a process proposal the user accepted, written by `f10 audit accept` ([cli.md](cli.md#accepting-a-proposal)).
Its row carries no task.
`key` and `proposal` are the candidate's key and kind as `f10 audit map` printed them.
`class` is the regression class the kind counts, empty for `lighter-flow`, and `areas` are the candidate's areas.
`project_wide` says the kind counts across the project, so `areas` only says where its rows were.
`rows` holds the ids of the `regression_found` rows the candidate was counted from, and `bugs` their tasks in the same order.
They are ids because a bug attributed again later gets a new row, and the old id still names the evidence the user accepted on.
`tasks` is `lighter-flow`'s evidence.
`file` is the instruction file the edit changed, `instruction` the text it added, and `report` the audit report that holds the diff.
`f10 audit changes` ([cli.md](cli.md#measuring-the-changes)) reads these rows.

## Commits, pushes and artifact files

The hook records these from the agent's tool calls, so it does not depend on how a call was written.
- `committed`: `f10 commit` records its own commit.
  A plain `git commit` is read from git's commit line, or from HEAD's reflog when the output was cut or quiet.
- `pushed`: read from git's ref lines, or from the remote-tracking ref after a quiet push.
  It carries the commit's `sha`.
- Both count only inside an f10 run, and a commit or push already recorded adds no second row.
- The file kinds are `plan_saved`, `spike_saved`, `review_round_opened`, `finding_verdict` and `judge_verdict`.
  Each comes from a Write or Edit of the file, or from a shell command that names its path.
  A named file counts only when it changed after the session's run started, because the command may only have read it.
- A plan is saved once until a replan archives it, however often it is edited.

## Finishes

`task_finished` is written by the code that closes the task, never by the hook, so a shell killed while finish closes its own workspace loses no row.
- Finish writes it once the task's work lands, even when its cleanup fails after.
  `by` names who ran it: `finish`, `watch`, or `""` for a batch.
  `--local` writes none, because the PR stays open.
  A rerun that finds the PR already merged writes none when a finish since the PR opened is on record.
- The janitor writes it with `by: janitor`, beside the branch's `task_sized`, when it removes a branch whose PR merged around finish.
  Both rows are dated at the merge, so a branch swept days later counts on its merge day.
  It writes neither when a finish since the PR opened is on record.
  The check keys on the PR's opening, not its merge, because the merge time is the host's clock and the row's is this machine's.

## Now

Five kinds are a project's **Now**, the tasks on its table ([cli.md](cli.md#now)).
No row holds the list whole: `f10 now` and the API fold these rows on every read.
None names a date, and the fold reads no clock and no time zone, so the same rows give the same list at any time and place.
- `now_proposed` has the source `claimed`.
  It is a proposal: its groups and its tasks, which it adds or refreshes. It takes no task off.
  `reopened` names the ones that had ended and that the board, read since, showed open again.
  A task can carry `alone` and the holds its note is about (`note_while`). `window` and `must` are written only in a project with working days, because both need a date. A later proposal that leaves them out keeps them.
  A task's `pr`, `additions` and `deletions` are its request and the size of its change when the proposal was saved.
- `now_edited` has the source `observed`.
  It is one change a person made, held in one of its keys: `order`, `group`, `note`, `after`, `added`, `removed`, `must` or `window`.
  `must` and `window` are written only in a project with working days.
  An `order` that names no task gives the order back to the facts, and its row names no task.
  `removed` sends the task back to the candidates, with the person's reason.
- `now_put_off` has the source `observed`.
  It is a task a person put off, with the reason. `stage` and `next` say how ready it was.
  In a project with working days `back_on` is the date it is on the table again, and `day_named` says the person named that date. `window` is when it should land once it is back, also only with working days.
- `now_landed` has the source `observed`.
  It is the host's word that a task's request merged or closed. `state` says which, and `at` is the host's time of it.
  A merge is written once per request.
  `bundle` is the lead of the bundle the task ended with, empty for a task shipped alone.
  A bundle that ends with no request to merge leaves a row per member with `pr` 0, and `finished` or `dropped` (closed as won't do) as its `state`, because the finish row names the lead alone.
- `now_started` has the source `observed`.
  It is a task somebody started, which joins Now as one added by hand does. `batch` is the batch that runs it, 0 for a PR picked up.
  A bundle's row names its lead in `task` and every member in `members`.
  `started_at` is when a person typed the start. The row changes nothing for a task, or a bundle, that was put off, was sent back or ended at that time or later. So a batch taken up again brings no task back.
  A batch writes one row per task for each time its start was typed.

The fold reads two more kinds, because a task can end with no merged request.
`task_finished` ends the task it names, and one with `wont_do` is not counted as finished.
One with `part` landed only part of the task, which stays open on the tracker.
`task_status_changed` ends a task whose newest status is closed, until a later row says it is open again.

Before the first `now_*` row, Now is what the Day's rows left.
It holds the unfinished tasks of the latest Day and of any Day saved for a later date.
The other tasks that were put off and have not landed count as put off.
The latest Day is the newest one dated on or before the time the Days were last changed, read in the zone that Day was saved in.
`day_*` rows written after the first `now_*` row are not read into Now.

## The Day

Four kinds are a project's **Day**, its plan for one date, which Now replaced.
Nothing writes them any more. `f10 now finished --day` and the API's `GetDay` fold them, so a past date reads as it stood.
Each payload names its date in `day`, as `YYYY-MM-DD` in the Day's zone.
- `day_proposed` has the source `claimed`.
  It is a whole proposal: its groups and its tasks. A task can carry `must`, `alone` and the holds its note is about (`note_while`).
  An older row also lists the tasks left out, which no reader shows any more.
  A task's `pr`, `additions` and `deletions` are its request and the size of its change when the proposal was saved.
- `day_edited` has the source `observed`.
  It is one change a person made, held in one of its keys.
  The keys are `order`, `group`, `note`, `after`, `window`, `added`, `removed` and `must`.
  An `order` that names no task gives the order back to the facts.
  Its row's task is the task changed, empty for an order.
  A person's change wins over every proposal, earlier or later.
- `day_task_moved` has the source `observed`.
  It is a task put off from `day` to the day `to`, with the reason and the window. `to` is the next working day, or a later date the person named.
  `stage` and `next` say how ready it was.
- `day_task_landed` has the source `observed`.
  It is the host's word that the request of a task in the Day `day` merged or closed.
  `state` says which, and `at` is the host's time of that merge or close.
  It is written once per task and Day, and can be written days after `day`, when a request landed after that day's last check.

A window's `start` and `end` are instants, and `zone` is the IANA zone they were given in.

## Changes on the host and the tracker

Two kinds record what a read of the host or the tracker found moved. Both have the source `observed`.
A row is written once per change, never once per read, so a request that stands still adds nothing however often it is read.
- `request_changed` is a request standing differently from what was last known.
  `changed` names the facts that moved, which are `state`, `head`, `checks`, `review`, `mergeable` and `draft`.
  The other keys are where the request stands now.
  `state` is open, merged or closed.
  `checks` is green, red or pending.
  `mergeable` is clean, conflicts, blocked or behind.
  `decision` is the review decision, and `review_by`, `review_state` and `review_at` are the latest review.
  A key the read did not ask for keeps the value last known.
  A read of every fact that finds no checks or no review decision records it as cleared, so a new head does not keep the old head's green.
  The row's task is the task the request joins, empty for a request with none.
  What was last known is the newest row for the request, else the saved board. A request neither knows gets a row with an empty `changed`, which is its baseline.
  Two readers write it. The daemon's poller reads every fact, for the projects an f10 web page has open ([web.md](web.md#how-it-stays-current)). A watch pass writes `state` and `head` for the requests it read.
  `checks` is the head's rollup of every check, and only the poller writes it and `draft`.
  A watch pass counts the required checks alone and does not read the draft mark, so it writes neither.
- `task_status_changed` is a task in another status than was last known.
- `task_size_set` is how big a task is, as a person, a skill or the tracker said it. A task's newest row holds, whatever its age.
  `size` is small, medium, large or very large, and `was` the size before.
  `by` is `person`, `capture`, `plan` or `implement`, or `tracker` for a size a read found changed there. `why` is the reason, where one was given.
  `held` is the size the tracker held after the write. While the tracker still shows that one, nobody changed it there, so the row's size stands.
  It has nothing to do with `task_sized`, which is the lines a branch changed.
- `task_signoff` is one change to who has to accept a task's work, or to whether they did.
  `needs` names the person, and an empty one says nobody has to. `given` records the acceptance, and false withdraws it.
  The last row of each sort wins, and naming another person leaves the sign-off owed again.
  `f10 bundle signoff`, the Now page and the task's page write it.
  `status` is the status now and `was` the one before, empty for a task first seen.
  Where the tracker cannot say what changed, a task that left its list of open tasks is recorded as `closed` only when the tracker states that it is closed. Leaving the list is no proof, because the list is its first page.
- `candidate_marked` is a person's word that a task is not a candidate for Now, or is one again, with the source `observed`.
  `hidden` is false for a task brought back.
  `priority`, `status` and `rule` are what was true of the task when it was hidden: its tracker priority and status, and the rule that admitted it to the pool.
  The task comes back by itself once one of them differs. Nothing is written to the tracker.
- `service_changed` is one of the project's declared services reaching a state, with the source `observed`.
  `state` is `starting`, `ready`, `exited` or `stopped`, and `code` is the command's exit code for `exited`.
  `task` is empty for a shared service, `port` is 0 for one that listens on none, `by` is who asked for the start, and `run` names the run.
  The process that runs the service writes the row, so a service that ends while no daemon runs is still recorded.
  A server started outside f10 writes none.
- `batch_step` is a step of a task that the daemon takes itself, with the source `observed`: one row as it begins and one as it ends.
  `step` is `integrate`, `test`, `push`, `ready`, `ci`, `merge` or `cleanup`.
  `state` is `started`, then `ok`, `red`, `failed` or `left`. `left` is a step that ended with nothing to say of how long it takes, such as a batch that stopped.
  `seconds` is how long an `ok` step took. For `ci` it counts from the checks' own start, and is 0 where the host gave none.
- `explain_changed` is an explain the daemon runs, or a question about a saved one, reaching a state, with the source `observed`.
  `state` is `running`, `done`, `failed`, `stopped` or `interrupted`.
  `run` names the run, and `record` the explain it wrote or added to. `question` says that it answers a question.
  Neither the words asked nor the answer is in the row.
- `settings_changed` is one or more settings files of the project changed, by a call or by hand, with the source `observed`.
  `files` has their names, such as `project.md` or `paces.md`, and nothing of what is in them.
  The daemon writes it, and only for a project a page has open. A change of your own file gives a row in each such project.

## Readers

- `f10 history` and `f10 audit map` read the same kinds per task through one shared count, so a round or a fix counts the same in both.
  The kinds are `task_sized`, `review_round_opened`, `finding_verdict`, `plan_superseded`, `task_halted`, `judge_verdict`, `regression_found` and the step windows.
- `f10 audit changes` reads `process_changed`, `regression_found` and `task_finished` by kind, for the regression rate before and after each accepted change.
- `f10 standup` reads the project's sessions active in the period ([cli.md](cli.md#standup)).
  It reads the `state_*` claims, which are asks, stops and the step a run is on.
  It also reads `task_halted`, `plan_saved`, `plan_superseded`, `spike_saved`, `review_round_opened`, `finding_verdict`, `judge_verdict`, `regression_found` and the step windows.
- `f10 now`, the API's `NowService` and f10 web's Now page read the `now_*` and `day_*` kinds, `task_finished` and `task_status_changed`, whatever their age.
  `f10 standup` reads the same rows for the tasks put off in its period.
- `f10 now` reads the newest row of any kind that names a task, `watch_reported` apart, for how long nothing happened to it.
- The pool of candidates reads `candidate_marked`, the newest row for each task, whatever its age.
- f10 web's Servers page reads `service_changed` from the event stream as the sign to list the services again. Where a service stands is read from its own record, never folded from these rows.
- A batch reads the `ok` rows of `batch_step` to tell when a step takes longer than it usually does ([cli.md](cli.md#steps-the-daemon-takes)).
  f10 web reads the kind as the sign to read a task again.
- f10 web's Explains pages read `explain_changed` as the sign to list the runs again, which is how an explain started on one device shows on another.
- f10 web's Settings page reads `settings_changed` as the sign to read the settings again.
- The saved board reads `request_changed`, `task_status_changed` and `task_size_set`.
- The board and `f10 finish` read `task_signoff`, whatever its age: a sign-off stands until someone changes it.
  The rows recorded after the board's file was read are laid over that file.
  So `f10 now`, a task card and f10 web's Candidates page show a recorded change with no call to the host.
- The API's `WatchEvents` streams every row in insertion order.
  Ask rows (`ask_raised`, `ask_answered`) have no project column, so the stream matches them to a project by their `main` label.
  `watch_reported` rows carry the project the watcher ran in.
  A `watch_reported` row about the whole project carries no task.
- `spike_saved` is a spike report written under the storage root's `spikes/`, recorded as `plan_saved` is for a plan.
  `f10 spike save` records it, and so does a Write of the report by a session in the main checkout.
- `f10 board --state` reads `task_finished` and `parent_delivered` ([board.md](board.md)).
  `parent_delivered` is what became of a parent once its last open subtask finished, and a parent's newest row holds.
  Its `outcome` says which:
  - empty: left open with every subtask closed
  - `closed`: closed by a batch, the watcher or the janitor
  - `kept`: kept open by a person with `--keep-parent`
  - `settled`: found closed already by the janitor
  - `unread`: could not be checked, so the janitor tries again

  A closed parent also gets a `task_finished` row of its own.
  Its row's task is the parent.
  Its payload names the parent, every subtask and who wrote the row: `batch`, `watch`, `janitor` or `finish`.
  It also holds the project's storage root, which keys the status line's notice.
- `f10 finish` and the janitor read both kinds, whatever their age, to tell which subtasks another finish just ended and which parents were left open.

## Versions

Every payload carries `v`, its version, which f10 sets when it writes the row.
A payload with no `v` is version 1, because rows written before versions existed have none.

Within a version, a payload message only gains fields, because a reader of an older row simply finds the new keys unset.
`buf breaking` refuses a renumbered, renamed or removed field (`proto/README.md`), so a key never changes meaning in place.
A real break, such as renaming or retyping a key, is a new message for the kind and a new version.
It comes with a function that turns the previous version's message into it.
f10 reads an old row through those functions, so a reader always sees the current shape, and the stored row stays as it was written.

Three kinds are at version 2 although one message reads both versions, because their second version only added keys.
`run_started` and `session_stopped` got theirs before payloads were messages, and f10 keeps writing `v: 2` because older f10s sharing the database read that number.
`regression_found` got its version for the fault pattern, so that a row written before the pattern existed differs from one that left it empty.
That is the one reason to stamp a version for added keys: when "not asked" must read differently from "unset".
It has a cost, because an f10 older than the stamp reads such a row as one from a newer version.
The difference is read from the stored `v`, in SQL or in `f10 ledger dump`, because the decoded message is the same for both versions.

Rows written before payloads were messages left empty keys out and stored an unset enum, such as an unanswered ask's `answered_by`, as `""`.
Both still read: a missing key is an empty field, and an empty enum reads as `*_UNSPECIFIED`.

A row whose `v` is above the newest version this f10 knows comes from a newer f10 sharing the database.
It reads as far as the current shape allows, and the reader is told the row is partial, so the row is never dropped.

## Indexed payload keys

Some payload keys are also generated columns, so a query can filter on them with an index:

| column      | payload key | index                            |
|-------------|-------------|----------------------------------|
| `p_path`    | `path`      | `events_kind_p_path_id (kind, p_path, id)` |
| `p_round`   | `round`     | `events_kind_p_round (kind, p_round, p_finding)` |
| `p_finding` | `finding`   | `events_kind_p_round`            |

The columns are virtual: SQLite computes them from `payload`, so old rows have them too.
A version that renames one of these keys also changes its column in the same release.
The column becomes a `COALESCE` over the old and the new name, so rows of both versions keep their value.

## What ran a run, and what it cost

`run_started` carries the run context in four keys: `f10_version`, `model`, `agent` and `profile`.
`agent` is the agent kind, `claude` unless a profile names another.
`profile` is the `kind`, `model` and `effort` that `f10 start` recorded on the branch.
A key the hook could not learn is empty, and an interactive session has no `profile`.
`session_stopped` fills the same keys only when the context changed since the session's last row that carried one, such as after a `/model` switch.
On every other stop row they are present and empty.
So a reader finds the context in force by taking the latest row with a non-empty `model`, never by testing whether the key exists.
A stop row cannot tell "unchanged" apart from "changed to unknown".

`turn_used` is the tokens one turn spent, read from the session's transcript as a delta since the previous turn, so a task's cost is the sum of its rows:

- `usage.input`, `usage.output`, `usage.cache_write` and `usage.cache_read` are the session's own messages.
  One API message spans several transcript lines that each repeat its usage, so each message counts once.
- `usage.by_model` splits the same four by model when the turn ran on more than one, and is empty (`{}`) otherwise.
- `usage.subagents` holds the same four for the subagents the turn ran, from inline sidechain lines and from the session's `subagents/` transcripts.
- `usage.through` is the uuid of the last transcript entry counted.

Counting starts when a run starts, which is when a capture, plan, ship or debug skill starts in the session.
So tokens spent before it are not attributed to the run.
Another skill in a run that is still counting keeps counting from where it was.
The turn in which the run reaches done is the last one counted, so later turns count for no task until the next run starts.
A run that failed or stopped partway keeps counting, because the daemon follows it up in the same session with skills such as catchup that start no run.
A session with no run writes no `turn_used`, so skills that start no run on their own, such as `/f10:review` run by hand, record no usage.
A turn whose transcript is missing or unreadable writes no `turn_used` row, and its `session_stopped` row is written as usual.
No prompt or response text reaches the ledger.
