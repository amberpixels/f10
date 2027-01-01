---
name: start
description: "f10 start skill - start tasks without leaving this session, each in its own worktree, agent host workspace and agent, run through the project's flow by the f10 daemon: plan, ship, then finish when the flow ends in it; a list, a range or a parent runs every task, ordered by the body's After: lines or typed on the line (A,B stacks B on A, C@A@B waits for A and B to merge), a dependent once its base has a commit (under --plan, once its base's plan is saved), pausing once an agent asks and nothing else can move; --discuss or a PR link opens one agent that summarises and waits; --propose reads the tasks (or the tasks a description finds) in this session and prints the one start command that bundles and orders them, starting nothing. Use when the user says \"/f10:start <task-id | ids | id -- id | parent | PR url | #n> [--plan | --discuss | --local | --flow <name>] [--pace <name>] [--after <task-id> | --base <branch>] [--task <id>] [--agent <profile> | --model <model>] [--parallel N] [--propose]\", asks to start, run or ship one or several tasks in new worktrees, to run a parent's subtasks, to discuss a task before planning, to pick up someone else's PR, or asks what to bundle, run in parallel or order before starting a set of tasks, which --propose answers in this session and --discuss in an agent of its own."
allowed-tools: Bash, AskUserQuestion, Read, Grep
argument-hint: "<id>[@<base>...][:profile]... | <id>,<id>... | <id> -- <id> | <PR url> [--plan | --discuss | --propose] [--pace <name>] [--follow]"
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
- `--help`: run the command's own `--help` and print it verbatim (`modes/binary.md`), then stop, and nothing below applies.
- `<id>`: a task to start.
  A parent id expands into its unfinished subtasks (**Parents** below).
  A bundle, `ABC-1+ABC-2`, is one entry with one branch, worktree, agent and PR.
  It is keyed on the lead, and any member's id reopens it.
  Its finish closes the riders the PR body closes, and the report names the riders left open.
  `<id> -- <id>` is a range.
  It runs every id from the first to the last as a task of its own, each with its own branch and PR, ordered by their `After:` lines.
  A range takes no typed order and no profile on its ends.
- **An order** on the line, which wins over the tasks' `After:` lines and is never written to the tracker:
  - A comma stacks, and a space runs tasks side by side.
    `A,B` builds B on A's branch and waits for A's first commit.
    `A B` runs two independent tasks at once.
    Never suggest a comma for tasks meant to run side by side, because B would be built on A's unreviewed work.
  - `A,B,C` is a chain, the same as `A B@A C@B`.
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
   It is the one step this skill runs, and its text is below **Exit**, after the core convention it reads.
   A plain start never reads them, because it runs no step.
   First run `f10 project load propose` for the repo's facts and the step's overlay.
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
   The rules read saved plans (a small plan's `Design:` line, its `Areas:` line), because a plain start reads no code.
   Print that line under the trees, and start as asked.
   A hint that errors (a flag a proposal does not take) prints nothing here.

**Run**

```
f10 start <arguments>
```

**A discussion or a PR** (`--discuss`, `--task` or a PR url) runs in the foreground and returns once the agent is prompted.
A bare `#n` runs as **every other start** does, because the binary asks the host whether it is a PR or a task.
A pickup then ends at once with its report and exit 0, or with exit 3 as below.
A task runs its flow.
The per-user f10 daemon then watches the task.
A merged PR, a stalled agent and a stopped run land in its watch log, which `f10 watch` reads.
Under `watch_catchup: on`, the daemon catches the task's open PR up with its target when the PR conflicts with it or must be caught up (`docs/cli.md` → Watch).

1. Print the command's report block in a fenced `yaml` block (the facts block) and any line beneath it, and stop.
2. **Exit 3 is a question**: a PR whose body, title and branch name no task.
   Ask the user for the task id once with `AskUserQuestion` (the PR's url in the question; the id comes through Other), rerun the same command with `--task <id>` appended, and relay its report.
3. Every other failure is final: print the message verbatim and stop.

**A start whose every task is closed**, none of them with a branch, opens a discussion instead of running the flow, because there is nothing left to run.
It prints one line saying so, and the report names, for each closed task, the commits that shipped it and any open task whose id is one digit off.
A PR pickup is unaffected.

**A start inside a discussion's worktree** hands the worktree to the start's first group, renamed to its lead, and opens the other groups as usual.
Run it in the foreground: it returns once the daemon has the batch, and prints that this agent gets its first prompt when the turn ends.
Print its output and end the turn there, because the daemon's first prompt comes into this pane.

**Every other start** runs the tasks through their flow, in the per-user f10 daemon.
From an agent pane (`HERDR_PANE_ID` is set), run it in the foreground.
It returns once the daemon has the batch, so this session holds no background shell and `/exit` stays clean.
Nothing is typed into this conversation afterwards.
The batch's end and each halt show on the status line, a halt and an ask also notify the user, and `/f10:status` has the details.
Only under `reports: pane` does the daemon also report the end, each halt and each ask to this pane as a prompt, while the pane is idle with an empty input box.
No other pane ever gets that prompt, so closing this one leaves the status line, the inbox and the notification to carry it.
With `--follow`, or from a session with no pane, the command follows the batch to its end instead and exits with the codes below.
Run that one in the background (`run_in_background`), because a flow can take hours and a foreground call ends at its timeout.
Its exit wakes this session.
Rerunning the same arguments picks up the batch already running.
`/f10:status --follow` follows every running batch by hand, and `f10 stop <id>` stops one.

1. Run it with the arguments from **Parents**.
   With a comma in the arguments as typed, the command first prints the order it took, such as `B is stacked on A (the comma); A B runs them side by side`.
   Then comes `batch <n>`, the record it keeps, which rerunning the same arguments and `f10 resume <id>` pick up.
   From a pane the command ends with a line saying where the batch reports: the status line, or this pane under `reports: pane`.
   A `handing over from f10 <old>: the batch starts on <new> in a few seconds` line instead means a newer f10 was installed while the daemon ran batches.
   The daemon is moving them to that release, and the start is queued there, so it needs nothing from anyone.
   Relay what it printed in one or two lines.
   With a comma in the arguments as typed, name the order taken, in the command's words, because `f10 stop` still costs nothing now.
   Neither ask nor change the arguments, because a comma is also the deliberate way to stack.
   Then end the turn.
   A start that refused before the batch existed exits non-zero there: act on its code below.
2. **Under `reports: pane`, a report arrives later** as a prompt whose first line is `f10 · batch <n> ended`, `halted <id>` or `asks <id>`, with its facts beneath as plain lines.
   It is the daemon's, not the user's, so answer it in one line and return to the work in hand.
   Add no analysis of the task unless the user asks, because the user has `/f10:status` for the details.
   - `ended`: say in one line that the batch ended and how, such as which tasks finished.
     The rows read as the exit codes below describe.
   - `halted`: say in one line which task halted and why, and that `f10 resume <id>` goes on once it is settled (point 5).
   - `asks`: say in one line which task asks.
     The user answers with `/f10:inbox`, or in the asking agent's pane: a reply typed in this pane never reaches that agent.

**Exit codes** come from a start that follows its batch, and from a start refused before its batch existed:

3. **Exit 0**: every task went through its flow.
   Print the report block (one row per task) in a fenced `yaml` block and any line beneath it, and stop.
   **Exit 3 is a question** when it names a task whose own PR already merged, before anything started.
   Ask once with `AskUserQuestion`, with three options.
   Close the task (`f10 finish <id>`), open a follow-up PR on a new branch (rerun with the id as `<id>-2`), or stop.
   Run the chosen command and relay its report.
   **Exit 3 is also a question** when its message says `this repo uses the <name> edition`, before anything started.
   Ask once with `AskUserQuestion`, with two options.
   The first option, use `/<name>:start`, is recommended and stops here.
   The second, go on with this edition, reruns the same command with `--any-edition`.
4. **The command waits through asks.**
   When an agent asks and nothing else can move, the command prints the batch's report and keeps following: an answer resumes the batch, and the command follows it on.
   The question waits in the asking agent's pane, on the status line and in the inbox, so print nothing about it and open no questionnaire.
   The user answers in that pane, with `f10 inbox`, or here with `/f10:inbox` when they ask for it.
   **Exit 4** comes only when the batch was stopped (`f10 stop`) while it waited on its asks.
   Print the report block and the line beneath it that says so, and stop.
5. **Exit 5**: a task halted; the lines beneath the report say which and why.
   A halt wins over an ask, so another task's question may still wait in its pane.
   Print the report block and those lines verbatim, and stop.
   A row `owned by batch <n> (pid …)` is a task another batch holds: name that batch; `f10 status --batches` shows it and `f10 stop <id>` stops it.
   The user settles a halt in that workspace, then runs `/f10:resume` in its pane, `f10 resume <id>`, or the same command again, and each one resumes where the task stands.
   While the batch's other tasks still run, the first two put the halted task back into that batch, with the tasks halted on it, and nothing else waits.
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
6. **Any other exit**: the command refused; its message names the cause.
   `batch <n> is running` means another session runs the same tasks: point at `f10 status --batches`, and at `f10 stop <id>` if the user wants to take it over.
   Print it verbatim and stop.

<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md modes/binary.md -->
<!-- edition: include steps/propose.md -->
