---
name: standup
description: "f10 standup skill - a status report of what you did since your last standup, built from your commits and PRs grouped by task: a section per day, upkeep folded into one line, reviews of others' work, and a Next section from one questionnaire, drafted through the adapter your settings or the project's overlay names. Use when the user says \"/f10:standup\", asks for a standup, a status report or a daily update, or what they did yesterday or last week."
argument-hint: "[--since <date> | --week] [--group <name>]"
# no allowed-tools on purpose: the Deliver adapter is whatever ~/.f10/standup.md or a project's standup overlay binds (an MCP tool, a skill, a command), and a fixed list would disable it
---

# f10 · standup

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `--since <date>`: the period starts at that date (`YYYY-MM-DD`, local midnight) or RFC 3339 time.
- `--week`: the period starts at last week's Monday, the summary for a Monday.
- `--other`: also show the activity that carries no task id.
- `-C <checkout>`, `--group <name>`, `--all`: the scope, passed to `f10 standup` as given: checkouts by path or name, a group from `~/.f10/standup.md` (whose own section there applies when that group alone is the scope), or every checkout under `F10_ROOTS`.
  Without them, this checkout.
- `<group>`: any other bare word is a group name, read as `--group <word>`.
- No argument: the period since the last standup you reported.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" standup`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the standup step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **standup** step.

**Exit**
- Stop at the printed report, its draft where a Deliver adapter applies, and the marked period.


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

The daemon reads an idle agent as a turn that has ended, so a turn that ends before its report reads as one that stopped without reporting.
When the hooks saw that turn end, the daemon sends the step again as a failed attempt.
So ending early costs a turn, and the third such turn with no progress halts.
A driven turn ends in only three ways: the step's report, an ask, or a failure.

- Run verify and every other long command in the foreground, with a raised `timeout` where needed.
- A command that must run in the background is waited on in the same turn, with a Monitor until-loop on its exit.
- Stay inside the session's existing permissions, because a permission dialog cannot travel through run state.

## The answer

An answer arrives as your next prompt, numbered the way the ask was.
A context line such as `f10: this reply answers your ask: 1. merge now` names the options chosen, and that line is the answer.
A prompt that arrives while no ask is recorded is steering, not an answer.

When the answer arrives, run `f10 state set <phase> running [<leaf>]`, which clears the ask.
In a ship run the leaf is the same flow entry the stop named, and the procedure prints that call beside the ask.
Then mark each answered gap **Resolved** in the plan file and fold it into the stages.
Then resume from the step that stopped.

## When f10 finishes the task

When the ship prompt says that f10 finishes the task after ship, end the report with the line `f10 status --next <id> --pr <number>` prints, verbatim, leaving out `--pr` when there is no PR.
Never write that line yourself, because the batch may have halted or stopped since the prompt was sent.
A driven run whose prompt does not say this adds no such line.

=== steps/standup.md ===

# Step · standup - a status report from a person's activity

Role: a colleague **writing a status report for a reader who was not there**.
Input: a period, a scope, and whether to show `other` activity.
The period is the default one, or the one `--since <date>` or `--week` names.
The scope is this checkout, or the checkouts `-C`, `--group` or `--all` name.
Output: the report printed raw, a draft of it where a **Deliver** adapter applies, and the period marked as reported.
Context: the `standup.md` overlay of each project in the report, and the person's own prose, which is everything in `~/.f10/standup.md` below its frontmatter.
Both are read as instructions.
There is no template.
Its commands are in the procedure (`f10 workbook step:standup`), which the skill prints or names.

**Which instructions apply** never depends on the directory the session runs in.
A project's overlay is loaded only for a project in the report, and only from that project's checkout.

- **The person's prose has two parts.**
  A group section is a `## <name>` heading whose name is a key of the frontmatter's `groups:`.
  It runs to the next such heading or to the end of the file, and any other heading inside it belongs to it.
  The person-wide prose is everything above the first group heading.
- **A Deliver adapter** is a skill, an MCP tool or a CLI command that creates a draft of the report, such as a Gmail draft to a given address.
  When none is picked, the report is printed and nothing else happens.
- **Wording, sections, audience and the Deliver adapter belong to the person**, because they depend on who reads the report: a manager wants outcomes, a team wants PR links.
  They come from three places, and a later one wins over an earlier one:
  1. the overlay of the project the report covers, only when the report covers exactly one project
  2. the person-wide prose
  3. the group section for the group the run names
- **A group section applies only when the scope is that one group alone**: no other `--group`, no `-C` and no `--all`.
  Otherwise only the person-wide prose applies.
  One line under the report then names the group sections left out and why, such as several groups or extra checkouts.
- **The Assigned adapter** names how to list a project's open tasks.
  It belongs to a tracker, so it is set per project: each project's own overlay names it, in any run.
  The person's prose may also name one, for a project by its `name` in the JSON, or for every project when it names none.
  The person's adapter wins over the project's overlay.
- So with one project in the report, its overlay feeds wording and Deliver as well as Assigned.
  With several, each project's overlay feeds Assigned only.

**`f10 standup --json` holds the report, and this step only renders it.**
The grouping, the states, the split between work and upkeep, and the days all come from it.
So do the ledger's additions.
They are what a task is blocked on, the steps that left no commit, its precise stage, its batch and its active minutes.
Never re-read git, the host or the ledger to second-guess them.
Never re-read them as a fallback when the command fails either.
The command already retries a host 5xx once per call, so a 5xx it still reports is not rerun, because a rerun repeats every call it made.
Any other failure follows `conventions/core.md`, whose one retry still applies to a transient error the command does not retry, such as a dropped connection.

1. **Collect** the read time, the person's settings and the report, in one call:

   ```
   date -u +%Y-%m-%dT%H:%M:%SZ; cat ~/.f10/standup.md 2>/dev/null; f10 [-C <checkout>]... standup --json [--since <date> | --week] [--group <name>]... [--all]
   ```

   Having no `~/.f10/standup.md` is normal.
   A project overlay then applies alone, where **Which instructions apply** allows one.
   The activity is under `projects`, one entry per tracker.
   A project's `repos` are the repositories its activity was read from.

2. **Load the overlays**, in one call.
   For each entry in `projects`, run `(cd <its first repos[].checkout> && f10 project load --overlays standup)`.
   It prints that checkout's `standup.md` overlays, layered, and nothing else.
   A project whose checkout is this session's reuses the load the skill already ran.
   When no project in the report is this session's checkout, ignore the overlay that load printed.
   A project with no overlay is normal.
   Use each overlay as **Which instructions apply** says.

3. **Resolve the tracker** in one call: every task's url, and the tracker title of a task whose `title` is empty (the first line of `task read`).
   Each runs with `f10 -C <its project's first repos[].checkout>`, because the task lives in that project's tracker.
   A task whose url does not resolve is rendered unlinked and named once under the report.
   It does not fail the run.
   PR urls are the JSON's `url`, and are never rebuilt.
4. **Render** the report under a header naming the period, taken from `since` and `period`.
   - **A section per entry in `days`**, oldest first, headed by its weekday and date.
     With more than one project, the section's lines go under each project's `name`, in the JSON's order.
     A project with several `repos` names each PR's `repo` beside its number.
     A section holds these lines for the tasks whose `days` carry its date:
     - **A task whose class that day is `work`** gets one line: its id linked to the tracker, its title, then its PRs linked in the JSON's order, which is chain order.
       A task with `riders` is a bundle, and its riders follow the title as `with FT-12, FT-13`, each linked.
       Its `stage`, else its `state` when it has no `stage`, goes only on the task's last line in the report, whether that is a work line or the upkeep line.
       It goes there only, because either one is where the task ended the period, not where it stood each day.
       Its `activity` entries for that day follow on the same line, in a short phrase each (`plan saved`, `review round 2: 3 fixed, 1 skipped`).
       A task with `driven` names its batch (`batch 12`) on its last work day.
     - **Every task whose class that day is `upkeep`** shares one line, such as `kept up to date: FT-12, FT-14 (in review)`.
       A task whose last line in the report is this one carries its `stage`, else its `state`, in parentheses.
     - **Each reviewed PR whose `days` carry that date** gets one line: its number linked, its title and its author.

     Without `--other`, a date with no task and no reviewed PR on it gets no section, since its only activity is `other`.
   - **Blocked**: the tasks with `blocked`, each with what it waits on and since when (`FT-12: question since Tue`, `FT-14: halted at review: no progress`).
     They go where the person's prose places them, and with no instruction, in their own section after the days, because what is stuck is what a standup reader most needs.
     An ask with `later_commit` adds that a commit after it may have settled it, naming the short sha, because the ledger still holds the ask open.
   - **Batches**: one line per entry in a project's `batches`, such as `batch 12: 5 tasks, 4 shipped, 1 needs you`, after that project's days.
   - **Active minutes** render only when the person's prose or the project's overlay asks for them, because minutes in a manager's report can backfire and a timesheet is a choice.
     Without that instruction, `active_minutes` stays out of the report.
   - **`other`** appears only when asked for, as one section after the days, with its PRs linked and its commits counted.
   - **An empty period**, one with no `days`, gets one line saying nothing was recorded since `since`.
   - **The ledger line**: when `ledger.contributed` is true, one line under the report says the plan, review and blocked details come from this machine only.
   - **Warnings**: each entry in `warnings` is one line under the report, as given, because it names a PR whose commits the host did not return and the report is missing them.
5. **Ask what is next**, in one `AskUserQuestion` with `multiSelect`.
   It offers:
   - the carry-over, which is the tasks whose `state` is neither `shipped` nor `closed`, minus the moved tasks below
   - the open tasks assigned to the user, per project, minus the carry-over
   - free text, through Other

   A project's assigned tasks come from the Assigned adapter that **Which instructions apply** picks for it: the person's, else its overlay's.
   With neither, a project on a GitHub tracker uses `f10 -C <its first checkout> task search "is:open assignee:@me"`.
   A project with no adapter and no such search gets one line saying only its carry-over is offered, and why.
   GitLab is one such case, because its search is text only, and so is a driver that may ignore the query.

   Put at most four options in a question, and at most four questions in the ask.
   The carry-over comes first, then the assigned tasks project by project in the JSON's order, each project's tasks in its tracker's order.
   Name what did not fit in one line.
   The answers become the report's **Next** section, each task linked as in point 4.
   **Moved tasks come first in Next, and are never offered.**
   A project's `moved` are the tasks the person put off to a later day, so they already said these are next.
   Each gets one line: the task linked as in point 4, then how ready it was, its reason and its window.
   Write those in plain words, such as "ready, only the merge is left, merge before 07:00 Europe/Kyiv".
   Print a window's times in its own `zone`, and name the zone.
   A moved task with an empty `title` gets its title as point 3 resolves one.
6. **Print** the whole report as one fenced `markdown` block, so it copies with its links intact.
   Print it this way even where a Deliver adapter is named.
7. **Deliver**, only where **Which instructions apply** picks an adapter.
   Deliver a draft of the same report, Next section included, in the markup the adapter takes, such as HTML links for mail.
   - **Draft, never send.**
     Call only the adapter's operation that creates a draft, never its send.
     An adapter that can only send, such as a `send_message` tool or a command that posts, is refused.
     The refusal is reported as a fallback, naming that the adapter would send.
   - **Links come from the report**: the JSON's urls and the tracker urls of point 3.
     Never re-read them from the delivered draft, because mail clients rewrite links.
   - **A skill or MCP adapter only delivers.**
     Its input is the rendered report and the destination.
     A skill that collects its own activity, such as one reading git for a daily status, is not a Deliver adapter, because it would draft a different report from the one printed.
   - **On success**, print a `draft` row: the draft's url when the adapter returns one, else its id.
     Name the destination in prose beneath it.
   - **A failure falls back instead of failing the run.**
     A missing tool or skill, missing auth and an erroring command all fall back.
     Report the fallback in the failure block's labels (`conventions/core.md`) under the header `f10 · standup delivery fell back`, with the error verbatim and `next` naming the fix, such as authenticating the MCP server.
     Point at the printed report as the text to send.
     Retry and substitution follow the core's failure points 2 and 3, so a failed Gmail adapter is never retried through another mail tool.
     The badge stays as it was, and the period is still marked, because the report was printed and read.
8. **Mark** the period as reported, only for the default period, where `period` is `last_standup` or `last_working_day`:

   ```
   f10 standup mark --since <the JSON's since> --at <the read time>
   ```

   `--at` is the read time, so work done while answering point 5 falls into the next standup.
   `--since` and `--week` are look-backs, so they leave the stored standup alone.

**Driven** (`modes/driven.md`): there is no questionnaire, and nothing becomes an ask.
The Next section lists the moved tasks, then the carry-over tasks, and says assigned tasks were not offered.
A driven run never marks, because nobody read the report.
It never delivers either, because the adapter's permission dialog would stall a pane nobody watches.
One line under the report names the adapter that was not called.

**On failure:** when `f10 standup` fails, report its stderr verbatim in the core's failure block, and do not mark.
It fails, for example, when the plugin's `f10` has no binary (it says so in one line), when git has no `user.email`, when a host CLI is not logged in, or when `~/.f10/standup.json` is unreadable.
A Deliver adapter that fails is point 7's fallback, not a run failure.
A `mark` that fails after the report printed leaves the report valid.
Say so, with its stderr, and say that the next standup starts where this one did.

Overlay: a `--- overlay: standup.md ---` section, printed apart from this text, extends this step and wins where the two differ.
