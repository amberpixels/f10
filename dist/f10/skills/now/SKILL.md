---
name: now
description: "f10 now skill - Now: the few tasks on the project's table, proposed from the board, the PRs and the handoffs, saved as data and opened as f10 web's Now page with a timeline, the tasks ordered by what is closest to done, what must land first and the candidates to add; run again it refreshes the list, takes nothing off and keeps what you changed. Use when the user says \"/f10:now\", asks what to work on now or next, what to merge and in what order, for a plan of today's merges, or to update the list."
allowed-tools: Bash, Read
argument-hint: "[<steering>]"
---

# f10 · now

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `-C <checkout>`: another project's list, by path, or by name once `F10_ROOTS` is set.
  It is passed to every `f10` call of the run.
- Any other text is steering for the proposal, in the user's words, such as "nothing touching billing" or "FT-12 first".
  It wins over the step's own defaults, and never over a change the person made on the page.
- No argument: Now for this checkout's project.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" now`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the now step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **now** step.

**Exit**
- Stop at Now as saved, printed, and opened in f10 web.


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
