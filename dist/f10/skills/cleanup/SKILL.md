---
name: cleanup
description: "f10 cleanup skill - tighten a change before review: comments cut to the why, markdown prose rewritten for clarity, development leftovers removed from code, each target proving its diff stayed in scope (a light pass without scope proofs on a small diff) and verify green after. Use when the user says \"/f10:cleanup [comments|prose|code] [<path>]\", asks to clean up or tighten comments, de-slop a skill or prompt or rewrite it for clarity, or strip dead code and debug leftovers before a commit. Bug hunting is /f10:review."
allowed-tools: Bash, Read, Edit, Grep, Glob, Agent, AskUserQuestion
argument-hint: "[comments|prose|code] [<path>...]"
---

# f10 · cleanup

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `comments`, `prose`, `code`: the targets to run, one or more; none named runs the ones that apply.
- `<path>`: a path, glob or file list, cleaned in full.
- No path: the current branch's change against its base.
  Say in one line which branch, base and targets you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" cleanup`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the cleanup step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **cleanup** step.

**Exit**
- Stop at the step's report, nothing committed.
- Next: `/f10:review`.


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
- A success report opens with the facts block `f10 task report <id>` prints, with a flag per artifact (`--help` lists them).
  A row no flag covers follows the same shape: the label padded to the block's widest, `↗` before a url, and an absolute path for a file.

## Long commands

A dev server, or a command that may outlast a minute, runs in a pane beside the agent, where the user sees it: `f10 pane run --label <name> -- <cmd>`, then `f10 pane wait <name>`, which exits with the command's code.
Exit 3 from `run` means no pane here, so run the command in place as before.
Exit 124 from `wait` means it is still running, so wait again.
`--until <regex>` waits for a server's ready line instead of its exit, and `f10 pane read <name>` prints its output.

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

=== conventions/voice.md ===

# Convention · voice - how a run talks and how f10 writes

The user watched the run, so what a run prints adds only what the screen did not show.
A later reader of a task body, a plan or a plugin file was not there, so what f10 writes explains itself.
This convention owns every sentence f10 prints or writes.
The report conventions own the blocks.

## What a run prints

Print what is true now and what the user does next.
Cut a clause that would still be true if the topic changed.
Cut a sentence the reader could not rebuild the behavior from.
These nine forms are cut by name:

1. **Frame marker** - "Here is what I recommend and why", "Let me explain", "Two things to note".
2. **Engagement marker** - "Fair point", "Great question", "You're right".
3. **Vacuous consequent** - "no guidance exists, so the gap is real".
4. **Coda** - a closing summary; "I've successfully implemented..." repeats the facts block.
5. **Endophoric marker** - "which is which", "as follows", "the below".
   Name the thing.
6. **Self-mention** - "Here's the definition I'm using".
   Give the definition.
7. **Nominalization** - "made changes to" is "changed", "perform a check" is "check".
8. **Pleonasm and inflation** - "deterministically guaranteed", "comprehensive", "robust", "seamless", "leverage", "delve".
   An adjective that survives deletion is deleted.
9. **Figure of speech** - any word not literally true of the code.
   Write the fact it stands for: a command, a value, a changed behavior.

Never narrate the visible: do not announce a step, recap a diff, or list the files you edited.
A clean step with nothing addressable says nothing.
State uncertainty once.

## What f10 writes

Task bodies, plans, reports and the plugin's own files follow these rules, and so does a chat reply longer than a few lines.
Forms 5-9 bind them too, but forms 1-4 do not, because those are habits of chat.

- **One rule per sentence**, because a second rule behind a semicolon gets skimmed past.
- **A "because" where a reason exists**, because a reader who knows why can apply the rule to a case it does not name.
- **The default before the exception**, because an exception means nothing until the default is known.
- **A term defined before it is used**, because otherwise the reader has to guess.
- **No coined nouns**, because a name only this file uses must be learned before the rule can be read.
  Write the phrase out.
- **Plain connectors** such as "so", "however" and "if", because they say how two facts relate, and stacked colons and semicolons leave the reader to work it out.

Clarity comes before length, so a rewrite may come out longer.
Never shorten prose by packing more into each sentence or by dropping a reason.

Where voice meets a correctness rule (a fact the user needs, a confirmation the PR or deploy step owes, a failure named in full), correctness wins.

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

- **A gap** stays on its default, and the report lists it (the plan's **Gaps** section).
- **A conflict** is settled by the task's intent, and each choice is written down (the catchup step's Driven paragraph).
- **A base with no code, or not on origin before `pr`**, is a wait.
  The procedure stops with `f10-state.sh wait <base-id>`, and the daemon sends ship again once the base moves.
- **A stale task's verdict** ends the run blocked and names the verdict file (the judge step's **Before planning**).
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

=== steps/cleanup.md ===

# Step · cleanup - comments cut to the why, prose rewritten for clarity, code leftovers removed, scope proven on a full pass

Input: targets and a scope (below).
Output: the cleaned files in the working tree, verify green and nothing committed. The pipeline's next step, or the user, decides where they go.
Its commands are in the procedure (`f10 workbook step:cleanup`), which the skill prints or names.
`project.md → Guardrails` and the `cleanup.md` overlay add the project's own rules.
The overlay may set its comment conventions, what never to remove and more artifact patterns.
It may also set typography, or choose to keep long dashes.

**Targets.**
Cleanup has three targets:
- `comments` cuts source comments down to the why.
- `prose` rewrites markdown: skills, prompts, steps and docs.
- `code` removes development leftovers from source.

With no target named, the scope's files choose them: `code` and `comments` run when the scope holds source files, and `prose` runs when it holds markdown.
Named targets run in the order `code`, `comments`, `prose`, because `code` may delete a comment that `comments` would otherwise have rewritten.
A flow entry names its targets after a colon, as in `cleanup:comments,prose`.
A bare `cleanup` entry runs the default targets.
Bug hunting is not a target, because it belongs to review.

**Scope.**
The scope is the set of files cleanup may change.
- With no scope given, it is the current branch's change against its base, working tree and untracked files included.
  Only the lines the branch added or changed are rewritten, and older content in the same files stays as it was.
- A path, glob or file list puts those files in scope in full.
  A directory means every file under it, recursively.

Whatever the scope, cleanup skips generated, vendored, fixture and lock files, changelogs and verbatim quotes.

**Size.**
A small change gets the **light pass** (below), and every other run gets the full **Procedure**.
A change is small when all of these are true:
- The scope is the default one, the branch's change.
- No target was named, either in `/f10:cleanup comments` or in a flow entry such as `cleanup:comments,prose`.
- The scope holds under 200 lines after the skips.

To count the lines, add the `+` lines of `f10 pr diff` (not the `+++` headers) to every line of the untracked files.
The step's first line says which pass runs, with the count when there is one.

**Dashes.**
Every target follows this rule, unless the project's guardrails or overlay say otherwise.
A line the pass rewrites keeps no em or en dash, and neither does any line of a file given by path.
Replace each with a plain hyphen, or restructure the sentence where a hyphen reads badly.
Ranges become `1-10`, and arrows in prose become words.
Fenced code blocks and verbatim quotes keep their dashes.

## Light pass

1. **Read the diff** and the untracked files.
   Open the lines around a hunk only when the hunk needs context.
2. **Rewrite with the Edit tool** whatever the applicable targets' rules flag on the added or changed lines.
   The light pass never moves a rule between files.
   Giving a rule stated in several files its one home, and the search outside the scope that it needs, belong to the full pass.
3. **Fix the dashes.**
   Grep the changed files for em and en dashes, and fix those on the added or changed lines.
   In a source file, fix only those inside comments, because a dash in code stays.
4. **Skip the proofs, but check density.**
   The light pass takes no snapshot or baseline, and it reads no file in full.
   It runs no `comments` or `literals` check, no inventory and no rules subagent.
   A target's Baseline and Check belong to the full pass only.
   The one exception is the density check (**Density**, below), which the `prose` and `comments` targets run in both passes.
   The `code` target still splits certain fixes from uncertain ones, and asks about the uncertain ones.
5. **Verify** as point 5 of the Procedure says.
6. **Report** in two lines.
   The first says what changed, or that nothing needed it.
   The second says the proofs were skipped for size, with the line count.
   Then add one line per `code` fix with its category, and one line per problem noticed and left alone, with its `file:line`.
   Each density flag left standing also gets a line, with its `file:line` and the reason it stays.

## Procedure

The full pass runs whenever the light pass does not.

1. **Snapshot first.**
   Before the first edit, copy every file in scope into the scratchpad, keeping its relative path.
   Run the rest of the pass from the checkout root, and spell the paths the same way.
   Every proof below compares against this snapshot, never against HEAD, because in a pipeline the tree already holds implement's uncommitted work.
   Take the baseline the target names, if it names one.
   When the overlay names a build that renders the prose in scope, also run that build now.
   Write it to `<scratchpad>/cleanup/build-before`, because the rules check compares against it (**A project that builds its prose**, below).
   Then grep for em and en dashes, prose arrows and any other character the house style forbids.
2. **Read every file in full before the first edit.**
   A comment that looks redundant can be the only record of a trap, and a rule that looks repeated can carry an exception.
3. **Rewrite with the Edit tool**, one hunk at a time, by the target's rules below.
   Never use sed, perl or python on source or prose.
   The dash rule and any house-style typography rule apply to every changed line.
4. **Prove the scope** with the target's check below, and report its output.
   Revert every change the check flags, unless the target names it as an allowed exception.
5. **Verify.**
   Implement's skip applies here too: if this session already ran those commands green and nothing has touched the tree since, say so and move on.
   If verify is red, revert the hunk that broke it when you can identify it, and verify again.
   If it is still red, the step fails.
6. **Report** with a prose section per target.
   Each section gives:
   - The baseline and final numbers, where the target has a baseline.
   - Each kind of change, with one before and after example.
   - Every exception the check allowed, and why.
   - Each problem noticed and left alone, with its `file:line`, because each one is a candidate task.
   - The output of the checks.
   - What each check read: `source`, or `rendered` with the build's path.

## Density

A dense sentence is hard to read, so the `prose` and `comments` targets measure density as well as judging it by `conventions/voice.md`.
The check is `f10-cleanup-check.sh prose`.
With the default scope, its ref is the fork point, the same one `f10 pr diff` uses, so only the lines the branch changed count.
With a scope given by path, `--all` checks every line.

It flags a sentence that has a semicolon, more than 3 joints or more than 30 words.
A joint is any of `, ; : (` or a spaced hyphen or dash.
A parenthetical counts once.
These limits match the prose that `conventions/voice.md` set, which runs about 1 joint and 11 to 14 words a sentence.
It prints `<file>:<line>: <reason>` for each flag, and exits 1 when anything is flagged.

In markdown, it skips frontmatter, fenced code and tables.
It also skips headings and code spans.
Frontmatter is skipped because skill descriptions are trigger lists, dense on purpose.
A leading bold label such as `**Name** - ` is the house style for naming a rule, so it is not a joint.
In a source file, it reads only the comments.

Run it after the rewrite, on every changed file.
Fix a flag by splitting the sentence, never by dropping a reason or a rule.
A flag may stay where splitting would hurt, such as a list the reader takes as one unit or a rule quoted verbatim.
The report names each flag that stays, with its reason.

## comments

The `comments` target changes only comments.
Code problems found on the way go in the report, and the code stays untouched.

**Baseline:** the comment lines and total lines of each file, heaviest first.
If the repo has an earlier comment cleanup (`git log -i --grep=comment`), read one of its diffs first and match its voice.

**Keep**
- Every ticket, issue, PR or error-tracker reference.
  Move it into the shorter sentence.
- Every load-bearing warning: a trap, an invariant another file relies on, or a "do not" with its reason.
- Public API docstrings in full, with every option, default, mode and return value.
  Tighten the wording, but never the contract.
  If the code accepts an option the docstring misses, add it.
- A module header, where the directory has a header convention.
  Take its whys from the commit that added the file (`git log --format=%b -- <file>`), never from guesswork.

**Cut**
- Restated code, such as a comment saying what the next line visibly does.
- History and phase narration: "previously", "used to", "phase 2", "now that X landed", "we chose to".
- Measurements that go stale, such as timings or counts from one run.
  State the mechanism instead.
- Boilerplate pasted across files.
  Leave one line in each file, or none where a README already says it.
- A second paragraph inside one comment.
  It is usually a separate comment that belongs on another line.

**Shape**
- A comment states the why in 1 to 3 lines.
  It may take 4 where cutting would drop a reason, and 5 or more lines is a doc's job.
- Keep the file's existing comment width, and do not reflow comments you are not otherwise changing.
- A trailing comment may be reworded, but the code before it stays byte-identical.

**Check:** `f10-cleanup-check.sh comments` against the snapshot.
It lexes strings and block comments, so a comment marker inside a string still counts as code.
It prints three kinds of line:
- `CODE CHANGED: <file>` where the code differs.
  A dash and a hyphen count as equal here.
- `DASH IN CODE: <file>:<line>` for each dash swapped outside a comment.
- `UNCHECKED: <file>` for a syntax it does not know.

Read the diff of each flagged or unchecked file by eye, and revert the change to code.
A `DASH IN CODE` swap is reverted too, by default.
Keep it only where no test, parser or separator matches on the old text, and name it in the report.
Then run the density check (**Density**, above) over the same files.

## prose

The goal is prose that reads at least as easily as before and loses no rule.
The check for how it reads is `conventions/voice.md`, both its parts; this target does not repeat those rules.

The pass never sets a percentage or word target, and never reports a word count as a score.
It never shortens prose by packing sentences tighter or by dropping a reason, so a rewrite may come out longer.

Every rewrite keeps:
- Every rule, default, exception, path, command, flag, number and ticket reference, with the same meaning.
- Code blocks byte-identical.
- Headings and structure that tools or other files cite: frontmatter, step names, anchors.
- The file's list style and its layout of one sentence per line; no reflow of paragraphs you did not change.

It fixes:
- A sentence that breaks a rule in `conventions/voice.md`.
- A rule said twice, such as an aphorism that restates the rule before it, or a rule restated as its own reason.
- A rule stated in more than one file.
  Before editing, list those rules and find their copies outside the scope with a repo-wide grep on a distinctive phrase.
  Give each rule one home, the file that owns the concept, which keeps the full statement.
  A copy becomes a reference to it, or goes if the reader already loaded that file.
  Snapshot every outside file you will edit.

A worked example, from the plan step's rule for a small plan.
Before, one packed sentence:

```
- **small** - every condition holds: the cause or the one place to change is already named (a feature's in its task; a bug's or a refactor's in the task's _Root cause_, this run's debug brief, or one `file:line` the investigation brief traced); one area; no decision another competent engineer would take the other way; no gap.
```

After, one rule per sentence, the default first:

```
Most plans are normal: the full shape above.

A plan is small when the work is already decided, which means all of these are true:
- You know where the change goes.
- It touches one area.
- No other competent engineer would make a different call on it.
- There are no gaps.

If you are unsure about any of them, the plan is normal.
```

**Inventory as you go.**
After each file, append its rules to `<scratchpad>/cleanup/inventory.md` under the file's path: one line per must, never, only, exception and default, quoted from the snapshot, noting where a moved rule went.

**Check**, all three every time:
- **Density:** the check under **Density**, above.
- **Literals:** `f10-cleanup-check.sh literals` against the snapshot, over every changed file.
  Every backtick span, fenced code line, path, `--flag` and multi-digit number in the snapshot must appear somewhere in the changed files (searched as a union, so a rule moved to its canonical home passes).
  Tokens dropped on purpose (a stale example, a duplicate) go in `$SNAP/.dropped`, one per line, and in the report; restore anything else.
- **Rules:** one fresh `general-purpose` subagent per run, or per about 15k words rewritten; never one per file, never a fork, so it judges blind.
  The Agent tool call carries the `model` and `effort` the load's `cleanup` profile line names.
  Give it the inventory, the changed files and their snapshots, and the instruction to Read the brief `${CLAUDE_PLUGIN_ROOT}/subagents/cleanup-rules.md` whole and follow it.
  The brief carries `conventions/voice.md`.
  It has the agent mark each inventory line `kept`, `changed` (quoting both) or `lost`.
  It also has the agent mark `harder` each changed sentence that reads harder than its snapshot, quoting both.
  The agent returns only the lines not marked `kept`.
  Restore every `lost` line, fix or justify every `changed` one, and rewrite or revert every `harder` one.

**A project that builds its prose.**
Some projects render their prose into the files the model reads, for example by inlining steps into skills.
The overlay names that build, and where it writes.
By default there is no build, and every check reads the source.
With a build, the edits and the inventory still work on the source, and so do the density and literals checks.
The source is where a rule is written, and its markers say when the rule holds.
The rules check reads the rendered output instead, because that is what the model reads.
A rule can survive in the source and still drop out of a rendered file.
After the rewrite, run the build again.
Then list every rendered file in `build-before` that carried a changed source file.
Diff each one against the new build.
A shared file, such as a convention, repeats the same hunk in every rendered file that includes it.
So hand the rules subagent each distinct hunk once, in place of the source pairs.
Each hunk names the source file it came from and every rendered file it appears in.
All the rendered files a source file reaches go to the same subagent.
The word count that splits the work between subagents counts the hunks, not the source.
A rule is `kept` only if it still appears in every rendered file that carried it before.
So a rule moved into a file that some rendered file does not include is `lost` for that rendered file.

## code

The `code` target removes development leftovers and leaves behavior unchanged.
It never renames across a public API, and it never changes logic.

Read the diff for five kinds of leftover:
1. **Artifact comments** - narration, phase markers, agent reasoning and mid-session breadcrumbs.
   Fix each one.
   A real concern left in one becomes a plain TODO.
2. **Dead code** - unused functions, variables and imports, commented-out blocks, and ignored arguments.
3. **Redundant indirection** - pass-through wrappers, chains with no transformation, and pointless intermediate variables.
4. **Pivot residue** - what a change of direction left behind: stale names, a second implementation nothing calls, always-true conditions, and shapes left from a renamed concept.
5. **Debug tooling** - debug logging, breakpoints and temporary lint suppressions.

Each fix is either certain or uncertain:
- A **certain** fix is one where nothing references the code, or the debug line is plainly temporary.
  Apply it.
- An **uncertain** fix is one where the code may be reached by reflection, is an exported name, or is a suppression that may be needed.
  Do not edit it.
  At the end of the step, put every uncertain item to the user in one `AskUserQuestion`, with a question per item and removal as the first option.

Report other quality problems, such as a swallowed error or a hardcoded value, and do not fix them.

**Check:** every changed hunk lies in a file in scope, and the report names each hunk with its category.
Green verify is the proof that behavior did not change.

**Driven** (`modes/driven.md`): the uncertain items become one ask in place of the `AskUserQuestion`, and the certain fixes stay applied and verified.

**On failure:** the step fails when a flagged change cannot be reverted cleanly, when verify stays red, or when a `lost` rule cannot be restored (`conventions/core.md`).
The report names the target and the file, and the other targets' finished work is kept.

Overlay: a `--- overlay: cleanup.md ---` section, printed apart from this text, extends this step and wins where the two differ.
