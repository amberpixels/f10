---
name: start
description: "f10 start skill - start tasks without leaving this session, each in its own worktree, agent host workspace and agent, run through the project's flow by the f10 daemon: plan, ship, then finish when the flow ends in it; a list, a range or a parent runs every task, ordered by the body's After: lines or typed on the line (A,B stacks B on A, C@A@B waits for A and B to merge), a dependent once its base has a commit (under --plan, once its base's plan is saved), pausing once an agent asks and nothing else can move; --discuss or a PR link opens one agent that summarises and waits; --propose reads the tasks (or the tasks a description finds) in this session and prints the one start command that bundles and orders them, starting nothing. Use when the user says \"/f10:start <task-id | ids | id -- id | parent | PR url | #n> [--plan | --discuss | --local | --flow <name>] [--pace <name>] [--after <task-id> | --base <branch>] [--task <id>] [--agent <profile> | --model <model>] [--parallel N] [--propose]\", asks to start, run or ship one or several tasks in new worktrees, to run a parent's subtasks, to discuss a task before planning, to pick up someone else's PR, or asks what to bundle, run in parallel or order before starting a set of tasks, which --propose answers in this session and --discuss in an agent of its own."
allowed-tools: Bash, AskUserQuestion, Read, Grep
argument-hint: "<id>[@<base>...][:profile]... | <id>,<id>... | <id> -- <id> | <PR url> [--plan | --discuss | --propose] [--pace <name>]"
---

# f10 · start

Start tasks beside this one.
`f10 start` gives each task a branch, a worktree, a workspace in the agent host (Herdr today) and a claude agent.
The per-user f10 daemon then prompts each agent one skill at a time, marked `--driven` (`modes/driven.md`).
The tasks one `f10 start` started are a **batch**, and any of its task ids names it to `f10 stop`, `f10 resume` and `f10 daemon logs`.
An **entry** is a task or a bundle, which is one branch, one agent and one PR.
`docs/concepts.md` → Start vocabulary defines the other words: base, stack, chain and proposal.
The first skill is `/f10:plan` when the flow leads with a `plan` the pace keeps and the task has no plan file.
Then comes `/f10:ship`, which runs every other flow entry.
Then comes finish, when the flow ends in a `finish` flow entry.
The pace can skip that flow entry as it skips any step, and the project's `ceiling: { finish: off }` skips it under every pace.
A spike is closed after ship either way, because `f10 finish` closes it without a merge.
A plan the main checkout saved for a task stays where it is, in the storage root every worktree shares, and the agent ships it instead of planning again.
A dependent opens once its base branch has a commit, and its finish waits for the base's.
Under `--plan` a dependent opens once its base's plan is saved, because it designs against that plan.
Two starts open one agent, prompt it once and leave it to you: `--discuss` and a PR pickup, because their agent waits for a person.
This skill expands parents, runs the command (`modes/binary.md`), relays its questions and prints its report.
It runs no step, except **propose** under `--propose`.

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `<id>`: a task to start.
  A parent id expands into its unfinished subtasks (**Parents** below).
  A bundle, `ABC-1+ABC-2`, is one entry with one branch, worktree, agent and PR.
  It is keyed on the lead, and any member's id reopens it.
  Its finish closes the riders the PR body closes, and the report names the riders left open.
  `<id> -- <id>` is a range.
  It runs every id from the first to the last as a task of its own, each with its own branch and PR, ordered by their `After:` lines.
  A range takes no typed order and no profile on its ends.
- **An order** on the line, which wins over the tasks' `After:` lines and is never written to the tracker:
  - `A,B` stacks B on A, and `A,B,C` is a chain, the same as `A B@A C@B`.
  - `C@A` names A as C's base, so `A,B C@A` puts two entries on one base.
  - `C@A@B` is a **join**: it waits until A and B have both merged, then branches from the default branch, and its flow must end in finish.
  - A space means no dependency, and a profile comes last: `C@A:opus`.
- `<id>:<profile>`: that task's agent profile, which wins over `--agent`.
- `<PR url>` or `#n`: pick that PR up; its branch is checked out tracking origin's and linked to its task, and the agent summarises it and waits.
  A merged or closed PR is picked up the same way, for a post-merge review: checked out at the commit it landed as, on a local-only branch named for the task, the agent told the PR's state; `--plan` is refused on it.
- `--discuss`: one worktree and one agent, prompted without `--driven`; it reads the tasks and waits.
  A parent opens the parent's worktree and its agent shows the subtask tree; several ids open the first id's, and its agent reads them all.
- `<note>`: with `--discuss` or a PR, the words after the ids; the agent acts on it after its summary, then waits.
- `--plan`: plan every task and implement none.
  A later start without it ships the saved plans.
- `--flow <name>` / `--local`: the flow every task runs instead of `default` (`f10 flow` lists them).
  A rerun keeps the flow a task's branch already records.
- `--pace <name>`: the pace every task runs at (`docs/project-setup.md` → Paces).
  It is recorded on each branch over any earlier one.
  A rerun that names none keeps the pace a task's branch records.
- `--after <task-id>` / `--base <branch>`: one task's base, over its body's `After:` line.
- `--agent <profile>`: every agent's profile, laid over the agents map's `default` (`docs/project-setup.md` → Agents).
  It is `kind:model:effort` (`claude:opus:high`), `model:effort` or either alone.
  `--model <model>` is the model-only form (`opus`, `fable`, `opus-5.5`), and near misses are corrected.
- `--parallel N`: at most N tasks run a skill at once, and at most twice N agents stay open, because an idle session still holds its memory.
  The default is half the CPU cores, from 2 to 8.
  Tasks past the cap queue in the start's order and show as `queued`.
  A task frees its slot once it asks, waits for its base's first commit, or waits at finish for its base.
- `--propose`: print how to start the tasks, and start nothing (**Propose** below).
  It runs in this session, with no worktree and no agent.
- Everything else (`--task`) goes to `f10 start` verbatim.
- A request to resume or go on with a stopped batch is `f10 resume <task-id>`, with any task of the batch, or bare when the user names none.
  It takes `--answer`, `--every` and `--parallel`, and it runs and exits as **Every other start** below says.

**Propose** (`--propose`) answers "what should I start, and in what order", and ends at a command to run.
**Parents** and **Run** below do not apply.

1. **Settle the tasks.**
   Ids and parents go on as typed.
   A description, such as "today we need the export fix and the two status tasks", goes to `f10 task search <query>`.
   Run one search for each thing it names, all in one Bash call.
   When the open hits are one clear set, take them and name them in one line.
   Otherwise ask once, in one `AskUserQuestion`, with a multi-select question for each thing named.
   Its options are the open hits as `<id> <title>`, cut to fit, four at most per question.
   No open hit for a thing is one line saying so, and the rest go on.
2. **Run the propose step.**
   It is the one step this skill runs, and its text is below **Exit**, after the conventions and the command reference it reads.
   A plain start never reads them, because it runs no step.
   First run `f10-load-project.sh propose` for the repo's facts and the step's overlay.
   Then follow the **propose** step with the tasks and the start flags given.
3. **Stop** at the proposal, with one line offering to run its command.

**Parents**: a task id whose task has subtasks is never started itself.
Its unfinished subtasks run instead.
The user picks which ones only when a candidate is a draft (a `draft` label), because a draft is an idea not ready to plan.
With no draft among them, the parent goes to `f10 start` as typed, which runs every subtask.
`--discuss` and a PR skip this section.

1. **Find the parents, in one Bash call**: `f10 task children <id> --json` for each listed id; not a range's ends or flags.
   Strip a `:profile` suffix (`:opus`, `:opus:high`) for the lookup and keep it.
   Exit 3 or `[]`: the id stays as given.
   Rows: the id is a parent; its unfinished rows are the candidates.
   A parent whose rows are all finished is dropped from the list with one line saying so.
2. **Show each parent's tree**: a line `<parent id>`, then the output of `f10 task children <id> --open --plain` verbatim, in one plain fenced block per parent.
   Never redraw it; the rows, glyphs and urls are the binary's.
3. **No draft among a parent's candidates**: the parent stays in the arguments, with no question.
   Say so in one line under its tree (`starting FT-397, FT-398 and FT-399`).
   Points 4 to 6 apply only to a parent with a draft candidate.
4. **Ask once, in one `AskUserQuestion`**: multi-select questions, header the parent id, for every parent with a draft candidate.
   An option is one candidate: label `<id> <title>`, cut to fit; description `after <after>`, or `first in its chain`.
   Non-draft candidates are marked recommended, draft ones are not.
   Packing: take the top-level chains (a `depth` 0 row and the rows under it) in order; keep a chain in one question when it fits in four options, fill a question with whole chains, and split a longer chain over consecutive questions in order.
   Past four questions, ask the rest in a further `AskUserQuestion` of up to four.
   A parent with one candidate gets a single-select question instead, `[include <id> | leave it out]`, since multi-select needs two options.
5. **Check for a broken chain**: a chosen candidate whose `after` is an unfinished sibling left out.
   Name each (`FT-75 is after FT-74, which you left out`) and ask once more, in one `AskUserQuestion`, a question per break: `[include FT-74 | drop FT-75]`.
   Apply the answers and check again; never fix a break silently.
   A base outside the siblings is not checked here: `f10 start` stacks on one with a branch and refuses one with no branch that is not finished.
6. **Build the arguments**: replace each such parent in place by its chosen subtasks, in the rows' order.
   Each subtask carries the parent's `:profile` suffix.
   Other ids and flags stay as given.
   Nothing left to start: say so in one line and stop.
7. **The hint**: with two ids or more, or a parent, in the arguments as typed, run `f10 start <the arguments as typed> --hint` in the same Bash call as point 1.
   Skip it when the arguments carry an order (`,` or `@`), because a proposal sets the order itself and refuses one.
   It runs before point 6 builds the expanded list, so it reads the typed arguments, and the proposal expands a parent itself.
   It prints one line only when bundling would save a CI wait, with the command that saves it.
   The rules read saved plans (a small plan's size, its `Areas:` line), because a plain start reads no code.
   Print that line under the trees, and start as asked.
   A hint that errors (a flag a proposal does not take) prints nothing here.

**Run**

```
f10 start <arguments>
```

**A discussion or a PR** (`--discuss`, `--task` or a PR url) runs in the foreground and returns once the agent is prompted.
A bare `#n` runs in the background with **every other start**, because the binary asks the host whether it is a PR or a task.
A pickup then ends at once with its report and exit 0, or with exit 3 as below.
A task runs its flow.
The per-user f10 daemon then watches the task.
A merged PR, a stalled agent and a stopped run land in its watch log, which `f10 watch` reads.
Under `watch_catchup: on`, the daemon catches the task's open PR up with its target when the PR conflicts with it or must be caught up (`docs/cli.md` → Watch).

1. Print the command's report block in a fenced `yaml` block (`conventions/report.md`) and any line beneath it, and stop.
2. **Exit 3 is a question**: a PR whose body, title and branch name no task.
   Ask the user for the task id once with `AskUserQuestion` (the PR's url in the question; the id comes through Other), rerun the same command with `--task <id>` appended, and relay its report.
3. Every other failure is final: print the message verbatim and stop.

**A start whose every task is closed**, none of them with a branch, opens a discussion instead of running the flow, because there is nothing left to run.
It prints one line saying so, and the report names, for each closed task, the commits that shipped it and any open task whose id is one digit off.
A PR pickup is unaffected.

**A start inside a discussion's worktree** hands the worktree to the start's first group, renamed to its lead, and opens the other groups as usual.
Run it in the foreground: it returns once the daemon has the batch, and prints that this agent gets its first prompt when the turn ends.
Print its output and end the turn there, because the daemon's first prompt comes into this pane.

**Every other start** runs the tasks through their flow.
Run it in the background (`run_in_background`), because a flow can take hours, and the command's exit wakes this session.
The batch runs in the per-user f10 daemon, so closing or clearing this session leaves it running; the command only prints its progress and exits with its code.
Rerunning the same arguments follows the batch already running; from another session `f10 status --batches` lists the batches, `f10 daemon logs <id> -f` follows one, and `f10 stop <id>` stops one.

1. Run it with the arguments from **Parents**.
   Its first line is `batch <n>`, the record it keeps; rerunning the same arguments picks that record up, and so does `f10 resume <id>`.
   When it exits, read its output and act on the exit code.
   A finished task's `<id> handoff:` lines are markdown: on every exit, relay them verbatim beneath the report block, outside the fence.
   A batch that waited on an ask prints a report each time it stops.
   A task that finished before the ask has its handoff only in that earlier report, so take the handoff lines from the whole output.
2. **Exit 0**: every task went through its flow.
   Print the report block (one row per task) in a fenced `yaml` block and any line beneath it, and stop.
   **Exit 3 is a question** when it names a task whose own PR already merged, before anything started.
   Ask once with `AskUserQuestion`, with three options.
   Close the task (`f10 finish <id>`), open a follow-up PR on a new branch (rerun with the id as `<id>-2`), or stop.
   Run the chosen command and relay its report.
   **Exit 3 is also a question** when its message says `this repo uses the <name> edition`, before anything started.
   Ask once with `AskUserQuestion`, with two options.
   The first option, use `/<name>:start`, is recommended and stops here.
   The second, go on with this edition, reruns the same command with `--any-edition`.
3. **The command waits through asks.**
   When an agent asks and nothing else can move, the command prints the batch's report and keeps following: an answer resumes the batch, and the command follows it on.
   The question waits in the asking agent's pane, on the status line and in the inbox, so print nothing about it and open no questionnaire.
   The user answers in that pane, with `f10 inbox`, or here with `/f10:inbox` when they ask for it.
   **Exit 4** comes only when the batch was stopped (`f10 stop`) while it waited on its asks.
   Print the report block and the line beneath it that says so, and stop.
4. **Exit 5**: a task halted; the lines beneath the report say which and why.
   A halt wins over an ask, so another task's question may still wait in its pane.
   Print the report block and those lines verbatim, and stop.
   A row `owned by batch <n> (pid …)` is a task another batch holds: name that batch; `f10 status --batches` shows it and `f10 stop <id>` stops it.
   The user settles a halt in that workspace, then runs `/f10:resume` in its pane, `f10 resume <id>`, or the same command again, and each one resumes where the task stands.
   The daemon reads each task's state from git, its PR and its files.
   So a turn typed by hand, a turn shorter than a poll, or an agent that never reported does not halt it.
   A failed or partial turn is sent again.
   The task halts when the same action failed three times in a row with nothing changed, and the lines list each attempt.
   A blocked stop, such as a judge's or a stale task's, halts at once.
   So does a stall the branch does not explain.
   So does a failure of the batch's own environment (a git read, a workspace gone, a base that halted).
   A task whose run stopped (a `next:` line under its halt) needs steering through `f10 resume <id> --answer`.
   The exception is a task that stopped for a catchup, when a later catchup ended clean: a resume prompts it again.
   A run counts as stopped for a catchup if it carries the guard's `stop guard` kind, or if a catchup failed.
   A ship stopped by its catchup guard gets a catchup from the daemon each time its base moves and resumes without a halt.
   The daemon runs a catchup itself (git, then verify, then the push).
   It prompts the agent only for a conflict or a red verify, or for verify itself when the project's Verify heading is prose.
   A catchup that git does not show settled after that turn is a failed attempt under the same rule.
   A task whose branch is on origin is caught up whenever its PR's target moves, at its next skill boundary, and the daemon pushes the caught-up branch.
5. **Exit 9**: the daemon runs batches on an older f10, and a newer one is installed, so it starts nothing new until they end.
   The message names the newer version and how many batches it waits for.
   Ask once with `AskUserQuestion`, with two options: start after the refresh (recommended), or cancel.
   Start after the refresh reruns the same command with `--after-refresh`, which queues the batch and returns at once with a `queued:` line.
   Relay that line and stop, because the newer daemon starts the batch once the older one has none left.
6. **Any other exit**: the command refused; its message names the cause.
   `batch <n> is running` means another session runs the same tasks: point at `f10 status --batches`, and at `f10 stop <id>` if the user wants to take it over.
   Print it verbatim and stop.


=== conventions/context.md ===

# Convention · context - per-project instructions

f10 is generic, and everything project-specific lives under `.f10/instructions/`, which every run loads first.

## Vocabulary

- **skill** - an entry point the user invokes (`/f10:*`), which runs one or more steps.
  `/f10:start` (bar `--propose`), `/f10:finish`, `/f10:status`, `/f10:board`, `/f10:read`, `/f10:inbox` and `/f10:resume` run the binary and no step.
- **step** - a unit of work in `steps/*.md`, named by its file.
  The skill owns the invocation: the argument, the modes, the authorization and where the session stops.
  The step owns the work, and each wins on its own side when they disagree.
- **overlay** - `.f10/instructions/<step>.md`, extending the step of that name.
  For a flow entry with no generic step, such as `e2e`, the overlay is the whole step.
- **base role** - a **senior engineer** in the project's stack, unless the step's `Role:` line names another.
  **Roles** below or the overlay can replace it.
  Under a replaced role, an instruction phrased for code applies by analogy or not at all, as the overlay says.
- **stage** - one ordered unit inside a plan, never a step or a skill.
- **batch** - the tasks one `f10 start` started, which the daemon prompts skill by skill.
  A discussion or a PR pickup has none.
- **task id** - the tracker's id, which names the plan, the branch and the report's rows.
  A planless run from free text has none, and no step invents one.
- **task kind** - one of `feature`, `bug`, `refactor` or `spike`.
  The plan records it as a `Kind:` line, and a plan without one is a feature.
  It is not the frontmatter's `tracker.kind`.
- **plan** - `<storage root>/plans/<TASK-ID>.md`.
  Write `/f10:plan` for the skill and the **plan** step for the step, because running a step means following it, never invoking the skill.
- **Other files** under the storage root are keyed the same way, each defined by its step:
  - findings in `reviews/<TASK-ID>/<round>.md`
  - verdicts in `verdicts/<task id or idea slug>/<n>.md`
  - `spikes/`, `handoffs/`, `audits/` and `explains/`

## Reading the project load

A skill carries its own steps, each under a `=== steps/<name>.md ===` line, and never reads `steps/` by hand.
The **project load** is what `f10-load-project.sh` prints, and a skill's facts line prints it before the model's first turn.
It holds the layered instructions, the resolved verify, the inferred signals and the overlays of the steps the skill carries.
Each carried step ends with a line naming its overlay's section in the project load.

1. **`storage root:`** is absolute: use it verbatim, never re-derived from the cwd.
2. **Layers.**
   The main checkout's instructions print first and a worktree's on top, and the last statement stands: the step the skill carries, then each layer's `project.md` and `<step>.md`.
   A field the worktree does not mention keeps main's value.
   A contradiction you cannot resolve is said, not picked.
3. **Inferred defaults** fill what `project.md` leaves out:
   - the host, from the remote
   - the task id prefix, from the project name
   - the stack, from its build file
   - verify, resolved as **Verify** below says

   State them once, the prefix included, and suggest `f10 init`, which writes them down.
   Never refuse to run for missing config.
4. **With no loader**, read `.f10/instructions/` from the main checkout and the worktree, else `~/.f10/<project>/instructions/`, and apply the points above by hand.
   `layering: replaces` in the worktree's frontmatter drops main's layer.
5. **Agent profiles.**
   A step that spawns a subagent passes the Agent tool the `model` and `effort` that its profile line's `Agent tool:` part names.
   That line is `<step>.<kind>` when the plan has a kind, else `<step>`, and a line with no `Agent tool:` part passes neither.

## `project.md`

The YAML frontmatter holds the facts the binary acts on, each described where it is acted on, and an unknown key is an error.
Headings hold the rest, all optional, and `docs/project-setup.md` is the full reference.

- **Tracker** - the frontmatter's `tracker:` gives the kind and the task id format.
  The heading binds the **fetch** and **create** adapters, and optionally a **parent** adapter (`steps/capture-adapter.md`) and **Properties** (`steps/capture.md`).
- **Hosting & PR** - how to open or refresh a PR or MR: a skill, or the branch naming, labels and assignee that `f10 pr` follows.
  A task's branch always carries its task id.
- **Verify** - the lint and test commands, and any "never run X" rules.
  The load prints it resolved on a `verify:` line.
  The line reads `declared (<layer>)`, `detected`, `judgment` or `absent`.
  `detected` means the justfile's or Makefile's entries.
  Run what it names, keeping the "never run X" rules.
  A `judgment` or `absent` line is yours to settle, and the report names the commands you chose.
  A `note:` in its place means the binary is missing or too old, so settle verify the same way.
- **Roles** - **Always** roles apply to every run, and **Conditional** ones when the task touches a named area.
  A bullet `+ <role>` adds a role, and `= <role>` replaces the base role.
  A step list scopes either (`plan, judge: = senior marketing analyst`), and none means every step.
  A role named in prose adds, because only `=` replaces.
  The base role is the first of these that applies:
  1. a Conditional `=`
  2. the overlay's `Role:` line
  3. an Always `=`
  4. the step's own role

  At the same rank, a step-scoped `=` beats an unscoped one, and the worktree's beats main's.
  A tie left is said, not picked.
  The investigate step settles the areas and the base role.
  With two Conditional `=` roles, the deliverable's area gives the base, and the other is added.
  A step takes its roles from the plan's `Roles` line, else the investigation brief, else the task's _Areas_ note, else none.
- **Review** - categories, a never-flag list and a human reviewer (`steps/review.md`).
- **Guardrails** - domain rules the plan and its code must honour.

Every adapter is a binding: a missing, erroring or ambiguous one fails its step, and no other tool stands in for it.

## Storage and stealth

The storage root holds every file f10 keeps for a task, keyed by its id.
Every worktree shares it.
A worktree's own `.f10/` holds only its `instructions/` layer.

Unless `project.md` says `visibility: public`:

- `.f10/` stays untracked, through `.git/info/exclude` rather than `.gitignore`, and nothing under it is committed or pushed.
- Nothing that leaves the machine mentions f10, plans or `.f10/`.
  That covers commits, branches, PR text and comments.
- Code and decisions are justified by the domain reason, never by the pipeline ("per the plan").
- The `Task:`, `Step:` and `Review:` trailers (`docs/traces.md`) and tracker links are allowed.

## Commits

Every committing step, the ship skill's catchup guard included, commits this way.

- Small, conventional commits in the repo's style, with no AI attribution lines.
- **Commit with `f10 commit --step <step> -m "<subject>" [-m "<body>"]`**, which adds the trailers itself and commits nothing when it cannot.
  `--merge <base>` merges a base the same way.
- `--step` is `implement` for implemented code, and otherwise the committing step, with any flags its caller names.

## Task references

Text that leaves the machine names a task by its title, never a bare id, because an id does not autolink on most trackers.

- **Text that renders links** links the first mention of every id as `<ID>: <title>`, the work's own task included.
  Such text is a PR or task body, a comment or a published page.
  Later mentions may stay bare, and code spans, `After:` lines and trailers stay as written.
- **The binary links on the way out.** The commands that send such text link a first mention left bare: `f10 pr create`, `pr edit`, `pr comment`, `task create` and `task comment`.
  Text f10 does not send, such as a page or a skill adapter's PR body, runs `f10 refs link <file>` first.
- **Text that renders nothing**, such as a title or a commit message, names a task other than the work's own as `<ID> (<title>)`.
- Each body, reply and commit message names the task in full once, and may use the bare id after.
- **One `f10 task ref <id>... --md`** gives every title and url, and without `--md` it prints `<ID> (<title>)`.
  A trailing `[closed]` is for you, never for the text.
  Pass `--fresh` only where `steps/pr.md` says.
- An unknown id, or a failed read, stays bare with no invented title.
  It does not fail the step.
- An `After:` line holds one id, bare or as the markdown link `f10 task ref` prints, because the binary parses it.
- A closing line keeps the form its host needs, such as `Closes #83`.

=== conventions/latency.md ===

# Convention · latency - what a run costs

**A run's cost is its turns, not its commands.**
A turn is one round trip: a message of tool calls, then their results.
One measured `/f10:ship` over already-written code took 202s: ~50s of commands, ~150s in fifteen turns of ~10s each.

1. **Independent calls go in one message.**
   A call that does not read another's output never waits for it.
2. **A badge never gets a turn of its own.**
   Join `f10-state.sh` to the step's first real command with `;`, or send it beside a `Read`.
3. **A mechanical sequence is one call.**
   Branch, format, commit, fetch, rebase and push run as one `Bash` call.
   Split only where you would read the output before choosing what comes next.
4. **A numbered procedure is a spec, not a turn budget.**
   Numbered items in a step file or a project adapter fix what happens and in what order.
   They never fix how many messages it takes, so collapse consecutive mechanical items, and still run every one.
5. **Read wide once.**
   Send a few targeted `Read` and `Grep` calls in one message, not a sequence that narrows down.
   Never send broad parallel `Explore` agents, because reconciling their contradictory summaries costs more turns than they save.

**Batching never licenses skipping.**
Never drop or reorder a command, and never substitute a tool for a declared adapter (`conventions/failure.md` rule 4).
Three kinds of call travel alone:

- A command whose output decides what comes next.
- Anything outward-facing (`pr`, `push`, `deploy`), which never shares a call with something that could have vetoed it.
- Each `f10-load-project.sh` call, because two loads together can pass the Bash output cap and come back as a file to read.
  Send them as separate calls in one message.

Correctness beats latency.

=== conventions/failure.md ===

# Convention · failure - a step cannot complete

A verify command stays red, an adapter errors, a tracker does not answer.
**Stop at the failing step, report, and let the user decide.**

1. **Do not advance the pipeline.**
   The run ends at the failing step.
   Do not "come back to it later".
2. **Never take an outward-facing action after a failure.**
   Run no `pr`, `push` or `deploy` after a failed step, on red verify, or with a blocking review unresolved, even when the user asked to "ship it".
3. **Retry once, only when it could plausibly work.**
   A network blip or a transient tracker 5xx may clear on a retry for the same cause.
   Never loop.
4. **Never silently substitute.**
   A declared adapter missing or erroring is a failure, not a reason to use another tool.
5. **Preserve the work.**
   Output what the step produced: the drafted task body, the investigation brief, the plan prose.
   After a failed `Write`, put the content in the report.
6. **Leave the workspace honest.**
   Make no partial commit, push no branch you cannot open a PR for, delete no evidence.
   Say exactly what was left half-done.
7. **Mark the badge before the report**: `f10-state.sh set <phase> failed`.
   Use `partial` when **this run produced something durable**: commits with a rejected push, an open PR with a red CI review, a deploy that errored after merge.
   Check for artifacts, do not judge severity.
   In the same call, `f10-state.sh note "<what failed>" "<next>"`.

```
f10 · <step> FAILED

what failed     <the action, and the adapter or command, quoted verbatim>
error           <the actual error text, not a paraphrase>
completed       <the steps that did succeed, and their artifacts>
state           <what exists now: branch, files written, task created, nothing>
preserved       <the content the step had produced, if any>
next            <the smallest thing the user can do to unblock it>
```

Then stop, without a question you could have answered yourself.

**A step that correctly declines has ended normally.**
Report it as an outcome:

- ship stopping at an open PR because the pipeline declares no review
- a gap left on its default
- `/f10:debug` finding no bug or no cause
- a spike ending at its report
- review findings you then fixed
- a planless flow skipping the plan file
- a judge verdict that ends a ship run (`steps/judge.md`), badge `blocked`, never `failed`

=== conventions/gaps.md ===

# Convention · gaps - open decisions that need the user

A **gap** is a fork the user decides, because it changes scope or is hard to reverse.
Settle everything else yourself, about 90% of the questions (`steps/investigate.md`).
A gap never blocks the work, because the plan ships on its defaults.
Filling gaps is optional at any stage.

The Gaps section is the last section of the plan file (`<storage root>/plans/<TASK-ID>.md`), in prose with no code:

```
## Gaps - need your call
_The plan proceeds on the **default** for each open gap unless you answer otherwise._

1. **<short title>** - <the question, one line>.
   Why it matters: <one line>.
   Default: <what the plan does if you don't answer>. - **Open**
```

With no real forks, the section is `## Gaps - none`.

**Filling** is one `AskUserQuestion`, a question per open gap, each with the default first and recommended.
Never ask one gap at a time across turns.
Offer it, and let the user decline, at these points:

- After `/f10:plan` saves the file, listing the open gaps by title.
- Before `/f10:ship` implements: fill now, or proceed on the defaults, which you name.
- Whenever the user asks.

A driven run never offers it: each gap stays on its default, and the report lists it (`modes/driven.md`).

**On answers**, mark each gap resolved in place and keep it in the file:

```
1. **<short title>** - … Default: <…>. - **Resolved: <the answer>**
```

Fold each decision into the stages, and into Consequences where it changes a cost.
Then re-save the plan file.
If an answer changes a default the code already built on, say so, because that is a redesign pass, not a silent edit.

=== conventions/report.md ===

# Convention · report - a step succeeded

What a step or skill prints when it **works**.
`conventions/failure.md` and `modes/dry-run.md` set the other two shapes.
A report is read once, to copy one value out of it: a url, a sha or a path.

## The facts block

Every success report opens with one aligned block, fenced and tagged `yaml` so the terminal colors it:

```yaml
task:    GH-2
title:   Add rate limiting to the public API
url:   ↗ https://github.com/amberpixels/f10/issues/2
plan:    /work/app/.f10/plans/GH-2.md
```

Print it with `f10 task report <id>` and a flag per artifact, such as `--plan`, `--branch`, `--commit` or `--pr`.
It aligns and orders the rows, and `--help` lists every flag.
A row no flag covers follows in the same shape: the padded label, a `↗` cell for a url, the value.

Nothing parses the block.
If a value would break the highlighting, print it untagged.

1. **Urls are bare.**
   Never `[text](url)`, `<url>`, backticks, or a trailing comma or period.
   **Paths are absolute**, as the storage root gives them, because upstream herdr and most terminals open only an absolute path on click.
   A relative path would resolve against the pane's directory, which may not be where f10 wrote the file.
2. **Facts in the block, prose beneath it.**
   Rows carry addressable values only: task id, url, plan path, branch, commit sha, environment.
   The one exception is a `title` row right under `task`: the task's title as the tracker holds it, so the reader recognises the id without opening it.
   What changed, how far the pipeline got and what the user does next are sentences under the block.
3. **Only rows the run produced.**
   No placeholders, no `n/a`, no empty values.
   A ship run prints the shipment rows its last step declares (`skills/ship/SKILL.md`).
   A pipeline ending in a project-defined `publish`, for example, prints its `report` url and no branch, PR or sha rows.
4. **Most identifying rows first**: the task, its title, its url, then this step's artifacts.
5. **The marker means "a url a browser opens"**, so it never marks a path, a sha or a branch.
   It is `↗` (U+2197), not the double-width `🔗`.

### Several tasks

Several tasks from one run take one row each, in place of the `task` and `url` rows.
Print them with `f10 task report <ids>`, verbatim, in the fenced `yaml` block.
Ids go in `After:` order, a task outside the chain last.
Titles go in the prose beneath.

A parent and its subtasks take one block, from `f10 task report --children <parent>`.
It draws the parent, then its open subtasks nested by `After:`, each url under its title:

```
FT-71        Rate limits
│            ↗ https://x/71
└─ FT-72     Count per key
   │         ↗ https://x/72
   └─ FT-73  Reject excess
             ↗ https://x/73
```

Titles break the highlighting, so it prints untagged.
Its rows carry the titles, so nothing goes beneath it.

Never draw the rows or the glyphs by hand, or turn them into a table.

### Other reports

A step that produces nothing addressable (`implement`) reports in prose.
A skill reports the whole run the same way.
Failure and dry-run reports use the same label column and bare urls, but their block is **plain-fenced and colonless**, with no marker cell, because their values are prose.

## The next skill

A skill's **Exit** block may name a `Next:` skill.
Offer it in one line under the report, with its condition if the Exit item gives one.
Leave the call to the user: never run it.

**A chained skill is not offered, it runs.**
When the argument goes on with `&& /f10:<skill> ...`, the user already made that call.
Invoke it with the Skill tool right after this skill's report, its arguments verbatim (`--driven` kept), without ending the turn.
A stop the steps call for (a `blocked` ask, a failure) still stops the chain.

## The badge

The badge is the run state, per phase (capture, plan, ship).
Hooks open and close phases and record the task.
A step calls it only for what f10 cannot see, such as a stop, a leaf or a task an adapter read:

```
f10-state.sh set <capture|plan|ship> <running|done|failed|partial|prior|skipped|blocked> [<leaf>]
f10-state.sh task <id> [<url>]
f10-state.sh note <reason> [<next>]
f10-state.sh pipeline <step>...
```

`bin/` is on the Bash tool's `PATH`, so the bare name is the command.
Each step's `Badge:` line says what it reports, and a step without one reports nothing.
Inside a pipeline, `/f10:ship` declares every step with `pipeline` and passes the current one as `<leaf>`.

- `prior`: the work exists from an earlier run, such as a reused plan.
- `partial`: the run stopped after producing something durable (`conventions/failure.md` rule 7).
- `blocked`: a decision ended the run, not breakage: a judge verdict or a driven ask.

`note` records why a run stopped and what unblocks it, for `f10 status`.
The daemon reads how a turn ended from it, stall detection reads it, and the ledger records every call.

**Never skip a badge call**, because `f10 stats` times each step from it.
A call that fails is ignored: never retry it, mention it or let it change the run.
Send it with the step's first real call (`conventions/latency.md`).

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

Where voice meets a correctness rule (a fact the user needs, a confirmation owed in `steps/pr.md` or `steps/deploy.md`, a failure named in full per `failure.md`), correctness wins.

=== commands ===

f10 0.77.0 commands, one per line: <command> <args> [flags] - what it does
workflow:
f10 task read [task-id] [--no-images] - write the task to stdout as markdown
f10 task current - print the task the branch names, else the one this session's run records (exit 1: none)
f10 task ref <task-id>... [--md --fresh] - print each task as `<id> (<title>)`, or a markdown link with --md, from the titles f10 already read; an unknown id prints bare
f10 task report <task-id>... | --children <parent-id> - print a report's facts block for the tasks: one task's task, title and url rows, else a row per task; then a row per artifact flag
f10 task stale [task-id] [--created] - print the stale step's check against stale_after: fresh, judged <verdict file>, needs judge, or undated
f10 task regression <task-id> [--commit --lines --base --found-by --confidence --repro --class --claimed --text] - record a bug task's origin: the task whose commit introduced it and how its review let it through, printed as `<origin> (<class>, <confidence>)`; or, with --claimed, the origin its text names
f10 task open [task-id] [--link --print] - open the task in the browser; with no task id, the task list
f10 task search <query> - find tasks by description
f10 task children [task-id] [--json --open --plain] - list the task's open subtasks in After: order (exit 3: the tracker has no parent link)
f10 task create [--status --priority --label --kind --parent --set] - create a task through the driver, else as an issue on the host, from markdown on stdin, `# <title>` first, and print its id (exit 3: neither creates tasks here)
f10 task comment [task-id] [--closed] - add markdown on stdin to the task as a comment, and print its url when the tracker gives one (exit 3: this tracker takes no comments here); a closed task is refused without --closed
f10 task retitle [task-id] [--all --dry-run] - write tracker.title onto the task's title on the host's issues, or onto every issue's with --all (exit 3: the tracker is not the host's)
f10 task update [task-id] [--status --priority --label --kind --assignee --parent --set --after] - set the task's status, priority, labels, assignee, parent, After: line or a named property (exit 3: this tracker takes no updates here)
f10 plan read [task-id] - write the plan to stdout
f10 plan open [task-id] [--link] - open the plan in your editor
f10 spike save [task-id] - write the spike report on stdin for the task, and print its path
f10 demo open [task-id] [--link] - open the demo report in the browser: the local page, else its published url
f10 demo script [task-id] - show a hands-on demo's script in a split beside the agent, redrawn as it changes (exit 3: no side pane here)
f10 demo show <script.md> - draw a demo script and redraw it whenever the file changes, until Ctrl+C
f10 pr open [number | task-id] [--link --print] - open the PR/MR in the browser: a number is a PR/MR, a task id its PR/MR; with none, the list
f10 pr checks [PR | task-id] [--json --brief --triage --log --rerun --record] - the CI state of a PR/MR's head: green, red, pending or none, with each failed job's log (exit 1: red, 8: pending)
f10 pr base [PR | task-id] [--origin --fork-point] - the branch a change is based on: its open PR/MR's target, else the stacked base, else the default branch
f10 pr diff [PR | task-id] [--name-only] - a change against its base: the working tree for the branch checked out here, else its open PR/MR's diff, else the branch's commits
f10 pr view [PR | task-id] [--comments] - a change's branch, base, task and open PR/MR with its description
f10 pr create --title --body-file [--label --assignee --draft] - open a PR/MR for the branch checked out here against its base and print its url; an open one is printed instead
f10 pr edit [PR | task-id] [--title --body-file] - rewrite an open PR/MR's title, its body, or both; base, labels and assignees stay
f10 pr comment [PR | task-id] [--reply-to --quote] - post the markdown on stdin as a comment on an open PR/MR and print its url; one already posted with that text is not posted again
f10 pr status [PR | task-id] --name --state --description|-m [--sha] - set a named commit status on an open PR/MR's head; one already set the same way is left alone
f10 pr catchup [--guard --no-fetch --mark] - print what a catchup of the current branch brings in: the base, how it was found, the method and why, and the mark a conflict sets
f10 refs check <file> - name each first mention left bare that f10 can title (exit 1: any)
f10 refs link <file> - rewrite each first mention left bare into a link, in place, and name the ids linked
f10 review pick [number] [--json --latest] - write the latest unhandled review to stdout
f10 review wait [number] [--json --budget --every --since] - poll until the latest unhandled review is done, within a budget
f10 review trigger [number] - perform the declared manual trigger: post its comment or request its review
f10 review ack [number] [--id] - mark the latest unhandled review handled, the way Review declares
f10 review settle [number] --id --revision - mark a review settled, the way Review declares, unless it changed since it was read
f10 review round [task-id] [--json] - print the task's findings directory, its latest round and the next one, or why none is allowed (exit 3)
f10 trace trailers --step [--task --round --fixed --skipped] - print the Task:, Step: and Review: trailer lines for a commit; nothing with traces off
f10 trace state --step [--task --round --open --asks --body-file] - rewrite the hidden state block in the branch's open PR body; nothing with traces off
f10 commit --message|-m --step [--task --round --fixed --skipped --merge --all|-a] - git commit, or git merge with --merge, with the step's trailers appended
f10 status [task-id] [--all --batches --next --pr --json --plain] - where this session's f10 run is, what it started, a task's run in its own worktree, or every live run in this repo
f10 standup [--since --week --group --all --json] - what you did since your last standup: commits and PRs, grouped by project and task (this checkout, or several with -C, --group, --all)
f10 standup mark --since [--at] - record a standup as reported: the next period starts when this one ended
f10 board [today | yesterday | last-workday | this-week | last-week | DATE] [--since --state --remote --group --all --detail --by --json --html --out] - what changed today (else the last working day): started, updated, reviewed, finished, new tasks; --state for where every task stands (this project, or several with -C, --group, --all)
f10 atlas [--group --all --json --out] - your public projects, the private ones you aliased, and the edges between them, from ~/.f10/atlas.md, their git history and their manifests (this project, or several with -C, --group, --all)
f10 start <id>[-suffix][@<base>...][:profile]... | <id>+<id>... | <id>,<id>... | <id> -- <id> | <PR url | #n> [note...] [--flow NAME | --local] [--pace NAME] [--agent PROFILE | --model MODEL] [--plan] [--after TASK-ID | --base BRANCH] [--answer [ID=]TEXT ...] [--every DURATION] [--parallel N] [--foreground] [--after-refresh] [--discuss] [--task TASK-ID] [--any-edition] f10 start <id>... | <parent> --propose [--facts FILE] [--json] [--hint] - start tasks: each in a worktree, a Herdr workspace and an agent, run through the flow
f10 resume [<task-id>] [--answer [ID=]TEXT ...] [--every DURATION] [--parallel N] [--flow NAME] [--foreground] - go on with a stopped batch, wherever each task stopped, the finish included: named by any of its tasks, or the one stopped batch in this project; bare in a task's own worktree, hand that task back to the daemon
f10 stop <task-id> - stop the batch a task belongs to, for good: no agent is prompted further, and its f10 start line starts a new one
f10 forward <task-id>[-suffix] <text...> - hand a command to the agent working on a task in another worktree
f10 inbox [--all] - the questions driven agents wait on in this project: list, answer, or walk them in a terminal
f10 inbox list [--json --all] - the open asks, then those answered in the last day
f10 inbox answer <task | project:task> [N=VALUE ...] [--by] - answer a task's open ask; questions not named take their default
f10 watch - what the f10 daemon watches in this project: tasks no batch owns, their merged PRs, stalled agents and stopped runs
f10 watch off <task-id> - hand a task back to manual control: no pass reports on it or finishes it
f10 watch on <task-id> - watch a task again after f10 watch off
f10 finish [<task-id>[-suffix] | <any id of a bundle>] [--yes --merge --ignore-checks --local --keep --discard --drop --close-parent --keep-parent --close] - finish a task: merge its PR (or a branch never pushed, here), archive the plan, remove the worktree, close the workspace, pull main; a spike with no PR closes without a merge
f10 stats [<task-id>] [--since] - active minutes per task by step group, with size and density; a task id adds its steps
f10 history <path>... [--since --task --json] - what the tasks that touched these files went through: review rounds, recurring findings, regressions, and the lessons and decisions anchored there, in at most 15 lines
f10 explain open <draft> [--wait] - open the draft in a Herdr split that runs explain read; --wait blocks until the read ends and prints the record (exit 3: not here)
f10 explain read <draft> [--session] - show the draft one beat per Enter; a question forks the explain session; writes the record
f10 audit map <range | all> [--json] - churn, tasks and pain per area over a range: review rounds, halts, replans, recurring fixed findings, regressions and implement time against the project
f10 lore add <intent|decision|finding|verdict|lesson> --change [--anchor --supersedes --chosen --rejected --severity --status --resolution --source --outcome --gate --commit --judged --retired --message|-m --file|-F --agent-model --agent-via --agent-session] - write one entry and print its id
f10 lore change [<task-id>] - print the lore change the task's current PR writes to: the task id, or <id>.<n> for its n-th PR
f10 lore show <change> [--json] - the change's effective entries, the intent first, then by time; a task id lists each of its PRs' changes, newest first
f10 lore why <path:line[@rev]> [--json] - why a line is the way it is: its change's intent, latest verdict, and the entries on the line
f10 lore lessons <path> [--json] - the lessons to read before editing a file
f10 lore findings <path>... [--json] - the findings settled without a fix on these files, wontfix and duplicate, with their reasons
f10 lore check <change> - exit 1 naming each reason when the change has no intent, no passing verdict, or an open blocker or major finding
f10 lore validate [<change>] - lint every entry of the change, or of every change, against the schema
workbook:
f10 agents [<step>...] [--kind --agent --pace --json] - print the agent profile each step runs on, and where each segment came from
f10 flow [<name>] [--pace --json] - list the flows project.md declares and what selects each, with their entries under the run's pace
f10 flow next [--start --pace --task --kind --resume-at --entry --driven --again --show --root] - print the next unit of ship's flow: its step, overlay and procedure; move the badge to it
f10 workbook [<skill> | <step> | step:<name>] [--task --kind --driven --flow --pace --json] - the commands a skill or step runs, in order, filled in for this repo; no name lists the names
f10 preamble <skill> [-- <args>...] - print what a skill's facts line injects before its first turn: forward check, task and project load
workshop:
f10 lab <run or set folder | task-id | PR> [--port --link] - browse an eval run or set folder, or a task's or a PR's change, in the browser: its file tree, each file's diff, a fuzzy file palette and a search across the files; runs until Ctrl+C
f10 lab skills [<release tag>] [<plugin dir>] [--print --port --link] - compare each built skill with what a release loaded at run time, source file by source file, in the lab; --print prints a row per skill and exits 1 when the build dropped a file the release loaded
f10 edition build [--name --skills --commands --source --out] - render the plugin source into a plugin directory: skills with their steps, conventions and modes inlined, subagent briefs, hooks, plugin.json and bin
system:
f10 init - register this checkout: write .f10/instructions/project.md from what detection found
f10 config [verify] [--json] - print the effective configuration, with the origin of every value
f10 doctor [--json] - check the plugin, the binary and the environment they run in; changes nothing
f10 daemon [--service] - the per-user process that runs batches and watches started tasks; f10 start starts it when needed
f10 daemon status - pid, version, the batches it runs and the projects it watches
f10 daemon stop [--now] - stop the daemon; each batch stops at its next tick, and f10 resume goes on
f10 daemon logs [<task-id>] [--follow|-f] - the daemon's log, or the newest log of the batch a task belongs to
f10 remote on [--port --mcp] - turn the tailnet listener on, and start the daemon
f10 remote off - turn the tailnet listener off
f10 remote token add <name> --scope - issue a token for a device and print it once
f10 remote token list - the tokens, by name, with their scopes
f10 remote token revoke <name> - delete a token
f10 remote install - install and load the service that starts the daemon at login and restarts it (launchd, systemd)
f10 remote uninstall - unload and remove the service
f10 mcp [--scope --token] - serve the daemon's API as MCP tools over stdio, for Claude Desktop and other MCP clients
f10 janitor [--dry-run] - remove task branches whose PR merged or closed, locally and on origin, and archive their plans; f10 start and f10 finish run it every few hours
f10 ledger dump [--json --project --task --session] - print the recorded events, oldest first
f10 ledger schema - print the JSON Schema of every event kind's payload, by version

=== modes/help.md ===

# Mode · help - the skill's full argument list

A skill's `argument-hint` shows only the common call.
The `--help` token shows every argument the skill takes.

## Activation

The token **`--help`** anywhere in the argument turns help mode on.
In help mode, load nothing, run no step and write nothing.
Do not call `f10-state.sh` either.

## What to print

Print the list in a plain fenced block:

```
/f10:<skill> <the argument-hint>

<token or case>   <what it does, in the reader's terms>
...
```

Give one row to each item of the skill's **Arguments** list, in the list's order.
Each row says what the item does for the user, not how the skill does it.
For example, write "report what would run, change nothing", never "follow `modes/dry-run.md`".
Some flags are only ever sent by another session, such as `--driven`.
Mark each of them `(sent by f10 start)`.
Then stop.

## Skills that only run the binary

A skill that only runs the `f10` binary (start, finish and board, as `modes/binary.md` describes) prints no list.
It runs `f10 <command> --help` in the foreground instead, and prints the output verbatim.
For the read skill, the command is `f10 task read --help`.

=== modes/driven.md ===

# Mode · driven - a run prompted from another session

A **driven** run is one that another session prompted, through `f10 start` or `f10 forward`.
Nobody is watching its pane.
A question asked in that pane stalls until someone happens to find it, so driven mode mostly changes **how questions travel.**
The steps, the plan, the pipeline and the reports stay the same.

## Activation

The token **`--driven`** anywhere in the argument turns driven mode on.
Strip the token, then read the rest of the argument as usual.

Driven mode holds for the whole run.
If a skill chains into another (`/f10:plan ... && /f10:ship ...`), it passes `--driven` on to the next one.

These skills take the token: catchup, ci, cleanup, debug, judge, plan, resolve, review, ship and standup.
Brainstorm, capture, demo and explain never see it, because nothing prompts them from another session.
A skill that only runs the binary (`modes/binary.md`) has no run for another session to prompt, so the token does not apply to it.

Some steps have a **Driven** paragraph of their own (judge, catchup).
That paragraph adds to this file for that step, so follow both.

## No interactive question, ever

In a driven run, never open `AskUserQuestion`.
Never end a turn on a question in chat.
Instead, every question the steps call for goes through run state.
Examples are a judge's rethink, a resolve `ask` and a deploy confirmation.

1. **Ask every question as one ask.**
   Run `f10-state.sh ask "<questions>" ["<context>"]`, each argument on one line.
   Number the questions, put each one's options in brackets, and list the default or recommended answer first: `1. Reuse the saved plan? [reuse | re-plan] 2. Deploy to staging? [yes | no]`.
   Choices go in the brackets, never as "Options: 1) ..." in the question, because the inbox offers only bracketed options as choices.
   Background the user needs, such as what failed, a log url or the shas involved, goes in the second argument.
   That way the banner and the inbox show it above the questions, one sentence per line.
   Still keep the one fact the answer turns on in the question itself, because the inbox walk asks each question on its own.
   Each option says what happens when it is chosen, such as `merge now - the app reads an empty volume until the copy runs`, because no layout can make a vague option clear.
   The context and the options name things as the user knows them, never by a shorthand you coined during the run.
   If the command warns that a question lists choices in its text, run the ask again with them in brackets, because the new ask replaces the first.
2. **Stop blocked, in the same call.**
   Append `; f10-state.sh set <phase> blocked [<leaf>]`.
   For ship, the leaf is the flow entry that stopped.
   The `Stop` hook leaves a `blocked` state alone.
3. **End the turn.**
   `f10-state.sh ask` prints the ask as a banner, rendered by f10.
   Print that banner verbatim as the final message, under a facts block that carries the task, inside a code fence.
   Claude Code collapses Bash output, so the banner shows only when you print it, and the fence keeps its rule and its indents as f10 drew them.
   Never type the banner by hand, because a hand-typed one drifts from the text the answers are read against.
   The banner ends with what to type and where, so add nothing after it.
   Never add a command meant for another session, such as `f10 forward`, `f10 status` or `f10 start --answer`.
   The session that started the task reads the ask through `f10 status <task-id>` and already knows its own way back.

When the turn ends, the `Stop` hook puts the ask in the user's inbox (`f10 inbox`).
Inside the agent host, it also shows this pane as blocked until the ask is answered.
The status line of this project's sessions then shows the asking task's id, and the inbox notifies the user.
They wait for the turn's end so that the banner is on screen before the user is told.
No other session is told the ask in its conversation, because the user answers it in this pane, or asks for it with `/f10:inbox`.
A batch's agents are never told another agent's ask, because they could only print it into their pane.

Six kinds of open question never become an ask:

- **A gap.** A driven run takes every gap on its default and lists the open ones in its report (`conventions/gaps.md`).
- **A conflict.** A driven catchup settles every conflict by the task's intent and writes each choice down (the **catchup** step's Driven paragraph).
- **A base with no code, or not on origin before `pr`.** Ship stops with `f10-state.sh wait <base-id>` and asks nothing.
  The daemon sends ship again once the base commits.
  For a stop at `pr`, it sends ship again once the base's branch is on origin or the base has finished (`skills/ship/SKILL.md` → the catchup guard, `steps/pr.md` point 4).
- **A stale task's verdict** (`steps/stale.md`).
  The run ends blocked and names the verdict file.
  The user decides either by sending `anyway`, as `f10 start <id> --answer anyway` or typed in this pane, or by closing the task.
- **A bug task that carries its own investigation** (`steps/debug.md`).
  It is trusted when the cited code still reads as the task says, and verified otherwise.
- **A bug that is costly to reproduce, under `debug_costly: skip` or `reproduce`** (`steps/debug.md`).
  The frontmatter's value decides, as the debug step says.
  The daemon's report names every task planned without a reproduction, so a skipped one is seen.

Three bug questions do become one ask each.
A report with more than three problems asks which to chase.
Under `debug_costly: ask`, a costly bug asks its three options.
A bug whose cause is not confirmed asks for the missing evidence, and then its plan is written marked `Reproduction: unconfirmed`, so the daemon goes on.

## A turn ends at its report, never before

The daemon and the watcher read an idle agent as a turn that has ended.
So a turn that ends before its report looks like one that stopped without reporting.
After a minute's grace the daemon reads where the task stands from git, the PR and the task's files, and a report that lands later is not read.
If the branch shows the step done, the daemon moves on.
Otherwise the task halts, because an idle agent on a running run may be waiting on a permission dialog that a new prompt could answer.

- Run verify, and every other long command, in the foreground.
  Raise the `timeout` where the default is too short.
- If a command must run in the background, wait for it in the same turn with a Monitor until-loop on its exit.
  Never end the turn expecting to be woken when it reports.
  If a turn ended on a background Bash command, a Monitor or a subagent, the daemon reads the agent as working for up to 30 minutes.
  So a turn that breaks this rule is not halted at once.
  The rule still holds, because a turn that waits reports sooner than one the daemon waits out.
  A background job that never notifies leaves the daemon waiting the full 30 minutes before it treats the agent as stalled.
- A driven turn ends in only three ways: the step's report, an ask or a failure.

## When a task halts

The daemon reads how far a turn got from the branch, the PR and the task's files, whoever prompted the turn.
A turn that stopped `failed` or `partial` is a failed attempt, and the daemon sends the step again.
A prompt held back by a draft in the agent's input box is not a failed attempt.
The daemon sends it again on a later poll once the box is empty, and `f10 status` shows the wait.
The task halts only in these cases:

- **An ask.** The task waits for the answer (**The answer**, below).
- **No progress.** The same action failed three times in a row, and git, the PR and the task's files did not change between the failures.
  The halt names the action and lists every attempt with its reason.
  A failure after which the state moved starts the count over.
- **A decision.** A run stopped `blocked` without an ask, such as a judge's stop or a stale task's verdict, halts at once, because sending the step again would roll the decision again.
- **A stall the branch does not explain** (**A turn ends at its report**, above), or a prompt the agent never took.
  The task halts, because typing into a pane that may hold a dialog could answer it.
- **Checks at finish.** A head whose checks failed is sent to the task's agent as `/f10:ci`, shown as `triaging checks`, and finish reads the checks again once the triage reports.
  It halts when the step asks, or when a triage leaves the same red head with no new fix or rerun recorded, naming the failed jobs.
  A head whose checks are still running holds the task as `waiting on checks`, and finish runs again each poll.
  It halts once the same head has been pending for 20 minutes.
  A push starts the wait over, because the new head has checks of its own.
- **The daemon's own environment fails**, because sending the step again cannot fix it.
  It covers a git read that fails, a workspace that is gone, a base task that halted, or a task another batch holds.

## The answer

An answer arrives as your **next prompt**, in plain text, numbered the way the ask was.
It may be typed in this pane, sent by the daemon, or sent from anywhere by `f10 inbox answer` or `/f10:inbox`.
A reply typed in this pane may pick options by letter, number or text, such as `b`, `1. a 2. b` or `1. b 2. 8080` for a free-text second question.
f10 then adds a context line on that prompt naming the options it chose (`f10: this reply answers your ask: 1. merge now`), and that line is the answer.
A reply with no such line is the user's own words.
The first answer to arrive closes the ask in the inbox, whichever way it came.

When the answer arrives:

1. Run `f10-state.sh set <phase> running [<leaf>]`, which clears the ask.
2. Fold the answers in as `conventions/gaps.md` does.
   Mark the gaps **Resolved** in the plan file, fold the decisions into the stages, and update Consequences where an answer changes a cost.
3. Resume from the step that stopped.

A prompt that arrives while no ask is recorded is not an answer.
Treat it as steering.

A **Claude Code permission dialog** cannot travel through run state.
The session that started the task sees only an idle agent.
So stay inside the session's existing permissions.
A dialog you cannot avoid is answered in this pane.

## When f10 finishes the task

Sometimes the ship prompt says that f10 finishes the task after ship.
The daemon does that when the run's flow ends in a `finish` entry that the pace does not turn off, read under the project's ceiling.
In that case, end the report with the line `f10 status --next <id> --pr <number>` prints, verbatim, and leave out `--pr` when there is no PR.
Never write that line yourself, because the batch may have halted or stopped since the prompt was sent.
The binary reads the batch records when the report is written.
While a running batch holds the task, it prints the promise: `Next: the daemon merges #204 and removes this worktree; nothing to do here.`
Otherwise it prints the command that lands the task, such as `f10 resume <id>` or `/f10:finish <id>`.

A driven run whose prompt does not say this adds no such line.

## Dry run

`--dry-run` together with `--driven` is a dry run that also lists which questions would become asks.

=== modes/binary.md ===

# Mode · binary - a skill that only runs the f10 binary

Some skills do all their work through one `f10` command: board, finish, inbox, read, resume, start and status.
The procedure of each is to run that command and relay its output.
Such a skill runs no step and loads no conventions.
The one exception is `/f10:start --propose`, which runs the **propose** step, so the start skill loads the conventions for that path alone.
Its `--help` runs the command's own help (`modes/help.md`).

## Relaying the output

- A line that starts with `!!!` goes first, verbatim, above everything else the command printed.
- A refusal is final, unless the skill names it as a question to put to the user.
  Print the message verbatim and stop, because the message already names the cause and what to do about it.
- The error `flag provided but not defined`, or an unknown command, means an older `f10` earlier on `PATH` shadows the plugin's own.
  Say so, quote the output of `f10 --version`, and point the user at `f10 doctor`.
- When the binary is missing, the plugin's `f10` fails with a one-line message of its own.
  Relay that message.

=== steps/propose.md ===

# Step · propose - read a set of tasks against the code, and print how to start them

Input: task ids, or a parent, and any start flags the user gave (`--flow`, `--local`, `--pace`, `--agent`, `--model`, `--parallel`).
Output: the proposal `f10 start <ids> --propose` prints, which is the bundles, the order and the one command to run.
This step starts nothing, and it writes no task, no plan and no tracker change.

The proposal reads the tracker and saved plans by itself.
What it cannot read is the code, so this step reads each task against the code and hands the result over as a **facts sheet** (`docs/cli.md` → Proposal).

1. **Read the tasks**, all the calls in one message (`conventions/latency.md`).
   - A parent: `f10 task children <id> --json`, and its open rows are the tasks.
     A draft row stays out, because the proposal leaves it out.
   - Each task: `f10 task read <id>`, and `f10 plan read <id>` when the task has a saved plan.
2. **Read the code each task names**, with a few targeted `Grep` and `Read` calls, sent together.
   Read only what fills the sheet below, because the proposal needs an estimate, not a design.
3. **Write the sheet**: a JSON object keyed by task id, one row per task.
   - `kind`: `feature`, `bug`, `refactor` or `spike`.
     A label decides first.
     A `bug`, `defect` or `regression` label makes a bug.
     A `refactor` or `tech-debt` label makes a refactor.
     A `spike`, `research` or `investigation` label makes a spike.
     Otherwise the description decides: an error, a trace or "used to work" is a bug, and "no behavior change" is a refactor.
     Anything else is a feature, and the description never makes a spike.
   - `areas`: the areas the task touches, in the words `flow_by_area` uses when the project declares it.
   - `files`: the files the change will most likely edit.
     The proposal bundles tasks that share a file, and orders two that share one but cannot bundle, so list only files the change edits, never files it only reads.
   - `lines`: the changed lines you expect, as a whole number.
   - `buildsOn`: the tasks in this set whose code this one needs, when no `After:` line says so.
     It is a list, because a task may need two of them.
   - `risky`: a word such as `migration`, when the change is one that should ship alone.

   Leave out a field you cannot fill, because an empty one reads as a fact.
   Write the sheet with one Bash heredoc to a file that `mktemp` names, since only the next command reads it.
4. **Run** `f10 start <ids> [the start flags] --propose --facts <file>`, with the ids as given (a parent stays a parent).
   Print its output verbatim in a plain fenced block.
   The command line under the levels is the proposal's outcome.
   It spells the order: `A,B` stacks B on A, and `C@A@B` waits for A and B to merge.

**On failure:** the command refuses or a task cannot be read (`conventions/failure.md`).
Print the sheet with the error, so the read is not lost.

Overlay: a `--- overlay: propose.md ---` section, printed apart from this text, extends this step and wins where the two differ.
