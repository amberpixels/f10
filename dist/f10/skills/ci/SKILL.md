---
name: ci
description: "f10 ci skill - triage a red CI run on the task's PR: read the first real failure's log, run verify, then make one fix round when the change broke it, rerun the failed jobs once when it flaked, and ask when the default branch is red too. Use when the user says \"/f10:ci [<task-id>]\", asks why CI is red on a PR, or wants a red run fixed or rerun."
allowed-tools: Bash, Read, Edit, Write, Grep, Glob, AskUserQuestion
argument-hint: "[<task-id>] [steering]"
---

# f10 · ci

Running this skill authorizes three actions, for this task's PR only:
- the fix round's commit and its push, which is never forced
- rerunning the PR's failed jobs
- the push of a catchup the step's guard integrates

**Arguments**
- `--help`: follow `modes/help.md` and stop.
  Nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
- `--driven`: follow `modes/driven.md`.
  Everything below still runs.
  The daemon and the watcher send it this way.
- `<task-id>`: the preamble runs the forward check (`modes/forward.md`); when it forwarded the task, print its report and stop.
  Otherwise the subject is the PR of the branch checked out here.
- No argument: the PR of the branch checked out here.
- Extra text is steering ("rerun only", "the lint job is known to flake").

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" ci`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then come the ci and catchup steps.
   Each included file opens with a `=== <path> ===` line.
   The block above also holds the forward check.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **ci** step.

**Exit**
- Stop at the step's report.
  The report shows a fix pushed, jobs rerun, an ask, or checks no longer red.
  Unless the step asked, run `f10-state.sh done ci` before the report, because the daemon and the watcher read it as the end of the turn they sent.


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

Print it with `f10 task report <id>`, verbatim, adding a flag for each artifact the step produced, such as `--plan <path>`, `--branch`, `--commit <sha>` or `--pr <url>` (`f10 task report --help` lists them).
The command aligns the labels, orders the rows, makes paths absolute, marks urls and drops an empty flag.
A row no flag covers goes after the block's rows in the same shape: the label with its colon, padded to the block's widest label, then a marker cell (`↗` for a url, blank otherwise), then the value.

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

The badge is the run state: where a run is, per phase (capture, plan, ship).
f10 writes most of it itself, because a hook sees each skill start and end, each task created or read, and each plan file written.
That covers opening a phase, closing capture and plan, and recording the task and its url.
A step calls the badge only for what f10 cannot see, such as a stop, a leaf or a task a project adapter read:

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
f10 task report <task-id>... | --children <parent-id> - print a report's facts block for the tasks: one task's task, title and url rows, else a row per task, from the titles f10 already read; then a row per artifact flag, in the report's order, paths made absolute
f10 task stale [task-id] [--created] - print the stale step's check against stale_after: fresh, judged <verdict file>, needs judge, or undated
f10 task regression <task-id> [--commit --lines --base --found-by --confidence --repro --class --claimed --text] - record a bug task's origin: the task whose commit introduced it and how its review let it through, printed as `<origin> (<class>, <confidence>)`; or, with --claimed, the origin its text names
f10 task open [task-id] [--link --print] - open the task in the browser; with no task id, the task list
f10 task search <query> - find tasks by description
f10 task children [task-id] [--json --open --plain] - list the task's open subtasks in After: order (exit 3: the tracker has no parent link)
f10 task create [--status --priority --label --kind --parent --set] - create a task through the driver, else as an issue on the host, from markdown on stdin, `# <title>` first, with --kind's labels and tracker.create's status and labels, and print its id (exit 3: neither creates tasks here)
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
f10 commit --message|-m --step [--task --round --fixed --skipped --merge --all|-a] - commit what is staged, or with --merge merge a base, with the step's Task:, Step: and Review: trailers appended; git's output and exit code pass through
f10 status [task-id] [--all --batches --next --pr --json --plain] - where this session's f10 run is, what it started, a task's run in its own worktree, or every live run in this repo
f10 standup [--since --week --group --all --json] - what you did since your last standup: commits and PRs, grouped by project and task (this checkout, or several with -C, --group, --all)
f10 standup mark --since [--at] - record a standup as reported: the next period starts when this one ended
f10 board [today | yesterday | last-workday | this-week | last-week | DATE] [--since --state --remote --group --all --detail --by --json --html --out] - what changed today (else the last working day): started, updated, reviewed, finished, new tasks; --state for where every task stands (this project, or several with -C, --group, --all)
f10 atlas [--group --all --json --out] - your public projects, the private ones you aliased, and the edges between them, from ~/.f10/atlas.md, their git history and their manifests (this project, or several with -C, --group, --all)
f10 start <id>[-suffix][@<base>...][:profile]... | <id>+<id>... | <id>,<id>... | <id> -- <id> | <PR url | #n> [note...] [--flow NAME | --local] [--pace NAME] [--agent PROFILE | --model MODEL] [--plan] [--after TASK-ID | --base BRANCH] [--answer [ID=]TEXT ...] [--every DURATION] [--parallel N] [--foreground] [--after-refresh] [--discuss] [--task TASK-ID] f10 start <id>... | <parent> --propose [--facts FILE] [--json] [--hint] - start tasks: each in a worktree, a Herdr workspace and an agent, run through the flow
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

=== modes/dry-run.md ===

# Mode · dry-run - load and report, change nothing

A dry run shows what a run would do, and does none of it.
Load as normal, and read the argument as the skill's Arguments items say.
Then report what the run would do.
Execute nothing.

## What a dry run reads

Reads stop once loading is done.
A dry run reads the instructions and `git worktree list`.
It may also make cheap checks, such as whether a `go.mod`, a `justfile` or a remote exists.

Nothing is fetched, so neither `f10 task read` nor the fetch adapter runs.
Nothing is written or created.
Every command a step would run is printed, quoted, and not run.

## What the report holds

The report has two parts, the context and the path.

**The context** is the output of `f10 config`, printed verbatim.
It shows where each fact came from, `declared` or `default`.

**The path** follows the format below.
It says how the argument was read and lists the steps in order.
For each step it gives the adapter, the overlay if there is one, and the step's exact output, such as the plan path, an archive move or the findings round.
The load's `instructions files:` line names the overlays before any step runs.

The path holds only facts that a step on it consumes.
Never invent content for it, such as a task body or plan prose.

```
f10 · <skill> · DRY RUN - nothing will be fetched, written, created, or pushed

Routing
  arg "<stripped>"  → <interpretation, e.g. matches ABC-#### → ABC-1042 | free-text | plan file>
  path              <steps in order>   (<what's skipped and why, e.g. a saved plan's `Kind: spike` ends it at implement, or plan skipped: the flow is planless, or the task has a plan file; the area that chose the flow, when `flow_by_area` did>)
  stops at          <the task, plan, shipment or verdict this run would end on>

Step: <name>
  adapter         <skill to invoke | CLI command, quoted - NOT run>
  overlay         <APPLIED .f10/instructions/<name>.md | none>
  guard           <catchup <method> onto <base> | catchup skipped (<why>) | nothing to bring in>, from `f10 pr catchup --guard <entry> --no-fetch`   (ship only: before implement, pr and a change judge)
  checks          <read before this entry with `f10 pr checks --brief`; red runs the ci step first>   (ship only: entries after the first pr)
  stale           <judge first if created before <today - stale_after>>   (when stale_after is declared and a plan would be written)
  would produce   <output path / action, e.g. write <storage root>/plans/ABC-1042.md>
  (one block per step on the path; for ship, per flow entry in order)

Not executed: <the first real side effect this run would have performed>
```

## After the report

Stop once the report is printed.
The user runs the command again without `--dry-run` to do the work.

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

=== modes/forward.md ===

# Mode · forward - a task another worktree holds

A task started with `f10 start` has a worktree, a workspace and an agent of its own.
A task-id command run for it here would work on the wrong branch.
So `/f10:plan`, `/f10:ship` and `/f10:ci` hand the command over to that task's agent before doing anything else.

## Activation

Forward mode applies when the argument is a task id, or a bundle of task ids joined by `+`.
`f10 forward` takes a bundle whole and finds the checkout of its lead task.

The skill's facts line (`f10 preamble`) makes the check before it prints anything else, as this call:

```
f10 forward <task-id> "/f10:<skill> <the argument verbatim>"
```

It acts on the exit code as below, so the model only reads the outcome.

## The exit code

- **exit 0** - another checkout holds the task's branch, and the command went to its agent.
  The preamble clears this session's badge, because this session has no run, and prints the command's output and nothing else.
  Print that output in a fenced `yaml` block.
  Its fields are task, workspace and sent.
  Print the note under it when there is one, then stop.
  The note says where the text landed: the open ask it answers, or the stopped run it resumes.
- **exit 3** - the task is here, as stderr says.
  Either its branch is this checkout's, or it has no worktree.
  The preamble goes on with the project load, and the skill runs here.
- **Any other exit** is a failure, handled as `conventions/failure.md` says.
  Examples are a session outside the agent host, no workspace showing the worktree, or an agent whose run stopped with a dialog open in its pane.
  The preamble prints the failure block, and the skill reports it and stops.

=== steps/ci.md ===

# Step · ci - triage a red CI run on the task's PR

It decides whether the change broke the build, the host flaked or the default branch is broken.
Input: the open PR of the branch checked out here, whose head reads red.
Output: one of a fix round pushed, the failed jobs rerun, or an ask.
Context: the loader's `verify:` line, `project.md → Hosting & PR` and the optional **`ci` overlay**.
Badge: none, because inside ship the step runs under the badge of the entry it runs before.
Sent on its own by `/f10:ci`, the step ends with `f10-state.sh done ci`.
That line is not a badge.
It is the end signal that the daemon reads, like catchup's.

No flow names `ci`.
The step runs when one of three callers reads red checks on the PR:

- **Ship** reads the checks at each entry boundary once the PR is open (`skills/ship/SKILL.md` → Run), and at its Exit.
- **The daemon** reads them on its tick, and sends `/f10:ci --driven` to the task's agent.
- **The watcher** reports a red PR once, and sends `/f10:ci --driven` only under `watch_ci: on`.

**The `ci` overlay** (`.f10/instructions/ci.md`) is optional.
It may name jobs that are known to flake, which are always rerun and never fixed.
It may also name jobs never to fix, such as a deploy preview or a licence scan, which are always an ask.
A job the overlay names overrides the table in point 3.

**The triage record.**
f10 keeps what this step tried as a git config key on the branch, `branch.<branch>.f10-ci`, which never leaves the machine.
A fix round counts for the whole branch, because it pushes a new head, and a limit kept per head would let the next red head be fixed again.
A rerun counts for its head, because a rerun leaves the head where it was.
Any read that finds the head green clears the record, so the limits hold for one red spell.
`f10 pr checks --record fix`, `f10 pr checks --record left` and `f10 pr checks --rerun` write it, and refuse an action already spent.
A `left` entry counts for its head, and marks a head the user chose to leave red.

1. **Read what the decision needs**, in one call: `f10 pr checks --triage`.
   - Green or pending means the head moved on since the caller looked.
     Say so in one line and end the step, because pending waits for no one but finish.
   - Red prints three fields:
     - `first`: the first failed job that was not cancelled, and its run
     - `default`: how that job last ended on the default branch
     - `tried`: this red spell's record
   - A `tried` line `left at <this head>` means the user, or ship's note on a red default branch, already chose to leave this head red.
     Say so in one line and end the step, so a later boundary or tick does not ask again.
2. **Bring the base in first** when the branch is behind or conflicts with it.
   Run the **catchup** step's **As a guard** with `f10 pr catchup --guard pr`, as before a `pr` entry.
   A guard that integrates pushes the result, never forcing, then ends this step, because the new head runs CI again on code that includes the base.
3. **Find the cause.**
   Read the `first` job's log with `f10 pr checks --log`, never a cancelled job's, because a cancelled job only stopped after another failed.
   Then run verify locally.
   The two facts decide:

   | local verify | `default` | what the step does |
   |---|---|---|
   | red | any | the change broke it: one fix round (point 4) |
   | green | green, or `none` | a flake or the host's trouble: `f10 pr checks --rerun`, once |
   | green | red | the default branch is broken: an ask, at every pace, and never a fix |

   `default: none` means the job has no finished run on the default branch, such as a new or renamed job.
   It counts as green, because a rerun costs little and a second red ends in an ask anyway.
   A log that shows a host failure (a timeout or a 5xx while downloading tools) while verify is red still follows the table: a red verify is the change's own.
4. **The fix round.**
   - If `tried` already holds a fix, this red spell has had its fix round, so go to point 5 instead.
   - Fix the cause the log and verify show, in the house style, then run verify until it is green.
   - Run `f10 pr checks --record fix`, then commit as `conventions/context.md` → Commits says, with `--step ci`.
     The commit message names the failing job and the cause in plain words.
   - Push, never forcing.
     When ship runs this step before a `pr` or `push` entry, leave the push to that entry, so the fix goes out with it.
     Every other entry pushes only on some outcomes, as a judge after `pr` does on yellow alone, so before one of those the step pushes its fix itself.
   - Red verify that cannot be fixed fails the step (`conventions/failure.md`), with the work left uncommitted.
5. **Ask** when the table says so, or when the action it picks is already in `tried`.
   That is red after a fix round, or red again after a rerun of the same head.
   The question names the job and its log url.
   It also gives the local verify result, the default branch's result and what was tried.
   The options, recommended first, are:
   - after a spent fix or rerun: **fix again**, **rerun once more**, or **leave it red**.
   - with the default branch red: **leave it red**, **fix it in this PR** or **rerun once more**.
     **Leave it red** comes first because the default branch needs its own fix.

   Interactive, it is one `AskUserQuestion`.
   Driven, it is one ask: `f10-state.sh ask "<text>"; f10-state.sh set ship blocked ci` (`modes/driven.md`).
   It runs no `done ci`, because the run waits on the answer.
   Ship mid-flow takes the default branch's case differently: it runs `f10 pr checks --record left`, notes it with `f10-state.sh note` and goes on, and the question is asked at the end of the run.
   **Leave it red** is recorded the same way, `f10 pr checks --record left`, so no later read of this head asks again.
   **Fix again** and **rerun once more** are the user's override of the record: the step runs `git config --unset branch.<branch>.f10-ci`, then the point the answer names.

**Report**: one line with the outcome and the job, or the ask.
For example, `ci: lint failed on the change - fixed in 3f2a1c9, pushed` or `ci: test flaked - reran run 77`.
A facts block carries a `commit` row when the step committed.

**On failure:** an `f10 pr checks` error, a rejected push, or red verify that cannot be fixed (`conventions/failure.md`).
A rejected push leaves the commit local, badge `partial` on `ci`.
Never force-push to clear it.

Overlay: a `--- overlay: ci.md ---` section in the project block above extends this step, and wins where the two differ.

=== steps/catchup.md ===

# Step · catchup - a branch brought up to date with its base, conflicts settled

Role: a **senior engineer and git expert** integrating someone else's changes into your branch, keeping both sides' intent.
Input: the current branch, in this checkout.
Output: the branch rebased onto its base or merged with it, every conflict settled, and verify green.
This step pushes nothing, and it writes no task, no plan and no tracker comment.
Context: the `catchup` and `catchup_stacked` frontmatter keys, which set the strategy, and the loader's `verify:` line.
Badge: none.
This step never writes a phase, because the ship run it may run between owns that state, and the daemon reads it to decide what to send next.
`f10 state` refuses `set` and `stop` during a catchup's turn.
Its `f10-state.sh done catchup` call (point 5) is not a badge: it is the end signal that the daemon reads.

A run that meets no conflict, or finds nothing to bring in, is a **correct run**.

**The branch marks.**
f10 records what a catchup needs as git config keys on the branch, `branch.<branch>.<key>`.

- `f10-after` and `f10-after-branch` are the base task and its branch, which `f10 start --after` records.
- `f10-landed` says the branch must take in the default branch.
  `f10 finish` sets it when the base task merged.
  The daemon sets it when the branch's pull request falls behind the default branch or conflicts with it.
  The watcher under `watch_catchup: on` sets it only when the branch conflicts with the default branch or the host will not merge it while behind.
  Ship's guard sets it when bringing the default branch in conflicts.
- `f10-base-moved` is set in the same ways, for an `f10-after-branch` base that moved past this branch.
  It names the base commit that the setter checked against origin before the branch is pushed.
- `f10-base-tip` is the base commit the branch was last built on.
  `f10 start --after` and `f10 finish` set it, and clearing the marks refreshes it.

`f10-landed` and `f10-base-moved` stay set until a catchup clears the marks.

To **clear the marks**, `git config --unset` each of `branch.<branch>.f10-landed` and `.f10-base-moved` that is set, where `<branch>` is the `branch` row `f10 pr catchup` printed.
A run that skipped point 2 has no such row, so it reads the branch with `git branch --show-current`.
It reads it only once the merge or rebase has concluded, because HEAD is back on the branch then.
Then set `.f10-base-tip` to the `sha` row when `found` is `f10-after-branch`.
Otherwise unset `.f10-base-tip`, because the base is now the default branch.

1. **Check the preconditions.**
   An **operation already in progress** is a merge or a rebase the user started by hand, or one the daemon started and stopped on a conflict.
   This step settles it in place.
   The project load prints an `in progress:` line among its facts when there is one.
   Without that line, look under `git rev-parse --git-dir`: a `MERGE_HEAD` there is a merge, and a `rebase-merge/` directory or a `rebase-apply/rebasing` file is a rebase.
   The operation's other side is the base, and ours and theirs follow point 4's rule for that operation.
   For an operation in progress, skip the fetch, the base lookup (point 2), the integration (point 3) and the dirty-tree stop below.
   Name the operation and its other side in one line, then go to point 4 and point 5.
   Point 5 reads that other side to decide which marks it may clear.
   Under a rebase, `git rebase --continue` carries on through the remaining commits, as point 4 says.

   With no operation in progress, a dirty tree stops the run: name the dirty files one per line and touch nothing.
   **Never stash**, and never pass `--autostash`, because the stash is shared across worktrees.

2. **Find the base and the method** with `f10 pr catchup`.
   It fetches origin and prints these `key: value` lines:
   - `branch`, the branch being caught up.
   - `base`, the ref to integrate, and `sha`, its commit.
   - `upstream`, the base's old tip, printed only with `method: onto`.
   - `found` and `how`, what the base was found through and how.
   - `method`, one of `merge`, `rebase`, `onto` or `none`, and `why`, what set it.
   - `mark`, the key and value that a conflict sets.
   - `code`, printed only for an `f10-after-branch` base.
     It is `yes`, or `none` when the base branch has no commit of its own past its own base, merges not counted.

   The base is the first of these that applies:
   - the default branch, when `f10-landed` is set;
   - the `f10-after-branch` branch, at the commit `f10-base-moved` names when that mark is set, and otherwise with its local branch read first;
   - the default branch.

   When `f10-base-moved` is set, `base` and `sha` are the commit it names, so no base commit past it rides in.
   When the branch holds `f10-base-tip` and the base no longer does, because the base was squash-merged or rebased, the method is `onto`.
   `found: f10-after-branch gone` means the base task was finished.
   In that case `git config --unset` both `f10-after` and `f10-after-branch`; the base printed is already the default branch.

   Print the `how` line before anything moves.

3. **Integrate** by the `method` line.
   The `why` line names the frontmatter key that set the method, `catchup:` or, for an `f10-after-branch` base, `catchup_stacked:`, or it says the method is the default.
   `catchup: off` turns off only ship's guard (**As a guard**, below).
   A run asked for by name, or sent by the daemon, still integrates.
   - `none`: the base is already in the branch, so there is nothing to bring in.
     Clear the marks and write the `done catchup` signal as point 5 does, then report and stop.
   - `merge`: `f10 commit --step catchup --merge <base> -m "<subject>"` (`conventions/context.md` → Commits), so the merge commit carries the trailers.
   - `rebase`: `git rebase <base>`.
   - `onto`: `git rebase --onto <base> <upstream>`, which replays only the branch's own commits and never the base's old ones.

   A clean integration goes on to point 5, and a conflict goes to point 4.
   Never pass `-X ours`, `-X theirs` or `--skip`.

4. **Settle each conflict, keeping both sides.**
   Take one side only where it supersedes the other, and say so.
   - Under a merge, ours is the branch and theirs is the base.
     Under a rebase, `onto` included, the two are **swapped**.
     Say which applies once, before touching a file.
   - Triage with `git diff --name-status --diff-filter=U`.
     `UU` is a textual conflict.
     `AA`, `DU`, `UD`, `AU` and `UA` are structural conflicts, and each gets a decision.
   - Never hand-merge a generated file, such as a lock file, a schema dump or a compiled asset.
     Settle its source, then regenerate it with the project's command, and ask first if that command is slow or has side effects.
   - Read the whole file.
     Where a hunk is unclear, read each side's history since `git merge-base`, with `git log` and `git diff`.
   - A rename on one side and a change on the other keeps the rename and re-applies the change.
     A file both sides added becomes one implementation.
     A change on one side and a delete on the other is decided from context, and asked when context does not settle it.
   - **Never leave a marker** (`<<<<<<<`, `=======`, `>>>>>>>`).
     Never invent code beyond merge glue, such as a combined import list.
   - **Genuine ambiguity** is both sides changing the same business logic in incompatible ways.
     Collect every such file into **one** `AskUserQuestion`.
     For each file, say what ours and theirs wanted, and offer keep ours, keep theirs, or a named reconciliation.
   - `git add` each settled file, then confirm with `git grep` over the staged files that no conflict or marker remains.
   - Then conclude the operation.
     Under a merge, commit with `f10 commit --step catchup -m "<subject>"`.
     Never use `git merge --continue`, because only `f10 commit` adds the trailers.
     Under a rebase, run `git rebase --continue` once for every conflicting commit; replayed commits keep their own messages.
   - Once the operation is concluded, each hunk settled by taking one side, or by a named reconciliation, is a **decision** on the branch's task (`docs/lore.md`).
     Anchor it at the commit that now holds it: `f10 lore add decision --change <the id f10 lore change prints> --anchor <path:line[-end]> --chosen <the side or the reconciliation> --rejected '<the other side>: <why it gave way>' -m "catchup: <path> - <the intent both sides had>"`.
     The body opens with `catchup: <path>` because the pr step renders the change's catchup decisions from it, under the PR's `## Catchup` heading.
     No decision is written for both sides kept mechanically, for a branch with no task, or for a clean integration.
     A failing `lore add` is one line in the report, never a failed step.

5. **Verify** with the load's `verify:` line (`conventions/context.md` → Verify).
   Red verify with no textual conflict is a **semantic conflict**, such as a renamed function or a dropped column.
   Fix it by the branch's intent, then verify again.
   Under a merge, the fix goes in a fix-up commit (`conventions/context.md` → Commits, `--step catchup`).
   Under a rebase, fold it into the commit it fixes.

   Once verify is green, clear the marks, then run `f10-state.sh done catchup`, all before the report.
   An operation already in progress on entry is the exception: unset a mark only when the operation's other side is the base that mark names.
   For `f10-landed`, that base is the default branch's tip, local or `origin/`.
   For `f10-base-moved`, it is the sha the mark holds, or a commit containing it.
   Any other mark stays set, because the daemon reads a cleared mark as that base brought in, and the report names it.

   The `done catchup` signal is how the daemon knows the turn ended.
   Git then tells the daemon whether the turn settled (see **Sent by the daemon or the watcher**).
   A settled turn has nothing in progress, no conflict marker, the base in the branch and verify green.
   Verify is green when the daemon's own run of it passes, or, where the turn ran verify itself, when the marks are cleared.
   Every run writes the signal, a run by hand included.

6. **Report** per `conventions/report.md`, with `branch`, `base` and `commit` (the new HEAD) rows.
   For an operation that was already in progress, `base` is the other side the loader named.
   Under the block, list:
   - the commits brought in, which for an operation already in progress are the ones the user's merge or rebase brings;
   - each file's resolution: kept both, merged intent, took one side (and why), regenerated, or asked;
   - verify green;
   - after a rebase or `onto`, that the next push needs `--force-with-lease`, which this step does not run.

   When `why` says the method was the default, name the frontmatter key that declares it: `catchup: merge | rebase | off`, or `catchup_stacked: merge | rebase` for a base found through `f10-after-branch`.

**As a guard**: `/f10:ship` runs this step before implement, before each `pr` entry and before a change judge, as the ship skill says.
It does so because the PR should carry the moved base, and a verdict should be on code that merges.
The guard differs from the run above in these ways:

- **Base and method** come from `f10 pr catchup --guard <entry>`, where the entry is `implement`, `pr` or `judge`.
  Before `pr` and before a change judge, it reads every base from origin, because origin holds what the PR targets.
  That way unpushed commits of another task never ride into this PR, and `f10-base-moved` changes nothing.
  Before implement, point 2's order stays, and a branch with no recorded base has nothing to do.
  Once this branch is on origin, the guard merges, whatever `catchup:` or `catchup_stacked:` says, so the push after it never forces.
  `found: f10-after-branch gone` unsets both keys, as point 2 says.
- **Nothing to do** puts nothing in the report.
  `method: skip` covers `catchup: off`, the default branch itself, no recorded base before implement, and a base not yet on origin before `pr`.
  `method: none` means the base is already an ancestor, and the guard still clears the marks.
- **A clean tree** is the ship skill's job: it commits the tree first where it has to, and the guard never stashes.
- **An operation already in progress** on entry belongs to the user, not to the guard.
  Fail the run before anything moves, and never abort the operation.
  Put the operation and its other side in the `state` row, and `/f10:catchup` in `next`.
- **A conflict fails the run.**
  The guard settles no conflict and asks nothing.
  Before failing, mark the branch with `f10 pr catchup --mark '<the mark row's value>'`, so point 2 finds the same base later.
  Never write the mark with `git config` by hand, because a stopped rebase detaches HEAD and the branch name then reads as empty.
  Then run `git merge --abort` or `git rebase --abort`, so the branch is as it was, with any mark kept.
  Put `/f10:catchup` in the `next` row.
  Run `f10-state.sh stop guard` after the failing `set`, so the daemon reads the stop as the guard's.
  The daemon reads the mark and that kind, never the note or the `next` row, to decide to send a catchup.
- **Verify** runs when commits came in, except before implement, because implement runs its own verify next.
  Red verify is a semantic conflict that the guard leaves to `/f10:catchup`.
  Run `git reset --hard` to the sha read before integrating, which is safe because the tree was clean, then mark and fail as for a conflict, the `stop guard` call included.
- **Marks** are cleared once the integration is clean and verify, where it ran, is green.
  The guard writes no `done catchup` signal, because ship's phase reports for it.
- **The report** is one line in the ship run, naming the base, the commits brought in and the method.
  A merge commit carries the `--step catchup` trailers, as point 3 says.

**Driven** (`modes/driven.md`): a driven run is one sent by the daemon, or by the watcher under `watch_catchup: on`.
The method is point 3's.
The sender pushes the branch itself once this run ends clean.

**Sent by the daemon or the watcher** with steering: the sender integrated the branch itself and prompts this step only for what git or verify could not settle.
The steering says which of four cases it is:

- **A merge or rebase is in progress**, with its conflicted files named.
  Point 1's operation-in-progress path settles it in place, and a rebase continues through its remaining commits.
- **The base came in cleanly and verify is red**, with the failing command and a log of its output named.
  Skip points 1 to 4, and fix it as point 5's semantic conflict.
- **The last turn left it unsettled**, naming what is left.
  That is conflict markers, uncommitted paths or the base missing from the branch.
  Settle that in place and commit it.
- **The base came in cleanly and the sender cannot run verify**: the project's Verify heading is prose, or the watcher sent it, since a watcher pass stays short.
  Skip points 1 to 4, and run point 5 whole, its marks included.
  That means verify, fix a red by the branch's intent, and clear the marks once green.

When the steering also says to run verify and clear the catchup marks (the sender cannot run verify), do so after settling, as point 5 says.
Otherwise leave the marks as they are, because the daemon clears them once its own verify is green.
Never abort the operation or reset the branch on a failure, because the daemon reads the state the run leaves and prompts again naming what is left.
After the turn, the daemon checks the branch from git, runs verify itself where it can, clears the marks and pushes.
A mark still set after a turn that was told to clear it reads as verify not green.
The run never asks: no `AskUserQuestion` and no `f10-state.sh ask`.
Verify runs in the foreground, or is waited on in the same turn, and the turn ends only at the report (`modes/driven.md`).
The daemon reads point 5's `done catchup` signal as the run's end.
The watcher reads only git: the mark, the tree, the base in the branch and no conflict marker.

Every question point 4 would put to the user is decided instead by the task's intent.
Read that intent once, from the plan file (`<storage root>/plans/<id>.md`, the id from `f10 task current`) and from the task body (`f10 task read <id>`).

- **Genuine ambiguity**: reconcile the two sides where they can be reconciled, as point 4 says.
  Where they truly clash, keep the side that serves the task, and name it in the report as `decided by the task's intent`.
- **A change against a delete** is decided the same way, and never asked.
- **A generated file**: settle its source and regenerate it with the project's command, without asking.
  A regenerate that fails is a failure, as below.

Each choice is written down, one per file, so the reviewer and the change judge see what was chosen:

- Point 4 writes a lore `decision` for a hunk settled by taking one side.
  A driven run writes one for every file decided by the task's intent, a change against a delete and a regenerate included.
- When the branch has an open PR, add a line to its body under a `## Catchup` heading: `<path>: kept <side>, <why>`.
  Read the body with `f10 pr view`.
  Add the line to the heading's existing lines, or under a new heading at the end of the body.
  Write it with `f10 pr edit --body-file <file>`, with the draft in a temp file outside the repo.
  With no PR, no line is written: lore and the report carry the choice, and the pr step renders the heading from lore when it opens the PR.

Any failure is `f10-state.sh note "<what failed>" "<what is left>"` and then `f10-state.sh done catchup`, never an ask.
The signal ends the turn, and git tells the daemon that it did not settle.
That covers the **On failure** cases below and a conflict the step cannot settle at all, such as a binary file both sides changed or a regenerate that fails.

**Sent by the watcher**: the prompt says so, and names the sha the branch stood at before the watcher integrated.
A failure then puts the branch back at that sha, with its marks kept, because nobody follows up in this pane.
For an operation still in progress, run `git merge --abort` or `git rebase --abort`, whatever was settled.
Otherwise, when verify is red after the integration concluded, run `git reset --hard <that sha>`.
The report says which of the two ran.
The watcher reads a mark that is still set as a catchup that did not end, and it reports it once.

Run by hand, without `--driven`, point 4 asks exactly as written.

**On failure:** the base has no ref, the operation cannot start, or verify stays red.
Abort with `git merge --abort` or `git rebase --abort` only if nothing is settled yet.
Otherwise keep the resolutions, and report which operation is in progress and which files are settled and staged.
An operation already in progress on entry is the user's, so never abort it.
It stays in progress, what was settled stays staged, and the report names it.

Overlay: a `--- overlay: catchup.md ---` section in the project block above extends this step, and wins where the two differ.
