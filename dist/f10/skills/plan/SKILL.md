---
name: plan
description: "f10 plan skill - produce a senior-architect implementation plan for a task: fetches or creates the task, investigates the code, writes a plan sized to the task (small, normal or large), then stops before implementing. Use when the user says \"/f10:plan [<task-id | description>]\"."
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
  Otherwise run the **fetch**, **investigate** and **plan** steps.
  Under `stale_after`, investigate judges an old task first and may end the run blocked before any plan.
  `anyway` in the steering skips that judge.
- `<description>`: free text, which the **capture** step makes a task.
  Then run **fetch**, **investigate** and **plan**.
- No argument (an argument that names no task, like "let's plan something", counts as none):
  - A task already in this conversation (e.g. the user just fetched and discussed it): the task and the design agreed in chat are settled.
    Skip `capture` and the **investigate** step's reading.
    Go to the **plan** step with at most a few targeted reads of the code you'll mirror or touch.
    The **investigate** step's points 1 and 2 still run for the kind: settle it, and for a bug confirm the cause or ask.
  - No task in the conversation, and `f10 task current` prints an id (the branch's task): run it as a `<task-id>`.
    Say in one line which task you took and where from.
  - `f10 task current` exits non-zero: ask for a task in one line and wait.
- Extra text beside a task id is steering for the run.
  For a bug, `no repro` skips the reproduction and `with repro` runs it in full.
  `as a feature` plans the task as a feature, with no debug pass (`steps/debug.md`).

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" plan`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes every step a plan run can reach.
   The block above also holds the forward check and the task.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the steps in the order the Arguments item gives.

**Exit**
- Stop at the saved plan, unless the argument chains a skill: then run it.
- Next: `/f10:ship <id>`.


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

=== steps/judge.md ===

# Step · judge - a verdict on an idea, task, plan or PR

Role: a **senior architect, thinking as the CTO**, with the burden of proof on the idea.
Input: a raw idea, a task, a saved plan, or a diff.
Output: a verdict in chat with the argument under it, and the **verdict file** (point 8). A change judge in a ship run also builds a yellow verdict's changes, and after `pr` pushes them and leaves a status and a comment on the PR.
Context: `project.md → Guardrails` and the project's CLAUDE.md, for every subject. After `pr`, the change judge also reads `project.md → Hosting & PR`.
Its commands are in the procedure (`f10 workbook step:judge`), which the skill prints or names.

**The judge writes only its verdict file.**
The one exception is a change judge in a ship run (a `judge` entry after `implement`), under the ship skill's authorization.
Its route writes code and commits, and after `pr` it also pushes and leaves traces on the PR.
A standalone `/f10:judge` never writes any of those, even when its subject is a PR.

Name a bug only where it changes the verdict.
**Proceed** is a full outcome.
However, never agree because agreeing is cheaper.

1. **Gather the subject.**
   How you read it depends on what you were given:
   - Free text: take it as written.
   - A task id: the task, plus its plan if it has one.
   - A PR number, a PR url or the current branch: the diff and the PR's comments.
     A branch with no PR is read against its base.
     Also read the task that the view's `task:` line names, and its plan.
   - A sha, a range or "the last N commits": `git show <sha>` or `git diff <range>`, plus the task and plan that the commit messages or the branch point to.
     Count the commits with `git log --oneline`, because `HEAD~N` skips the commits that came in through merged branches.
   - No argument: the subject this conversation is about.
     Say in one line which subject you took before you judge it.

   When the subject includes a plan, read its `## Consequences` as costs the plan **claims** are acceptable.
   You decide whether each one is, in point 5, because writing a cost down never clears it.
   A harm in an area that `project.md → Guardrails` or the project's CLAUDE.md marks as high-risk is a defect, whether the plan names it or not.
   The project names such areas in its own words: data correctness, a value other code reads, money or security, for example.
   A yellow verdict may fold in a change that removes the harm.
   A change that only names, rewords or documents the harm does not count, because the same harm would ship.
   So with no change that removes it, the verdict is at best **rethink**.
   A cost you judge harmless, such as a slower build, is not such a harm.
   A cost the section leaves out is a defect where it changes the verdict.
   So is `## Consequences - none` on a design with an evident cost.
   A plan saved before the section existed has none, so read its costs from its stages and never count the missing section against it.
   A `Size: small` plan has one stage and `- none` sections by design, so those are its shape, not omissions.
   If a small plan hides a real decision, it is sized wrong.
   Resizing it to normal is then a change the verdict names, whatever its color.
2. **Restate the problem, then find it in the code**, with a few targeted `Read` and `Grep` calls sent in one message.
   If the stated problem and the real one differ, build the judgment on the real one.
   On a plan or a change, read the history of the files the plan's stages name or the diff touches, in the same message.
   An idea or a bare task names no files yet, so it reads none.
3. **Symptom or cause.**
   If the subject treats a symptom, name where the cause lives and what fixing it takes.
   A bug's plan names its root cause under `## Reproduction`.
   A fix that lands away from that cause treats a symptom.

   **Premise.** Check in the code each claim the subject rests on, the way point 2 finds the problem.
   Such claims read like "X is slow", "Y is unused" or "a job already handles Z".
   A claim the code contradicts is a defect.
   A performance or cost claim with no measurement caps the verdict at **rethink** when the plan acts on it before measuring.
   The smallest thing that changes such a verdict is the measurement.
   A plan whose first stage measures, and whose later stages depend on the result, is not capped, because it no longer acts on the claim.
4. **What already exists**: look in the codebase, in the dependencies and in the open tracker tasks.
5. **The longer-lived shape**: if there is a design you would build instead, name that one design, grounded in what you read.
   Weigh its cost now against the cost of reaching it later.
   A quick hack counts as a hack only if a better shape is reachable now.
   Weigh the history from point 2 under the same rules, as evidence about these files rather than a rule of its own:
   - Two or more regressions in the window, on these files or shipped by the tasks that touched them, make a regression hotspot.
     A hotspot is a cost the subject must address, or the verdict names it.
   - A subject that takes an option a decision rejected, with no reason given, is at best **proceed with changes**.
   - A plan's `## History` section says what the plan did with each fact, so judge the reasons it gives, not only whether the section exists.

   Weigh the subject against `project.md → Guardrails` and the risk areas the project's CLAUDE.md marks.
   A subject that crosses one, with no reason you accept, is at best **rethink**.
6. **For code: keep, reshape or discard**, and say which parts.
7. **Verdict.** Choose one of four, each with its color:
   - **proceed** (green) - the problem is real and the shape is right.
     Build it as it stands.
   - **proceed with changes** (yellow) - the shape is right, and the named changes fold in.
   - **rethink** (orange) - the problem is real, but this shape is wrong.
     For existing code, this is the refactor verdict.
   - **stop** (red) - do not build it, because it is not real, it is already solved, or it is not worth the cost.

   Open the reply with the verdict's **banner**, a block tagged `diff`.
   Line two of the banner is the reason, under 80 characters.
   Use no emoji.
   `(!)` marks yellow and `(?)` marks orange:

   ```diff
   + ▌ PROCEED
   + ▌ <the reason, one line>
   ```
   ```diff
   + ▌ PROCEED WITH CHANGES (!)
   + ▌ <the reason, one line - what folds in>
   ```
   ```diff
   - ▌ RETHINK (?)
   - ▌ <the reason, one line - where the real problem lives>
   ```
   ```diff
   - ▌ STOP
   - ▌ <the reason, one line - what already solves it, or what it costs>
   ```

   Under the banner, write only what is wrong.
   Points 2 to 6 are the investigation, not the reply.
   What holds gets one sentence at most.
   Never recap the problem, list what to keep, or show the evidence that it checks out.
   - **Green**: one or two sentences on why it holds.
   - **Yellow**: one sentence on what holds, then a numbered list with one item per change.
     Each item gives the defect in bold (what is wrong and where, with `file:line` when there is one), then the fix in one or two lines.
   - **Orange** and **red**: a short paragraph or two on what is wrong with the shape, or why not to build it, and where the real problem lives.

   Close with the smallest thing that would change the verdict, in one line.
   In later replies, show the banner again only when the verdict changes.
8. **Write the verdict file** on every run, whatever the verdict, at the path the procedure prints.
   Its directory is the task id when the subject resolves to one (point 1), else a short kebab slug of the subject.
   The main agent writes the file, on a `--blind` run too.
   A spawned blind judge skips this point.

   The file opens with a header of `key: value` lines, one per line and in this order, because a hook parses it:

   ```
   task: FT-76
   subject: plan FT-76
   verdict: proceed with changes
   reason: <the banner's line two, verbatim>
   run: ship before pr
   blind: yes
   decision: folded
   ```

   - `task:` the task id, empty for an idea.
   - `subject:` the kind of subject and its reference: `idea <one line>`, `task <id>`, `plan <id>`, `pr <number or url>`, `branch <name>`, `range <a>..<b>` or `commit <sha>`.
   - `verdict:` exactly one of `proceed`, `proceed with changes`, `rethink` or `stop`, in lowercase.
     Anything else is recorded as a parse error.
   - `run:` `standalone`, `before plan`, `ship before pr` or `ship after pr`.
   - `blind:` `yes` on a `--blind` run, omitted otherwise.
   - `decision:` what a ship run did with the verdict, in the words the routes below give, because `f10 status` shows it beside the verdict.
     A standalone run omits it.
     The words are:
     - `continue`
     - `folded`, which means folded into the plan for `implement` to build
     - `built`, which means a change judge built the changes
     - `refactor as agreed`
     - `asked`
     - `block`
     - `stop`
     - `overridden`, which the stale step writes

   Two sections follow the header.
   `## Changes`, on a yellow verdict, has one line per change, numbered as in the reply.
   Each line opens with `<n>. ` at its start, because `f10 status` counts those lines as the changes a `built` decision built.
   In a ship run it lists only the changes the run takes, so a change the user declined at the gaps question is left out.
   `## Argument` holds the reply under the banner, and nothing parses it.
   It cites the history from point 2, by the ids its lines printed, only when the history changed the verdict.

   Write the file once the verdict is final for this run.
   A standalone run writes it after the reply, and a ship run writes it once the route is chosen.
   If the verdict changes later in the same discussion, rewrite the same file.
   The file stays under the storage root.
   Never name it or its path in a commit, a PR comment, a status or tracker text.

   With a task id, the verdict also goes to lore.
   Its `--judged` is `task` when the subject is `task <id>`, `plan` when it is `plan <id>`, and `change` otherwise.
   An idea writes no lore entry.

**Blind** (`--blind`) is for judging work this session produced, because a judge in the context that wrote the work grades its own reasoning.
Ship's plan judge always runs this way (**In a ship flow**, below).
Gather the subject as point 1 says.
Then spawn **one fresh `general-purpose` agent**.
Never use `fork`, because a fork inherits the whole conversation.
Give the agent the subject verbatim and the checkout root.
Its instruction is to Read the brief `${CLAUDE_PLUGIN_ROOT}/subagents/judge.md` whole and follow it.
The brief carries the conventions and this step, and has the agent follow this step except point 8.
The agent writes no file, routes nothing and spawns no judge of its own.
It returns the verdict with its argument.
The Agent tool call carries the `model` and `effort` that the `Agent tool:` part of the load's `judge` profile line names, and neither when the line has none.
Relay the agent's verdict unchanged.
You may dispute it in one line.
The agent writes nothing, so you write the verdict file, with `blind: yes` and your dispute, if any, under `## Argument`.

**Discussion** follows a yellow or orange verdict.
Open with the shape you would build and the objection you expect to it.
Keep "don't change it" a live option, with its own cost.
Offer at least one shape the author did not.
Close each turn with what is now settled and the one question still open.

**Before planning**: the stale step runs this step on a task older than the frontmatter's `stale_after`, with the subject `task <id>`.
The question is whether the task, as written, is still worth doing against today's code.
It may be already solved or overtaken by another task, or its premise may be gone.
Only **proceed** lets the run go on.
Every other verdict stops the run blocked, and the stale step routes it, because there is no plan yet to fold changes into.
The verdict file says `run: before plan`, and `decision: continue` or `decision: block`.

**In a ship flow**, the verdict routes the run, and no verdict is a failure.
A `judge` entry is one of two judges, depending on its position in the flow:

- Before `implement`, it is the **plan judge**.
  Its subject is `plan <id>`, and it routes as **Before `pr`** says below.
  It runs blind (**Blind**, above) at every plan size, because the session that wrote the plan holds its justifications.
  A small plan can hide the same costs as a large one.
  The main agent writes the verdict file with `blind: yes`, then folds or asks as the routes say.
  A yellow verdict's changes fold into the plan file in place, and no code is written.
- After `implement`, it is the **change judge**.
  It runs inline, because it builds a yellow verdict's changes itself.
  Its route depends on whether a `pr` entry ran earlier in the same run, never on whether the branch happens to have a PR.

When the tree is clean, the change judge judges the branch after the catchup guard (`steps/catchup.md` → **As a guard**), so its verdict is on code that merges with the base.
The tree is always clean right after a `pr` entry.
With uncommitted work in the tree, the guard is skipped, and the verdict is on the old base.

**Before `pr`** (`plan → judge → implement`, `implement → judge → pr`):

- **proceed** - continue (`decision: continue`).
  The verdict is one line in the report.
- **stop** - end **blocked** (`decision: block`), with a note of the reason and the smallest thing that would change the verdict.
  Then print the verdict as the report, naming any durable work, such as commits or an open PR.
- **rethink** or **proceed with changes** - discuss it (**Discussion**, above).
  Then turn each change or objection into a gap, all in one `AskUserQuestion` (`steps/plan.md` → Gaps), with the judge's answer first and **block the run** as a real option.
  On **continue**, the ship skill folds the answers into the plan file (stages, Consequences and Gaps).
  Then the two judges differ:
  - The plan judge runs the next step, and `implement` builds the revised plan (`decision: folded`).
  - The change judge builds the changes first, through **Building the changes** below, and then runs the next step (`decision: built`).
    An agreed rethink's refactor is built the same way (`decision: refactor as agreed`).
  On **block**, end as **stop** does, with this verdict in the note (`decision: block`).

**Driven** before `pr` (`modes/driven.md`):

- **proceed** continues.
- **proceed with changes** continues without asking.
  The ship skill folds the changes in, the change judge builds them (**Building the changes**), and the report gives the verdict and the changes one line each.
  `decision:` is `folded` for the plan judge and `built` for the change judge.
- **rethink** becomes one ask: the objections numbered, the judge's answer first, and **block the run** among the options.
  The file says `decision: asked`, and the run ends blocked.
  The answer rewrites the `decision:` line, and a change judge told to go on builds the agreed refactor before the next step.
- **stop** ends blocked.

**Building the changes** is how a change judge turns a yellow verdict, or an agreed rethink's refactor, into code.
It works the same before or after `pr`:

1. The ship skill folds the changes into the plan file, as for the plan judge.
   A planless flow has no plan file, so the changes fold into its inline plan, and no plan file is created for them.
2. Make the changes in the project's house style, following its CLAUDE.md rules and the `project.md` guardrails.
3. Run verify.
   Red verify fails the step (`conventions/core.md`).
   The changes stay uncommitted, and nothing is posted.
4. Commit only when the tree was clean before point 2.
   The tree is clean then because an earlier entry (`commit`, `push`, `pr`) already committed implement's work.
   Commit with `f10 commit --step judge`.
   With `traces: on`, the commit body names each change in plain words for a reader of the PR.
   When the tree held implement's uncommitted work, leave the changes in the tree, because a commit would sweep that work into a judge commit.
   The next committing entry then carries both, and a flow with none leaves them uncommitted, as implement would.

Before `pr` the route ends there: it pushes nothing, sets no status and posts no comment.

**After `pr`** (`implement → pr → review:local → judge → pr`): the code is on an open PR, so every verdict ends on the PR.
Each route leaves a **trace** there, which **The trace** below describes: a status, a comment and the state block.
First read the PR.
The step fails (`conventions/core.md`) if the read prints `no open PR`, because the PR was closed or merged since `pr` ran, or `no PR read`.

- **Green, proceed** - leave the trace and continue (`decision: continue`).
  The verdict is one line in the report.
- **Yellow, proceed with changes** - the named changes are the work:
  1. Build them (**Building the changes**, above).
     The tree is always clean after `pr`, so the changes are committed.
  2. Push to the PR's branch, never forcing.
  3. Leave the trace on the pushed commit and continue (`decision: built`).

  There is no second review round.
- **Orange, rethink** - discuss it (**Discussion**, above).
  Once the shape is settled, ask one `AskUserQuestion` with two options, **refactor as agreed** and **stop**.
  List **refactor as agreed** first when the judge believes the agreed refactor is reachable.
  **Refactor as agreed** runs the yellow route with the agreed refactor as its changes, and its comment names the reconsidered design (`decision: refactor as agreed`).
  **Stop** runs the red route.
  If the discussion clears the design, the judge changes its verdict to green and shows a new banner.
- **Red, stop** - leave the "do not merge" trace, then end as **stop** does before `pr` (`decision: stop`).
  The PR stays open.
  Never close it, convert it to a draft or label it.
  The report names the PR as durable work.

**Driven** after `pr`:

- **Green** and **yellow** continue without asking.
- **Orange** becomes one ask: the objections numbered, **refactor as agreed** first, and **stop** among the options.
  The file says `decision: asked`, and the run ends blocked.
  The answer resumes the run at `judge`.
  **Refactor as agreed** runs the yellow route, and **stop** runs the red route.

**The trace** is what the judge leaves on the PR after `pr`.
It is left when the frontmatter says `traces: on` and the branch has an open PR or MR.
With `traces: off`, every route still runs, but the judge sets no status, posts no comment and writes no state block.

- **Status**: a commit status named `judge` on the PR's head, set after this step's push, and on the pushed commit after a yellow push.
  The state and the text depend on the verdict:
  - green: `success`, with the reason.
  - yellow: `success`, with `proceed with changes: <n> changes`.
  - red: `failure`, with `do not merge: <the reason>`, cut to fit.

  A driven orange ask sets `failure` with `rethink: waiting on a decision` before the run ends blocked.
  The status for the color the verdict settles on replaces it.
- **Comment**: its text goes on stdin.
  Never post one while an orange ask waits.
  - green: one line, the verdict and its reason.
  - yellow: the verdict and its reason, a line per change, and the commit's short sha.
  - red: "Do not merge", the reason, and the smallest thing that would change the verdict.
- **State block**: written after the status.
  A driven orange ask passes `--asks 1` along with its `failure` status.
  When the judge resumes on the answer, it passes `--asks 0` before it sets the settled color's status.
  A non-zero exit makes the step `partial`, never a failed step.

The status and the comment both read as the user's own, under the core's stealth rule.
A failed post makes the step `partial` (`conventions/core.md`).
A retry is safe, because `f10 pr comment` and `f10 pr status` never post the same thing twice.

**On failure:** the step fails on an unknown task id or a PR it cannot read (`conventions/core.md`).
A verdict file that cannot be written is a failure too.
The verdict stays in chat, and the report carries the file's content and its path.
After `pr`, the step also fails when the PR was closed or merged since `pr` ran, on red verify, on a failed post (above), and on a rejected push.
A rejected push stops the step with the commit left local, badge `partial` on `judge`, and nothing posted.
Never force-push to clear it.
A **stop** verdict is a success, not a failure.

Overlay: a `--- overlay: judge.md ---` section, printed apart from this text, extends this step and wins where the two differ.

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
   - **Regression of** follows for a bug whose attribution named the task that introduced it (`steps/debug.md` → Attribute).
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
   - **Size** comes last.
     It holds the plan's size and the reason in a clause, such as `Size: small - one cause at <file:line>, one area`.
     How to choose the size comes after the full plan shape, below.

   A bug, a refactor and a spike each open with a section of their own, after the header lines and before the stages:
   - **bug** - `## Reproduction` opens with the debug pass's outcome.
     That line is one of `Reproduction: full`, `obvious`, `unconfirmed`, `traced`, `trusted`, `skipped (costly)` or `skipped (no repro)` (`steps/debug.md` → The outcome).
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
     The history may change only one header line, the size.
     A `small` plan is raised to `normal` when its files' tasks needed a median of 2 review rounds or more, which means most of them needed a second round.
     If it stays `small`, its bullet says why this one differs.
   - **A plan that departs from a lesson or a decision records it as a decision of its own.**
     This lets whoever reads the file's lore later see the override and its reason.
     Its anchor is one of the `anchors` that `f10 history --json` lists for the entry, and its message names the entry's id.
   - **With nothing found**, the section is the one line `No history for these files.`, which the command prints.
     The section is never left out, so a reader can tell "checked, nothing" from "not checked".

   ```
   ## History
   - drive/drivetick.go: median 2 review rounds over FT-388, FT-402, FT-410. Size raised to normal; stage 3 adds a resume-path test.
   - recurring finding: tests and docs in 4 of 5 (FT-371, FT-390, FT-395, FT-401). Stage 2 covers it.
   - decision 01M705ARP6 (FT-301) rejected an in-memory title cache, because hooks are separate processes. This plan reads task_refs instead.
   ```

   Then comes **`## Consequences`**, a few lines of prose in the sense of an architecture decision record (ADR).
   It says what the chosen design makes easier, what it makes harder, the constraint the design now depends on, and what to revisit under which condition.
   For a bug, it also names the related failures this fix leaves uncovered, if there are any.
   When no trade-off is worth naming, write `## Consequences - none`.

   The last section is **`## Gaps`**, in the shape **Gaps** below gives, or `## Gaps - none`.
   The hand-off (point 4) offers to fill the open gaps.

   Each of these sections holds something different.
   The stage tradeoffs weigh the alternatives.
   History records what the files' past changed in the plan.
   Consequences records what the chosen alternative costs.
   Gaps holds what is still undecided.
   Rollout and monitoring stay out of the plan (**Altitude**, below).

   **Size the plan** by how much design the implementer still has to do, the same way capture sizes a task body.
   Most plans are normal, which means the full shape above.

   A plan is small when the work is already decided, which means all of these are true:
   - You know where the change goes.
     For a feature, the task says so.
     For a bug or a refactor, the task's _Root cause_, this run's debug brief, or a single `file:line` from the investigation brief names it.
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

   Once the plan is saved, its size changes only when a judge's change is folded into it.
   That change rewrites the `Size:` line and adds the sections a normal plan has.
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
   A bundle uses its lead's id, and a plan with no task id uses a short kebab slug.
   With in-repo storage under stealth, keep `.f10/` listed in the exclude file that `git rev-parse --git-path info/exclude` names.
   With **out-of-tree storage** (`~/.f10/<project>/`), write **nothing** inside the project directory.
   - **A `Write` error is a real failure**, never a sign that the file is "already written".
   - **In plan mode or read-only mode, never stop silently.**
     Call `ExitPlanMode` to present the plan and get the go-ahead, or ask the user to leave plan mode with shift+tab.
     Then write the file.
   - **The intent** a plan with a task id records in lore is two to four sentences on what the change does and why.
     It is written for someone reading it beside the code later.
     It gives the domain reason, with no plan, stage or f10 vocabulary.
     A spike's intent states the question and what its answer decides.
     A plan with no task id writes no intent.
     A replan is a run that archived a plan, and it supersedes the standing intent.
     A follow-up PR's plan is not a replan, because `f10 finish` archived the first PR's plan, so it writes a fresh intent into its own change.
     A judge revising the plan file in place is not a replan.
4. **Hand off.**
   Confirm the file exists and present the plan.
   In the report, name the size and its reason in one line.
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
