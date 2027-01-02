# Concepts

These are the terms the skills and the other docs use.
The README keeps a line or two for each, and this page holds the rest.

## Pipeline

### Step

A step is the unit of work, one file in `steps/*.md`.
Skills are thin routers over steps.
[Skills and steps](skills-and-steps.md) says which lines belong in which.

### Flow

A flow is the list of steps a task runs through, in order.
A project declares its flows under `flows:` in `project.md`, and `f10 flow` lists them.
With none declared, the flow is `plan implement pr finish`.

`plan` leads a flow, and it runs only for a task with no plan file.
`/f10:ship` runs the entries after it.
A flow with no leading `plan` skips the plan file, and for free text it skips the ticket too.

An entry can take an argument after a colon, such as `review:local`, `review:ci`, `cleanup:comments,prose` or `deploy:staging`.

- `review:host` runs the host's own code review, shaped into the same findings.
- `review:local+ci` runs both reviews, with one resolve.
- `local+ci?` runs the CI review only where a remote reviewer is declared.
- A pace's `reviewers: 2` dial, or `/f10:review <id> pair`, gives round one two blind reviewers at once, whose findings are joined into one file. It is off by default, because it costs a second review.
- A `judge` entry before `implement` judges the plan, and one after `implement` judges the change.
- A name with no generic step, such as `e2e`, is project-defined, because its `.f10/instructions/<name>.md` *is* the step.

Brainstorm, debug, judge, demo, explain, handoff, catchup and audit also run on their own, whenever you ask for them.

`f10 start` runs the `default` flow.
`--local` runs `local`, and `--flow <name>` runs any other.
[Flows](project-setup.md#flows) and [Paces](project-setup.md#paces) cover declaring them.

### Brainstorm

Brainstorm is the optional conversation before capture.
It is about what to build, whether to build it, and in which shape.
It takes a raw idea or a task already written, and after `/f10:read` it goes on with the task you read.
It opens no run, and all it writes is the settled shape, on the task.
On a tracker task it offers to rewrite the task's text, and you see the whole new text and approve it first.
The original request stays word for word in a callout at the top, and the text below it is the task from then on.
You can have the shape posted as a comment instead, which is also what a tracker that takes no rewrite gets.
It ends in a shape you hand to `/f10:plan` or `/f10:capture`, or in the decision not to build.

### Judge

Judge gives a verdict on an idea, a task, a plan, a PR or a commit range.
It weighs whether the problem is real or only stated, and whether the change treats a symptom or the cause.
It also weighs what already exists, and what shape would last longer.
`--blind` runs it in a fresh agent that never saw the conversation.
Ship's plan judge always runs blind, so the session that wrote a plan never grades it.
A plan's stated costs are claims the judge rules on, not costs already accepted, and a task's claims about the code are checked, not taken as given.

Inside a flow, proceed continues the run and stop ends it blocked.
The other two verdicts, proceed with changes and rethink, open a discussion that ends in your call.
With `stale_after: 3w` in the frontmatter, a task older than three weeks is judged before it is planned.
Only a proceed verdict then lets the plan go on.
The judge creates nothing.

### Review

Review is the bug hunt, in two halves: review and resolve.

`review` gives the full diff to a **blind** reviewer, one that never saw your session.
That reviewer is the default when the project declares nothing.
It checks four core categories: correctness and logic, architecture and guidelines, security and performance, and tests and docs.
It ranks what it finds by severity, reports every blocker and major finding and at most three of the rest, and says how many it left out.
It skips style unless style affects correctness.
The findings go to a **findings file**.
A project adds categories under `project.md → Review`, each with a source-of-truth file, and lists what never to flag.

`resolve` gives each finding a verdict: `fix`, `skip` or `ask`.
It also writes what a fix changed, and an `ask`'s question with your answer.
The commit that carries a fix writes its own sha under the finding, so f10 web can show the change.
`+note` adds a code comment, and `+reply` answers the reviewer.
Resolve verifies the fixes again and puts every `ask` to you in one questionnaire.
Your stated choice beats the reviewer.

One round is the default.
A second round runs when round one fixed six or more findings, when the run's pace says `review: { rounds: 2 }`, or when you ask for it.
The second round reports on every prior finding first.
There is no third round, so whatever is still open goes to you.

A review is local (before the PR) or CI or human (after it), and each flow places it or leaves it out.
A `review` entry in a flow runs both halves.
With no `review` entry, ship stops at the PR.

### Demo

Demo shows *what was built*, so you know what code you did not write does before you merge it.
It says what changed in plain words.
Then it runs a **demo script** that takes screenshots and writes a `report.html`.
The project chooses whether that page is kept locally, published as a private page, or both.
With `--hands-on`, it seeds the state and hands you the running app instead.

The executor, which runs the app for the demo, is declared and never guessed.
In a project that declares services, the app is started through them, so the demo, the person and f10 web share one server.
For a project with no `demo` overlay, demo proposes one from the project's e2e config, dev-server recipe, seed task and test user.
It writes that proposal to `.f10/instructions/demo.md`.
The overlay also says where reports go: a local file, a private published page, or both.
`--publish` or `--local` overrides that for one run.

A demo takes one shot per claim.
It takes a before and after only where something visible already existed.
Its report has rows only for the artifacts it wrote.
A demo hunts no bugs and gives no verdict.

### Explain

Explain answers *what is this*, for a reader who knows the codebase.
A change becomes two to five **pairs**, each saying what something was and what it is now.
A concept, file, package or function gets three or four sentences from the code.
It runs nothing, and the one file it writes is its own record.
It costs less than a demo, so run it first.

### Catchup

Catchup brings a branch up to date with its base.
The base is the branch `f10 start --after` recorded, else the default branch.
It merges or rebases, as the `catchup: merge | rebase | off` frontmatter key says, and it rebases by default.

Catchup keeps both sides' intent.
Lock files are regenerated.
Only the files that are truly ambiguous are put to you, in one questionnaire.
A red verify after a clean integration is a semantic conflict, and catchup settles it the same way.
A run with nothing to settle is a correct run.
Ship also catches up on its own when the base moved.
It does so before implement, before each `pr` entry, and before a `judge` entry that comes after implement.
Ship hands off to catchup when it meets a conflict.
Catchup pushes nothing.

### Convention

A convention is a rule every step obeys, kept in `conventions/`:

- `core.md`: the procedure the preamble prints and the `--help` and `--dry-run` arguments.
  It also holds how a run talks, stealth, and the failure block.
  Every skill that runs a step carries it.
- `voice.md`: how a run talks and how f10 writes, in full.
  Cleanup and its rules check carry it, because they judge prose against it.

Everything else a run used to read as a convention is now either a command's behavior or the procedure `f10 workbook` prints, so the skills no longer carry it.
The rest of this section is the reference for maintainers, and no run loads it.

#### The procedure

`f10 workbook <skill | step:<name>>` prints a skill's or a step's commands in order, filled in from the repo's facts.
A skill's preamble prints the skill's procedure under the facts block, so a run reads it without a turn of its own.
A step file holds only what the model judges, such as what makes a good title, plan, finding, verdict or report.
The command reference (`f10 help --agent`) is no longer inlined.
A run reads `f10 <command> --help` when it needs a flag.

#### Reading the project load

- `storage root:` is absolute, and a run uses it verbatim.
- The main checkout's instructions print first and a worktree's on top, and the last statement stands.
  A field the worktree does not mention keeps main's value.
- Inferred defaults fill what `project.md` leaves out.
  They are the host from the remote, the task id prefix from the project name, the stack from its build file, and verify.
  `f10 init` writes them down.
- A step that spawns a subagent passes the Agent tool the `model` and `effort` its profile line names (`f10 agents`).
- The `verify:` line reads `declared (<layer>)`, `detected`, `judgment` or `absent`.
  A `judgment` or `absent` line is the run's to settle, and its report names the commands it chose.

#### Commits and task references

- Every committing step commits through `f10 commit --step <step>`, which adds the `Task:`, `Step:` and `Review:` trailers ([traces](traces.md)) and commits nothing when it cannot.
- Text that leaves the machine names a task by its title: a first mention in a PR or task body links it as `<ID>: <title>`.
  `f10 pr create`, `pr edit`, `pr comment`, `task create`, `task comment` and `task rewrite` link a first mention left bare.
  `f10 refs link <file>` does it for text f10 does not send.
- A title or a commit message names another task as `<ID> (<title>)`.
- An `After:` line holds one id, because the binary parses it.

#### Reports and badges

- A success report opens with a facts block that `f10 task report` prints.
  The block has aligned labels, a `↗` cell for a url, and bare urls and absolute paths.
  It holds the files kept for the task, which the command finds, and the rows the run adds, such as the PR.
- A failure prints the block `conventions/core.md` gives, plain-fenced and colonless.
- The badge is the run state per phase (capture, plan, ship).
  Its states are `running`, `done`, `failed`, `partial`, `prior`, `skipped` and `blocked`.
  Hooks open and close phases.
  The procedure names the calls a step still makes, such as a stop, a leaf or a note.
  `f10 stats` times each step from these calls.

#### Latency

A run's cost is its turns, not its commands, so independent calls go in one message and a mechanical sequence is one call.
An outward-facing call (a push, a PR or a deploy) travels alone, after anything that could veto it.

#### When a driven task halts

The daemon reads how far a turn got from the branch, the PR and the task's files, whoever prompted the turn.
A turn that stopped `failed` or `partial` is a failed attempt, and the daemon sends the step again.
A prompt held back by a draft in the agent's input box is not a failed attempt.
The daemon sends it again on a later poll once the box is empty, and `f10 status` shows the wait.
A turn that ended without its report is a failed attempt when the hooks saw it end and the pane shows Claude's input box.
The hooks see a normal end through Stop, and an end on an API error through `StopFailure`.
The daemon sends the step again from where the branch stands, and `f10 status` shows the resend.
A turn that reported and left a shell running still shows as working in Herdr, and the daemon goes on with the task all the same.
It does so only when the hooks saw the last prompted turn end, nothing but shells and monitors is left running, and the pane shows the input box.
Otherwise it waits, and five minutes after the report the batch's log and `f10 status` say that the task is stuck and name what is left running.
The task halts only in these cases:

- **An ask.** The task waits for the answer (`modes/driven.md` → The answer).
- **No progress.** The same action failed three times in a row, and git, the PR and the task's files did not change between the failures.
  The halt names the action and lists every attempt with its reason.
  A failure after which the state moved starts the count over.
- **A decision.** A run stopped `blocked` without an ask, such as a judge's stop or a stale task's verdict, halts at once, because sending the step again would roll the decision again.
- **A stall whose pane may hold a dialog** (`modes/driven.md` → A turn ends at its report), or a prompt the agent never took.
  The branch does not explain the stop, and no hook saw the turn end, or the pane shows no input box.
  The task halts, because typing into a pane that may hold a dialog could answer it.
- **Checks at finish.** A head whose checks failed is sent to the task's agent as `/f10:ci`, shown as `triaging checks`, and finish reads the checks again once the triage reports.
  It halts when the step asks, or when a triage leaves the same red head with no new fix or rerun recorded, naming the failed jobs.
  A head whose checks are still running holds the task as `waiting for CI`, and finish runs again each poll.
  It halts once the same head has been pending for 20 minutes.
  A push starts the wait over, because the new head has checks of its own.
- **The daemon's own environment fails**, because sending the step again cannot fix it.
  It covers a git read that fails, a workspace that is gone, a base task that halted, or a task another batch holds.

### Mode

A mode is a way of running a skill that changes how it executes, kept in `modes/`:

- `driven.md`: `--driven`, a run prompted from another session
- `forward.md`: a task id that another worktree holds
- `binary.md`: a skill that only runs the f10 binary and relays its output, as board, finish, inbox, read, resume, start and status do.
  `/f10:start --propose` is the exception, because it runs the propose step and so carries `conventions/core.md`.
- `paced.md`: `/f10:explain --paced`, an explanation one beat per turn

`--help` and `--dry-run` are two lines of `conventions/core.md`, because a dry run is the procedure printed and not run.

## Start vocabulary

`f10 start` runs tasks, and these words name what it runs.
Each word has one meaning in start's commands, its messages and its docs.

- **entry**: a task or a bundle, which is one branch, one agent and one PR.
  Where start is the subject, a unit of a flow is written "flow entry", so "entry" alone never means that there.
  The pages about flows and about ship say "entry" for a flow's unit, because no task entry is in sight there.
- **bundle**: several tasks in one entry, typed `A+B`.
  The first task is the lead, and the others are its riders.
  The members ship in one PR, and nothing orders the work inside it.
  A bundle also gains members after it started: the task of a PR merged into its branch, and a task added with `f10 bundle add`.
  Its PR finishes every member it delivers.
- **sign-off**: one person's acceptance of a task's work, kept beside the task.
  A PR is not ready to merge while a task it delivers still waits for one.
- **base**: what an entry comes after, which is another entry or a branch.
- **stack**: an entry on one base, typed `B@A`.
  It is opened at the base's first commit, and its finish waits for the base's.
- **chain**: a line of stacks, each one's base the entry before it, typed `A,B,C`.
- **join**: an entry with several bases, typed `C@A@B`.
  It waits until every base has merged, then branches from the default branch.
- **proposal**: what `f10 start <ids> --propose` prints, which is the bundles, the order and the one command to run, the order spelled in it.
  It starts nothing.
- **level**: one row group of a proposal, holding the entries whose bases all sit in earlier levels.
  It is not a stage, which is a unit of a task's plan.
- **batch**: the tasks one `f10 start` started, kept as a record so that it can be stopped and resumed.
  Any task id of a batch names it to `f10 stop`, `f10 resume` and `f10 daemon logs`.
  A task outside the daemon's hands (a discussion, a `--local` run, a halt, skills run by hand) goes back to the daemon with `/f10:resume` in its own pane.
  A task halted in a batch that still runs goes back into that batch, with the tasks halted on it, by `f10 resume <id>` or `/f10:resume`.
- **driven**: the mode of an agent working through its flow without the user, prompted by the daemon skill by skill (`modes/driven.md`).

The daemon is the per-user process that prompts a batch's agents.
With `--foreground`, `f10 start` does that itself.

## Artifacts

### Task

A task is the tracker item.
Its **task id** names every artifact downstream.
Its **kind** is `feature`, `bug`, `refactor` or `spike`, and the plan records it.
f10 reads the kind from the steering, a label or the description.
Only the steering or a label can make a task a spike, because a spike skips the PR.

- A bug's cause is confirmed before it is planned, by a reproduction or by evidence such as logs, records or history.
  Its fix starts with a test that fails first.
- A refactor proves that behavior did not change, with tests green before and after.
- A spike is a research task that answers a question.
  Its run ends at a spike report, and its code is never committed.

### Stage

A stage is one ordered unit inside a plan file.
It is not a step and not a skill.

### Plan file

The plan file is `<storage root>/plans/<TASK-ID>.md`, which hands the work from plan to ship.
The storage root (see [Storage](#storage)) is anchored to the checkout root, whatever directory you launched from.
A plan that exists only in chat is a failed run.
A superseded plan is archived, never edited.

The plan closes with **Consequences**, which says what the chosen design costs and when to revisit it, and then **Gaps**.
Its `Design:` line says small, normal or large, by how much the implementer still has to design.
It does not say how big the task is, which is the task's own size ([cli.md](cli.md#task-size)).
A small plan is one stage, and its Consequences and Gaps are one-liners ending in `- none`.

### Findings file

The findings file is `<storage root>/reviews/<TASK-ID>/<round>.md`, which carries a review to resolve.
It holds the reviewed sha, then one block per finding.
Each block has a title, a summary, the file and line, the category and a concrete fix.
Resolve appends its verdicts and never edits the reviewer's text.
A task has two rounds at most.
The findings files stay in the checkout's `.f10/` until `f10 finish` moves them to the archive with the plan, closing the review series.

### Verdict file

The verdict file is `<storage root>/verdicts/<TASK-ID or slug>/<n>.md`, one per judge run.
It opens with a header that holds the subject, the verdict and its reason.
In a ship run, the header also records what the run decided.
The argument follows the header.
An idea with no task files its verdicts under a slug of the idea.

### Spike report

The spike report is `<storage root>/spikes/<TASK-ID>.md`, what a spike's run ships.
`f10 spike save` writes it and creates `spikes/` on first use, so a project that never runs a spike has no such dir.
It holds the question, the answer, its evidence, the recommendation and the follow-up tasks.

### Audit report

The audit report is `<storage root>/audits/<YYYY-MM-DD-HHMM>-<sha7>.md`, one per `/f10:audit`.
Its header records the branch and the sha the audit ran at.
The next audit with no window starts from that sha.
`f10 audit list` and `f10 audit show` read the reports, and so does the API.

Its bugs and its clusters' findings are in one fixed shape, which the audit step gives, so f10 can count them and f10 web can open each one.
Older reports hold other shapes. f10 reads those it knows, and shows the rest as text.
An audit started from f10 web or with `f10 skill start` runs in a worktree of its own and has no task ([Started skills](cli.md#started-skills)).
Once a finding becomes a task, `f10 audit link` ties the two in a `## Tasks` section at the end.

### Debug brief

The debug brief is `<storage root>/debug/<TASK-ID>.md`, what `/f10:debug` found on a task.
It opens with header lines that f10 parses.
`task` is the task id, and `reproduction` is the outcome or `not a bug`.
`cause` is the root cause as `file:line`, with its `confidence` beside it.
`regression of` is added once the origin is recorded.
Its body holds the report, the evidence, the root cause and the test that fails before the fix.
The file is how a later run knows the task was debugged.
`f10 finish` archives it with the plan, and the task's page on f10 web still shows it.
The preamble sends a bug with no brief to debug before it is planned.
The investigate step writes the plan's reproduction from a saved one.
A raw report's brief is saved under a short slug until `/f10:capture` makes its task and moves the file to the task's id.
`f10 finish` archives the brief with the plan, in `debug/archive/`.

### Explain record

The explain record is `<storage root>/explains/<key>.<time>.md`, one per `/f10:explain`, plain or paced.
An explain that f10 web or `f10 explain start` ran leaves one too.
The key is the task id, else a slug of the subject, and the time is UTC.
A second explain of a subject gets a file of its own, and no record is ever replaced or deleted.
One only gains the questions asked about it later in f10 web, with their answers.

It opens with header lines that f10 writes:

- `subject`, `asked` (the words that framed the question), `task` and a `path` per file or folder explained
- `branch` and `commit` it was written at, with `uncommitted: yes` when it read work no commit held
- `written`, `session` and `agent`
- `mode`, plain or paced, and for a paced one `read: <n> of <total>`
- for one the daemon ran, `about`, such as `task FT-12` or `path cli/stack`, and `given`.
  `given` is a hash of the diff, the task and the plan it was made from.
  The two say whether it still answers the same question.

Under them come a title, the subject and the **beats**, each under a `## <n>` heading.
Each question a reader asked stands with its answer under the beat it followed, and `## Settled` says what the answers changed.
So a saved explain reads whole or a beat at a time, and neither calls a model.
A record from before the header existed is listed and read as plain text.

`f10 explain list` and `f10 explain show` read the records, and so does the API.
Each says how far the code has moved since: the commits on its branch, or only those that touched its paths.
A branch that is gone is said to be gone.

While the daemon runs one, `<storage root>/explains/runs/<id>.json` says since when, and how it ended. It stays a week. A run that fails or is stopped leaves no record.

A paced run keeps `<key>.<time>.draft.md` while it goes on.
Inside Herdr, `f10 explain read` runs in a split beside the chat, shows the beats and writes the record.
Reading the next beat then costs no model turn, and the chat stays usable.
A draft abandoned for a week becomes a record at the next paced run.

### Gap

A gap is a decision only you can make.
The plan records each gap with a default, so the plan can always ship.
Filling the gaps is one optional questionnaire.
The plan step (`steps/plan.md` → Gaps) gives the section's shape.

### Shipment

The shipment is what a ship run leaves, named by the flow's last step:

- `implement`: verified code
- `commit`: local commits
- `push`: pushed commits
- `pr`: an open PR/MR
- `deploy`: a running environment

A spike's shipment is its spike report.
A project whose flow has no git step still ships.

### Task card

A **task card** is one task with everything that hangs on it.
It holds the task's tracker entry, its PR, its demo report and its plan.
It also holds its verdicts, its findings with how each was settled, its handoff and the tasks it depends on.
f10 web draws one page per card and reaches it from **Tasks**, whose foot lists the project's tasks with the person's own first.
A card leaves out a part that does not exist, and still finds the files of a finished task in the archive.
`f10 web` opens it at Tasks ([web.md](web.md)).

### Service

A **service** is a command a project declares to run while a task is worked on, such as its web app.
One started through f10 is a **run**, which has a state, a port, an address and a log.
A run belongs to a task, or to the project when its service is shared.
A **server started outside** is one f10 did not start, found by its listening port and its folder, and listed with an address and no log.
`f10 service` and f10 web's Apps page show both ([cli.md](cli.md#services)).

### Now

**Now** is the few tasks on a project's table, in order.
It is one standing list with no date. A task stays until it is finished, put off or sent back, and no clock takes it off.
Each task is in a group such as "merge now" or "read closely", and names what must land before it.
`/f10:now` proposes tasks for Now, and f10 web's Home shows them by whose move each is, with a timeline of their merge order under View.
A proposal adds and refreshes, and takes nothing off.
A project with working days reads the same list by the day (`docs/project-setup.md`, **Working days**).
It then has a date, says what is left over, and brings back what was put off.
Now is folded from a record of every change, so what a person changed outlasts any later proposal.
A task finishes when the host says its request merged or when `f10 finish` closes it, never by a click.
The **Day** is what Now replaced: a plan for one date. Saved Days can still be read, under What was finished in f10 web.

While a page of f10 web is open and visible, the daemon keeps what it shows current.
It reads the project's open requests in one batch every twenty seconds, and asks the tracker what changed every minute.
What moved is recorded.
For a request that is a merge, a close or a push, checks turned red or green, a review, or a conflict.
For a task it is a new tracker status.
The page hears of it through the event stream and reads the saved board again.
The saved board has the recorded changes laid over it, so a merge shows within a minute with no reload.
With no page open, or with the page hidden for over a minute, the daemon makes none of these reads.
A source that fails is read less and less often until it answers, and a rate limit holds the reads until the host says it resets.
The page says how old each card's facts are meanwhile.
A task put off heads the candidates, with its reason, since when and how ready it was.
`f10 standup --json` carries it (`docs/cli.md`, **Now**).

The **pick** is how a morning starts.
`/f10:standup` offers the tasks close to done and the ones to start on one page of f10 web, each with why, and waits.
The person ticks tasks, edits the report's Next section filled from them and confirms, or answers in the chat instead, and the first answer wins.
The standup then drafts the report and arranges Now, with each ticked task in it as the person's own choice (`docs/cli.md`, **The morning's pick**).

## Project binding

### Project instructions

The project instructions are `<checkout root>/.f10/instructions/`, which holds `project.md` and optional per-step **overlays**.
`project.md` keeps typed facts in its frontmatter and prose below it.
A linked worktree's instructions layer on top of main's, unless they declare `layering: replaces`.

### Layers

A project's instructions extend the generic steps in layers, and a later layer wins over an earlier one.
The layers come in this order:

1. the generic step
2. `main/project.md`
3. `main/<step>.md`
4. `worktree/project.md`
5. `worktree/<step>.md`

Under a team's edition that bakes facts in, the edition's own `project.md` is read before `main/project.md`.
A later layer may restate what it holds and may not change it: a different value is an error, never an override ([editions](editions.md#what-an-edition-bakes-in)).

Inferred defaults fill in only what no layer declares.
[Reading the project load](#reading-the-project-load) above holds the full contract.
The loader prints all of it in one bundle, the generic step files included, so a run never reads `steps/` by hand.

A worktree with no instructions of its own takes main's whole.
A worktree that declares `layering: replaces` shuts main's out.
Plans never layer.
They go to the storage root, which by default is the main checkout's `.f10/`, so every worktree shares them.

### Role

Each step runs under a base role.
A project can replace the base role, always or by area (`= senior marketing analyst` on report work).
It can also add roles, always or by area (`+ senior UI/UX engineer` when the task touches user-facing UI).
The investigate step settles the areas and the base role, and the plan file records the roles for ship ([Roles](project-setup.md#roles)).

### Adapter

An adapter is how a capability, such as "fetch a task", "open a PR" or "verify", binds in a project.
It is a skill or a CLI command.
f10 names the capability, and the project supplies the adapter.

### Remote review

A remote review is a review that CI or a human posts on the PR after it opens.
`project.md → Review` declares it in four facts: who posts it, where it arrives, what triggers it, and what marks it done and handled.
It also declares the mark a settled review gets.
`f10 init` infers these facts from a Claude Code review workflow, and `f10 review pick|wait|ack|settle|trigger` acts on them.

- `/f10:review <id> ci` reads the latest remote review in, triggers a new one, or hands it to `/f10:resolve <id> ci`.
- `/f10:resolve <id> ci` reads the review in, settles it and marks it.

A declared human reviewer answers the asks on a remote review.
A local round's asks come to you.

### Visibility

Visibility is `stealth` (the default) or `public`.
Stealth work reads as if f10 never existed: commits, PRs, tickets and code comments never mention it.
Under stealth, `.f10/` stays untracked through `.git/info/exclude`.

### Storage

Storage is where the plans, findings and other files live.
`in-repo` is the default: the main checkout's `.f10/`, shared by every worktree.
`out-of-tree` is `~/.f10/<project>/`, which holds the instructions *and* the plans for every worktree.
It puts nothing inside the project directory.
f10 uses it when the repo has no `.f10/instructions/`.

The root's `state/` holds f10's own bookkeeping: the batch records and task leases, the janitor's stamp, a deferred pull, the watcher's last reports and the files tracker's lock.
f10 writes and rebuilds these files, and the user never edits them.
A root from an older release has them at its top level, and the first f10 command that reads the root moves them into `state/`.
An entry an older binary still holds a lock on stays where it is until that lock is released, so both binaries keep locking the same file.
