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
