---
name: plan
description: "f10 plan skill - produce a senior-architect implementation plan for a task: reads or creates the task, investigates the code, writes a plan sized to the task (small, normal or large), then stops before implementing. Use when the user says \"/f10:plan [<task-id | description>]\"."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ExitPlanMode
argument-hint: "[<task-id | free-text description>]"
---

# f10 · plan

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `<task-id>`, such as `ABC-1234`, `#123` or a url.
  A bundle joins ids with `+` (`ABC-1+ABC-2`), and its plan goes in the lead's file.
  When some members already have plans of their own, the preamble prints an `f10 plans (bundle)` section, and the plan step's **Bundle** rule says how to plan the members it names.
  The preamble runs the forward check (`modes/forward.md`): when it forwarded the task, print its report and stop.
  Otherwise it reads the task and prints its facts.
  They are the lead and its riders, the base task, the kind, and whether the task is ready to plan.
  A task that is **not ready** gets one command in place of everything else: run it with the Skill tool, and follow nothing else here.
  An old task goes to the judge first under `stale_after`, and a bug with no debug brief goes to debug first, and each command ends with this skill again.
  `anyway` in the steering plans an old task with no judge.
  A ready task runs the **investigate** and **plan** steps.
- `<description>`: free text, which the preamble keeps as a **transient task**.
  That is a task on this machine only, with an id such as `FT-T12`, which the tracker never hears of.
  The preamble reads it as it would read a `<task-id>`, so the run goes on as for one.
  The plan file, its verdicts and its lore are keyed by that id.
  If the text describes no task ("let's plan something"), close the transient with `f10 task update <id> --status closed`, then run as with no argument.
  `/f10:capture <id>` later puts it on the tracker, and so does the first ship or start that needs a branch.
- No argument (an argument that names no task, like "let's plan something", counts as none):
  - A task already in this conversation (e.g. the user just fetched and discussed it): the task and the design agreed in chat are settled.
    Skip the **investigate** step's reading.
    Go to the **plan** step with at most a few targeted reads of the code you'll mirror or touch.
    The **investigate** step's points 1 and 2 still run for the kind: settle it, and hand a bug with no debug brief to debug as point 2 says.
  - No task in the conversation, and `f10 task current` prints an id (the branch's task): run it as a `<task-id>`.
    Say in one line which task you took and where from.
    Then run `f10 preamble --facts plan -- <id>` as the next call and follow its text.
  - `f10 task current` exits non-zero: ask for a task in one line and wait.
- Extra text beside a task id is steering for the run.
  `as a bug`, `as a feature`, `as a refactor` or `as a spike` sets the kind, whatever the task's issue type or labels say.
  `as a feature` on a task labelled a bug plans it with no debug pass.
  `no repro` and `with repro` go to debug with the task.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" plan`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then come the steps a plan run follows.
   The block above also holds the forward check, the task and its facts.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the steps in the order the Arguments item gives.

**Exit**
- Stop at the saved plan, unless the argument chains a skill: then run it.
- Next: `/f10:ship <id>`.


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

=== steps/investigate.md ===

# Step · investigate - what a fetched task needs, before it is planned

Input: the task the preamble read, and the `task facts` it printed beside it.
The facts are the lead and its riders, the base task, the kind and any debug brief.
Output: the **investigation brief** the plan step designs from.
On a planless flow, it is the inline plan `/f10:ship` prints.
Its commands are in the procedure (`f10 workbook step:investigate`), which the skill prints or names.

It runs only when a plan will be written, so a run that reuses a saved plan skips it.

1. **Settle the kind**: `feature`, `bug`, `refactor` or `spike`.
   A kind the task facts state wins, because the steering, a debug brief, an issue type or a label gave it.
   Otherwise the description decides: an error, a trace or "used to work" is a bug, and "no behavior change" is a refactor.
   The brief then names the description as the source, so the user can overrule it.
   The description never makes a spike, because a spike skips the PR.
   A task that only asks a question stays a feature, and the brief says it reads like a spike.
   Otherwise it is a feature.
   A bundle has one kind, a bug when any member is one, and the areas of all its members.
2. **Investigate only the real unknowns.**
   What this conversation settled is ground truth, because the user agreed it here.
   A rewritten task opens with a callout headed `Original request (replaced by the text below)`.
   The text below the callout is the task, and it wins where the two differ, because the callout is only background.
   The task text is read in three parts:
   - The **problem** it states is trusted.
     A bug's reported behavior is the exception, and its debug brief checked it.
   - Its **factual claims** about the code or the system, such as "X is slow", "a job already reconciles Y" or "nothing reads Z", are checked in the code.
     A problem stated as such a claim ("saving is slow") is checked like any other claim.
     What stays trusted is the goal behind it, such as a faster save.
     Each one held, failed, or cannot be checked from the code.
     A performance or cost claim with no measurement in the task or the code is unmeasured.
   - Its **proposed solution** is one candidate design, weighed in point 4 like any other.
     The brief names the design it chose and why, so no default rests on "as the task scopes" alone.

   Read only what the design needs: the code you will touch or mirror, its callers and consumers, and its tests.
   The consumers include every reader of a value the change stops writing or writes differently.
   - **bug**: read the debug brief the task facts name, and check that its `file:line` still reads as it says.
     Then carry it into the plan: its reproduction and root cause, and its `regression of` line as the plan's `Regression of:` header.
     A bug with no brief was settled from the description, because the preamble sends a labelled one to debug before this step runs.
     Hand it to debug: run `/f10:debug <id> && <this skill as it was typed>` with the Skill tool, and follow nothing else here.
     The brief debug saves makes the kind a fact on the next run, so the task is handed over once.
     Under `debug: off` there is no hand-over: trace the root cause from the code, and say in the brief that the pass was off.
   - **refactor**: find the behavior that must not change, the tests that pin it, and where coverage is missing.
   - **spike**: state the question so an answer can be checked, the decision each answer feeds, and the cheapest experiment that answers it.
     A question that cannot be stated that way is a gap.
3. **Surface obstacles**: a task out of date against the code, conflicting or missing requirements, hidden coupling, data or migrations.
4. **Decide like a senior engineer.**
   Settle about 90% of the open questions from the code and its house style.
   A fork that changes scope or is hard to reverse becomes a **gap**, with the default you would proceed on.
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

=== steps/plan.md ===

# Step · plan - from investigation to an architect-grade plan

Role: a **senior software architect** in the project's stack, unless the investigation brief settled another base role, plus the conditional roles its areas trigger.
Input: the investigate step's brief.
Its commands are in the procedure (`f10 workbook step:plan`), which the skill prints or names.

1. **Design a conventional solution.**
   Reuse the abstractions the code already has.
   A claim the brief marked unmeasured is measured by a stage before any stage acts on it, and the later stages say what each result changes.
   Follow the project's CLAUDE.md and the guardrails `project.md` declares.
   For example, when the project names a canonical UI component gallery, design with its components and never build a parallel set.
2. **Write a staged plan.**
   The plan opens with a few **header lines**, one fact each, in this order:
   - **Roles** comes first.
     It records the roles the plan was written under, which are the `Role:` line above with the conditional roles added, so that `/f10:ship` runs the later steps under the same roles.
     Usually the line is one flat list.
     When `project.md → Roles` replaces a base role or scopes a role to some steps, the line names the roles for each group of steps, each with its source, such as `Roles: all steps: senior marketing analyst (replaces base, report work) + senior Python developer (framework work)`.
   - **Kind** follows, but only for a `bug`, a `refactor` or a `spike` (`Kind: bug`).
     A plan with no Kind line is a feature.
   - **Areas** follows when the frontmatter declares `flow_by_area`.
     It lists the areas the investigation brief settled, in the words the map uses.
     `/f10:ship` picks the flow from it when it runs on the plan alone.
   - **Regression of** follows for a bug whose debug brief names the task that introduced it, in its `regression of:` line.
     It holds the line `f10 task regression` printed, such as `Regression of: FT-414 (missed, confirmed)`.
   - **Depends on** follows when the task has a base task.
     It has one when the steering names one (`f10 start --after`, or an order such as `B@A`) or the task body ends in an `After:` line.
     It holds the base task's id and the path of its plan.
     A join started under `--plan` names several bases, and the line holds each id with its plan's path.
     The plan designs against the base task's plan, or the base task itself when that plan is not written yet, never against this checkout.
     There is no fallback when the base task is absent.
   - **Bundle** follows when the plan covers several tasks (`Bundle: ABC-1+ABC-2`).
     The first task is the lead, and the others are its riders.
     A bundled plan also has a `## Riders` section, which lists each rider's acceptance criteria under the rider's id.
     The stages cover every task in the bundle.
     Members planned one by one instead keep a plan file each, with no `Bundle:` line, and `/f10:ship` then builds them all, lead first.
     When some members of a bundle already have plans of their own, the preamble prints an `f10 plans (bundle)` section.
     The plan step follows it, whether ship or the plan skill runs it:
     - It plans only the members that section names as unplanned, each into its own file `<storage root>/plans/<ID>.md`, with no `Bundle:` line.
     - It leaves every saved plan as it is, because those plans were reviewed one by one.
     - Each member's lore intent goes to `--change <that member's id>`, because the lead's intent belongs to the lead's work and is neither replaced nor superseded.
   - **Design** comes last.
     It says how much design is left for the implementer, as small, normal or large, with the reason in a clause, such as `Design: small - one cause at <file:line>, one area`.
     How to choose it comes after the full plan shape, below.
     How big the task is, is another question, which **The task's size** in point 3 answers.

   A bug, a refactor and a spike each open with a section of their own, after the header lines and before the stages:
   - **bug** - `## Reproduction` opens with the debug pass's outcome.
     That line is one of `Reproduction: full`, `obvious`, `unconfirmed`, `traced`, `trusted`, `skipped (costly)` or `skipped (no repro)`, taken from the debug brief's `reproduction:` line.
     With debug off, it is `Reproduction: not run (debug off)`.
     Then it holds the steps or input, and the expected behavior against the actual one, or, with no run, the evidence that shows the bug.
     It also names the root cause at `file:line` and the test that will fail before the fix.
     An `unconfirmed` or `skipped` one also says what was tried, so the reviewer and the judge see what is unproven.
     The first stage writes that test.
     Sometimes no automated test can reproduce the bug, as with a race, a third-party outage or UI timing.
     In that case the section says so and names a manual check instead.
   - **refactor** - `## Invariant` holds the behavior that stays the same and the tests that prove it.
     When coverage is missing, the first stage writes characterization tests, which pass before any change is made.
     An existing assertion that must change is a behavior change, so the plan names it and says why.
     Without that, the work is not a refactor.
   - **spike** - `## Question` holds the question, the decision its answer feeds, and the evidence that counts as an answer.
     A spike's stages are experiments, not features to build, and each one names the evidence it produces.
     A spike's Consequences section states what the likely recommendation would commit the project to.

   Then come the ordered **stages**.
   Each stage names the critical files it touches, any data or migration work, and the tests to add or adjust.
   The stages also weigh the main tradeoffs and the alternatives.

   Then comes **`## History`**, because the files a plan touches often have a record that should change the approach.
   Write the plan in two passes: draft the stages, which names the files, then revise the draft against their history.
   - **Each bullet says what the plan did with one fact**, `kept as is, because ...` included, and cites the ids the line printed.
     A plan that ignores a recurring finding, or contradicts a decision, says why in that bullet.
   - **The history is evidence for the design, not a rule over it.**
     The history may change only one header line, `Design:`.
     A `small` plan is raised to `normal` when its files' tasks needed a median of 2 review rounds or more, which means most of them needed a second round.
     If it stays `small`, its bullet says why this one differs.
   - **A plan that departs from a lesson or a decision records it as a decision of its own.**
     This lets whoever reads the file's lore later see the override and its reason.
     Its anchor is one of the `anchors` that `f10 history --json` lists for the entry, and its message names the entry's id.
   - **With nothing found**, the section is the one line `No history for these files.`, which the command prints.
     The section is never left out, so a reader can tell "checked, nothing" from "not checked".

   ```
   ## History
   - drive/drivetick.go: median 2 review rounds over FT-388, FT-402, FT-410. Design raised to normal; stage 3 adds a resume-path test.
   - recurring finding: tests and docs in 4 of 5 (FT-371, FT-390, FT-395, FT-401). Stage 2 covers it.
   - decision 01M705ARP6 (FT-301) rejected an in-memory title cache, because hooks are separate processes. This plan reads task_refs instead.
   ```

   Then comes **`## Consequences`**, a few lines of prose in the sense of an architecture decision record (ADR).
   It says what the chosen design makes easier, what it makes harder, the constraint the design now depends on, and what to revisit under which condition.
   For a bug, it also names the related failures this fix leaves uncovered, if there are any.
   When no trade-off is worth naming, write `## Consequences - none`.

   The last section is **`## Gaps`**, in the shape **Gaps** below gives, or `## Gaps - none`.

   Each of these sections holds something different.
   History records what the files' past changed in the plan.
   Consequences records what the chosen alternative costs.
   Gaps holds what is still undecided.

   **Size the plan** by how much design the implementer still has to do, not by how big the task is.
   Most plans are normal, which means the full shape above.

   A plan is small when the work is already decided, which means all of these are true:
   - You know where the change goes.
     For a feature, the task says so.
     For a bug or a refactor, the task's _Root cause_, its debug brief, or a single `file:line` from the investigation brief names it.
   - It touches one area.
   - No other competent engineer would make a different call on it.
   - There are no gaps.
   - The plan rests on no task claim that the brief marked failed, unchecked or unmeasured.

   If you are unsure about any of them, the plan is normal.
   A spike is never small, because its `## Question` has to spell out the decision and the evidence.
   Neither is a refactor without test coverage, because writing the characterization tests is a stage of its own.

   A small plan keeps the header lines and cuts the rest down to a few parts.
   First comes the brief in a few lines, then one stage that names the change, its files and its test.
   Then come `## History`, `## Consequences - none` and `## Gaps - none`.
   For a bug, the `## Reproduction` section shrinks to the root cause at `file:line`, the expected behavior against the actual one, and the failing test.
   A refactor's `## Invariant` stays as written.

   A plan is large when it bundles tasks, cuts across the codebase, or has a boundary worth fencing off.
   It has the normal shape, with the stages arranged around that boundary.

   Once the plan is saved, its `Design:` line changes only when a judge's change is folded into it.
   That change rewrites the line and adds the sections a normal plan has.
   A decision the implementer meets while building goes in the implement step's hand-off, as it does for any plan, and does not resize the plan.

   **Altitude: write as a senior engineer who knows this codebase, not as a code generator.**
   - **Prose, no code.**
     Name the file, type and function, and say *what* changes and *why*.
     Use a signature or a one-line pseudocode sketch at most, and only when words leave the intent unclear.
   - **No effort estimates.**
   - **No process boilerplate**, such as deployment checklists, rollout or monitoring sections, or speculative feature flags.
     Include it only when the task calls for it, and then in one line.
   - **A handful of stages.**
     A small plan has one.
     When a plan reaches eight, collapse them.
     The tradeoffs are real ones, not filler risk tables.
3. **Save the plan.**
   The plan file is this step's deliverable, at the path the procedure prints, because `/f10:ship` reads that exact path.
   Its name is the exact tracker id, uppercased, as in `ABC-2049.md`.
   A bundle uses its lead's id, and a transient task's plan uses its transient id, as in `ABC-T12.md`.
   With in-repo storage under stealth, keep `.f10/` listed in the exclude file that `git rev-parse --git-path info/exclude` names.
   With **out-of-tree storage** (`~/.f10/<project>/`), write **nothing** inside the project directory.
   - **A `Write` error is a real failure**, never a sign that the file is "already written".
   - **In plan mode or read-only mode, never stop silently.**
     Call `ExitPlanMode` to present the plan and get the go-ahead, or ask the user to leave plan mode with shift+tab.
     Then write the file.
   - **The intent** every plan records in lore is two to four sentences on what the change does and why.
     It is written for someone reading it beside the code later.
     It gives the domain reason, with no plan, stage or f10 vocabulary.
     A spike's intent states the question and what its answer decides.
     A replan is a run that archived a plan, and it supersedes the standing intent.
     A follow-up PR's plan is not a replan, because `f10 finish` archived the first PR's plan, so it writes a fresh intent into its own change.
     A judge revising the plan file in place is not a replan.
   - **The task's size** is small, medium, large or very large, as the capture step defines the words.
     It says how big the task is, so a large task can have a small plan.
     Set it on a task that has none, which its status line shows by naming no size.
     Otherwise set it only when the code showed a different one, with the reason in a clause.
     The command keeps a size a person set, and says so.
     A bundle's members each have their own.
4. **Hand off.**
   Confirm the file exists and present the plan.
   In the report, name how much design is left and the reason in one line, and a task size you changed in another.
   Then offer to fill the open gaps (**Gaps**, below).

**On failure:** when the file cannot be written for any reason other than read-only mode, put the full plan in the message, with the path it was meant for.

## Gaps

A **gap** is a fork the user decides, because it changes scope or is hard to reverse.
Settle everything else yourself, which is about 90% of the questions.
A gap never blocks the work, because the plan ships on its defaults.
Filling gaps is optional at any stage.

The Gaps section is the plan file's last section, in prose with no code:

```
## Gaps - need your call
_The plan proceeds on the **default** for each open gap unless you answer otherwise._

1. **<short title>** - <the question, one line>.
   Why it matters: <one line>.
   Default: <what the plan does if you don't answer>. - **Open**
```

With no real forks, the section is `## Gaps - none`.

**Filling** is one `AskUserQuestion`, with a question per open gap, each with the default first and recommended.
Never ask one gap at a time across turns.
Offer it, and let the user decline, at these points:

- After `/f10:plan` saves the file, listing the open gaps by title.
- Before `/f10:ship` implements: fill now, or proceed on the defaults, which you name.
- Whenever the user asks.

A driven run never fills it: each gap stays on its default, and the report lists it.

**On answers**, mark each gap resolved in place and keep it in the file:

```
1. **<short title>** - ... Default: <...>. - **Resolved: <the answer>**
```

Fold each decision into the stages, and into Consequences where it changes a cost.
Then re-save the plan file.
If an answer changes a default the code already built on, say so, because that is a redesign pass, not a silent edit.

Overlay: a `--- overlay: plan.md ---` section, printed apart from this text, extends this step and wins where the two differ.
