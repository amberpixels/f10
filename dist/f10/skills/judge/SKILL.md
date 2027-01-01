---
name: judge
description: "f10 judge skill - a senior architect's verdict on an idea, a task, a plan or a PR: proceed (green), proceed with changes (yellow), rethink (orange), or stop (red). Use when the user says \"/f10:judge [<idea | task-id | PR>]\", asks to roast, sanity-check or challenge something, or doubts whether a change treats the cause or a symptom. Add --blind to judge in a fresh agent with no conversation context."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, WebSearch, WebFetch
argument-hint: "[<idea | task-id | PR | this branch>] [--blind]"
---

# f10 · judge

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `--blind`: strip it and follow the step's **Blind** paragraph.
- `<subject>`: an idea, task id, PR, branch, sha or range; the step's point 1 reads it.
  For `task <id>` or a bare task id, the preamble reads the task and prints its facts.
  A `before planning:` line there makes this the step's **Before planning** run.
  An argument that names no subject ("let's judge something") counts as none.
- No argument:
  - A subject in this conversation: judge that.
    Say in one line which subject you took, then start.
  - Nothing open, on a branch other than the default branch: that branch against its base, as `f10 pr base` prints it, when it has commits or uncommitted changes past it.
    No change yet: the task `f10 task current` prints, judged as `task <id>`.
    Say in one line which subject you took, then start.
  - Otherwise: ask for the subject in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" judge`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the judge step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **judge** step.

**Exit**
- Stay in the discussion until the user closes it, talking normally while they argue.
- A skill chained to the argument (`/f10:judge task <id> && /f10:plan <id>`) runs after a **proceed**, and only then.
  Any other verdict ends the run at its report, as the step's **Before planning** says.
- Next: `/f10:plan <id>` or `/f10:capture <id>` on the idea's transient id after **proceed** on a raw idea, `/f10:plan` after **rethink** on a task.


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

=== steps/judge.md ===

# Step · judge - a verdict on an idea, task, plan or PR

Role: a **senior architect, thinking as the CTO**, with the burden of proof on the idea.
Input: a raw idea, a task, a saved plan, or a diff.
Output: a verdict in chat with the argument under it, and the **verdict file** (point 8). A change judge in a ship run also builds a yellow verdict's changes. After `pr` it pushes them, corrects the PR's wording and leaves a status and a comment on the PR.
Context: `project.md → Guardrails` and the project's CLAUDE.md, for every subject. After `pr`, the change judge also reads `project.md → Hosting & PR`.
Its commands are in the procedure (`f10 workbook step:judge`), which the skill prints or names.

**The judge writes only its verdict file.**
The one exception is a change judge in a ship run (a `judge` entry after `implement`), under the ship skill's authorization.
Its route writes code and commits.
After `pr` it also pushes, corrects the PR's wording (**The PR's wording**) and leaves traces on the PR.
A standalone `/f10:judge` never writes any of those, even when its subject is a PR.

Name a bug only where it changes the verdict.
**Proceed** is a full outcome.
However, never agree because agreeing is cheaper.

1. **Gather the subject.**
   How you read it depends on what you were given:
   - Free text: an idea.
     Keep it as a transient task, a task on this machine only that the tracker never hears of: `f10 task create --transient` with the idea on stdin prints its id.
     The verdict file and the lore entry are then keyed by that id, and `/f10:capture <id>` later puts the idea on the tracker.
   - A task id: the task, plus its plan if it has one.
   - A PR number, a PR url or the current branch: the diff and the PR's comments.
     A branch with no PR is read against its base.
     Read the diff first and write one line of your own that titles it, before you read the PR's title and body (**The PR's wording**).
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
   A `Design: small` plan has one stage and `- none` sections by design, so those are its shape, not omissions.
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
   Some claims are about something outside this code: what a tool prints, what an API returns, what a library does with an input.
   Run the tool or read the installed source for each one that the design depends on, and cover the cases the plan leaves out, not only the one it names.
   A claim you could not check is named in the verdict.
   A performance or cost claim with no measurement caps the verdict at **rethink** when the plan acts on it before measuring.
   The smallest thing that changes such a verdict is the measurement.
   A plan whose first stage measures, and whose later stages depend on the result, is not capped, because it no longer acts on the claim.

   **The task's rules.** List each "must", "never", "only" and "done when" line of the task, and each constraint.
   For each one, look for the input or state in which this plan or change breaks it.
   A rule the subject breaks, or gives no way to keep, is a defect, and it is named before any other.

   **The whole.** For a change, list what the task asked, what the change delivers, what it adds and what is missing.
   Read them from the task, the plan, the diff and the change's `addition` entries (`docs/lore.md`).
   A part of the task that the change does not deliver, and that nothing names as left out, is a defect, named right after a broken rule.
   The task or the plan names a part as left out, in a stage, a gap, its Consequences or a rider under `Part of`.
   The PR's description does so only where there is no plan to read, because in a ship run the run that skipped the part also drafted it.
   The fix is to build the part: yellow when that folds in, and **rethink** when it does not.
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
   Its directory is the task id the subject resolves to (point 1), a transient one for an idea.
   A branch or a PR that names no task is the one case left with a short kebab slug of the subject.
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

   - `task:` the task id, an idea's transient one included, empty only for a slug.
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
     - `overridden`, which f10 writes for a stale task the user said to plan `anyway`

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

   A subject with a task id, an idea's transient one included, also writes its verdict to lore.
   Its `--judged` is `task` when the subject is `task <id>`, `plan` when it is `plan <id>`, and `change` otherwise.
   A subject keyed by a slug writes no lore entry.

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

**Before planning**: a task older than the frontmatter's `stale_after` is judged before it is planned, with the subject `task <id>`.
The plan and ship skills send such a task here first, and the task facts then carry a `before planning:` line.
The question is whether the task, as written, is still worth doing against today's code.
It may be already solved or overtaken by another task, or its premise may be gone.
The verdict file says `run: before plan`, and `decision: continue` or `decision: block`.

- **Proceed** lets the run go on: a skill chained after this one runs, and the report it ends with carries the verdict in one line.
- **Any other verdict**, yellow included, stops the run blocked with no ask, because there is no plan yet to fold changes into.
  That holds for a driven run too, and no chained skill runs.
  The note names the verdict file and the command that goes on anyway, which is the chained skill with `anyway` added to its argument (`/f10:plan <id> anyway`).
  Report the task's facts block with a `verdict` row, and stop.

The saved verdict is what lets the next run go on, so the task is judged once within `stale_after`.

**In a ship flow**, the verdict routes the run, and no verdict is a failure.
A `judge` entry is one of two judges, depending on its position in the flow:

- Before `implement`, it is the **plan judge**.
  Its subject is `plan <id>`, and it routes as **Before `pr`** says below.
  It runs blind (**Blind**, above) at every plan size, because the session that wrote the plan holds its justifications.
  A small plan can hide the same costs as a large one.
  The main agent writes the verdict file with `blind: yes`, then folds or asks as the routes say.
- After `implement`, it is the **change judge**.
  It runs inline, because it builds a yellow verdict's changes itself.
  Its route depends on whether a `pr` entry ran earlier in the same run, never on whether the branch happens to have a PR.

When the tree is clean, the change judge judges the branch after the catchup guard has brought the base in, so its verdict is on code that merges with the base.
With uncommitted work in the tree, the guard is skipped, and the verdict is on the old base.

**Before `pr`** (`plan → judge → implement`, `implement → judge → pr`):

- **proceed** - continue (`decision: continue`).
  The verdict is one line in the report.
- **stop** - end **blocked** (`decision: block`), with a note of the reason and the smallest thing that would change the verdict.
  Then print the verdict as the report, naming any durable work, such as commits or an open PR.
- **rethink** or **proceed with changes** - discuss it (**Discussion**, above).
  Then turn each change or objection into a gap, all in one `AskUserQuestion`, with the judge's answer first and **block the run** as a real option.
  On **continue**, the ship skill folds the answers into the plan file (stages, Consequences and Gaps).
  Then the two judges differ:
  - The plan judge runs the next step, and `implement` builds the revised plan (`decision: folded`).
    A folded change that adds behavior the task did not ask for is an addition (`docs/lore.md`), which the ship skill writes with `--origin judge` when it folds the change in.
  - The change judge builds the changes first, through **Building the changes** below, and then runs the next step (`decision: built`).
    An agreed rethink's refactor is built the same way (`decision: refactor as agreed`).
  On **block**, end as **stop** does, with this verdict in the note (`decision: block`).

**Driven** before `pr` (a run with `--driven`):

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
5. A change that adds behavior the task did not ask for is an addition (`docs/lore.md`), written with `--origin judge` once verify is green.
   A change that corrects how the task's own work is done is not one.

Before `pr` the route ends there: it pushes nothing, sets no status and posts no comment.

**After `pr`** (`implement → pr → review:local → judge → pr`): the code is on an open PR, so every verdict ends on the PR.
Each route leaves a **trace** there, which **The trace** below describes: a status, a comment and the state block.
First read the PR.
The step fails (`conventions/core.md`) if the read prints `no open PR`, because the PR was closed or merged since `pr` ran, or `no PR read`.

- **Green, proceed** - check the PR's wording (below), leave the trace and continue (`decision: continue`).
  The verdict is one line in the report.
- **Yellow, proceed with changes** - the named changes are the work:
  1. Build them (**Building the changes**, above).
     The tree is always clean after `pr`, so the changes are committed.
  2. Push to the PR's branch, never forcing.
  3. Check the PR's wording against the code as pushed.
  4. Leave the trace on the pushed commit and continue (`decision: built`).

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

**The PR's wording** is three texts that a judge whose subject has a PR compares with the change.
They are the PR's title, the description of the change in its body, and the change's intent in lore.
To keep from agreeing with the text in front of it, the judge writes its own one-line title from the diff before it reads the PR's (point 1).
A reader who hits another problem this change fixes should recognise that line.
It then compares its title and its list from **The whole** with the three texts.
A text is wrong when it says something the diff does not do.
It is too narrow when it names one symptom or place and the change reaches further, or leaves out something the change adds.
A description is not too narrow for leaving out an addition that the additions section lists.

Only a change judge in a ship run after `pr` corrects what it finds, and only on a PR whose `mine:` line says `yes`.
It runs with `traces: off` too.
With a skill as the PR adapter, it writes only the intent, and the report gives the title and description it would write.

- **The title** is written again with no id, because `f10 pr edit` adds it and keeps a marker's tag.
- **The description** is the body as `f10 pr view` prints it, with only the description's sentences changed.
  Every section under a heading, the closing keyword lines and the hidden state block stay as they are.
  The additions section is rendered from lore at each `pr` entry, so the judge never edits it, and the report names an addition it lacks.
- **The intent** is superseded, in two to four sentences in the domain's words.

A correction is not a change of the verdict: the color, `## Changes` and `decision:` stay.
`## Argument` holds the old title beside the new one, and the report and the PR comment each say in one line what was corrected.

Any other judge that finds such a text says so in one line under its argument, with the title it would give, and writes nothing.
The red route checks no wording.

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
  - with a corrected title or description: one more line saying which.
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
A rejected push stops the step with the commit left local, badge `partial` on `judge`, and nothing posted.
Never force-push to clear it.
A **stop** verdict is a success, not a failure.

Overlay: a `--- overlay: judge.md ---` section, printed apart from this text, extends this step and wins where the two differ.
