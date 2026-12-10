
=== steps/review.md ===

# Step · review - the diff to a findings file

Input: the diff against its base, the task text when a task id is known, and the prior round's findings file when one exists.
Output: the **findings file**, and nothing else.
`steps/resolve.md` settles it.
Context: `project.md → Review`.
It adds categories and lists what never to flag, and it names who answers an `ask`.
Badge: none.
Inside a ship pipeline, the leaf is `review` for every reviewer.

This step picks the reviewers and owns what they share.
Each reviewer's procedure is a step of its own, loaded only when that reviewer runs, because the whole review does not fit one load.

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

A `?` after `ci` makes the CI review optional.
`f10 flow <name>` settles it before the entry reaches this step, keeping the CI review only when Review declares a remote reviewer and a `pr` or `push` comes before the entry.
A `?` that still reaches this step, from a binary too old to settle it, is settled here by the same rule, and the report says so in one line.

**Only the change checked out here.**
Whatever the argument names, the change reviewed is always the current branch against its base.
The argument only says which task the change belongs to:

- A task id names the task, which `f10 task read <id>` reads.
  It comes in the project's id format, as an id or as a tracker url.
- A PR or MR names its head branch and its task, which `f10 pr view <PR>` prints on its `branch:` and `task:` lines.
  It comes as a number, a url or "this branch".

When the branch of that task or PR is not the current one, decline in one line.
Name the worktree that holds the branch (`git worktree list`), or say that none does.
That decline is a normal end.

## The findings file

**Path.**
The file is `<storage root>/reviews/<TASK-ID>/<round>.md`, and `f10 review round` prints its parts:

- `round:` and `path:` - this round's number and file, `1.md` or `2.md`, because there is no third round
- `latest:` - the latest round's file
- `dir:` - the directory, named by the task id, else by the branch name.
  Create it when it is missing.
- `archive:` - where the directory's earlier rounds moved, because the PR they reviewed merged or closed
- `pr:` - the value for the header's `pr:` line

A directory holds one series of rounds, and a series belongs to one PR.
So a follow-up PR on the same task starts again at round 1.
`f10 finish` and the janitor archive the directory too, to `reviews/archive/<TASK-ID>.<N>/`.

**Shape.**
Every findings file has the same shape, whoever reviewed it:

```markdown
task: GH-13
round: 2
reviewed: e6af491 dirty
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
failure: /f10:review run twice before any resolve writes 2.md, and round two can only say still open
confidence: confirmed
Round two exists so fixes get read; written before a resolve it can only say still open for
every id. Fix: decline when 1.md holds findings without a verdict.
verdict: fix
reason: the Rounds section now declines on an unsettled round one
```

The **header** holds one field per line in the example's order.
These rules are what the example does not show:

- `task:` is the branch name when there is no task id.
- `reviewed:` adds `dirty` when the working tree differed from HEAD, as in a flow like `implement → review → pr`.
- `pr:` is `none` while the branch has no open PR.
  Every round writes it, because it says which series the round belongs to.
- `reviewer:` is `local`, or the remote identity that the frontmatter's `review.reviewer` declares.
  A round both reviews wrote lists both, as `local, claude[bot]`.
- Optional lines go between `reviewer:` and `verdict:`, in this order:
  - `engine: host <level>` on a host engine round
  - `depth: light` on a light round (the review-local step's **Depth**)
  - `review:` on a remote round, the url where a `+reply` posts
  - `revision:` on a remote round, pick's revision of the review's text
- `verdict:` is `clean` when every category found nothing.

The sections follow the header:

- **`## Prior round`** comes only in round two, with one block per round-one id.
  The block's heading is the finding's title, then ` - `, then one status: `fixed`, `still open`, `fix introduced a problem`, `explanation accepted` or `explanation disputed`.
  A line of evidence follows, then a `where:` line, which `fix introduced a problem` requires.
  Three statuses **reopen** the finding, so it needs a verdict again: `still open`, `fix introduced a problem` and `explanation disputed`.
  A finding's last verdict is the one under the latest block that names its id.
- **`## Categories`** lists the four core categories first, then the project's, each with a count or `none found`.
  The core categories are **correctness and logic**, **architecture and guidelines**, **security and performance**, and **tests and docs**.
- **`## Findings`** holds one block per finding, its lines in the example's order.
  A `lore: <id>` line follows `confidence:` once the lore entry exists.
  `failure:` is one line: a concrete input or state, and the wrong output, crash or cost it leads to.
  `confidence:` is `confirmed` when the reviewer traced that failure through the code.
  It is `plausible` when the scenario is concrete but one link in it could not be traced, and the body then names that link.
  The body says what is wrong, why it matters, and a concrete fix.

Two more kinds of line:

- In a file both reviews wrote, every block carries `source:`, either `local` or `remote`, and a prior block keeps the `source:` of its round-one block.
  A block without `source:` belongs to the one reviewer the header names.
- Resolve appends `verdict:`, with its `+reply` or `+note` attachments, and `reason:`.
  A block holds **one** `verdict:`, and resolve rewrites it when an `ask` is answered.

A malformed file fails the step.
A file is malformed when it has no header, when a finding lacks its id, `where:` or `category:`, or when a round-two file is missing a round-one id.
A block without `failure:` or `confidence:` is not malformed, because older files and remote reviews may give neither.

## The base and the diff

The base is what `f10 pr base` prints: the open PR's target, else the branch `f10 start --after` recorded for a stacked task, else the default branch.
The diff is `f10 pr diff`, plus every file `git ls-files --others --exclude-standard` lists.
`f10 pr diff` compares the base with the base after the working tree's work is merged into it.
So a change main already holds drops out, even after a squash merge, and a follow-up PR on a reused branch shows only its new commits.
A branch that conflicts with its base is diffed from the point where it left the base instead.
Read an untracked text file whole when it is under a few hundred KB.
Leave a larger file, or a binary one (a `Binary files differ` line), unread.
List it as one tests-and-docs finding: "not reviewed: `<path>`, `<size>`, untracked".
Read the full diff every round.

## The blind reviewer

The main agent first gathers these facts:

- the checkout root, the base ref and its sha, and the diff command
- the task id and its text (`f10 task read <id>`)
- the round number, the prior round's path and the output path.
  `f10 review round` prints them as `round:`, `latest:` and `path:`.
- the `pr:` value for the header
- each lesson that implement's hand-off in this run said it overrode, with the lesson id, its path and the reason.
  There are none when the hand-off noted none, or when the review runs standalone.
- the review roles: the base role where Roles replaces it, and the added roles.
  They come from the sources that `conventions/context.md` → Roles ranks, the plan's `Roles` line first.
- the depth: `full`, or `light` when the flow entry carries a `depth light` dial from the run's pace
- whether the CI review joins this round (`local+ci`)

It then spawns **one fresh `general-purpose` agent** and hands it those facts.
Never use `fork`, because a fork inherits the whole conversation.
Its instruction is to Read the brief `${CLAUDE_PLUGIN_ROOT}/subagents/review-local.md` whole and follow it.
The brief carries the conventions and the **review-local** step.
It starts with the call that prints the repo's facts.
The Agent tool call carries the `model` and `effort` that the load's `review` profile line names (`conventions/context.md` → Agent profiles).

When the agent returns, the main agent checks the file's header, and in round two it checks that every prior id has a status.
It then relays the agent's summary unchanged.

## Lore and the state block

Every reviewer writes the lore entries for the blocks it wrote, once its findings file is on disk.
The main agent then writes one state block per round, once the file is final:

- after the blind reviewer returns and its file passes the main agent's checks
- after the host engine's lore entries
- after the CI review's ack, or after a stop that ends the CI review, which in a `local+ci` round is the round's only state block

**Lore** (`docs/lore.md`) needs a task id, so a round keyed by a branch name writes none.
Run `f10 lore change` once after `f10 review round`.
It prints the `<change>`: the task id for the task's first PR, and `<id>.<n>` for a later one.

- Each finding this round adds gets `f10 lore add finding --change <change> --source <local|remote> --severity <s> --status open --anchor <where> -m <summary>`.
  `--source` is the block's source, as **Two more kinds of line** says.
  Whoever wrote the block picks the severity: `blocker`, `major`, `minor` or `nit`, and `minor` when it cannot tell.
- Each reopened prior block gets `f10 lore add finding --change <change> --supersedes <its round-one block's lore id> --status open -m <the evidence line>`.
  A round-one block with no `lore:` line writes nothing.

Each call prints the new entry's id, which becomes the block's `lore:` line, so resolve can supersede that entry later.
A failing `lore add` is one line in the report and never a failed step, because the findings file stays the record that `f10 status` falls back to.

**The state block** (`docs/traces.md`) is `f10 trace state --step review --round <n> --open <count>`.
The count is this round's findings plus the reopened prior blocks, so a clean round passes `--open 0`.
No block is written with `traces: off`, or when no PR or MR is open.
A non-zero exit marks the run `partial` (`conventions/failure.md` rule 7), and is never a failed step.

## Rounds

**One round is the default.**
A `rounds` dial on the flow entry, from the run's pace, comes first.
`rounds 1` means one round, whatever round one's resolve fixed.
`rounds 2` means round two whenever round one's resolve fixed something.
Without the dial, round two runs only when round one was heavy: its resolve fixed six or more findings.

Otherwise, never run, suggest or offer a second round.
A resolve that settles every finding, with verify green, ends the review.
A user who asks for round two by name gets it.

When `f10 review round` exits 3, that is a **decline**, for one of three reasons:

- The branch adds nothing to its base ("already merged, nothing to review"), as after its PR was squash-merged.
- Round one still holds findings without a verdict, so a round two could only say `still open`.
- Round two already exists.
Print its `decline:` line and the findings it names.
This is a normal end.
Never delete or rewrite a round.

**Inside a ship pipeline**, a `review` entry runs this step and then `steps/resolve.md`.
One resolve settles each round.
Round two runs the review and its resolve again only when round two applies (above), and that resolve recorded a `fix` of its own before any questionnaire.
Otherwise the first round ends the entry, and a fix chosen in the final questionnaire never opens round two.
The `ask` verdicts of both rounds go to the user in resolve's one questionnaire, before the next pipeline step.
With `traces: on`, the entry's trace on the PR is made the same way, by the entry's last resolve, a clean entry's included.

**Report** per `conventions/report.md`: a `findings` row, then the verdict and the count per category, in the reviewer's words.

**On failure:** the reviewer never returns, writes no file, or writes a malformed one (`conventions/failure.md`).

Overlay: a `--- overlay: review.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/review-host.md ===

# Step · review-host - the local review on the host's own code review

Input: the facts the review step's **The blind reviewer** lists, which the main agent gathers first.
Output: the findings file and its lore entries.
Badge: none.

The host is the agent running the session: in Claude Code, its built-in `code-review` skill, which verifies each finding before it reports it.
It takes the blind reviewer's place in rounds, resolve, lore and the state block.

1. **Invoke** the host's `code-review` skill with the Skill tool, from the main agent, because the skill's higher levels spawn reviewer agents and a spawned agent may not be allowed to.
   Hand it nothing beyond its arguments, no plan and no facts, so it reviews the diff exactly as it would when the user runs it.
   Whatever part of the review the skill runs inline still shares the main agent's context, which in a ship flow holds the plan and the implementation.
   So a project that wants a reviewer that never saw the session keeps `review:local`.
   Its arguments are a level, a findings bound and a target:
   - **Level**: `high` by default.
     A `Host level:` line in `project.md → Review` overrides it.
     Its value is one of `low`, `medium`, `high`, `xhigh` or `max`.
     Always pass it, because with none the skill reuses the level the user typed last.
     Never pass `ultra`, because that is a billed cloud review only the user launches.
   - **Findings bound**: always `--max-findings all`, because the skill otherwise keeps the cap the user chose last, and point 2 applies its own cap.
     The skill keeps the level and the bound for the user's next `/code-review`, and the report says so in one line.
   - **Target**: the PR number when `f10 review round` prints one on `pr:`, because the PR's target branch is the base.
     With no open PR it is the current branch.
     The skill then diffs against the default branch, so when `f10 pr base` names another branch, the report says so in one line.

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

   The skill ranks findings most severe first, so a cap of three per category keeps the first three.
   **Never flag** items are dropped.
   A run that reports no findings is recorded as a `clean` round.
   The header says `reviewer: local`, because the findings parser reads any other name as a remote reviewer, and adds `engine: host <level>`.
3. **Round two** writes `## Prior round` before the skill runs, so the agent that made the fixes does not judge them.
   One fresh `general-purpose` agent writes it: it Reads the brief `${CLAUDE_PLUGIN_ROOT}/subagents/review-local.md` whole, runs its first call, and follows point 5 of the **review-local** step it carries.
4. **Lore** is written as the review step's **Lore and the state block** says, with `--source local`.

**On failure:** no `code-review` skill in the session, or a run that ends without `ReportFindings`, fails the entry (`conventions/failure.md`).
It never falls back to the blind reviewer, because the flow declared the host.

Overlay: a `--- overlay: review-host.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/review-ci.md ===

# Step · review-ci - the remote review read into the findings file

Input: the review that arrived on the PR or MR, so the CI review runs after `pr`.
Output: the findings file and its lore entries, with the review marked handled.
Badge: none.

It runs as `review:ci` in a flow, as the CI part of `review:local+ci`, and standalone as `/f10:review ci`, whose skill replaces **Pick** with a question.
`/f10:resolve ci` runs its points 3 and 4.

## The protocol

The frontmatter's `review:` facts say who posts the review, where it arrives, what triggers it, and what marks it done, handled and settled.
`f10 review pick|wait|ack|settle|trigger` applies them over `gh` or `glab`, and refuses a value outside their vocabulary (`docs/project-setup.md` → Review).
When the facts are missing or the host refuses them, the entry fails before any reviewer is spawned, because there is nothing to wait for.
Three of them change what this step does:

- **trigger** is `automatic`, `manual` followed by how, or both.
  An automatic trigger fires on open or on push, and a manual one reads like `manual, comment \`@claude\` on the PR`.
  `f10 review trigger` performs a manual how written as a comment or a review request, and pick's JSON then shows `triggerable: true`.
  Any other how is a step a human takes, told to the user in the declared words.
- **handled** means a findings file read the review in, which `f10 review ack` marks.
  A check run has no remote handled mark, and a new push starts a new check run.
- **settled** is optional: the mark resolve leaves once every finding has a verdict.
  A settled review counts as handled.

**Wait** is `f10 review wait --budget 8m`, run once more if it expires, and then a failure.
Keep the Bash timeout above the budget.

**Trigger and wait** runs `f10 review trigger`, which prints a time, what it did, and the url.
Then wait with `--since <that time>`, and skip point 2, because a review that postdates the trigger is proven new.
A trigger can be refused, when the trigger is automatic only or its how is one `f10 review trigger` cannot read.
Print the refusal in one line, name the declared words when there are any, and stop, a normal end.

## The remote review

1. **Pick.**
   `f10 review pick --json` prints the latest unhandled review by the declared reviewer, and never a settled one.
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
   A review that raised nothing is `clean`.
   `reviewed:` is pick's sha, `reviewer:` is the declared identity, `review:` is the picked url, and `revision:` is pick's revision.
   In round two, a prior finding the remote no longer raises is `fixed` if the code shows it fixed, else `still open`.
   If the review's body is not in the findings shape, say once that the review-local step's brief can be pasted into the workflow, and do not print the brief.
4. **Ack.**
   Write the lore entries with `--source remote`, then run `f10 review ack --id <id>` with pick's id.
   The ack marks the review handled, so a run that dies in resolve never picks it again.
   Handled means consumed, not settled: resolve's **CI review** point 5 leaves the settled mark.
   Ack and trigger are outward-facing, and run under the run's authorization.
   In stealth mode they read as the user's own.

## Local and CI

**`review:local+ci`** writes the local and the CI review into one round file, which one resolve settles, with one commit and one report.
The CI review is triggered or awaited first, so it runs while the local reviewer reads.

1. **Pick** with `f10 review pick --json`, and when it says to trigger, trigger now and keep the time it prints.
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
