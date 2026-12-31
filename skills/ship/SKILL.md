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
- For a judge entry after `pr`, push the catchup guard's integration and its own changes to that PR, and, with `traces: on`, post its status and comment.
  It also corrects that PR's title and description where they misstate the change.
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
  Otherwise it reads the task and prints its facts.
  They are the lead and its riders, the base task, the kind, and whether the task is ready.
  Then look for **`<storage root>/plans/<TASK-ID>.md`** (a bundle's lead) (glob the plans dir if the exact name misses).
  Found: reuse it, never asking; a task with a plan file never plans again, and replanning is `/f10:plan <id>` by hand.
  A bundle whose members were planned one by one gets an `f10 plans (bundle)` section in the preamble, because no plan then covers the whole bundle.
  So the lead's plan alone does not settle such a bundle.
  A member the section lists with no plan of its own is planned first, as the Missing line below says, under the plan step's **Bundle** rule.
  Ship then builds every member's plan in member order, lead first, in this worktree, and leaves each file as written.
  The plan judge reads every plan as one subject, `plan <lead>`, through `f10 plan read <lead>`, which prints them all.
  A yellow verdict folds each change into the plan file it concerns.
  Implement builds the plans in order with one hand-off, and review, `pr` and finish treat the bundle as one change.
  Missing: a task that is **not ready** gets one command in place of everything else, so run it with the Skill tool and follow nothing else here.
  An old task goes to the judge first under `stale_after`, and a bug with no debug brief goes to debug first, and each command ends with this skill again.
  `anyway` in the steering goes on with an old task with no judge.
  A ready task runs the **investigate** step.
  Then the flow, whose first unit is the plan step when the flow leads with `plan` (**Run**, below).
  With `flow_by_area`, `f10 start` leaves planning to ship.
  A **planless** flow (below) never plans, and the investigation brief becomes the inline plan.
- `<description>`: free text, which the preamble keeps as a **transient task**.
  That is a task on this machine only, with an id such as `FT-T12`, which the tracker never hears of.
  The preamble reads it as it would read a `<task-id>`, and the run goes on as for one.
  A flow the frontmatter names in `untracked` ships it as it is, so nothing reaches the tracker.
  Under any other flow the transient is not ready, because a branch and a PR need a tracker task.
  The preamble's command then captures it and ships it, and plans it first when the flow plans and no plan is saved.
  If the text describes no task, close the transient with `f10 task update <id> --status closed`, then run as with no argument.
- No argument (flags or a flow word alone count as none; a description is free text, above): a task already in this conversation (a plan just saved, a task fetched), else the branch's task, the id `f10 task current` prints.
  Say in one line which task you took and where from, then run it as a `<task-id>`, forward mode included, so a saved plan is reused.
  With no saved plan for it, run `f10 preamble --facts ship -- <id>` as the next call and follow its text, because it prints that task and its facts alone.
  `f10 task current` exiting non-zero: ask for a task in one line and wait (driven: an ask, per `modes/driven.md`).
- Extra text beside the subject is steering.
  `as a bug`, `as a feature`, `as a refactor` or `as a spike` sets the kind, whatever the task's issue type or labels say.
  `as a feature` on a task labelled a bug plans it with no debug pass.
  `no repro` and `with repro` go to debug with the task.
  `resume at <entry>` starts the flow at that entry and counts the ones before it done.
  The daemon sends it once a catchup settled the stop.
  `(entry <n>)` picks the `n`th entry where the flow names it twice.
  Both go to the first `f10 flow next` call as `--resume-at <entry> [--entry <n>]`, which walks the badge there.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" ship`

**Run**
1. The block above is the repo's facts and the overlays of the steps this skill carries, and a failure block there ends the run.
   It also holds the forward check, the task and its facts.
   The flow is declared in the `project.md` it prints.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the step that runs before the flow: investigate.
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
   - A unit fails as its step says (`conventions/core.md`): `f10 state set ship failed|partial <entry>` with a `note`, then the report.
   - A driven ask stops as `modes/driven.md` says.
     Its answer runs `f10 state set ship running <entry>`, which keeps the place inside the entry.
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
A dial the header prints goes to the unit's step: `rounds`, `depth` and `reviewers` to **review**, `marker` and `handoff` to **pr**.
A `judge` entry judges by position, which the header names.
Before `implement` it is the **plan judge** (subject `plan <id>`), always blind: its yellow verdict revises the plan file in place and writes no code.
After `implement` it is the **change judge**, which runs inline and builds a yellow verdict's changes itself.
It builds them by the judge step's **Building the changes**, never by a rerun of `implement`.
A pace's judge effort reaches only the blind judge, whose profile comes from `f10 agents judge` (with `--pace` when the argument gave one).
A `pr` entry opens the branch's PR, or refreshes it when one is open.
A project-defined entry's unit is its overlay, which is the whole step.

A flow with no leading `plan` is **planless**: it writes no plan file, and a brief inline plan in chat stands in for it unless a saved one exists.
Every run has a task id, a transient one for free text, so investigate runs and the id ties the run to it.
The id names the run's badge, report and review directory, and the branch unless it is transient.
Once the task is read, it marks `f10 state set plan skipped`.
Its inline plan states the kind and its one line: a bug's reproduction and root cause, a refactor's invariant or a spike's question.
It lists any gaps on their defaults.
The inline plan also writes the change's intent as the plan step does (`f10 lore add intent --change <change> -m <what and why>`, `docs/lore.md`).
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
  Wait ends the run blocked: `f10 state set ship blocked implement`, with a `note` naming the base task.
  Proceed builds against the base task's plan as the plan file records it.
  **Driven**, nothing is asked: `f10 state set ship blocked implement; f10 state wait <base-id>; f10 state note "waiting on <base-id>: its branch has no code yet" "rerun ship once <base-id> commits; the daemon does it by itself"`, then the report.
- A guard failure is `set ship failed <entry>`, or `partial` once the run left something durable, such as the guard's own commit or an open PR (`conventions/core.md`).
  Its `state` row names that commit.
  The same call then runs `f10 state stop guard`, because the daemon tells the guard's stop from any other by that kind alone.
  Its `note` names catchup, and a driven run's `next` is `run /f10:catchup --driven in the worktree, then run f10 resume <id>`.

A `judge` entry routes the run by its verdict as the **judge** step says, its changes folded into the plan.
A plan written this run needs no re-confirming.
After the last unit, `f10 state set ship done` follows the report back.

**Lore** (`docs/lore.md`), after the flow's last entry and before the report back, when the run has a task id and is not a spike (a spike's knowledge is its report): the change's decisions and lessons, written now because every anchor names HEAD, the pushed commit after the last `pr` or the committed one after `commit`, so cleanup and the commit no longer move its lines.
A flow ending at `implement` anchors the base commit and the tree's lines, and the report says so.
`<change>` here and below is what `f10 lore change` prints: the task id for the task's first PR, `<id>.<n>` for a later one.
**Additions** (`docs/lore.md`) are written when their work is done, never here.
The final report says `additions: none`, or the count with each one's origin.
It also repeats each task the last `pr` entry proposed for a large addition unrelated to the task, one line each (the **pr** step, point 10).
**The intent** is brought up to date by the flow's last `pr` entry (the **pr** step, point 5).
A change judge after `pr` corrects it when it misstates the change (the **judge** step, **The PR's wording**).
A flow with no `pr` entry does it here, by the same judgment.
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

**Report back**, after the last step (a spike's: implement), when the run's task is on the tracker, the frontmatter's `report_back` is not `off`, and the shipment left the machine: a flow whose last delivering entry is `implement` or `commit` promises it does not, and reports back nothing.
A transient task under an `untracked` flow is not on the tracker, so it has nobody to tell.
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
Any other failure leaves the shipment standing: `f10 state set ship partial <last step>` with a `note`, and the comment is never retried, since it may have posted.
A driven run reports back too; nothing is asked.

**Exit**
- Stop after the flow's last entry before a trailing `finish` (a spike's: implement) and the report back, with the final report.
  The facts block holds the **shipment** rows the last delivering entry declares, plus a judge's, demo's or handoff's when they ran.
  `f10 task report` prints the rows of the task's files itself, so pass only the others and leave its rows as they are.
  Those rows include the branch, the PR/MR url, the sha and the deploy url.
  They also include a spike report's path, a project-defined step's rows and a demo report.
  A handoff file from a `handoff` entry or a `pr` entry is printed once.
  The facts block also has a `comment` row with the url report back got.
  When the shipment is a PR, it has a `checks` row with the state `f10 pr checks` prints.
  That state is read once and never waited on, and the prose beneath names the failed jobs.
  A red read runs the **ci** step (`f10 flow next --show ci`) with its push first, then reads once more for the row.
  After the facts block comes review status ("stopped at PR" is a normal end), then deploy status.
  Then comes a bug's or refactor's proof, or a spike's answer (implement's line) and its close.
  Then come what changed, the additions, decisions and lessons lines, and a one-line reminder of gaps left on their defaults.
  A driven ship that f10 finishes ends with the `Next:` line `f10 status --next` prints (`modes/driven.md`).

<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md modes/forward.md -->
<!-- edition: include steps/investigate.md -->
