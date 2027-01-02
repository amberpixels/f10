---
name: standup
description: "f10 standup skill - a status report of what you did since your last standup, built from your commits and PRs grouped by task: a section per day, upkeep folded into one line, reviews of others' work, and a Next section picked once, on f10 web's page or in the chat, which also puts the picked tasks into Now, drafted through the adapter your settings or the project's overlay names. Use when the user says \"/f10:standup\", asks for a standup, a status report or a daily update, or what they did yesterday or last week."
argument-hint: "[--since <date> | --week] [--group <name>] [--chat]"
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
- `--chat`: ask what is next in the chat, with the questionnaire, and open no page.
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
- Stop at the printed report, its draft where a Deliver adapter applies, Now where a pick was answered, and the marked period.
- A run that opened a pick ends its first turn at the printed link and offer, and goes on when the answer arrives.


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
5. **Ask what is next**, once, in one of two ways.
   **The page** (point 6) is the way a run asks unless it is driven or has `--chat`.
   **The questionnaire** is the other way, and the rest of this point describes it: one `AskUserQuestion` with `multiSelect`.
   Both ways offer the same tasks:
   - the carry-over, which is the tasks whose `state` is neither `shipped` nor `closed`, minus the tasks put off below
   - the tasks to start, per project, minus the carry-over
   - free text, through Other

   A project's tasks to start come from its pool of candidates, which is the list the person sees on f10 web's Candidates page: `candidates` in `f10 -C <its first checkout> now inputs --json`.
   Take the ones whose `rule` is `backlog` or `related`, in the pool's order, and use each one's `why` as the reason it is offered.
   A task the person marked as not a candidate is not in the pool, so it is never offered.
   A row with `not_candidate` is left out of the carry-over's offer the same way.
   **Which instructions apply** may pick an Assigned adapter for the project, the person's or else its overlay's.
   Its tasks are added after the pool's, minus the ones already offered, because the adapter is the person's own instruction.
   A project whose pool holds no such task and that has no adapter gets one line saying only its carry-over is offered.

   Put at most four options in a question, and at most four questions in the ask.
   The carry-over comes first, then the tasks to start project by project in the JSON's order, each project's tasks in the pool's order.
   Name what did not fit in one line.
   The answers become the report's **Next** section, each task linked as in point 4.
   **The tasks put off come first in the offer.**
   A project's `put_off` are the tasks the person took off Now in the period, each with its reason and how ready it was.
   Offer each with both in plain words, such as "put off: users are on. Ready, only the merge is left".
   They are offered and not taken as next, because only the person brings one back.
   A task put off that has an empty `title` gets its title as point 3 resolves one.
   In a project with working days an entry also has the date it is back, as `back_on`.
   One with `back: true` is on the table again by the person's own word: list it under Next as in Now already, and do not offer it.
   One without it says when it is back: "on the next working day", or the date where `day_named` says the person gave one.
6. **The page** asks the same question in the browser, and its answer also puts the ticked tasks into Now (`steps/now.md`).
   The question it opens is a **pick**: the tasks offered, the report, and one answer.
   The page and the chat can both answer it, and the first answer wins.
   - **Read each repo's board**: `f10 -C <checkout> now inputs --json` for every `repos[].checkout` of every project, which is the call point 5 takes the candidates from.
     Its `rows` give each task's stage, next move and request, its `now` gives the list as it stands, and its `candidates` give the tasks to start with why each is there.
   - **Write the offer** to a file in the session's scratch directory, as JSON with `report` and `projects`.
     `report` is the whole report of point 4 as markdown, with one line `<!-- next -->` where the Next section's lines go, under its heading.
     Each of `projects` has the project's `name`, a `heading` line for its tasks in the Next section, and its `tasks` in the order to show them.
     Each task has:
     - `task`: its `id`, its `title` and its tracker `url`, as point 3 resolved them.
     - `checkout`: the checkout of the repo whose Now the task goes to. That is the repo its request is in, and for a task with no request the project's first `repos[].checkout`.
     - `section`: `near` for a task close to done, which has an open request, a saved plan or a run in progress, or was put off. `start` for a candidate to start.
     - `why`: one line on why it is offered, in the board's words, such as "its request is green and reviewed".
       A task to start takes the candidate's own `why`, such as "backlog" or "follow-up of Three quick repairs".
     - `line`: the task's line of the Next section, as point 4 would render it, link included.
     The tasks are the ones put off, then the carry-over, then the tasks to start.
     One with `back: true` is left out of the offer, and its line stands in the report's Next section already.
     The `why` and the `line` of one put off carry its reason and how ready it was.
   - **Open the pick**: `f10 now pick open <file>`.
     It prints `pick: <id>` and `link: <url>`, and opens the link in the browser.
     Three other outcomes each change the way:
     - `page: none - <reason>` means no page can open. Ask with the questionnaire, and repeat the reason in one line under the report.
     - A refusal that names an entry of the offer is fixed and sent once more. A second refusal means the questionnaire, with the refusal in one line under the report.
     - `answered: <id>` means an answer given on the page earlier today is still waiting for a standup. Run `f10 now pick wait <id>` in the foreground, take the answer it prints, and ask nothing.
   - **Print the link, then the offer as a numbered list**, under each project's name.
     The list has the tasks close to done, then the tasks to start, each with its reason.
     One line above the list says the answer can be given on the page or typed here.
     The list is what a reply in the chat chooses from, so it is printed even though the page shows the same.
   - **Wait**: run `f10 now pick wait <id>` in the background, and end the turn. Open no `AskUserQuestion`.
     A harness that cannot run a command in the background cannot wait this way: run `f10 now pick cancel <id>` and ask with the questionnaire.
   - **When the turn resumes**, one of these happened:
     - **The wait printed an answer with `way: page`.** Its `text` is the report from here on. Print and deliver it as the person left it, and render nothing again.
     - **The person chose in the chat.** Stop the background wait first, so the answer does not start a second turn.
       Then map the reply to the list's tasks, and render the Next section with them.
       Write the answer to a file as JSON with two fields.
       `picked` holds one entry per project, each a `project` and its `tasks` by id.
       `text` is the whole report with its Next section filled.
       Send it with `f10 now pick answer <id> <file>`.
       `won: true` means this answer stands. `won: false` means the page answered first: use the `text` and `picked` it prints, and say so in one line.
     - **The wait printed an answer with `way: chat`.** That is the answer this run sent. Do nothing for it.
     - **The wait printed `state: cancelled`**, or failed. Ask with the questionnaire.
     - **The person wrote something that is no choice**, such as a correction to the report. Do what was asked, and leave the pick open.
       When the report itself changed, cancel the pick and open a new one from the new report.
   - **A `failed` entry in the answer** names a ticked task Now did not take. Repeat each in one line under the report.
7. **Print** the whole report as one fenced `markdown` block, so it copies with its links intact.
   Print it this way even where a Deliver adapter is named.
8. **Deliver**, only where **Which instructions apply** picks an adapter.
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
9. **Arrange Now**, only when a pick was answered, on the page or in the chat.
   For each repo that had a task ticked, run the now step's points 1 to 8 (`steps/now.md`) with `f10 -C <its checkout>`.
   The ticked tasks are already in Now as the person's own choice, so the proposal arranges them.
   It says what must land before what, and gives a note where a handoff calls for one. The binary orders them.
   A ticked task with no request goes in the group `to start`.
   An offered task the person left unticked is not proposed, unless the now step's own rules put it in.
   Then print each page's link, from `f10 -C <its checkout> web --now --link`, under the report.
   A proposal that fails to save does not fail the run, because the report is already printed and delivered.
   Name the failure under the report, with the command to run again.
   A run that asked with the questionnaire changes nothing in Now.
10. **Mark** the period as reported, only for the default period, where `period` is `last_standup` or `last_working_day`:

    ```
    f10 standup mark --since <the JSON's since> --at <the read time>
    ```

    `--at` is the read time, so work done while answering point 5 falls into the next standup.
    `--since` and `--week` are look-backs, so they leave the stored standup alone.

**Driven** (`modes/driven.md`): there is no pick and no questionnaire, and nothing becomes an ask.
Now is not changed.
The Next section lists the tasks put off, marked so, then the carry-over tasks, and says the tasks to start were not offered.
A driven run never marks, because nobody read the report.
It never delivers either, because the adapter's permission dialog would stall a pane nobody watches.
One line under the report names the adapter that was not called.

**On failure:** when `f10 standup` fails, report its stderr verbatim in the core's failure block, and do not mark.
It fails, for example, when the plugin's `f10` has no binary (it says so in one line), when git has no `user.email`, when a host CLI is not logged in, or when `~/.f10/standup.json` is unreadable.
A Deliver adapter that fails is point 8's fallback, not a run failure.
A `mark` that fails after the report printed leaves the report valid.
Say so, with its stderr, and say that the next standup starts where this one did.

Overlay: a `--- overlay: standup.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/now.md ===

# Step · now - Now proposed, saved and opened

Role: a **senior engineer planning merges for a colleague**, who will follow the list in order.
Input: the project, and any steering the user typed.
Output: Now saved as data, printed, and its page opened.
Its commands are in the procedure (`f10 workbook step:now`), which the skill prints or names.

**Now** is the few tasks on the project's table, in order, each in a group, with what must land before it.
It is one standing list with no date: a task stays until it is finished, put off or sent back.
In a project with **working days** the same list is read by the day.
It says what an earlier day left, and a task put off is back on its date by itself.
The inputs have `now.calendar` only in such a project, and what this step says of a date holds only there.
It is kept as a record of every change, so this step never edits a file.
It writes a proposal, and `f10 now propose` saves it.

**A proposal adds tasks and refreshes the ones there, and takes nothing off.**
A task you leave out stays on the list as it was, so say in the report what looks ready to put off, and let the person do it.

**The binary orders the list, from the board's facts, on every read.**
So the proposal never ranks tasks by how ready they are, and a task moves when its checks go green with no new proposal.
The order is, first to last:

- what must be done today, with working days
- what does not wait
- the least work left
- the smaller change
- the proposal's own order

The proposal says what only a reader of the task and its handoff can know.
That is which tasks, what must land before what, a change that deploys alone, a note and a judgment group.

**What the person changed stays.**
The page lets the person reorder tasks, change a group or a note, and add tasks.
It also lets them put a task off, with a reason, and send one back to the candidates.
With working days they can also name the date it is back and the time it should land, and mark a task as one that must be done today.
The binary keeps each of those over any proposal, so write the proposal for every task it should hold, and never copy the person's changes into it or work around them.
In the inputs, `yours` on a task names what the person set.
Propose around it: a task the person moved first stays first in your reasoning, and a group they picked is the group you reason from.

1. **Read the inputs** in one call: `f10 now inputs --json`.
   It reads the board fresh and prints:
   - `rows`: the person's own tasks on the board, and a teammate's task they took over by starting it on this machine (`taken_over`).
     Each has its stage, its step, its next move and its `holds`.
     The holds are the facts that keep a task from merging, such as `conflict`, `checks-red` or `review`.
     No other teammate's task is in the rows, and the binary refuses one in a proposal.
     A row's `pr` is its request, with checks, mergeability and review counts.
     A row's `handoff` is the path of the file that says what the change leaves for whoever ships it.
     A row with `members` is a bundle: one request that delivers several tasks, the row's own task leading.
     Propose it once, by that task, because Now draws a bundle as one task that opens to its members.
     Each member carries its own step.
     Where somebody has to accept it, it also carries the person and whether they did (`sign_off`, `given`).
     A bundle with a sign-off still owed waits for that person, so its note names the member and the person.
     A row with `off` is a task the person put off or sent back: leave it out, because the binary refuses it in a proposal.
   - `now`: the list as it stands.
     Its tasks carry how long nothing has happened to them (`moved_at`, `untouched`), and `many` says that too many are open.
     `held` entries are the tasks the person put off (`put_off`) or sent back, each with the reason and when.
     With working days, `calendar` holds the date and whether it is a working day (`working`).
     A task then says since when it is left over (`left_over_since`), and one that was put off and is back carries the reason and how ready it was (`carried`).
   - `candidates`: the pool the person sees on the Candidates page, closest to done first, each with `why` it is there.
     The tasks the person put off lead it (`put_off`), and are theirs to bring back.
     Beside the rows that could land, it holds the tracker's backlog (`rule: backlog`).
     It also holds the deeper tasks tied to open work, each with `rule: related` and the `related` task.
     A task the person marked as not a candidate is not in it, and is never proposed.
     Such a task can still be among the `rows`, where it carries `not_candidate`: leave it out, because the binary refuses it in a proposal.
2. **Read the handoffs** the rows name, all in one call, for the tasks that could land soon.
   A handoff names migrations, jobs to run by hand, settings, the deploy order and breaks for consumers.
   Those decide what must land first and the notes more than anything on the board.
   A row with no handoff has none: never write one here.
3. **Choose the tasks.**
   Now is for what can land soon: a request that is open, reviewed or close to it, with checks green or a known fix.
   Choose them from the rows and the `candidates`, so the person and you pick from one list.
   A task with no request is left out, unless it is only waiting to be opened and the user's steering asks for it.
   A `backlog` or `related` candidate is proposed only when the steering asks for it, by name or by what it is about, and then in `to start`.
   A task the person put off or sent back is left out of the proposal too.
   Now is meant to be a few tasks. With `many` set, propose no new one unless the steering asks.
   A task whose `yours` names `added` is in Now by the person's choice, such as a tick in the morning's pick or a start of the task. Always name it, with or without a request, so it gets its label and its place.
   A teammate's task gets in only by the person's word. When the steering names one, add it for them with `f10 now add <task>` before the proposal, which then places it.
   Never run that command for a task the steering did not name: a refused proposal means leave the task out.
   Write no list of what was left out and no reason for it: the page lists the other candidates by itself.
4. **Group them**, only where a judgment applies.
   A group is a short label for what the person does with its tasks, with one line of why.
   Three groups are read from the facts, and a proposal never writes them: `merge now`, `settle first` and `waiting`.
   A task with no group gets one of those, or `in progress`.
   Use the groups already there before coining one, and at most three of your own.
   These cover most lists:
   - `read closely`: mergeable, but the change is large or touches something that fails badly, and deserves a real read first.
   - `to start`: a task the person added that has no request yet, because they picked it to start.
5. **Say what holds a task's place.**
   The list is in the order you would work through it where nothing else decides, because that order breaks a tie.
   - `after` names the tasks that must land before one, and only where one change really depends on another landing.
     That is a stacked branch, a migration another change reads, or an order the handoff states.
     A branch is stacked when the row has an `after`, or when its request's `base` is another task's branch.
     Never use `after` for a preference.
   - `alone: true` goes on a change that must not share a deploy with another, as the handoff says.
     Such a task keeps the place you gave it in the list.
   - With no `calendar` in the inputs, never write `window` or `must`: both need a date, and the binary refuses them.
     A time goes in the note, such as "before users start at 07:00 Berlin time".
     Write one only when the handoff or the user gives it, and never guess.
   - With `calendar`, that time is a `window`, and a task can have `must`:
     - `window` has a `start` and an `end` as RFC 3339 times, and a `zone` as an IANA name.
       With only an `end` in this working day the task is one that must be done today, and a `start` keeps it at the place you gave it.
     - `must: true` goes on a task the user's steering says must be done today, and on no other.
     - What the person set for either holds over yours, as a group does.
6. **Write a note** for a task only when it carries something the person must know before merging it.
   That is a risk, a step to run by hand or a blocker, in one line.
   A note about a fact that can change names that fact in `note_while`, in the words of the row's `holds`, such as `"note_while": ["conflict"]`.
   The page then stops showing the note as true once the fact has cleared.
   A note about a step to run by hand or a risk has no `note_while`, and always shows.
   Name other tasks by title, and add the id in brackets.
   Most tasks need no note.
7. **Write a label** for every task: two to four words that name the thing changed, such as "theme and layout".
   The page's timeline prints it where the title does not fit.
   It tells the task apart from the others on the list, so no two tasks share one, and it never holds the id.
   The binary refuses a label over 40 characters and a label two tasks share.
8. **Save the proposal** from a file in the session's scratch directory: `f10 now propose <file>`.
   Its JSON holds two keys.
   Each entry of `groups` has a `name` and a `reason`.
   Each entry of `tasks` has a `task` and a `label`.
   Where they apply, an entry also has a `group`, a `note` with its `note_while`, `after` and `alone`.
   With working days it can also have `window` and `must`.
   The binary adds each task's request and the size of its change.
   It refuses a task the project does not know and a teammate's task the person did not add, naming the entry.
   It also refuses a task put off or sent back, and one that is finished or closed.
   It prints Now as saved.
   That print is in the binary's order, after the person's changes were applied, so it differs from the proposal.
9. **Open the page**: `f10 web --now`.
   It prints the link and opens it (`docs/web.md`).
10. **Report** the printed list in a fenced block.
    Then add one line per thing the person should know that the block does not say.
    Examples are a time that is close, a task left over for days, or a task that looks ready to put off.
    Then the link.

**Driven** (`modes/driven.md`): nothing is asked, and the proposal is made on the defaults above.
The page is not opened.
Run `f10 web --now --link` instead, and put the link in the report.

**On failure:** when `f10 now inputs` or `f10 now propose` fails, report its stderr verbatim in the core's failure block.
A refused proposal is fixed and sent once more, because the refusal names the entry.
A page that does not open is not a failure: the proposal is saved, and the report carries the link.

Overlay: a `--- overlay: now.md ---` section, printed apart from this text, extends this step and wins where the two differ.

Overlay: a `--- overlay: now.md ---` section, printed apart from this text, extends this step and wins where the two differ.
