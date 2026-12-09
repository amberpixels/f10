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
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- A flow name as a word (`/f10:ship direct: fix typo …`; `f10 start --local` sends `/f10:ship local: <id>`, `--flow <name>` sends `<name>:`), or named in the user's own words: run that flow.
  Otherwise the flow the frontmatter's `flow_by_area` maps the task's area to (the investigation brief's areas, else the plan's `Areas` line), else `default`.
  Two areas mapping to different flows: the deliverable's area wins, as for Roles, and the brief names the other.
  The area map is the project's choice, not yours: never self-select another flow, though for tiny work you may suggest one.
  Name the flow an area chose, and the area, in one line before the first step.
- `--pace <name>`: run the flow at that pace for this run alone (**Paces**, below).
  Without it, the run takes the pace the branch records, else the project's or the user's `pace:`.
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
  Then run the **plan** step when the flow leads with `plan`.
  With `flow_by_area`, `f10 start` leaves planning to ship.
  A **planless** flow (below) never runs it, and the investigation brief becomes the inline plan.
  Then the flow.
- `<description>`: free text, which the **capture** step makes a task.
  Then **fetch**, **investigate**, **plan** and the flow run.
- No argument (flags or a flow word alone count as none; a description is free text, above): a task already in this conversation (a plan just saved, a task fetched), else the branch's task, the id `f10 task current` prints.
  Say in one line which task you took and where from, then run it as a `<task-id>`, forward mode included, so a saved plan is reused.
  `f10 task current` exiting non-zero: ask for a task in one line and wait (driven: an ask, per `modes/driven.md`).
- Extra text beside the subject is steering.
  For a bug, `no repro` skips the reproduction, and `with repro` runs it in full.
  `as a feature` plans the task as a feature, with no debug pass (`steps/debug.md`).
  `resume at <entry>` (sent by the daemon once a catchup settled the stop) starts the flow at that entry and counts the ones before it done; `(entry <n>)` picks the `n`th entry of the badge's pipeline where the flow names it twice.
  The badge walks to that place: after `pipeline`, one call runs `set ship running` on each entry before it, in order, then on the entry itself.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" ship`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also holds the forward check and the task read.
   The flow is declared in the `project.md` it prints.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then comes every step a flow can reach.
   Each included file opens with a `=== <path> ===` line.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow those steps in the order the Arguments item gives.
3. Run each flow entry from its step's text, with its badge joined to the entry's first real command: `f10-state.sh set ship running <entry>; <command>`.
   A `review` entry runs the **review** step and then the **resolve** step.
   A `pr` entry runs the **handoff** step too, unless its `handoff off` dial is set.
   A project-defined entry has no step in this skill, because its overlay is the whole step.
   When the block above holds no overlay for such an entry, Read `<entry>.md` in every layer that the `instructions files:` line names, main's first.
   A compaction drops this skill's text: when a step's text is no longer in context, Read this skill's file again, as the line the compaction leaves says.
4. **Read the checks at each boundary** once the branch has an open PR (after the first `pr` entry), in the same call as the entry's badge: `f10-state.sh set ship running <entry>; f10 pr checks --brief`.
   It costs no turn, because the line comes back with the badge.
   - `checks: red`: run the **ci** step before the entry, under the entry's badge.
     Before a `pr` or `push` entry the step leaves its fix for that push, and before any other entry it pushes the fix itself.
   - `checks: pending`, `green` or `none`: go on, because only finish waits on checks.
   - A default branch that is red too does not stop the run: the step notes it, and the run asks once at its end, interactive or driven.

**Flows** are the frontmatter's `flows:`, a name to its ordered entries, a list or one string split on spaces or arrows (`plan judge implement cleanup:comments,prose pr review:ci deploy:staging`).
With none declared, the flow is `default: plan implement pr finish`.
`f10 flow` lists them and what selects each.

**Paces** tune the chosen flow (`docs/project-setup.md` → Paces).
Once the flow is chosen, run `f10 flow <name> [--pace <name>]`.
Pass `--pace` only when the argument gave one.
Run the entries it prints in its order, never the frontmatter's list.
It prints one entry per line.
An entry marked `skipped` does not run: say so in one line, and leave it out of the badge's `pipeline`.
An entry marked `in place of` runs as printed: say so in one line.
In a checkout with no origin remote, for example, `commit` runs in place of `pr`, because finish lands the branch locally.
Never advise `--local` for such a checkout.
Dials after an entry go to its step with the entry: `rounds` and `depth` to **review**, `marker` and `handoff` to **pr**.
A pace's judge effort is never an entry dial.
It reaches only a judge that spawns an agent (`--blind`), whose profile comes from `f10 agents judge`.
Ship's plan judge is always such a judge.
That call takes `--pace <name>` when the argument gave one.
The change judge runs inline, on the task agent's profile.
A leading `plan` the pace skips makes the run planless, as a flow with no `plan` is.
A trailing `finish` entry belongs to the daemon, so ship never runs it and leaves it out of the badge's `pipeline`.
With it in the flow, the report's `Next:` names `/f10:finish <id>`, unless f10 finishes the task (`modes/driven.md`).
A `finish` the pace skips adds no `Next:` line.
With no pace, the list is the declared flow, with an optional CI review (`ci?`) already settled.
An `f10 flow` too old to take a name fails on it: run the declared flow, and say in one line that the pace was not applied.

An entry is a step, or `step:arg`.
The step is a generic step plus its overlay, or a project-defined one, and the argument is passed to it.
`review:local` or `review:ci` sets the review's `by` (who reviews).
`review:host` runs the local review on the host's own code review.
`review:local+ci` runs both into one round and one resolve.
`review:local+ci?` runs the CI review only where it can run, and `f10 flow <name>` settles the `?` before ship sees the entry.
Bare `cleanup` runs a light pass on a diff under 200 added lines.
`cleanup:<targets>` names the cleanup targets, which always get the full pass.
`deploy:<env>` names the environment.
The run starts at the entry after a leading `plan`, which runs only for a task with no plan file.
An entry may end in a `[label]` (`pr[pr-polish]`), which is a display name only.
Run the step before the bracket, as if the label were absent.
`resolve` is never named: a `review` entry runs it.
A `judge` entry judges by position.
Before `implement` it is the **plan judge** (subject `plan <id>`), whose yellow verdict revises the plan file in place and writes no code.
It runs blind at every plan size, as the **judge** step's **Blind** paragraph says, so the session that wrote the plan never grades it.
After `implement` it is the **change judge**, which builds a yellow verdict's changes itself.
Those changes are routed as the **judge** step says before and after `pr`.
A `pr` entry opens the branch's PR, or refreshes it when one is open, so a flow may name `pr` again after review or judge to bring the description up to date.
A flow with no leading `plan` is **planless**: it writes no plan file, and a brief inline plan in chat stands in for it unless a saved one exists.
Free-text input also skips capture, fetch and investigate, so the run has no task id.
A task id runs fetch and investigate, and ties the run to the id.
The id names its badge, report, branch and review directory.
Once fetched, it marks `f10-state.sh set plan skipped`.
A reused saved plan marks `prior` instead (below).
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
Its rows are the ones that step declares.
A project-defined step declares them on its overlay's `Shipment:` line.
A `judge`, `demo` or `handoff` after it adds rows, never replaces them.
A `demo` entry with nothing to show skips in one line (the **demo** step), a normal end that adds no rows.

**A spike ends after implement**, whatever the flow: a `Kind: spike` plan answers a question, and its code never leaves the machine.
No step after implement runs (no cleanup, commit, push, pr, review, judge or deploy); the shipment is the spike report.
The final report ends with its close: `f10 finish <id>`, which archives the plan and the report, discards the experiment code and removes the worktree, branch and workspace; `--keep` keeps the experiment, committed on a `kept/` branch.
A driven spike needs no close in the report: the daemon closes it after ship.
In the main checkout, discard the experiment code by the paths the report names before `f10 finish`, which refuses a dirty main checkout.
Its report back (below) carries the question, the answer and the recommendation; it names the spike report's path only under `visibility: public`, since stealth keeps `.f10/` paths off the tracker.
The kind is known from the plan, or a planless run's inline plan, before the flow starts, so the badge declares `f10-state.sh pipeline implement`, and a dry run prints the path cut at implement.

**The catchup guard** brings the base in before three kinds of entry, as the **catchup** step's **As a guard** says; under `catchup: off` it never integrates, but the question below for a base with no code still runs.
Catchup is never a flow entry.

- **Before implement**, only where `f10 start --after` or `f10 finish` recorded a base on the branch (`f10-after-branch` or `f10-landed`); `f10 pr catchup --guard implement` prints `method: skip` otherwise.
  A base with no code yet is the guard's `code: none` line, the rule the daemon releases dependents by, for a base held locally or only on origin. Before integrating, ask once (AskUserQuestion) **wait**, or **proceed on the plan's assumption**.
  Wait ends the run blocked (`f10-state.sh set ship blocked implement`, a `note` naming the base task).
  Proceed builds against the base task's plan as the plan file records it, with no fallback if it is absent.
  **Driven**, nothing is asked and ship never proceeds: `f10-state.sh set ship blocked implement; f10-state.sh wait <base-id>; f10-state.sh note "waiting on <base-id>: its branch has no code yet" "rerun ship once <base-id> commits; the daemon does it by itself"`, then the report.
  The daemon holds the task as `waiting on <base-id>` and sends ship again, `resume at implement`, once the base commits; other tasks keep moving.
- **Before every `pr` entry**, the first and each refresh: `f10 pr catchup --guard pr` first, which fetches and checks ancestry; only when its `method` is `merge`, `rebase` or `onto`, commit what the tree holds as the pr step would (`conventions/context.md` → Commits, `--step implement`) and integrate, so the push carries it.
  `skip` or `none` leaves the commit to pr and its adapter.
  A base not yet on origin stops the run in the pr step (its point 4).
  In a driven run, that stop is a wait.
  The daemon holds that task as `waiting on <base-id>` until the base is on origin or has finished, then sends ship again, `resume at pr`.
- **Before a change judge** (a `judge` after `implement`; the plan judge has no code): with uncommitted work in the tree (implement leaves its work uncommitted, so `implement judge pr` always has some), skip it in one line: that judge sees the branch on its old base, and a later `pr` entry's guard, when the flow has one, brings the base in before the code leaves.
  After a `pr` entry, push the integration, never forcing, so the PR head is the code judged and the judge's status lands on it.

The guard runs under the badge of the entry it guards, from the **catchup** step's text.
A failure is `set ship failed <entry>`, or `partial` once the run left something durable, the guard's own commit or an open PR (`conventions/failure.md` rule 7), its `state` row naming that commit and its `note` naming catchup and `/f10:catchup`.
In the same call, after that `set`, run `f10-state.sh stop guard`, because the daemon tells the guard's stop from any other failure by that kind alone.
The guard marks the branch before failing (the **catchup** step).
The daemon catches a marked branch up by itself, again each time the base moves, then prompts ship again at this entry.
It halts, naming the files, when three catchups in a row meet the same conflict with the same base.
A driven run's `next` is `run /f10:catchup --driven in the worktree, then run f10 resume <id>`: the resume prompts ship again at this entry.
The `next` is for a person, and the daemon never reads it.

Run the flow's entries **in the declared order**, each from its own step's text.
A plan written this run needs no re-confirming.
A `judge` entry routes the run by its verdict.
The plan judge routes it as the judge step's before-`pr` route says, and its changes are folded into the plan file for `implement` to build.
The change judge routes it differently before and after a `pr` entry (the **judge** step).
A change judge's changes are folded into the plan, before or after `pr`.
They are built by the judge step's own route (**Building the changes**), never by a rerun of `implement`.

**Badge** (`conventions/report.md`): `f10-state.sh pipeline <entry>...` once the flow is selected, every entry after `plan` as the flow names it, one argument each (`pipeline judge implement cleanup pr review:local judge pr`), which also declares the last as final; `f10-state.sh set ship running <entry>` before each entry, named as the flow names it, joined to the entry's first real command; `f10-state.sh set ship done` after the last.
Pass each entry as `f10 flow` prints it, a label included.
Single-quote a labelled one (`'pr[pr-polish]'`), because zsh reads an unquoted bracket as a glob and fails with `no matches found` before the command runs.
A plan from an earlier run (plan file, or reuse) adds `f10-state.sh set plan prior`.
Stopping mid-way with durable artifacts is `set ship partial <step>` with a `note` (`conventions/failure.md` rule 7).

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
   It leaves the machine: no f10, plan or findings mention under stealth (`conventions/context.md`), and other tasks named by title.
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
  A red read runs the **ci** step with its push first, then reads once more for the row.
  After the facts block comes review status ("stopped at PR" is a normal end), then deploy status.
  Then comes a bug's or refactor's proof, or a spike's answer (implement's line) and its close.
  Then come what changed, the decisions and lessons lines, and a one-line reminder of gaps left on their defaults.
  A driven ship that f10 finishes ends with the `Next:` line `f10 status --next` prints (`modes/driven.md`).

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include modes/help.md modes/dry-run.md modes/driven.md modes/forward.md -->
<!-- edition: include steps/capture.md steps/capture-adapter.md steps/fetch.md steps/investigate.md steps/stale.md steps/judge.md steps/debug.md steps/plan.md steps/implement.md steps/catchup.md steps/ci.md steps/cleanup.md steps/commit.md steps/push.md steps/pr.md steps/handoff.md steps/review.md steps/review-host.md steps/review-ci.md steps/resolve.md steps/demo.md steps/deploy.md -->
