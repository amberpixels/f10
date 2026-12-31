---
name: debug
description: "f10 debug skill - investigate a report (an error, a stack trace, log lines, a screenshot of a user complaint, a description, or a bug task) down to its cause in the code, reproducing it only when that is the cheapest proof; each confirmed bug gets a saved debug brief and the command that turns it into a task and a plan, and a report that holds no bug gets an answer. Use when the user says \"/f10:debug <report | task-id>\", pastes an error, a trace, logs or a screenshot of a complaint to chase, asks why something happened or did not, or says something broke (\"works on staging, not prod\")."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ExitPlanMode
argument-hint: "<error | trace | logs | screenshot | description | task-id>"
---

# f10 · debug

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `<report>`: an error, a stack trace, log lines, a screenshot or a complaint in plain words, run through the **debug** step.
  Each bug with a confirmed cause gets a debug brief, saved as a file, and the command that makes a task from it and plans it (the step's point 6).
  For an urgent bug with a small fix, a quicker flow the project declares may be suggested, and it runs only when the user picks it.
  An argument that reports nothing ("let's debug something") counts as none.
- `<task-id>`: a bug that already is a task, named by an id with the project's prefix.
  Any other first word, an error code such as `ERR-500` included, opens a report.
  The preamble reads it and prints its facts, and the brief is saved under its id.
  The plan and ship skills send a bug task here first, with themselves chained after (`/f10:debug <id> && /f10:plan <id>`).
  Text beside the id is steering: `no repro` skips the reproduction, and `with repro` runs it in full.
- No argument:
  - An error, a trace, logs or a screenshot already in this conversation: that is the report.
    Say in one line which one you took, then start.
  - Nothing in the conversation: ask for the report in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" debug`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the debug step.
   For a task id, the block above also holds the task and its facts.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **debug** step.

**Exit**
- Stop at the saved briefs and the command the step's point 6 names, unless that point runs it.
  A skill chained to the argument runs after a brief that names a bug, and never after a `not a bug` brief.
  A quicker flow the user picked ends where `/f10:ship` ends.
  Stop at debug's report when the report holds no bug, or when its cause stays unsettled.
- Next: `/f10:plan <id>` for a task, once its brief is saved.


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

=== steps/debug.md ===

# Step · debug - from a report to a confirmed cause

Input: a raw report, or a task id.
A raw report is an error, logs, a screenshot or a complaint.
A task is the same report in a tracker, and runs the same investigation.
The plan and ship skills send a bug task here before they plan it, and the preamble printed the task and its facts.
Output: a debug brief file per bug, and the command that goes on from it.
Its commands are in the procedure (`f10 workbook step:debug`), which the skill prints or names.

**This step investigates and never fixes.**
It finds the real cause and proves it exists, and the fix goes through plan and ship.
It makes no task and writes no plan, because other skills do that from the brief.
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
   - Not a bug (working as built, data, config, a third party) gets an answer with evidence.
     On a raw report it gets no brief and no task.
     On a task it gets a brief that says `not a bug`, because the brief is how the next run knows the task was looked at.
   - Unsettled: one `AskUserQuestion` for all of them (driven: one ask), naming the exact evidence that would settle each.
     Retry once with the answer.
     On a raw report, a likely cause gets an option to keep it as `unconfirmed`, and a problem still unsettled gets no brief.
     On a task, the brief is written anyway as `unconfirmed`, because the reviewer and the judge see the gap in the plan.

   One problem's outcome never holds back the others.
   On a raw report, a run with no brief and no answer ends `blocked`, with a note on what to collect, and a run with answers only ends `skipped`.
5. **The brief** is a file, `<storage root>/debug/<key>.md`, which the main agent writes with `Write`.
   `<key>` is the task id, or for a raw report a short kebab slug of the problem.
   On a task it is written for every outcome of point 4, because the file is the only proof that this step ran.
   The file opens with a header of `key: value` lines, one per line, because f10 parses it:

   ```
   task: FT-76
   reproduction: traced
   cause: internal/upload/retry.go:41
   confidence: confirmed
   ```

   - `task:` the task id, empty for a raw report.
   - `reproduction:` the outcome (**The outcome**, below), or `not a bug`.
   - `cause:` the root cause at `file:line`, left out when there is none.
   - `confidence:` `confirmed` or `likely`, left out for `not a bug`.

   The body follows under `## ` headings:
   - `## Report` - the report, in one line
   - `## Evidence` - what shows the bug, and what was tried
   - `## Root cause` - the cause, since when, and whom it affects
   - `## Test` - the test that fails before the fix, its code included, else a manual check
   - `## Attribution` - a raw report only: the commit that introduced the bug, the faulty lines and how they were found.
     It also holds the fault's pattern, and why its review did not see the lines when that is known (**Attribute**).
     The capture step records them once the task exists.

   A `not a bug` brief holds only `## Report` and `## Answer`, with the evidence for the answer.
6. **The next command.**
   This step ends by naming the command that goes on, because a skill has no return value.
   - **On a task with a skill chained after this one** (`/f10:debug <id> && /f10:plan <id>`): run the chained skill, as for any chain.
     After a `not a bug` brief, stop at the answer and run no chained skill, because the user decides whether the task is still worth planning.
   - **On a task with no chain**: end with `Next: /f10:plan <id>`.
   - **On a raw report**: each brief gets the line `/f10:capture <the brief's path> && /f10:plan`.
     Capture makes the task from the brief, and plan then plans it.
     Run the lines one after the other with the Skill tool, and in a run that may not use it, print them.
   - **A quicker flow.** For a bug that hurts users now with a one-place fix, offer a quicker flow the project declares.
     Run it only when the user picks it, and never in a driven run.
     A planless flow skips the task and the plan, and a flow ending in `push` skips the PR.
     The option is `/f10:ship <name>: <the brief's path>`, saying what it skips (`f10 flow <name>`).

## The outcome

- `full` - a run reproduced it
- `obvious` - a failing test is the reproduction
- `traced` - other evidence confirmed it
- `trusted` - the task's own investigation, taken as written
- `skipped (costly)` or `skipped (no repro)` - point 2
- `unconfirmed` - the brief says what was tried

## Attribute

On a task, every outcome but `not a bug` records the commit that introduced the bug, as the procedure says, once the brief is on disk.
The commit is the `git bisect` result when one ran, else `git blame` on the root-cause lines at the base, which is only a lead until its diff is read.
A fault no diff review could see adds `--class out-of-reach`.
With no cause or no commit, drop `--commit` and `--lines`.

A known cause also records the fault's pattern, with or without a commit, so the same kind of miss can be counted later.
The words are those of Orthogonal Defect Classification.

`--type` says what was wrong:
- `assignment` - a value set wrongly or never
- `checking` - a missing or wrong condition
- `algorithm` - wrong logic, fixed with no design change
- `function` - the fix needs a design change
- `timing` - a shared resource not serialized
- `interface` - a wrong exchange between modules or functions
- `relationship` - a wrong association between data structures or procedures

`--qualifier` says how:
- `missing` - code that should be there is not
- `incorrect` - it is there and wrong
- `extraneous` - it should not be there

`--trigger` says what would have exposed the fault.
A fault a review could have seen takes a review trigger, and an `out-of-reach` one takes a test trigger.

Review triggers:
- `design-conformance` - comparing the code with its spec
- `logic-flow` - following the logic or the data
- `backward-compatibility` - knowing how earlier versions behaved
- `lateral-compatibility` - knowing the systems it talks to
- `concurrency` - thinking about shared resources and locks
- `internal-document` - wrong comments or internal docs
- `language-dependency` - knowing a detail of the language
- `side-effect` - behavior outside the code under review
- `rare-situation` - an unusual configuration or use

Unit test triggers:
- `simple-path` - a test of one branch
- `complex-path` - a test of a combination of branches

Function test triggers:
- `test-coverage` - a plain call of one function
- `test-variation` - invalid, extreme or boundary inputs
- `test-sequencing` - calls in a particular order
- `test-interaction` - two bodies of code working together

System test triggers:
- `workload-stress` - running at or near a resource limit
- `recovery-exception` - a handler or recovery path running
- `startup-restart` - starting, or restarting after a failure
- `hardware-configuration` - a particular hardware setup
- `software-configuration` - a particular software setup

`--question` is one line, the question a reviewer would have had to ask to catch the fault.

When the origin's review may never have seen the lines, also pass `--unreviewed` with your reading of why.
f10 works the reason out from the origin's review rounds, its flow and git, and uses yours only where they cannot tell.

`--unreviewed` says why:
- `no-review-step` - the task's flow had no review entry
- `changed-after-review` - the lines changed after the reviewed commit, in a review fix, a catch-up with the base or a later commit
- `review-not-run` - the flow had a review entry, and the review never ran
- `no-flow` - the task was done by hand, outside a flow

A failure here is one line in the report, never a stop.
f10 writes a printed task into the brief's header as `regression of: <the line>`, and the plan's `Regression of:` header comes from there.
A raw report has no task id yet, so its brief's `## Attribution` section holds the same facts, and capture records them.

Overlay: a `--- overlay: debug.md ---` section, printed apart from this text, extends this step and wins where the two differ.
