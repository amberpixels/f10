---
name: review
description: "f10 review skill - a blind local review of a change into a findings file, each finding with a failure scenario and a confidence mark; with host, the host's own code review shaped into that file; with pair, two blind reviewers at once, their findings joined into one file; with ci, reads in the remote review on the PR or MR; with since, runs /f10:audit over the work shipped since a ref. Use when the user says \"/f10:review <task-id | PR | this branch> [host | ci | pair]\" or \"/f10:review since [<ref>]\", asks for a code review of a branch or PR, wants bugs found before a PR is opened, wants the CI review's findings read in, or wants to check how recent tasks fit together (since hands that to /f10:audit). Pick it over the host's built-in code review when the findings should feed /f10:resolve, lore and the PR trace, or when the project's review categories, guardrails and lessons should apply. Settling the findings is /f10:resolve."
allowed-tools: Bash, Read, Write, Grep, Glob, Agent, AskUserQuestion, Skill
argument-hint: "<task-id | PR | this branch> [host | ci | pair] | since [<ref>]"
---

# f10 · review

`/f10:resolve` settles the findings; `/f10:judge` is the verdict on the shape.
Running `/f10:review ci` authorizes the `f10 review ack` and `f10 review trigger` the remote review makes.

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `ci`: strip it and run the step's **CI review**, with its **Pick** replaced by a choice from `f10 review pick --latest --json`:
  - **No review by the reviewer**: do what **Pick** does when no review is done.
  - **The latest review is still running**: wait, with no question.
  - **A done review**: ask one AskUserQuestion with two options, **Resolve this review** and **Trigger a new review**.
    Name the reviewer, and the review's age from `updatedAt` ("claude[bot], ~10 minutes ago").
    The option that comes first, as the recommended one, depends on the review:
    - Unhandled: resolve first, even when stale, because its findings are unread.
    - Handled and not settled: resolve first, unless `stale: true`, which means commits landed on the PR after the review saw it.
    - Settled, or handled and stale: trigger first.

    A driven run asks nothing: it takes the first option, and the report names it.
    With `triggerable: false` there is no question.
    Resolve then, or for a settled review, say in the declared words what the user does and stop, a normal end.
  - **Resolve**: invoke `/f10:resolve <id> ci` with the Skill tool, keeping `--driven`.
    Resolve reads the review in itself, so no findings file is written here.
  - **Trigger**: trigger and wait, then run the CI review's points 3 and 4 on the review it returns.
- `host`: strip it and run the local review on the step's **host engine**, the host's own code review.
- `pair`: strip it and run round one with two blind reviewers, as the step's **A pair** says.
  It costs a second review, so it is for a change where a missed bug is expensive.
  It does not combine with `host`, and with `ci` it does nothing.
- `since [<ref>]`: invoke `/f10:audit` with the Skill tool, then stop.
  Pass `since <ref>` when a ref was given, and nothing otherwise.
  Nothing below applies.
- `<subject>`: a task id, PR or branch; the step's **Only the change checked out here** paragraph reads it.
- No argument: the current branch against its base.
  Say in one line which branch and base you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" review`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then come the review, review-host and review-ci steps.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **review** step.

**Exit**
- Stop once the findings file is written, or once the `/f10:resolve` it handed off to ends.
- Next: `/f10:resolve`.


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

=== steps/review.md ===

# Step · review - the diff to a findings file

Input: the diff against its base, the task text when a task id is known, and the prior round's findings file when one exists.
Output: the **findings file**, and nothing else.
The resolve step settles it.
Context: `project.md → Review`.
It adds categories, lists what never to flag, and names who answers an `ask`.
Its commands are in the procedure (`f10 workbook step:review`), which the skill prints or names.

This step picks the reviewers and owns what they share: the findings file, the diff, lore and rounds.

## The reviewers

The flow entry or the standalone argument names who reviews:

- **The blind reviewer**: `review`, `review:local`, or `/f10:review` with no reviewer named.
  A fresh agent reads the diff, as **The blind reviewer** below says.
- **The host engine**: `review:host` or `/f10:review host`, which runs the host's own code review.
  It does not combine with `ci`.
  Follow the **review-host** step.
- **The CI review**: `review:ci` or `/f10:review ci`, which reads the remote review that arrived on the PR or MR.
  Follow the **review-ci** step.
- **Both**: `review:local+ci` writes the blind reviewer and the CI review into one round, as the review-ci step's **Local and CI** says.

**A pair**: under a `reviewers 2` dial or a `pair` argument, round one has two blind reviewers.
Read `${CLAUDE_PLUGIN_ROOT}/subagents/review-pair.md` whole then, and follow it.

A `?` after `ci` makes the CI review optional.
It is kept only when Review declares a remote reviewer and a `pr` or `push` comes before the entry.
`f10 flow <name>` settles that before the entry runs.
A `?` that still reaches this step is settled here by the same rule, and the report says so in one line.

**Only the change checked out here.**
Whatever the argument names, the change reviewed is always the current branch against its base.
The argument only says which task the change belongs to:

- A task id names the task, as an id or a tracker url.
- A PR or MR names its head branch and its task, which `f10 pr view <PR>` prints on its `branch:` and `task:` lines.
  It comes as a number, a url or "this branch".

When the branch of that task or PR is not the current one, decline in one line.
Name the worktree that holds the branch (`git worktree list`), or say that none does.
That decline is a normal end.

## The findings file

**Path.**
The file is `<storage root>/reviews/<TASK-ID>/<round>.md`: `1.md` or `2.md`, because there is no third round.
The directory is named by the task id, else by the branch name.
Create it when it is missing.
A directory holds one series of rounds, and a series belongs to one PR, so a follow-up PR on the same task starts again at round 1.
Earlier series sit under `reviews/archive/<TASK-ID>.<N>/`.

**Shape.**
Every findings file has the same shape, whoever reviewed it:

```markdown
task: GH-13
round: 2
reviewed: e6af491 dirty
snapshot: 4c1d9e07b2a85f3c6d0e1a9b7c2f4e8d5a6b3c10
base: main e6af491
pr: #204
reviewer: local
verdict: findings

## Prior round

### 1.3 Asks fire once per round, not once per entry - explanation accepted
The reason cites the pipeline rule that a round with a fix holds its asks.
where: steps/resolve.md:62
verdict: skip +reply
reason: accepted as written; nothing to send, the reviewer is local

## Task rules

- "round two never starts on an unsettled round" - broken, 2.1
- "the round number never repeats" - held: two reviews in a row, and one after an archive

## Categories

- correctness and logic: 1
- architecture and guidelines: none found
- security and performance: none found
- tests and docs: none found

## Findings

### 2.1 A second review on an unsettled round burns the last round
summary: the round number comes from the file count, so a review before any resolve writes 2.md
where: steps/review.md:128
category: correctness and logic
severity: major
failure: /f10:review run twice before any resolve writes 2.md, and round two can only say still open
confidence: confirmed
Round two exists so fixes get read; written before a resolve it can only say still open for
every id.
Fix: decline when 1.md holds findings without a verdict.
verdict: fix
changed: the Rounds section now declines on an unsettled round one
commit: 9f2c1e7
```

The **header** holds one field per line in the example's order.
These rules are what the example does not show:

- `task:` is the branch name when there is no task id.
- `reviewed:` is the line `f10 review round --snapshot` printed.
  It adds `dirty` when the working tree differed from HEAD, as in a flow like `implement → review → pr`.
- `snapshot:` is the line the same command printed, and is written only when it printed one.
  It names the commit that keeps a dirty tree as the round read it, which is how a later bug is traced to the lines this round saw.
  A remote round has no local tree, so it writes none.
- `pr:` is `none` while the branch has no open PR.
  Every round writes it, because it says which series the round belongs to.
- `reviewer:` is `local`, or the remote identity that the frontmatter's `review.reviewer` declares.
  A round both reviews wrote lists both, as `local, claude[bot]`.
- Optional lines go between `reviewer:` and `verdict:`, in this order:
  - `engine: host <level>` on a host engine round
  - `depth: light` on a light round (the review-local step's **Depth**)
  - `reviewers: 2` on a paired round
  - `review:` on a remote round, the url where a `+reply` posts
  - `revision:` on a remote round, pick's revision of the review's text
- `verdict:` is `clean` when every category found nothing.

The sections follow the header:

- **`## Prior round`** comes only in round two, with one block per round-one id.
  The block's heading is the finding's title, then ` - `, then one status: `fixed`, `still open`, `fix introduced a problem`, `explanation accepted` or `explanation disputed`.
  A line of evidence follows, then a `where:` line, which `fix introduced a problem` requires.
  Three statuses **reopen** the finding, so it needs a verdict again: `still open`, `fix introduced a problem` and `explanation disputed`.
  A finding's last verdict is the one under the latest block that names its id.
- **`## Task rules`** has one line per rule the task sets, as `- "<the rule>" - <state><the rest>`, in the task's words.
  The state is `broken` with the finding's id, `held` with the run or the traced input that showed it, or `not settled` with why.
  A rule that was only read is `not settled`.
  Only the blind reviewer writes the section, and a round with no task text leaves it out.
- **`## Categories`** lists the four core categories first, then the project's, each with a count or `none found`.
  The core categories are **correctness and logic**, **architecture and guidelines**, **security and performance**, and **tests and docs**.
  A `Not shown:` line follows the list when the reviewer cut findings, with their count per severity.
- **`## Findings`** holds one block per finding, worst severity first, its lines in the example's order.
  A CI review's blocks follow the local ones and are never cut.
  `severity:` is one of four, by what happens to the user when the change ships:
  - `blocker`: data or money lost or wrong, a security hole, or a rule of the task broken in a way that does harm.
  - `major`: a wrong result, a crash, or a part of the task that does not work, in a case a user will meet.
  - `minor`: a real fault in a rare case, or one with a small cost.
  - `nit`: anything less.
  A `lore: <id>` line follows `confidence:` once the lore entry exists.
  `failure:` is one line: a concrete input or state, and the wrong output, crash or cost it leads to.
  `confidence:` is `confirmed` when the reviewer traced that failure through the code.
  It is `plausible` when the scenario is concrete but one link in it could not be traced, and the body then names that link.
  The body says what is wrong and why it matters, then a concrete fix on a line that opens with `Fix:`.

Two more kinds of line:

- In a file both reviews wrote, every block carries `source:`, either `local` or `remote`, and a prior block keeps the `source:` of its round-one block.
  A block without `source:` belongs to the one reviewer the header names.
- Resolve appends `verdict:`, with its `+reply` or `+note` attachments.
  `reason:`, `changed:`, `question:` and `answer:` follow where they apply.
  `f10 commit` adds `commit:`, which later edits keep.
  A block holds **one** `verdict:`, and resolve rewrites it when an `ask` is answered.

A malformed file fails the step.
A file is malformed when it has no header, when a finding lacks its id, `where:` or `category:`, or when a round-two file is missing a round-one id.
A block without `severity:`, `failure:` or `confidence:` is not malformed, because older files and remote reviews may give neither.

## The diff

The diff is the base against the base with the branch's work merged in, so a change the base already holds drops out, plus every untracked file.
Read an untracked text file whole when it is under a few hundred KB.
Leave a larger file, or a binary one (a `Binary files differ` line), unread.
List it as one tests-and-docs finding: "not reviewed: `<path>`, `<size>`, untracked".
Read the full diff every round.

## The blind reviewer

The main agent first gathers these facts:

- the checkout root, the base ref and its sha, and the diff command
- the task id and its text
- the round number, the prior round's path and the output path
- the `pr:` value for the header
- the `reviewed:` value for the header, and the `snapshot:` value when `f10 review round --snapshot` printed one.
  The reviewer writes both as handed and never runs that command itself, because a second run would keep a tree that has moved since.
- each lesson that implement's hand-off in this run said it overrode, with the lesson id, its path and the reason.
  There are none when the hand-off noted none, or when the review runs standalone.
- the review roles: the base role where `project.md → Roles` replaces it, and the added roles.
  The added roles come from the plan's `Roles` line first, else the investigation brief, else the task's _Areas_ note
- the depth: `full`, or `light` when the flow entry carries a `depth light` dial from the run's pace
- whose change it is: the user's own with no PR open or with `mine: yes` in `f10 pr view`
- whether the CI review joins this round (`local+ci`)

It then spawns **one fresh `general-purpose` agent** and hands it those facts.
Never use `fork`, because a fork inherits the whole conversation.
Its instruction is to Read the brief `${CLAUDE_PLUGIN_ROOT}/subagents/review-local.md` whole and follow it.
The Agent tool call carries the `model` and `effort` that the load's `review` profile line names in its `Agent tool:` part.

When the agent returns, the main agent checks the file's header, and in round two it checks that every prior id has a status.
The header's `reviewed:` and `snapshot:` lines must be the ones the command printed, and the main agent corrects them when they are not.
It then relays the agent's summary unchanged.

## Lore and the state block

Every reviewer writes the lore entries for the blocks it wrote, once its findings file is on disk.
Lore (`docs/lore.md`) needs a task id, so a round keyed by a branch name writes none.

- Each finding this round adds gets one `open` entry, with `--source` the block's source.
  Its `--severity` is the block's `severity:` line, and `minor` when the block has none.
- Each reopened prior block gets `f10 lore add finding --change <change> --supersedes <its round-one block's lore id> --status open -m <the evidence line>`.
  A round-one block with no `lore:` line writes nothing.

Each entry's printed id becomes the block's `lore:` line, so resolve can supersede that entry later.
A failing `lore add` is one line in the report and never a failed step, because the findings file stays the record that `f10 status` falls back to.

The main agent writes **one state block per round** (`f10 trace state --step review --round <n> --open <count>`, `docs/traces.md`) once the file is final.
The file is final after the blind reviewer's file passes its checks, after the host engine's lore entries, or after the CI review's ack or the stop that ends it.
No block is written with `traces: off`, or when no PR or MR is open.
In a `local+ci` round that last one is the round's only state block.
Its open count is this round's findings plus the reopened prior blocks, so a clean round passes `--open 0`.
A non-zero exit marks the run `partial`, and is never a failed step.

## Rounds

**One round is the default.**
A `rounds` dial on the flow entry, from the run's pace, comes first.
`rounds 1` means one round, whatever round one's resolve fixed.
`rounds 2` means round two whenever round one's resolve fixed something.
Without the dial, round two runs only when round one was heavy: its resolve fixed six or more findings.

Otherwise, never run, suggest or offer a second round.
A resolve that settles every finding, with verify green, ends the review.
A user who asks for round two by name gets it.

A **decline** from `f10 review round` is a normal end: print its `decline:` line and the findings it names.
It declines when the branch adds nothing to its base, when round one still holds findings without a verdict, or when round two already exists.
Never delete or rewrite a round.

**Inside a ship pipeline**, a `review` entry runs this step and then the resolve step.
One resolve settles each round.
Round two runs the review and its resolve again only when round two applies (above), and that resolve recorded a `fix` of its own before any questionnaire.
Otherwise the first round ends the entry, and a fix chosen in the final questionnaire never opens round two.
The `ask` verdicts of both rounds go to the user in resolve's one questionnaire, before the next pipeline step.
With `traces: on`, the entry's trace on the PR is made the same way, by the entry's last resolve, a clean entry's included.

**Report**: the verdict and the count per category, in the reviewer's words.

**On failure:** the reviewer never returns, writes no file, or writes a malformed one (`conventions/core.md`).

Overlay: a `--- overlay: review.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/review-host.md ===

# Step · review-host - the local review on the host's own code review

Input: the facts the review step's **The blind reviewer** lists, which the main agent gathers first.
Output: the findings file and its lore entries.
Its commands are in the procedure (`f10 workbook step:review-host`), which the skill prints or names.

The host is the agent running the session: in Claude Code, its built-in `code-review` skill, which verifies each finding before it reports it.
It takes the blind reviewer's place in rounds, resolve, lore and the state block.

1. **Invoke** the host's `code-review` skill with the Skill tool, from the main agent, because the skill's higher levels spawn reviewer agents and a spawned agent may not be allowed to.
   Hand it nothing beyond its arguments, no plan and no facts, so it reviews the diff exactly as it would when the user runs it.
   Whatever part of the review the skill runs inline still shares the main agent's context, which in a ship flow holds the plan and the implementation.
   So a project that wants a reviewer that never saw the session keeps `review:local`.
   Its arguments, as the procedure names them:
   - **Level**: always pass one, because with none the skill reuses the level the user typed last.
     A `Host level:` line in `project.md → Review` overrides the default `high`.
     Never pass `ultra`, because that is a billed cloud review only the user launches.
   - **Findings bound**: always `--max-findings all`, because the skill otherwise keeps the cap the user chose last, and point 2 applies its own cap.
     The skill keeps the level and the bound for the user's next `/code-review`, and the report says so in one line.
   - **Target**: with no open PR it is the current branch, which the skill diffs against the default branch.
     So when `f10 pr base` names another branch, the report says so in one line.

   Never pass `--fix` or `--comment`: resolve makes the fixes, and a comment would leave the machine before resolve read it.
2. **Shape** each finding the skill reports through `ReportFindings` into one block:
   - the title is its short summary, else its summary
   - `summary:` is its summary
   - `where:` is its `file:line`
   - `failure:` is its failure scenario
   - `confidence:` is `confirmed` for `CONFIRMED`, and `plausible` for `PLAUSIBLE` or no verdict
   - `category:` maps its category onto the core categories:
     - security and performance findings go to **security and performance**
     - tests and docs go to **tests and docs**
     - simplification and reuse go to **architecture and guidelines**
     - efficiency goes to **security and performance** when it names a runtime cost, and to **architecture and guidelines** otherwise
     - the rest go to **correctness and logic**
     - a finding on a project category's subject goes to that category, whatever the skill called it

   Give each a `severity:`, as the review step defines the four, and sort them worst first.
   Write every `blocker` and `major` and at most three of the rest, with the `Not shown:` line when some are cut.
   **Never flag** items are dropped.
   A run that reports no findings is recorded as a `clean` round.
   The header says `reviewer: local`, because the findings parser reads any other name as a remote reviewer, and adds `engine: host <level>`.
3. **Round two** writes `## Prior round` before the skill runs, so the agent that made the fixes does not judge them.
   One fresh `general-purpose` agent writes it: it Reads the brief `${CLAUDE_PLUGIN_ROOT}/subagents/review-local.md` whole, runs its first call, and follows point 5 of the **review-local** step it carries.
4. **Lore** is written as the review step's **Lore and the state block** says, with `--source local`.

**On failure:** no `code-review` skill in the session, or a run that ends without `ReportFindings`, fails the entry (`conventions/core.md`).
It never falls back to the blind reviewer, because the flow declared the host.

Overlay: a `--- overlay: review-host.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/review-ci.md ===

# Step · review-ci - the remote review read into the findings file

Input: the review that arrived on the PR or MR, so the CI review runs after `pr`.
Output: the findings file and its lore entries, with the review marked handled.
Its commands are in the procedure (`f10 workbook step:review-ci`), which the skill prints or names.

It runs as `review:ci` in a flow, as the CI part of `review:local+ci`, and standalone as `/f10:review ci`, whose skill replaces **Pick** with a question.
`/f10:resolve ci` runs its points 3 and 4.

## The protocol

The frontmatter's `review:` facts say who posts the review, where it arrives, what triggers it, and what marks it done, handled and settled.
When the facts are missing or the host refuses them, the entry fails before any reviewer is spawned, because there is nothing to wait for.
Three of them change what this step does:

- **trigger** is `automatic`, `manual` followed by how, or both.
  An automatic trigger fires on open or on push, and a manual one reads like `manual, comment \`@claude\` on the PR`.
  `f10 review trigger` performs a manual how written as a comment or a review request, and pick then shows `triggerable: true`.
  Any other how is a step a human takes, told to the user in the declared words.
- **handled** means a findings file read the review in.
  A check run has no remote handled mark, and a new push starts a new check run.
- **settled** is optional: the mark resolve leaves once every finding has a verdict.
  A settled review counts as handled.

**Wait** runs once more if its budget expires, and then fails.
Keep the Bash timeout above the budget.

**Trigger and wait** triggers, keeps the time the trigger prints, and waits with `--since <that time>`.
It skips point 2, because a review that postdates the trigger is proven new.
A trigger can be refused, when the trigger is automatic only or its how is one `f10 review trigger` cannot read.
Print the refusal in one line, name the declared words when there are any, and stop, a normal end.

## The remote review

1. **Pick** the latest unhandled review by the declared reviewer.
   A settled one is never picked.
   A done review is the review, even when `stale: true`.
   Print one line naming its sha and the commits since (`git rev-list --count <sha>..HEAD`), and go on, because a CI that reviews only on open never reviews a later push.
   When no review is done, the trigger decides:
   - **automatic**: wait.
   - **automatic, manual**: wait one budget, and when it expires, trigger and wait.
   - **manual** and triggerable: trigger and wait now.
   - **manual** and not triggerable, which pick shows as `f10 never performs it`: say in the declared words what the user does, and stop.
     In a ship run that is not driven, ask once (AskUserQuestion) whether they triggered it, and wait only on yes.
     In a driven run, that question is the run's one ask (`modes/driven.md`).

   Round two of an entry reaches the CI the same way: an automatic trigger fires on resolve's push, and a manual one is posted as the re-review comment.
2. **Already written?**
   A picked sha is already written when it equals the `reviewed:` sha of the `latest:` file `f10 review round` prints.
   Say so in one line and stop, a normal end.
   This rule holds for every arrival kind, a check run included, so pick's `stale` never changes it.
3. **Shape it into the findings file**: one block per finding, with `where:` from its `path:line`, `category:` mapped to the core or project categories, and its fix in the body.
   When the review gives a finding's failure scenario or its confidence, they become the block's `failure:` and `confidence:` lines, and otherwise the block leaves them out.
   Give each block a `severity:` line, as the review step defines the four.
   A review that raised nothing is `clean`.
   `reviewed:` is pick's sha, `reviewer:` is the declared identity, `review:` is the picked url, and `revision:` is pick's revision.
   In round two, a prior finding the remote no longer raises is `fixed` if the code shows it fixed, else `still open`.
   If the review's body is not in the findings shape, say once that the review-local step's brief can be pasted into the workflow, and do not print the brief.
4. **Ack.**
   Write the lore entries with `--source remote` first, then ack with pick's id.
   The ack marks the review handled, so a run that dies in resolve never picks it again.
   Handled means consumed, not settled: resolve's **CI review** point 5 leaves the settled mark.
   Ack and trigger are outward-facing, and run under the run's authorization.

## Local and CI

**`review:local+ci`** writes the local and the CI review into one round file, which one resolve settles, with one commit and one report.
The CI review is triggered or awaited first, so it runs while the local reviewer reads.

1. **Pick**, and when it says to trigger, trigger now and keep the time it prints.
2. **The blind reviewer** writes the round file, told that the CI review joins the round.
3. **The CI review** then runs points 1 to 3 into the same file.
   It never triggers twice, and a review triggered in point 1 is awaited with `--since` the kept time.
   Its blocks go under `## Findings`, numbered on from the local ones and tagged `source: remote`, and their counts are added to `## Categories`.
   `verdict:` becomes `findings` when either review raised one.
   The header's `reviewer:` lists both reviewers, and `review:` and `revision:` are the CI review's.
   It adds no prior blocks, because the blind reviewer wrote every one, so point 3's "no longer raises" rule does not apply.
4. **Ack** as point 4 says.

A stop in **Pick** or **Already written?** ends the CI review only: a manual trigger nobody can fire, a refused trigger, or a review already written.
The header then keeps `reviewer: local`, the resolve covers the local blocks, and the report says the CI review was skipped and why.

Overlay: a `--- overlay: review-ci.md ---` section, printed apart from this text, extends this step and wins where the two differ.
