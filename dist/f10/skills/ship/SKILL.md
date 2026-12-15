---
name: ship
description: "f10 ship skill - take a task through the project's flow: implement, then whatever the project declares (review, commit, PR/MR, deploy); fetches and plans as needed, then runs the flow end to end. Use when the user says \"/f10:ship [<task-id | plan-file.md | description>]\"."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ScheduleWakeup, ExitPlanMode
argument-hint: "[<task-id | plan.md | description>] [--pace <name>]"
---

# f10 · ship

Running this skill **is** the user's explicit authorization for the writes below.
It satisfies the global "never push / open a PR unless asked" rule for this task's PR only.
- Push and open or refresh this task's PR (the **pr** step).
- Post resolve's `+reply`, and push resolve's fixes to that PR.
- Post review's `f10 review ack`.
- For a CI review in the flow, post its `f10 review trigger` (when the Review section declares a manual how it can read) and resolve's `f10 review settle`.
- For a judge entry after `pr`, push the catchup guard's integration and its own changes to that PR, and post its status and comment.
- Post the run's report-back comment and status on the task (**Report back**).

Deploy has its own confirmation (the **deploy** step).

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- A flow name as a word (`/f10:ship direct: fix typo …`; `f10 start --local` sends `/f10:ship local: <id>`, `--flow <name>` sends `<name>:`), or named in the user's own words: run that flow.
  Otherwise the flow the frontmatter's `flow_by_area` maps the task's area to (the investigation brief's areas, else the plan's `Areas` line), else `default`.
  Two areas mapping to different flows: the deliverable's area wins, as for Roles, and the brief names the other.
  The area map is the project's choice, not yours: never self-select another flow, though for tiny work you may suggest one.
  Name the flow an area chose, and the area, in one line before the first step.
- `--pace <name>`: run the flow at that pace for this run alone (**Paces**, below).
  Without it, the run takes the pace the branch records, else the project's `pace:`, else the user's.
- `<plan.md>`: a plan file; run the flow with it.
- `<task-id>` (project id format / id / url), or a bundle joined by `+` (`ABC-1+ABC-2`, keyed on the lead): the preamble runs the forward check (`modes/forward.md`); when it forwarded the task, print its report and stop.
  Otherwise run the **fetch** step, whose task read the preamble already printed, then look for **`<storage root>/plans/<TASK-ID>.md`** (a bundle's lead) (glob the plans dir if the exact name misses).
  Found: reuse it, never asking; a task with a plan file never plans again, and replanning is `/f10:plan <id>` by hand.
  A bundle whose members were planned one by one gets an `f10 plans (bundle)` section in the preamble, because no plan then covers the whole bundle.
  So the lead's plan alone does not settle such a bundle.
  A member the section lists with no plan of its own is planned first, as the Missing line below says, under the plan step's **Bundle** rule.
  Ship then builds every member's plan in member order, lead first, in this worktree, and leaves each file as written.
  The plan judge reads every plan as one subject, `plan <lead>`, through `f10 plan read <lead>`, which prints them all.
  A yellow verdict folds each change into the plan file it concerns.
  Implement builds the plans in order with one hand-off, and review, `pr` and finish treat the bundle as one change.
  Missing: run the **investigate** step.
  Under `stale_after` it judges an old task first and may end the run blocked, which `anyway` in the steering skips.
  Then the flow, whose first unit is the plan step when the flow leads with `plan` (**Run**, below).
  With `flow_by_area`, `f10 start` leaves planning to ship.
  A **planless** flow (below) never plans, and the investigation brief becomes the inline plan.
- `<description>`: free text, which the **capture** step makes a task.
  Then **fetch**, **investigate**, **plan** and the flow run.
- No argument (flags or a flow word alone count as none; a description is free text, above): a task already in this conversation (a plan just saved, a task fetched), else the branch's task, the id `f10 task current` prints.
  Say in one line which task you took and where from, then run it as a `<task-id>`, forward mode included, so a saved plan is reused.
  `f10 task current` exiting non-zero: ask for a task in one line and wait (driven: an ask, per `modes/driven.md`).
- Extra text beside the subject is steering.
  For a bug, `no repro` skips the reproduction, and `with repro` runs it in full.
  `as a feature` plans the task as a feature, with no debug pass (`steps/debug.md`).
  `resume at <entry>` starts the flow at that entry and counts the ones before it done.
  The daemon sends it once a catchup settled the stop.
  `(entry <n>)` picks the `n`th entry where the flow names it twice.
  Both go to the first `f10 flow next` call as `--resume-at <entry> [--entry <n>]`, which walks the badge there.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" ship`

**Run**
1. The block above is the repo's facts and the overlays of the steps this skill carries, and a failure block there ends the run.
   It also holds the forward check and the task read.
   The flow is declared in the `project.md` it prints.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then come the steps that run before the flow: capture, fetch, investigate, stale and debug.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow those steps in the order the Arguments item gives.
3. **Run the flow one unit at a time.**
   `f10 flow next` prints one unit: the step to run now with its overlay and its procedure.
   A header above it says which entry the unit belongs to and why it runs.
   A unit is one step, so an entry may take several.
   A `pr` entry takes the catchup guard, then `pr` with its handoff.
   A `review` entry takes `review`, then `resolve`.
   Any entry takes the **ci** step first when the PR's checks read red.
   The binary moves the badge, reads the checks and runs the catchup guard's check itself, and the header carries what they printed.
   - Start once the flow is chosen: `f10 flow next --start <flow> --task <id>`.
     Add `--pace <name>` when the argument gave one, and `--resume-at <entry> [--entry <n>]` for the daemon's steering.
     Add `--kind spike` when a planless run's inline plan is a spike, and `--driven` in a driven run.
   - Do the unit's work as its text says, then run `f10 flow next` (with `--driven` in a driven run) for the next one, until it prints `flow: done`.
     It refuses to move on from a ship that stopped `failed`, `partial` or `blocked`, because that stop is what the daemon and `f10 status` read.
   - `f10 flow next --again` prints the current unit again without moving, for a compaction that dropped its text.
     `f10 flow next --show <unit>` prints any of ship's units (`catchup` for the **ci** step's point 2, for example) without moving.
   - A unit fails as its step says (`conventions/core.md`): `f10-state.sh set ship failed|partial <entry>` with a `note`, then the report.
   - A driven ask stops as `modes/driven.md` says.
     Its answer runs `f10-state.sh set ship running <entry>`, which keeps the place inside the entry.
     Then the run goes on with `f10 flow next`.

**Flows** are the frontmatter's `flows:`, a name to its ordered entries.
`f10 flow` lists them and what selects each, and `f10 flow <name> [--pace <name>]` prints the entries a pace leaves, which `flow next` follows.
Name in one line each entry the pace skips, and in one line each entry that runs in place of another.
In a checkout with no origin, for example, `commit` runs in place of `pr`, because finish lands the branch locally.
Never advise `--local` there.
A trailing `finish` belongs to the daemon, so ship never runs it.
With it in the flow, the report's `Next:` names `/f10:finish <id>`, unless f10 finishes the task (`modes/driven.md`).

An entry is a step, or `step:arg`, and an optional `[label]` is a display name only.
`review:local` or `review:ci` sets who reviews, `review:host` runs the local review on the host's own code review, `review:local+ci` runs both into one round and one resolve.
Bare `cleanup` runs a light pass on a diff under 200 added lines, and `cleanup:<targets>` names the targets, which get the full pass.
`deploy:<env>` names the environment.
A dial the header prints goes to the unit's step: `rounds` and `depth` to **review**, `marker` and `handoff` to **pr**.
A `judge` entry judges by position, which the header names.
Before `implement` it is the **plan judge** (subject `plan <id>`), always blind: its yellow verdict revises the plan file in place and writes no code.
After `implement` it is the **change judge**, which runs inline and builds a yellow verdict's changes itself.
It builds them by the judge step's **Building the changes**, never by a rerun of `implement`.
A pace's judge effort reaches only the blind judge, whose profile comes from `f10 agents judge` (with `--pace` when the argument gave one).
A `pr` entry opens the branch's PR, or refreshes it when one is open.
A project-defined entry's unit is its overlay, which is the whole step.

A flow with no leading `plan` is **planless**: it writes no plan file, and a brief inline plan in chat stands in for it unless a saved one exists.
Free-text input also skips capture, fetch and investigate, so the run has no task id.
A task id runs fetch and investigate, and ties the run to the id.
The id names the run's badge, report, branch and review directory.
Once fetched, it marks `f10-state.sh set plan skipped`.
Its inline plan states the kind and its one line: a bug's reproduction and root cause, a refactor's invariant or a spike's question.
It lists any gaps on their defaults.
With a task id, the inline plan also writes the change's intent as the plan step does (`f10 lore add intent --change <change> -m <what and why>`, `docs/lore.md`).
A standing intent or a failing add is one line in the report, never a failed step.

The **shipment** is what the flow leaves, decided by its last delivering entry:
- `implement`: verified code
- `commit`: a sha
- `push`: a branch and a sha
- `pr`: the PR's url
- `deploy`: the environment's url

A spike's shipment is its spike report, whatever the flow.
A project-defined step declares its rows on its overlay's `Shipment:` line.
A `judge`, `demo` or `handoff` after it adds rows, never replaces them.
A `demo` entry with nothing to show skips in one line (the **demo** step), a normal end that adds no rows.

**A spike ends after implement**, so its code never leaves the machine.
`flow next` reads the plan's `Kind: spike`, or `--kind spike`, and prints `flow: done` after implement.
So no cleanup, commit, push, pr, review, judge or deploy runs.
The final report ends with its close: `f10 finish <id>`, which archives the plan and the report, discards the experiment code and removes the worktree, branch and workspace; `--keep` keeps the experiment, committed on a `kept/` branch.
A driven spike needs no close in the report: the daemon closes it after ship.
In the main checkout, discard the experiment code by the paths the report names before `f10 finish`, which refuses a dirty main checkout.
Its report back (below) carries the question, the answer and the recommendation; it names the spike report's path only under `visibility: public`, since stealth keeps `.f10/` paths off the tracker.

**The catchup guard** brings the base in before every `pr` entry and every change judge, as the **catchup** step's **As a guard** says.
It also runs before `implement` when the branch records a base.
`flow next` runs `f10 pr catchup --guard <entry>` and prints a `catchup` unit only when there is work for it.
That is a `method` of `merge`, `rebase` or `onto`, or a base before implement that has no code yet.
A change judge on a dirty tree skips the guard in one line.
- Before a `pr` entry, commit what the tree holds as the pr step would, then integrate, so the push carries it.
  The commit is `f10 commit --step implement`.
  After a `pr` entry, push the integration, never forcing.
- A base with no code yet (`code: none`) before implement asks once (AskUserQuestion) **wait**, or **proceed on the plan's assumption**.
  Wait ends the run blocked: `f10-state.sh set ship blocked implement`, with a `note` naming the base task.
  Proceed builds against the base task's plan as the plan file records it.
  **Driven**, nothing is asked: `f10-state.sh set ship blocked implement; f10-state.sh wait <base-id>; f10-state.sh note "waiting on <base-id>: its branch has no code yet" "rerun ship once <base-id> commits; the daemon does it by itself"`, then the report.
- A guard failure is `set ship failed <entry>`, or `partial` once the run left something durable, such as the guard's own commit or an open PR (`conventions/core.md`).
  Its `state` row names that commit.
  The same call then runs `f10-state.sh stop guard`, because the daemon tells the guard's stop from any other by that kind alone.
  Its `note` names catchup, and a driven run's `next` is `run /f10:catchup --driven in the worktree, then run f10 resume <id>`.

A `judge` entry routes the run by its verdict as the **judge** step says, its changes folded into the plan.
A plan written this run needs no re-confirming.
After the last unit, `f10-state.sh set ship done` follows the report back.

**Lore** (`docs/lore.md`), after the flow's last entry and before the report back, when the run has a task id and is not a spike (a spike's knowledge is its report): the change's decisions and lessons, written now because every anchor names HEAD, the pushed commit after the last `pr` or the committed one after `commit`, so cleanup and the commit no longer move its lines.
A flow ending at `implement` anchors the base commit and the tree's lines, and the report says so.
`<change>` here and below is what `f10 lore change` prints: the task id for the task's first PR, `<id>.<n>` for a later one.
**Decisions**: each fork implement's hand-off noted becomes `f10 lore add decision --change <change> --anchor <path:line[-end][#symbol]> --chosen <option> --rejected 'option: reason' -m <why>`.
Pass `--rejected` once per option, and anchor to the code as it is now committed.
The final report says `decisions: none`, or the count.
**Lessons**: read this run's findings under `<storage root>/reviews/<id>/`, their resolve verdicts and fixes, the judge's verdicts, and what the run itself hit.
A lesson is knowledge about a file a reader of the code alone would not get: a trap (an ordering, shared state, a silent default), an invariant two places depend on, why the simpler shape fails.
Not a lesson: a bug this change fixed, a style finding, what a comment at the line already says, a restatement of the intent.
Most changes leave none, and the final report says so in one line: `lessons: none`, or the count with the paths.
Run `f10 lore lessons <path>` first for each file: a standing lesson this change proves wrong is superseded inside its own change, `f10 lore add lesson --change <that change> --supersedes <id> --anchor <path:line[-end]> -m <the corrected text>`, or `--retired` with a one-line body saying what retired it.
A lesson implement's hand-off marked as overridden is the first candidate: superseded with the corrected text, or retired, with the decision noted beside it as the reason.
A new one is `f10 lore add lesson --change <change> --anchor <path:line[-end][#symbol]> -m <text>`.
Nothing is asked, driven or not; a failing `lore add` is one line in the report, never a failed step, and never holds the report back.

**Report back**, after the last step (a spike's: implement), when the run has a task id, the frontmatter's `report_back` is not `off`, and the shipment left the machine: a flow whose last delivering entry is `implement` or `commit` promises it does not, and reports back nothing.
A spike's answer is the exception: it carries no code, so it is posted.

1. Compose one comment from the shipment rows (each url, the PR/MR, commits by sha) and two or three lines on what changed.
   It leaves the machine, so under stealth (`conventions/core.md`) it does not mention f10, plans or findings.
   It names other tasks by title.
   A bundle comments on the lead and names the riders.
2. `f10 task comment <id> --closed` with it on stdin, in a call of its own.
   `--closed` lets the comment through when the task already closed, because a report on the task this run shipped is always intended.
3. With `tracker.status.shipped` declared, `f10 task update <id> --status <that word>`, for every bundle member.
   This point runs only for a flow with no `pr` entry, because `f10 pr create` moves shipped itself.

Skip point 2 when the tracker is the host's issues and the shipment is a PR/MR carrying the task's closing keyword.
The host links the two, and closes the issue on merge, not when the PR opens.

Exit 3 from either is a normal end: the tracker takes no such write, and the final report alone carries the shipment.
Any other failure leaves the shipment standing: `f10-state.sh set ship partial <last step>` with a `note`, and the comment is never retried, since it may have posted.
A driven run reports back too; nothing is asked.

**Exit**
- Stop after the flow's last entry before a trailing `finish` (a spike's: implement) and the report back, with the final report.
  The final report starts with the facts block.
  The facts block holds the **shipment** rows the last delivering entry declares, plus a judge's, demo's or handoff's when they ran.
  Those rows include the branch, the PR/MR url, the sha and the deploy url.
  They also include a spike report's path, a project-defined step's rows and a demo report.
  A handoff file from a `handoff` entry or a `pr` entry is printed once.
  The facts block also has a `comment` row with the url report back got.
  When the shipment is a PR, it has a `checks` row with the state `f10 pr checks` prints.
  That state is read once and never waited on, and the prose beneath names the failed jobs.
  A red read runs the **ci** step (`f10 flow next --show ci`) with its push first, then reads once more for the row.
  After the facts block comes review status ("stopped at PR" is a normal end), then deploy status.
  Then comes a bug's or refactor's proof, or a spike's answer (implement's line) and its close.
  Then come what changed, the decisions and lessons lines, and a one-line reminder of gaps left on their defaults.
  A driven ship that f10 finishes ends with the `Next:` line `f10 status --next` prints (`modes/driven.md`).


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
- Independent calls go in one message, because a run's cost is its turns.
- A success report opens with the facts block `f10 task report <id>` prints, with a flag per artifact (`--help` lists them).
  A row no flag covers follows the same shape: the label padded to the block's widest, `↗` before a url, and an absolute path for a file.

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
Every question the steps call for goes into one ask, which the procedure prints as `f10-state.sh ask` joined to a `blocked` badge.

- Number the questions, and put each one's options in brackets with the default first: `1. Reuse the saved plan? [reuse | re-plan]`.
  The inbox offers only bracketed options as choices.
- Each option says what happens when it is chosen, such as `merge now - the app reads an empty volume until the copy runs`.
- Keep the one fact the answer turns on in the question, because the inbox asks each question on its own.
  Other background, such as what failed or a log url, goes in the second argument.
- Name things as the user knows them, never by a shorthand coined during the run.
- Print the banner the command prints, verbatim, in a code fence under a facts block that carries the task, and end the turn.
  Add nothing after it, because the banner already says what to type and where.

These open questions never become an ask:

- **A gap** stays on its default, and the report lists it (`steps/plan.md` → Gaps).
- **A conflict** is settled by the task's intent, and each choice is written down (the catchup step's Driven paragraph).
- **A base with no code, or not on origin before `pr`**, is a wait.
  The procedure stops with `f10-state.sh wait <base-id>`, and the daemon sends ship again once the base moves.
- **A stale task's verdict** ends the run blocked and names the verdict file (`steps/stale.md`).
- **A bug task that carries its own investigation** is trusted when the cited code still reads as the task says, and verified otherwise.
- **A costly bug under `debug_costly: skip` or `reproduce`** follows the frontmatter's value.

Three bug questions do become one ask each: a report with more than three problems, a costly bug under `debug_costly: ask`, and a cause not confirmed.
The last one's plan is still written, marked `Reproduction: unconfirmed`, so the daemon goes on.

## A turn ends at its report

The daemon reads an idle agent as a turn that has ended, so a turn that ends before its report reads as one that stopped without reporting.
A driven turn ends in only three ways: the step's report, an ask, or a failure.

- Run verify and every other long command in the foreground, with a raised `timeout` where needed.
- A command that must run in the background is waited on in the same turn, with a Monitor until-loop on its exit.
- Stay inside the session's existing permissions, because a permission dialog cannot travel through run state.

## The answer

An answer arrives as your next prompt, numbered the way the ask was.
A context line such as `f10: this reply answers your ask: 1. merge now` names the options chosen, and that line is the answer.
A prompt that arrives while no ask is recorded is steering, not an answer.

When the answer arrives, run `f10-state.sh set <phase> running [<leaf>]`, which clears the ask.
In a ship run the leaf is the same flow entry the stop named, and the procedure prints that call beside the ask.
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

=== steps/capture.md ===

# Step · capture - from a description to a task

Input: a free-text description, or a debug brief.
Its commands are in the procedure (`f10 workbook step:capture`), which the skill prints or names.

1. **Scope it yourself**, and ask only when the description is too thin to scope.
   Pieces that each ship on their own become a **parent** plus one **subtask** per piece, unless the user asks for one task.
2. **Draft each task** for the engineer who picks it up.
   - **Title:** short and imperative.
     From a debug brief, it names the defect, not the fix.
   - **Body**, sized by what the reader needs to act:
     - **small** - one place, nothing to decide: a couple of paragraphs, no headings
     - **normal** - several places or one decision: the problem, the scope and an _Areas_ note
     - **large** - cross-cutting: normal, plus _Acceptance criteria_ and _Out of scope_
   - A parent holds the problem, the settled shape and what is out of scope.
   - **_Areas_** names the parts touched, such as UI, schema or auth, because later steps pick roles from it.
   - **A debug brief** makes it at least normal, its _Reproduction_ and _Root cause_ copied as written, the `Reproduction: <outcome>` line included.
   - No estimates, and a snippet only when its shape is the ask.
   - A closed task the description asks to change gets a new follow-up task.
   - **`After: <id>`** is the body's last line, only when the order is known and that task is open.
   - On GitHub and GitLab, each paragraph is one line, because a newline renders as `<br>`.
3. **Properties** under `project.md → Tracker` are set from the draft by each entry's rule, and one the draft does not settle stays unset, because a wrong value misfiles the task.
4. A create failure that says the task may exist is never re-run.
   The user checks the tracker.
   A subtask the host refused to link (GitLab) goes on the parent's checklist, and any other unlinked one is named in the report.

Keep PII out of anything logged: ids, not names or emails.

Overlay: a `--- overlay: capture.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/capture-adapter.md ===

# Step · capture-adapter - create a task when `f10 task create` cannot

Its commands are in the procedure (`f10 workbook step:capture-adapter`), which the skill prints or names.

- **Render the draft for the tracker**: GFM on GitHub or GitLab, blocks for a Notion adapter, no markdown on Jira Cloud, plain paragraphs elsewhere.
- **The adapter** sets the properties, labels and status itself.
- **Record the task**, which f10 cannot see: `f10-state.sh task <id> <url>` (the parent's for a split), then `f10-state.sh set capture done`.
- **A split** links subtasks through the tracker's parent link or **parent** adapter, else a checklist in the parent's body.

Overlay: a `--- overlay: capture-adapter.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/fetch.md ===

# Step · fetch - read a task

Input: a task id in the project's format, or a bundle.
Its commands are in the procedure (`f10 workbook step:fetch`), which the skill prints or names.

1. f10 records a task it read itself on the run, so only a fetch adapter's read is recorded by hand: `f10-state.sh task <id> <url>`.
2. **A bundle** is several tasks shipped in one PR, their ids joined by `+` (`ABC-1+ABC-2`).
   The first id is the **lead**, which names the plan, the branch and the verdicts.
   The others are its **riders**.
3. **Pass on what the task states**:
   - the **base task**, which the steering names (`f10 start --after`) or the body's last line `After: <id>` gives
   - the **kind**: the steering's word (`as a bug`) wins over the `kind:` item `f10 task read` prints, and no item means no kind
     - an adapter's read maps labels by hand: `bug`, `defect` or `regression` is a bug, `refactor` or `tech-debt` a refactor, `spike`, `research` or `investigation` a spike

Overlay: a `--- overlay: fetch.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/investigate.md ===

# Step · investigate - what a fetched task needs, before it is planned

Input: the task the fetch step read, with its base task and its stated kind.
Output: the **investigation brief** the plan step designs from.
On a planless flow, it is the inline plan `/f10:ship` prints.
Its commands are in the procedure (`f10 workbook step:investigate`), which the skill prints or names.

It runs only when a plan will be written, so a run that reuses a saved plan skips it.

1. **Settle the kind**: `feature`, `bug`, `refactor` or `spike`.
   A kind the fetch step passed on wins.
   Otherwise the description decides: an error, a trace or "used to work" is a bug, and "no behavior change" is a refactor.
   The brief then names the description as the source, so the user can overrule it.
   The description never makes a spike, because a spike skips the PR.
   A task that only asks a question stays a feature, and the brief says it reads like a spike.
   Otherwise it is a feature.
   A bundle has one kind, a bug when any member is one, and the areas of all its members.
2. **Investigate only the real unknowns.**
   What this conversation settled is ground truth, because the user agreed it here.
   The task text is read in three parts:
   - The **problem** it states is trusted.
     A bug's reported behavior is the exception, and the debug step below checks it.
   - Its **factual claims** about the code or the system, such as "X is slow", "a job already reconciles Y" or "nothing reads Z", are checked in the code.
     A problem stated as such a claim ("saving is slow") is checked like any other claim.
     What stays trusted is the goal behind it, such as a faster save.
     Each one held, failed, or cannot be checked from the code.
     A performance or cost claim with no measurement in the task or the code is unmeasured.
   - Its **proposed solution** is one candidate design, weighed in point 4 like any other.
     The brief names the design it chose and why, so no default rests on "as the task scopes" alone.

   Read only what the design needs: the code you will touch or mirror, its callers and consumers, and its tests.
   The consumers include every reader of a value the change stops writing or writes differently.
   - **bug**: the debug step and its **Attribute**, as the procedure says.
     When this run already holds a debug brief (`/f10:debug`), check that its `file:line` still reads as it says.
     Then carry it over and run only **Attribute**.
     The steering `as a feature` makes it a feature with no pass, the opt-out for a "bug" label on a missing feature.
   - **refactor**: find the behavior that must not change, the tests that pin it, and where coverage is missing.
   - **spike**: state the question so an answer can be checked, the decision each answer feeds, and the cheapest experiment that answers it.
     A question that cannot be stated that way is a gap.
3. **Surface obstacles**: a task out of date against the code, conflicting or missing requirements, hidden coupling, data or migrations.
4. **Decide like a senior engineer.**
   Settle about 90% of the open questions from the code and its house style.
   A fork that changes scope or is hard to reverse becomes a **gap**, with the default you would proceed on (`steps/plan.md` → Gaps).
5. **Write the brief**, short:
   - the kind, with a bug's reproduction and root cause, a refactor's invariant, or a spike's question
   - the base task, when there is one
   - what changes, and where
   - the **areas** the task touches, correcting or deriving its _Areas_ note, and the roles in `project.md → Roles` they trigger
   - the base role each step runs under where Roles or an overlay replaces it, and what set it
   - the task's factual claims, each marked held, failed, unchecked or unmeasured
   - the obstacles, the decisions taken, and the gaps with their defaults

**The base role** is the first of these that applies.
They rank a Conditional `=` role first, then the overlay's `Role:` line, then an Always `=` role, then the step's own.
At the same rank, a step-scoped `=` beats an unscoped one, and the worktree's beats main's.
A tie left is said, not picked.
A role named in prose adds, because only `=` replaces.

Overlay: a `--- overlay: investigate.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/stale.md ===

# Step · stale - judge an old task before it is planned

The investigate step runs this when the frontmatter declares `stale_after` (`10d`, `3w`), because the work an old task asks for may no longer make sense.
Its commands are in the procedure (`f10 workbook step:stale`), which the skill prints or names.

1. **Read the check's answer**:
   - `fresh`: go on.
   - `undated`, or a non-zero exit: say so in the brief and go on, without asking the tracker again for a date.
   - `judged <path>`: a verdict covers the task, so name its file in the brief and go on.
   - `needs judge`: run the **judge** step on `task <id>` (its **Before planning**).
2. **Proceed** runs `f10-state.sh set plan running`, and the brief and the final report carry the verdict in one line.
3. **Any other verdict**, yellow included, stops the run blocked with no ask.
   That holds for a driven run too.
   The anyway command in its note is `/f10:ship <id> anyway` on a planless flow, because a plan file would take the task off it, and `/f10:plan <id> anyway` otherwise.
   Report the task's facts block with a `verdict` row, and stop: no plan, and no chained skill.

**Anyway** in the steering is the user's override.
Write it as a verdict file in `verdicts/<id>/<n>.md` under the storage root.
Its fields let later runs find it as `judged`:

- `task: <id>`
- `subject: task <id>`
- `verdict: proceed`
- `reason: planned anyway by the user`
- `run: before plan`
- `decision: overridden`

The brief says the user overrode the check.

Overlay: a `--- overlay: stale.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/debug.md ===

# Step · debug - from a report to a confirmed cause

Input: a raw report from `/f10:debug`, or a bug task from the investigate step.
A raw report is an error, logs, a screenshot or a complaint.
A task is the same report in a tracker, and runs the same investigation.
Output: a debug brief per bug, or an investigation report.
Its commands are in the procedure (`f10 workbook step:debug`), which the skill prints or names.

**This step investigates and never fixes.**
It finds the real cause and proves it exists, and the fix goes through plan and ship.
A reproduction is not required.
A reproduction test that failed is kept for the fix: the brief carries its code, implement adds it first, and it turns green with the fix.
The tree is left as found, because the fix may run in another worktree.

**A task that carries an investigation** (a root cause at `file:line` with its evidence) asks once: **trust it** or **verify it**.
Trust carries it into the brief as written, with the outcome `trusted`.
Verify runs the points below and checks the result against the task's account.
A driven run trusts it when the cited code still reads as the task says, and verifies otherwise.

1. **Split a raw report into problems**, each investigated on its own, because unrelated problems never share a task.
   With more than three, ask which to chase (driven: one ask).
   A bug task stays one task and one PR, unless its parts should ship separately, which the brief then proposes as a gap.
   An expected behavior inferred from the code is marked as inferred.
2. **Gather evidence, cheapest first**: the code path, its git history against the onset, config, logs and data, then a reproduction.
   Production is read-only.
   A failing unit test is the cheapest reproduction, and it stays required when the cause looks obvious, because that is where a fix lands on the symptom.
   A reproduction the project cannot run cheaply, such as one needing production data, is asked about first.
   The options are **reproduce anyway** with an estimate, **diagnose from the code** (`skipped (costly)`), and **I'll give you a reproduction**.
   A driven run asks only under `debug_costly: ask`, and otherwise takes `skip` (the default) or `reproduce`.
   The steering `no repro` gives `skipped (no repro)`, and `with repro` forces a reproduction.
3. **Settle the cause** at the `file:line` where the bad value or decision is made, not where it surfaces.
   It is **confirmed** when it explains every symptom and evidence beyond the code read shows it.
   A change dated to the onset counts only when its diff introduces the cause.
   Otherwise it is **likely**.
4. **Sort each problem.**
   - A confirmed bug gets a brief.
   - Not a bug (working as built, data, config, a third party) gets an answer with evidence, and no task.
   - Unsettled: one `AskUserQuestion` for all of them (driven: one ask), naming the exact evidence that would settle each.
     Retry once with the answer.
     From `/f10:debug`, a likely cause gets an option to capture it as `unconfirmed`, and a problem still unsettled gets no task.
     From a task, it is planned anyway as `unconfirmed`, because the reviewer and the judge see the gap in the plan.

   One problem's outcome never holds back the others.
   From `/f10:debug`, a run with no brief and no answer ends `blocked`, with a note on what to collect, and a run with answers only ends `skipped`.
5. **The brief**, which becomes a task by capture, or a task's plan `## Reproduction`:
   - the report, in one line
   - `Reproduction: <outcome>`, and the evidence
   - the root cause at `file:line`, since when, and whom it affects
   - the test that fails before the fix, else a manual check
6. **The path**, from `/f10:debug`.
   The usual path is capture, fetch, investigate and plan.
   For a bug that hurts users now with a one-place fix, offer a quicker flow the project declares.
   Run it only when the user picks it, and never in a driven run.
   A planless flow skips the task and the plan, and a flow ending in `push` skips the PR.
   The option is `/f10:ship <name>: <the brief>`, saying what it skips (`f10 flow <name>`).

## The outcome

- `full` - a run reproduced it
- `obvious` - a failing test is the reproduction
- `traced` - other evidence confirmed it
- `trusted` - the task's own investigation, taken as written
- `skipped (costly)` or `skipped (no repro)` - point 2
- `unconfirmed` - the brief says what was tried

## Attribute

Once a task id exists, every outcome records the commit that introduced the bug, as the procedure says.
The commit is the `git bisect` result when one ran, else `git blame` on the root-cause lines at the base, which is only a lead until its diff is read.
A fault no diff review could see adds `--class out-of-reach`.
With no cause or no commit, drop `--commit` and `--lines`.
A failure here is one line in the brief, never a stop.
A printed task becomes the plan header's `Regression of: <the line>`.

Overlay: a `--- overlay: debug.md ---` section, printed apart from this text, extends this step and wins where the two differ.
