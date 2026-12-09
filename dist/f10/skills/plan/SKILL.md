---
name: plan
description: "f10 plan skill - produce a senior-architect implementation plan for a task: fetches or creates the task, investigates the code, writes a plan sized to the task (small, normal or large), then stops before implementing. Use when the user says \"/f10:plan [<task-id | description>]\"."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill, ExitPlanMode
argument-hint: "[<task-id | free-text description>]"
---

# f10 · plan

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--driven`: follow `modes/driven.md`; everything below still runs.
- `<task-id>`, such as `ABC-1234`, `#123` or a url.
  A bundle joins ids with `+` (`ABC-1+ABC-2`), and its plan goes in the lead's file.
  When some members already have plans of their own, the preamble prints an `f10 plans (bundle)` section, and the plan step's **Bundle** rule says how to plan the members it names.
  The preamble runs the forward check (`modes/forward.md`): when it forwarded the task, print its report and stop.
  Otherwise run the **fetch**, **investigate** and **plan** steps.
  Under `stale_after`, investigate judges an old task first and may end the run blocked before any plan.
  `anyway` in the steering skips that judge.
- `<description>`: free text, which the **capture** step makes a task.
  Then run **fetch**, **investigate** and **plan**.
- No argument (an argument that names no task, like "let's plan something", counts as none):
  - A task already in this conversation (e.g. the user just fetched and discussed it): the task and the design agreed in chat are settled.
    Skip `capture` and the **investigate** step's reading.
    Go to the **plan** step with at most a few targeted reads of the code you'll mirror or touch.
    The **investigate** step's points 1 and 2 still run for the kind: settle it, and for a bug confirm the cause or ask.
  - No task in the conversation, and `f10 task current` prints an id (the branch's task): run it as a `<task-id>`.
    Say in one line which task you took and where from.
  - `f10 task current` exits non-zero: ask for a task in one line and wait.
- Extra text beside a task id is steering for the run.
  For a bug, `no repro` skips the reproduction and `with repro` runs it in full.
  `as a feature` plans the task as a feature, with no debug pass (`steps/debug.md`).

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" plan`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then comes every step a plan run can reach.
   Each included file opens with a `=== <path> ===` line.
   The block above also holds the forward check and the task.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the steps in the order the Arguments item gives.

**Exit**
- Stop at the saved plan, unless the argument chains a skill: then run it.
- Next: `/f10:ship <id>`.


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

=== steps/capture.md ===

# Step · capture - from a description to a task

Input: a free-text description of a feature or a bug, or a debug brief.
Context: `project.md → Tracker`, for the id format and the **Properties** a new task carries.

1. **Scope it yourself**, and ask only when the description is too thin to scope.
   Pieces that each ship on their own become a **parent** plus one **subtask** per piece, unless the user asks for one task.
2. **Draft each task.**
   - **Title:** short and imperative.
     A task from a debug brief names the defect, not the fix.
   - **Body**, sized by what the reader needs to act, not by the size of the change:
     - **small** - one place, nothing to decide: a couple of paragraphs, no headings
     - **normal** - several places or one decision: the problem, the scope and an _Areas_ note
     - **large** - cross-cutting or worth fencing off: normal, plus _Acceptance criteria_ and _Out of scope_

     A heading goes only over what the sentences above it do not already say.
     A parent holds the problem, the settled shape and what is out of scope.
   - **_Areas_** names the parts of the codebase touched, such as UI, schema or auth, because later steps pick roles from it.
   - **A debug brief** makes the task at least normal, and its _Reproduction_ and _Root cause_ go in as written, the `Reproduction: <outcome>` line included, so a later pass can trust them.
   - **Altitude:** write for the engineer who picks it up.
     A snippet goes in only when its shape is the ask, reproduction stops at what reproduces it, and there are no estimates.
   - **Other tasks** named in the body carry their titles from one `f10 task ref` call (`conventions/context.md` → Task references).
     A closed task the description asks to change gets a new follow-up task, never its own body.
   - **A dependency** is the body's last line, `After: <id>`, written only when the order is known.
     Check with a fresh `f10 task ref` that the task is open, because a `[closed]` one gets no line and becomes shipped work in the prose.
     Tasks meant to run in sequence are created in that order.
   - On GitHub and GitLab, each paragraph is one line, because a single newline renders as `<br>`.
3. **Create it** with `f10 task create`, the draft on stdin with `# <title>` first, and these flags:
   - `--kind <bug|refactor|spike>` for a task that has a kind, which adds the kind's labels
   - `--priority`, and `--status` only to override the project's default
   - `--label` and `--set <key>=<value>`, once each
   - `--parent <id>` for a subtask

   The command adds the project's default status and labels (`tracker.create`) itself.
   A default status or label that `project.md` states only in prose is still passed with `--status` or `--label`, because the command reads only the frontmatter.

   It prints the new id, and `f10 task open <id> --link` prints the url.
   - **Exit 3** means nothing here creates tasks: follow the **capture-adapter** step and create through the project's create adapter.
   - **A failure that says the task may exist** is never re-run, and the user checks the tracker.
     Any other failure wrote nothing, so fix the input and run it again.
   - **Kind**: a bug or a refactor gets `--kind`, and a debug brief always gets `--kind bug`.
     A spike gets `--kind spike` only when the user calls it one, because that label alone makes ship skip the PR.
   - **Properties** declared under `project.md → Tracker` (a capture overlay may add some) are chosen from the draft by each entry's rule.
     A property the draft does not settle stays unset, because a wrong value misfiles the task.
     A warning that a `--set` was dropped is retried with `f10 task update <id> --set <key>=<value>`.
   - **A split** creates the parent first, and each subtask with `--parent`.
     An existing task joins with `f10 task update <id> --parent <parent>`.
     Then check `f10 task children <parent>`, and on exit 3 give the parent a checklist of its subtasks.
     A create warning that the host refused the parent link (GitLab) gets the checklist too.
     Any other subtask missing from the rows is named in the report, for the user to link.
   - **A claimed regression** ("regression of FT-414") is recorded once the task exists: `f10 task regression <new-id> --claimed <id> --text "<the phrase>"`.
     It is the user's word, kept apart from what debug later finds, and a failure is one line in the report.
4. **Report** per `conventions/report.md` with `f10 task report <id>`, or `f10 task report --children <parent>` for a split.

Keep PII out of anything logged: ids, not names or emails.

**On failure:** `f10 task create` fails with anything but exit 3, or the create adapter errors or is missing (`conventions/failure.md`).

Overlay: a `--- overlay: capture.md ---` section in the project block above extends this step, and wins where the two differ.

=== steps/capture-adapter.md ===

# Step · capture-adapter - create a task when `f10 task create` cannot

The capture step loads this when `f10 task create` exits 3, because neither a driver nor the host's issues create tasks here.
The task goes through the create adapter `project.md → Tracker` declares: a skill to invoke, or a command.

- **Render the draft for the tracker**, because markdown is not a safe default:
  - GitHub or GitLab: GFM, each paragraph on one line
  - Notion, through an adapter that takes structured content: blocks, not a markdown string
  - Jira Cloud: not markdown
  - unknown: plain paragraphs, with no markup that reads as noise
- **The `After:` line** is what `f10 task ref <id> --md` prints on a GFM tracker, and the bare id on any other.
- **The title**: when `f10 config` shows a `tracker.title` other than `none`, run `f10 task retitle <id>` right after the adapter creates the task.
  The host's issues take `{id}: {title}` by default, so the key need not be declared.
  A failed retitle is reported, and the task is never created again.
- **Properties** are set by the adapter's own means.
- **Labels and status** are the adapter's to set too, because `f10 task create` never ran: the kind's labels (`tracker.kinds` in `f10 config`, else `bug`, `refactor` or `spike`), and `tracker.create`'s status and labels.
- **The badge**: f10 sees no task the adapter created, so record it with `f10-state.sh task <id> <url>`, the parent's for a split, then `f10-state.sh set capture done`.
- **A split** links each subtask through the tracker's native parent link, or the **parent** adapter the project declares.
  A tracker with no parent link gets a checklist in the parent's body, one item per subtask title, edited in once the subtasks exist.

Overlay: a `--- overlay: capture-adapter.md ---` section in the project block above extends this step, and wins where the two differ.

=== steps/fetch.md ===

# Step · fetch - read a task

Input: a task id in the project's format, or a bundle.
Context: `project.md → Tracker` (the **fetch adapter**).

1. **Read the task** with `f10 task read <id>`, unless the skill's preamble already printed it.
   When it cannot read this tracker, it says so, and the project's fetch adapter reads the task instead.
   f10 records a task it read itself on the run, so only an adapter's read is recorded by hand: `f10-state.sh task <id> <url>`.
2. **A bundle** is several tasks shipped in one PR, their ids joined by `+` (`ABC-1+ABC-2`).
   The first id is the **lead**, which names the plan, the branch and the verdicts.
   The others are its **riders**.
   The bundle is the argument, else what `f10 task current` prints, and `f10 task read` reads every member.
3. **Pass on what the task states**:
   - the **base task**, which the steering names (`f10 start --after`) or the body's last line `After: <id>` gives
   - the **kind**: the steering's word (`as a bug`) wins over the `kind:` item on the header line `f10 task read` prints, which f10 reads from the labels and the project's `tracker.kinds`
     - no `kind:` item names no kind
     - a task the fetch adapter read maps its labels by hand: `bug`, `defect` or `regression` is a bug, `refactor` or `tech-debt` a refactor, and `spike`, `research` or `investigation` a spike

**On failure:** the tracker does not know the id, or does not answer (`conventions/failure.md`).

Overlay: a `--- overlay: fetch.md ---` section in the project block above extends this step, and wins where the two differ.

=== steps/investigate.md ===

# Step · investigate - what a fetched task needs, before it is planned

Input: the task the fetch step read, with its base task and its stated kind.
Output: the **investigation brief** the plan step designs from.
On a planless flow, it is the inline plan `/f10:ship` prints.

It runs only when a plan will be written, so a run that reuses a saved plan skips it.
When the frontmatter declares `stale_after`, run the **stale** step first.

1. **Settle the kind**: `feature`, `bug`, `refactor` or `spike`.
   A kind the fetch step passed on wins.
   Otherwise the description decides: an error, a trace or "used to work" is a bug, and "no behavior change" is a refactor.
   The brief then names the description as the source, so the user can overrule it.
   The description never makes a spike, because a spike skips the PR.
   A task that only asks a question stays a feature, and the brief says it reads like a spike.
   Otherwise it is a feature.
   A bundle has one kind, a bug when any member is one, and the areas of all its members.
2. **Investigate only the real unknowns.**
   What this conversation settled is ground truth, because the user agreed it here.
   The task text is read in three parts:
   - The **problem** it states is trusted.
     A bug's reported behavior is the exception, and the debug step below checks it.
   - Its **factual claims** about the code or the system, such as "X is slow", "a job already reconciles Y" or "nothing reads Z", are checked in the code.
     A problem stated as such a claim ("saving is slow") is checked like any other claim.
     What stays trusted is the goal behind it, such as a faster save.
     Each one held, failed, or cannot be checked from the code.
     A performance or cost claim with no measurement in the task or the code is unmeasured.
   - Its **proposed solution** is one candidate design, weighed in point 4 like any other.
     The brief names the design it chose and why, so no default rests on "as the task scopes" alone.

   Read only what the design needs: the code you will touch or mirror, its callers and consumers, and its tests.
   The consumers include every reader of a value the change stops writing or writes differently.
   - **bug**: run the **debug** step on the task, then its **Attribute**, with the badge `f10-state.sh set plan running debug` joined to its first command.
     With `debug: off`, trace the root cause from the code, and the brief says the pass was off.
     When this run already holds a debug brief (`/f10:debug`), check that its `file:line` still reads as it says.
     Then carry it over and run only **Attribute**.
     The steering `as a feature` makes it a feature with no pass, the opt-out for a "bug" label on a missing feature.
   - **refactor**: find the behavior that must not change, the tests that pin it, and where coverage is missing.
   - **spike**: state the question so an answer can be checked, the decision each answer feeds, and the cheapest experiment that answers it.
     A question that cannot be stated that way is a gap.
3. **Surface obstacles**: a task out of date against the code, conflicting or missing requirements, hidden coupling, data or migrations.
4. **Decide like a senior engineer.**
   Settle about 90% of the open questions from the code and its house style.
   A fork that changes scope or is hard to reverse becomes a **gap**, with the default you would proceed on (`conventions/gaps.md`).
5. **Write the brief**, short:
   - the kind, with a bug's reproduction and root cause, a refactor's invariant, or a spike's question
   - the base task, when there is one
   - what changes, and where
   - the **areas** the task touches, correcting or deriving its _Areas_ note, and the roles in `project.md → Roles` they trigger
   - the base role each step runs under where Roles or an overlay replaces it, and what set it (`conventions/context.md` → Roles)
   - the task's factual claims, each marked held, failed, unchecked or unmeasured
   - the obstacles, the decisions taken, and the gaps with their defaults

Overlay: a `--- overlay: investigate.md ---` section in the project block above extends this step, and wins where the two differ.

=== steps/stale.md ===

# Step · stale - judge an old task before it is planned

The investigate step runs this when the frontmatter declares `stale_after` (`10d`, `3w`), because the work an old task asks for may no longer make sense.

1. **Check** with `f10 task stale <lead id> --created <date>`, the date being the created date the read showed, else no flag.
   - `fresh`: go on.
   - `undated`, or a non-zero exit: say so in the brief and go on, without asking the tracker again for a date.
   - `judged <path>`: a verdict covers the task, so name its file in the brief and go on.
   - `needs judge`: run the **judge** step, its badge `f10-state.sh set plan running judge` joined to its first command, on `task <id>` (its **Before planning**).
2. **Proceed** runs `f10-state.sh set plan running`, and the brief and the final report carry the verdict in one line.
3. **Any other verdict**, yellow included, stops the run blocked.
   A driven run stops the same way, without an ask.
   Run `f10-state.sh set plan blocked judge; f10-state.sh note "stale task: <verdict> - <reason>" "<verdict file>; <the anyway command> to go on, or close the task"`.
   The anyway command is `/f10:ship <id> anyway` on a planless flow, because a plan file would take the task off it, and `/f10:plan <id> anyway` otherwise.
   Report the task's facts block with a `verdict` row, and stop: no plan, and no chained skill.

**Anyway** in the steering is the user's override.
Write it as a verdict file in `verdicts/<id>/<n>.md` under the storage root.
Its fields let later runs find it as `judged`:

- `task: <id>`
- `subject: task <id>`
- `verdict: proceed`
- `reason: planned anyway by the user`
- `run: before plan`
- `decision: overridden`

The brief says the user overrode the check.

Overlay: a `--- overlay: stale.md ---` section in the project block above extends this step, and wins where the two differ.

=== steps/judge.md ===

# Step · judge - a verdict on an idea, task, plan or PR

Role: a **senior architect, thinking as the CTO**, with the burden of proof on the idea.
Input: a raw idea, a task, a saved plan, or a diff.
Output: a verdict in chat with the argument under it, and the **verdict file** (point 8). A change judge in a ship run also builds a yellow verdict's changes, and after `pr` pushes them and leaves a status and a comment on the PR.
Context: `project.md → Guardrails` and the project's CLAUDE.md, for every subject. For a change judge, also the loader's `verify:` line. After `pr`, the change judge also reads `project.md → Hosting & PR` and the frontmatter's `traces`.

**The judge writes only its verdict file.**
The one exception is a change judge in a ship run (a `judge` entry after `implement`), under the ship skill's authorization.
Its route writes code and commits, and after `pr` it also pushes and leaves traces on the PR.
A standalone `/f10:judge` never writes any of those, even when its subject is a PR.

Name a bug only where it changes the verdict.
**Proceed** is a full outcome.
However, never agree because agreeing is cheaper.

1. **Gather the subject.**
   How you read it depends on what you were given:
   - Free text: take it as written.
   - A task id: `f10 task read <id>`, plus `f10 plan read <id>` if the task has a plan.
   - A PR number, a PR url or the current branch: `f10 pr diff [<PR>]` and `f10 pr view --comments [<PR>]`.
     A branch with no PR is read against its base.
     Also read the task that the view's `task:` line names, and its plan.
   - A sha, a range or "the last N commits": `git show <sha>` or `git diff <range>`, plus the task and plan that the commit messages or the branch point to.
     Count the commits with `git log --oneline`, because `HEAD~N` skips the commits that came in through merged branches.
   - No argument: the subject this conversation is about.
     Say in one line which subject you took before you judge it.

   When the subject includes a plan, read its `## Consequences` as costs the plan **claims** are acceptable.
   You decide whether each one is, in point 5, because writing a cost down never clears it.
   A harm in an area that `project.md → Guardrails` or the project's CLAUDE.md marks as high-risk is a defect, whether the plan names it or not.
   The project names such areas in its own words: data correctness, a value other code reads, money or security, for example.
   A yellow verdict may fold in a change that removes the harm.
   A change that only names, rewords or documents the harm does not count, because the same harm would ship.
   So with no change that removes it, the verdict is at best **rethink**.
   A cost you judge harmless, such as a slower build, is not such a harm.
   A cost the section leaves out is a defect where it changes the verdict.
   So is `## Consequences - none` on a design with an evident cost.
   A plan saved before the section existed has none, so read its costs from its stages and never count the missing section against it.
   A `Size: small` plan has one stage and `- none` sections by design, so those are its shape, not omissions.
   If a small plan hides a real decision, it is sized wrong.
   Resizing it to normal is then a change the verdict names, whatever its color.
2. **Restate the problem, then find it in the code**, with a few targeted `Read` and `Grep` calls sent in one message.
   If the stated problem and the real one differ, build the judgment on the real one.
   On a plan or a change, send `f10 history --task <id> <path>...` in the same message, over the files the plan's stages name or the ones `f10 pr diff --name-only` lists.
   It prints what the tasks that touched those files went through.
   That covers review rounds, recurring findings and regressions, plus the lessons and decisions anchored there.
   An idea or a bare task names no files yet, so it runs none.
3. **Symptom or cause.**
   If the subject treats a symptom, name where the cause lives and what fixing it takes.
   A bug's plan names its root cause under `## Reproduction`.
   A fix that lands away from that cause treats a symptom.

   **Premise.** Check in the code each claim the subject rests on, the way point 2 finds the problem.
   Such claims read like "X is slow", "Y is unused" or "a job already handles Z".
   A claim the code contradicts is a defect.
   A performance or cost claim with no measurement caps the verdict at **rethink** when the plan acts on it before measuring.
   The smallest thing that changes such a verdict is the measurement.
   A plan whose first stage measures, and whose later stages depend on the result, is not capped, because it no longer acts on the claim.
4. **What already exists**: look in the codebase, in the dependencies and in the open tracker tasks.
5. **The longer-lived shape**: if there is a design you would build instead, name that one design, grounded in what you read.
   Weigh its cost now against the cost of reaching it later.
   A quick hack counts as a hack only if a better shape is reachable now.
   Weigh the history from point 2 under the same rules, as evidence about these files rather than a rule of its own:
   - Two or more regressions in the window, on these files or shipped by the tasks that touched them, make a regression hotspot.
     A hotspot is a cost the subject must address, or the verdict names it.
   - A subject that takes an option a decision rejected, with no reason given, is at best **proceed with changes**.
   - A plan's `## History` section says what the plan did with each fact, so judge the reasons it gives, not only whether the section exists.

   Weigh the subject against `project.md → Guardrails` and the risk areas the project's CLAUDE.md marks.
   A subject that crosses one, with no reason you accept, is at best **rethink**.
6. **For code: keep, reshape or discard**, and say which parts.
7. **Verdict.** Choose one of four, each with its color:
   - **proceed** (green) - the problem is real and the shape is right.
     Build it as it stands.
   - **proceed with changes** (yellow) - the shape is right, and the named changes fold in.
   - **rethink** (orange) - the problem is real, but this shape is wrong.
     For existing code, this is the refactor verdict.
   - **stop** (red) - do not build it, because it is not real, it is already solved, or it is not worth the cost.

   Open the reply with the verdict's **banner**, a block tagged `diff`.
   Line two of the banner is the reason, under 80 characters.
   Use no emoji.
   `(!)` marks yellow and `(?)` marks orange:

   ```diff
   + ▌ PROCEED
   + ▌ <the reason, one line>
   ```
   ```diff
   + ▌ PROCEED WITH CHANGES (!)
   + ▌ <the reason, one line - what folds in>
   ```
   ```diff
   - ▌ RETHINK (?)
   - ▌ <the reason, one line - where the real problem lives>
   ```
   ```diff
   - ▌ STOP
   - ▌ <the reason, one line - what already solves it, or what it costs>
   ```

   Under the banner, write only what is wrong.
   Points 2 to 6 are the investigation, not the reply.
   What holds gets one sentence at most.
   Never recap the problem, list what to keep, or show the evidence that it checks out.
   - **Green**: one or two sentences on why it holds.
   - **Yellow**: one sentence on what holds, then a numbered list with one item per change.
     Each item gives the defect in bold (what is wrong and where, with `file:line` when there is one), then the fix in one or two lines.
   - **Orange** and **red**: a short paragraph or two on what is wrong with the shape, or why not to build it, and where the real problem lives.

   Close with the smallest thing that would change the verdict, in one line.
   In later replies, show the banner again only when the verdict changes.
8. **Write the verdict file** on every run, whatever the verdict.
   Its path is `<storage root>/verdicts/<key>/<n>.md`, with the root copied verbatim from the load's `storage root:` line.
   `<key>` is the task id when the subject resolves to one (point 1), else a short kebab slug of the subject.
   `<n>` is the next integer in that directory.
   The main agent writes the file, on a `--blind` run too.
   A spawned blind judge skips this point.

   The file opens with a header of `key: value` lines, one per line and in this order, because a hook parses it:

   ```
   task: FT-76
   subject: plan FT-76
   verdict: proceed with changes
   reason: <the banner's line two, verbatim>
   run: ship before pr
   blind: yes
   decision: folded
   ```

   - `task:` the task id, empty for an idea.
   - `subject:` the kind of subject and its reference: `idea <one line>`, `task <id>`, `plan <id>`, `pr <number or url>`, `branch <name>`, `range <a>..<b>` or `commit <sha>`.
   - `verdict:` exactly one of `proceed`, `proceed with changes`, `rethink` or `stop`, in lowercase.
     Anything else is recorded as a parse error.
   - `run:` `standalone`, `before plan`, `ship before pr` or `ship after pr`.
   - `blind:` `yes` on a `--blind` run, omitted otherwise.
   - `decision:` what a ship run did with the verdict, in the words the routes below give, because `f10 status` shows it beside the verdict.
     A standalone run omits it.
     The words are:
     - `continue`
     - `folded`, which means folded into the plan for `implement` to build
     - `built`, which means a change judge built the changes
     - `refactor as agreed`
     - `asked`
     - `block`
     - `stop`
     - `overridden`, which the stale step writes

   Two sections follow the header.
   `## Changes`, on a yellow verdict, has one line per change, numbered as in the reply.
   Each line opens with `<n>. ` at its start, because `f10 status` counts those lines as the changes a `built` decision built.
   In a ship run it lists only the changes the run takes, so a change the user declined at the gaps question is left out.
   `## Argument` holds the reply under the banner, and nothing parses it.
   It cites the history from point 2, by the ids its lines printed, only when the history changed the verdict.

   Write the file once the verdict is final for this run.
   A standalone run writes it after the reply, and a ship run writes it once the route is chosen.
   If the verdict changes later in the same discussion, rewrite the same file.
   The file stays under the storage root.
   Never name it or its path in a commit, a PR comment, a status or tracker text.

   With a task id, add a lore entry beside the file: `f10 lore add verdict --change <change> --outcome <verdict> --gate judge --commit <HEAD's sha> --judged <task|plan|change> -m <reason>`.
   `<change>` is what `f10 lore change <task>` prints, so a verdict on a follow-up PR never grades the first one.
   `--judged` is `task` when the subject is `task <id>`, `plan` when it is `plan <id>`, and `change` otherwise.
   An idea writes no lore entry.
   A failing `lore add` is one line in the report, never a failed step.

**Blind** (`--blind`) is for judging work this session produced, because a judge in the context that wrote the work grades its own reasoning.
Ship's plan judge always runs this way (**In a ship flow**, below).
Gather the subject as point 1 says.
Then spawn **one fresh `general-purpose` agent**.
Never use `fork`, because a fork inherits the whole conversation.
Give the agent the subject verbatim and the checkout root.
Its instruction is to Read the brief `${CLAUDE_PLUGIN_ROOT}/subagents/judge.md` whole and follow it.
The brief carries the conventions and this step, and has the agent follow this step except point 8.
The agent writes no file, routes nothing and spawns no judge of its own.
It returns the verdict with its argument.
The Agent tool call carries the `model` and `effort` that the load's `judge` profile line names (`conventions/context.md` → Agent profiles).
Relay the agent's verdict unchanged.
You may dispute it in one line.
The agent writes nothing, so you write the verdict file, with `blind: yes` and your dispute, if any, under `## Argument`.

**Discussion** follows a yellow or orange verdict.
Open with the shape you would build and the objection you expect to it.
Keep "don't change it" a live option, with its own cost.
Offer at least one shape the author did not.
Close each turn with what is now settled and the one question still open.

**Before planning**: the stale step runs this step on a task older than the frontmatter's `stale_after`, with the subject `task <id>`.
The question is whether the task, as written, is still worth doing against today's code.
It may be already solved or overtaken by another task, or its premise may be gone.
Only **proceed** lets the run go on.
Every other verdict stops the run blocked, and the stale step routes it, because there is no plan yet to fold changes into.
The verdict file says `run: before plan`, and `decision: continue` or `decision: block`.

**In a ship flow**, the verdict routes the run, and no verdict is a failure.
A `judge` entry is one of two judges, depending on its position in the flow:

- Before `implement`, it is the **plan judge**.
  Its subject is `plan <id>`, and it routes as **Before `pr`** says below.
  It runs blind (**Blind**, above) at every plan size, because the session that wrote the plan holds its justifications.
  A small plan can hide the same costs as a large one.
  The main agent writes the verdict file with `blind: yes`, then folds or asks as the routes say.
  A yellow verdict's changes fold into the plan file in place, and no code is written.
- After `implement`, it is the **change judge**.
  It runs inline, because it builds a yellow verdict's changes itself.
  Its route depends on whether a `pr` entry ran earlier in the same run, never on whether the branch happens to have a PR.

When the tree is clean, the change judge judges the branch after the catchup guard (`steps/catchup.md` → **As a guard**), so its verdict is on code that merges with the base.
The tree is always clean right after a `pr` entry.
With uncommitted work in the tree, the guard is skipped, and the verdict is on the old base.

**Before `pr`** (`plan → judge → implement`, `implement → judge → pr`):

- **proceed** - continue (`decision: continue`).
  The verdict is one line in the report.
- **stop** - end **blocked** (`decision: block`).
  Run `f10-state.sh set ship blocked judge` and, in the same call, `f10-state.sh note "stop: <the reason, one line>" "<the smallest thing that would change the verdict>"`.
  Then print the verdict as the report, naming any durable work, such as commits or an open PR.
- **rethink** or **proceed with changes** - discuss it (**Discussion**, above).
  Then turn each change or objection into a gap, all in one `AskUserQuestion` (`conventions/gaps.md`), with the judge's answer first and **block the run** as a real option.
  On **continue**, the ship skill folds the answers into the plan file (stages, Consequences and Gaps).
  Then the two judges differ:
  - The plan judge runs the next step, and `implement` builds the revised plan (`decision: folded`).
  - The change judge builds the changes first, through **Building the changes** below, and then runs the next step (`decision: built`).
    An agreed rethink's refactor is built the same way (`decision: refactor as agreed`).
  On **block**, end as **stop** does, with this verdict in the note (`decision: block`).

**Driven** before `pr` (`modes/driven.md`):

- **proceed** continues.
- **proceed with changes** continues without asking.
  The ship skill folds the changes in, the change judge builds them (**Building the changes**), and the report gives the verdict and the changes one line each.
  `decision:` is `folded` for the plan judge and `built` for the change judge.
- **rethink** becomes one ask: the objections numbered, the judge's answer first, and **block the run** among the options.
  The file says `decision: asked`, and then `f10-state.sh set ship blocked judge` ends the run.
  The answer rewrites the `decision:` line, and a change judge told to go on builds the agreed refactor before the next step.
- **stop** ends blocked.

**Building the changes** is how a change judge turns a yellow verdict, or an agreed rethink's refactor, into code.
It works the same before or after `pr`:

1. The ship skill folds the changes into the plan file, as for the plan judge.
   A planless flow has no plan file, so the changes fold into its inline plan, and no plan file is created for them.
2. Make the changes in the project's house style, following its CLAUDE.md rules and the `project.md` guardrails.
3. Run the load's `verify:` line (`conventions/context.md` → Verify).
   Red verify fails the step (`conventions/failure.md`).
   The badge is `partial` on `judge` when the run left anything durable, else `failed`.
   The changes stay uncommitted, and nothing is posted.
4. Commit only when the tree was clean before point 2.
   The tree is clean then because an earlier entry (`commit`, `push`, `pr`) already committed implement's work.
   Commit as `conventions/context.md` → Commits says, with `--step judge`.
   With `traces: on`, the commit body names each change in plain words for a reader of the PR.
   When the tree held implement's uncommitted work, leave the changes in the tree, because a commit would sweep that work into a judge commit.
   The next committing entry then carries both, and a flow with none leaves them uncommitted, as implement would.

Before `pr` the route ends there: it pushes nothing, sets no status and posts no comment.

**After `pr`** (`implement → pr → review:local → judge → pr`): the code is on an open PR, so every verdict ends on the PR.
Each route leaves a **trace** there, which **The trace** below describes: a status, a comment and the state block.
First read the PR with `f10 pr view`.
The step fails (`conventions/failure.md`, badge `partial` on `judge`) if it prints `no open PR`, because the PR was closed or merged since `pr` ran, or `no PR read`.

- **Green, proceed** - leave the trace and continue (`decision: continue`).
  The verdict is one line in the report.
- **Yellow, proceed with changes** - the named changes are the work:
  1. Build them (**Building the changes**, above).
     The tree is always clean after `pr`, so the changes are committed.
  2. Push to the PR's branch, never forcing.
  3. Leave the trace on the pushed commit and continue (`decision: built`).

  There is no second review round.
- **Orange, rethink** - discuss it (**Discussion**, above).
  Once the shape is settled, ask one `AskUserQuestion` with two options, **refactor as agreed** and **stop**.
  List **refactor as agreed** first when the judge believes the agreed refactor is reachable.
  **Refactor as agreed** runs the yellow route with the agreed refactor as its changes, and its comment names the reconsidered design (`decision: refactor as agreed`).
  **Stop** runs the red route.
  If the discussion clears the design, the judge changes its verdict to green and shows a new banner.
- **Red, stop** - leave the "do not merge" trace, then end as **stop** does before `pr` (`decision: stop`).
  The PR stays open.
  Never close it, convert it to a draft or label it.
  The report names the PR as durable work.

**Driven** after `pr`:

- **Green** and **yellow** continue without asking.
- **Orange** becomes one ask: the objections numbered, **refactor as agreed** first, and **stop** among the options.
  The file says `decision: asked`, and then `f10-state.sh set ship blocked judge` ends the run.
  The answer resumes the run at `judge`.
  **Refactor as agreed** runs the yellow route, and **stop** runs the red route.

**The trace** is what the judge leaves on the PR after `pr`.
It is left when the frontmatter says `traces: on` and the branch has an open PR or MR.
With `traces: off`, every route still runs, but the judge sets no status, posts no comment and writes no state block.

- **Status**: a commit status named `judge` on the PR's head, set after this step's push: `f10 pr status --name judge --state <success|failure> -m '<text>'`.
  After a yellow push, add `--sha <the pushed commit>`.
  The command cuts the text to 140 characters.
  The state and the text depend on the verdict:
  - green: `success`, with the reason.
  - yellow: `success`, with `proceed with changes: <n> changes`.
  - red: `failure`, with `do not merge: <the reason>`, cut to fit.

  A driven orange ask sets `failure` with `rethink: waiting on a decision` before the run ends blocked.
  The status for the color the verdict settles on replaces it.
- **Comment**: post it with `f10 pr comment`, the text on stdin.
  Never post one while an orange ask waits.
  - green: one line, the verdict and its reason.
  - yellow: the verdict and its reason, a line per change, and the commit's short sha.
  - red: "Do not merge", the reason, and the smallest thing that would change the verdict.
- **State block** (`docs/traces.md`): run `f10 trace state --step judge` after the status.
  A driven orange ask passes `--asks 1` along with its `failure` status.
  When the judge resumes on the answer, it passes `--asks 0` before it sets the settled color's status.
  A non-zero exit makes the step `partial`, never a failed step.

The status and the comment both read as the user's own (`conventions/context.md`).
A failed post makes the step `partial` (`conventions/failure.md` rule 7).
A retry is safe, because `f10 pr comment` and `f10 pr status` never post the same thing twice.
The report adds a `commit` row when a yellow verdict pushed.
It adds a `status` row (the sha and its state) and a `comment` row (its url) when they were posted.

**On failure:** the step fails on an unknown task id or a PR it cannot read (`conventions/failure.md`).
A verdict file that cannot be written is a failure too.
The verdict stays in chat, and the report carries the file's content and its path.
After `pr`, the step also fails when the PR was closed or merged since `pr` ran, on red verify, on a failed post (above), and on a rejected push.
A rejected push stops the step with the commit left local, badge `partial` on `judge`, and nothing posted.
Never force-push to clear it.
A **stop** verdict is a success, not a failure.

Overlay: a `--- overlay: judge.md ---` section in the project block above extends this step, and wins where the two differ.

=== steps/debug.md ===

# Step · debug - from a report to a confirmed cause

Input: a raw report from `/f10:debug`, or a bug task from the investigate step.
A raw report is an error, logs, a screenshot or a complaint.
A task is the same report in a tracker, and runs the same investigation.
Output: a debug brief per bug, or an investigation report.
Badge: leaf `debug`, in the capture phase (`f10-state.sh set capture running debug`).
When investigate runs it, the leaf is in the plan phase.

**This step investigates and never fixes.**
It finds the real cause and proves it exists, and the fix goes through plan and ship.
A reproduction is not required.
A reproduction test that failed is kept for the fix: the brief carries its code, implement adds it first, and it turns green with the fix.
The tree is left as found, because the fix may run in another worktree.

**A task that carries an investigation** (a root cause at `file:line` with its evidence) asks once: **trust it** or **verify it**.
Trust carries it into the brief as written, with the outcome `trusted`.
Verify runs the points below and checks the result against the task's account.
A driven run trusts it when the cited code still reads as the task says, and verifies otherwise.

1. **Split a raw report into problems**, each investigated on its own, because unrelated problems never share a task.
   With more than three, ask which to chase (driven: one ask).
   A bug task stays one task and one PR, unless its parts should ship separately, which the brief then proposes as a gap.
   An expected behavior inferred from the code is marked as inferred.
2. **Gather evidence, cheapest first**: the code path, its git history against the onset, config, logs and data, then a reproduction.
   Production is read-only.
   A failing unit test is the cheapest reproduction, and it stays required when the cause looks obvious, because that is where a fix lands on the symptom.
   A reproduction the project cannot run cheaply, such as one needing production data, is asked about first.
   The options are **reproduce anyway** with an estimate, **diagnose from the code** (`skipped (costly)`), and **I'll give you a reproduction**.
   A driven run asks only under `debug_costly: ask`, and otherwise takes `skip` (the default) or `reproduce`.
   The steering `no repro` gives `skipped (no repro)`, and `with repro` forces a reproduction.
3. **Settle the cause** at the `file:line` where the bad value or decision is made, not where it surfaces.
   It is **confirmed** when it explains every symptom and evidence beyond the code read shows it.
   A change dated to the onset counts only when its diff introduces the cause.
   Otherwise it is **likely**.
4. **Sort each problem.**
   - A confirmed bug gets a brief.
   - Not a bug (working as built, data, config, a third party) gets an answer with evidence, and no task.
   - Unsettled: one `AskUserQuestion` for all of them (driven: one ask), naming the exact evidence that would settle each.
     Retry once with the answer.
     From `/f10:debug`, a likely cause gets an option to capture it as `unconfirmed`, and a problem still unsettled gets no task.
     From a task, it is planned anyway as `unconfirmed`, because the reviewer and the judge see the gap in the plan.

   One problem's outcome never holds back the others.
   From `/f10:debug`, with no brief and no answer, the badge goes `blocked` with a `note` on what to collect, and with answers only, `skipped`.
5. **The brief**, which becomes a task by capture, or a task's plan `## Reproduction`:
   - the report, in one line
   - `Reproduction: <outcome>`, and the evidence
   - the root cause at `file:line`, since when, and whom it affects
   - the test that fails before the fix, else a manual check
6. **The path**, from `/f10:debug`.
   The usual path is capture, fetch, investigate and plan.
   For a bug that hurts users now with a one-place fix, offer a quicker flow the project declares.
   Run it only when the user picks it, and never in a driven run.
   A planless flow skips the task and the plan, and a flow ending in `push` skips the PR.
   The option is `/f10:ship <name>: <the brief>`, saying what it skips (`f10 flow <name>`).

## The outcome

- `full` - a run reproduced it
- `obvious` - a failing test is the reproduction
- `traced` - other evidence confirmed it
- `trusted` - the task's own investigation, taken as written
- `skipped (costly)` or `skipped (no repro)` - point 2
- `unconfirmed` - the brief says what was tried

## Attribute

Once a task id exists, for every outcome: `f10 task regression <task-id> --commit <sha> --lines <path:start-end> --found-by <bisect|blame> --confidence <confirmed|likely|unclear> --repro <outcome's first word>`.
The commit is the `git bisect` result when one ran, else `git blame` on the root-cause lines at the base, which is only a lead until its diff is read.
A fault no diff review could see adds `--class out-of-reach`.
With no cause or no commit, drop `--commit` and `--lines`.
A failure here is one line in the brief, never a stop.
A printed task becomes the plan header's `Regression of: <the line>`.

Overlay: a `--- overlay: debug.md ---` section in the project block above extends this step, and wins where the two differ.

=== steps/plan.md ===

# Step · plan - from investigation to an architect-grade plan

Role: a **senior software architect** in the project's stack, unless the investigation brief settled another base role, plus the conditional roles its areas trigger.
Input: the investigate step's brief.
Context: `project.md` guardrails and house style.

1. **Design a conventional solution.**
   Reuse the abstractions the code already has.
   A claim the brief marked unmeasured is measured by a stage before any stage acts on it, and the later stages say what each result changes.
   Follow the project's CLAUDE.md and the guardrails `project.md` declares.
   For example, when the project names a canonical UI component gallery, design with its components and never build a parallel set.
2. **Write a staged plan.**
   The plan opens with a few **header lines**, one fact each, in this order:
   - **Roles** comes first.
     It records the roles the plan was written under, which are the `Role:` line above with the conditional roles added, so that `/f10:ship` runs the later steps under the same roles.
     Usually the line is one flat list.
     When `project.md → Roles` replaces a base role or scopes a role to some steps, the line names the roles for each group of steps, each with its source, such as `Roles: all steps: senior marketing analyst (replaces base, report work) + senior Python developer (framework work)`.
   - **Kind** follows, but only for a `bug`, a `refactor` or a `spike` (`Kind: bug`).
     A plan with no Kind line is a feature.
   - **Areas** follows when the frontmatter declares `flow_by_area`.
     It lists the areas the investigation brief settled, in the words the map uses.
     `/f10:ship` picks the flow from it when it runs on the plan alone.
   - **Regression of** follows for a bug whose attribution named the task that introduced it (`steps/debug.md` → Attribute).
     It holds the line `f10 task regression` printed, such as `Regression of: FT-414 (missed, confirmed)`.
   - **Depends on** follows when the task has a base task.
     It has one when the steering names one (`f10 start --after`, or an order such as `B@A`) or the task body ends in an `After:` line.
     It holds the base task's id and the path of its plan.
     A join started under `--plan` names several bases, and the line holds each id with its plan's path.
     The plan designs against the base task's plan, or the base task itself when that plan is not written yet, never against this checkout.
     There is no fallback when the base task is absent.
   - **Bundle** follows when the plan covers several tasks (`Bundle: ABC-1+ABC-2`).
     The first task is the lead, and the others are its riders.
     A bundled plan also has a `## Riders` section, which lists each rider's acceptance criteria under the rider's id.
     The stages cover every task in the bundle.
     Members planned one by one instead keep a plan file each, with no `Bundle:` line, and `/f10:ship` then builds them all, lead first.
     When some members of a bundle already have plans of their own, the preamble prints an `f10 plans (bundle)` section.
     The plan step follows it, whether ship or the plan skill runs it:
     - It plans only the members that section names as unplanned, each into its own file `<storage root>/plans/<ID>.md`, with no `Bundle:` line.
     - It leaves every saved plan as it is, because those plans were reviewed one by one.
     - Each member's lore intent goes to `--change <that member's id>`, because the lead's intent belongs to the lead's work and is neither replaced nor superseded.
   - **Size** comes last.
     It holds the plan's size and the reason in a clause, such as `Size: small - one cause at <file:line>, one area`.
     How to choose the size comes after the full plan shape, below.

   A bug, a refactor and a spike each open with a section of their own, after the header lines and before the stages:
   - **bug** - `## Reproduction` opens with the debug pass's outcome.
     That line is one of `Reproduction: full`, `obvious`, `unconfirmed`, `traced`, `trusted`, `skipped (costly)` or `skipped (no repro)` (`steps/debug.md` → The outcome).
     With debug off, it is `Reproduction: not run (debug off)`.
     Then it holds the steps or input, and the expected behavior against the actual one, or, with no run, the evidence that shows the bug.
     It also names the root cause at `file:line` and the test that will fail before the fix.
     An `unconfirmed` or `skipped` one also says what was tried, so the reviewer and the judge see what is unproven.
     The first stage writes that test.
     Sometimes no automated test can reproduce the bug, as with a race, a third-party outage or UI timing.
     In that case the section says so and names a manual check instead.
   - **refactor** - `## Invariant` holds the behavior that stays the same and the tests that prove it.
     When coverage is missing, the first stage writes characterization tests, which pass before any change is made.
     An existing assertion that must change is a behavior change, so the plan names it and says why.
     Without that, the work is not a refactor.
   - **spike** - `## Question` holds the question, the decision its answer feeds, and the evidence that counts as an answer.
     A spike's stages are experiments, not features to build, and each one names the evidence it produces.
     A spike's Consequences section states what the likely recommendation would commit the project to.

   Then come the ordered **stages**.
   Each stage names the critical files it touches, any data or migration work, and the tests to add or adjust.
   The stages also weigh the main tradeoffs and the alternatives.

   Then comes **`## History`**, because the files a plan touches often have a record that should change the approach.
   Write the plan in two passes.
   First draft the stages, which names the files.
   Then run one `f10 history --task <id> <path>...` call over every file the stages name, and revise the draft against what it prints.
   `--task` leaves this task's own commits out, which the branch alone would not do when the plan runs from another checkout.
   The command lists the tasks whose commits touched those files lately, their review rounds and recurring findings, the regressions they shipped, and the lessons and decisions anchored there.
   It drops a task whose lines were mostly rewritten since, so the record it prints still applies to the code.
   It prints a median or a rate only over three reviewed tasks or more, because two tasks are an anecdote.
   Only reviewed tasks count, because work from before the ledger has no review to count.
   - **Each bullet says what the plan did with one fact**, `kept as is, because ...` included, and cites the ids the line printed.
     A plan that ignores a recurring finding, or contradicts a decision, says why in that bullet.
   - **The history is evidence for the design, not a rule over it.**
     The history may change only one header line, the size.
     A `small` plan is raised to `normal` when its files' tasks needed a median of 2 review rounds or more, which means most of them needed a second round.
     If it stays `small`, its bullet says why this one differs.
   - **A plan that departs from a lesson or a decision records it as a decision of its own.**
     This lets whoever reads the file's lore later see the override and its reason.
     The entry's anchor is one of the `anchors` that `f10 history --json` lists for it.
     Once the file is on disk, write `f10 lore add decision --change <change> --anchor <the entry's anchor> --chosen <the plan's approach> --rejected '<what the entry holds>: <why it no longer holds>' -m "<why, naming the entry's id>"`.
   - **With nothing found**, the section is the one line `No history for these files.`, which the command prints.
     The section is never left out, so a reader can tell "checked, nothing" from "not checked".
   - **A replan runs `f10 history` again**, because its stages may name other files.

   ```
   ## History
   - drive/drivetick.go: median 2 review rounds over FT-388, FT-402, FT-410. Size raised to normal; stage 3 adds a resume-path test.
   - recurring finding: tests and docs in 4 of 5 (FT-371, FT-390, FT-395, FT-401). Stage 2 covers it.
   - decision 01M705ARP6 (FT-301) rejected an in-memory title cache, because hooks are separate processes. This plan reads task_refs instead.
   ```

   Then comes **`## Consequences`**, a few lines of prose in the sense of an architecture decision record (ADR).
   It says what the chosen design makes easier, what it makes harder, the constraint the design now depends on, and what to revisit under which condition.
   For a bug, it also names the related failures this fix leaves uncovered, if there are any.
   When no trade-off is worth naming, write `## Consequences - none`.

   The last section is **`## Gaps`**, in the shape `conventions/gaps.md` gives, or `## Gaps - none`.
   The hand-off (point 4) offers to fill the open gaps.

   Each of these sections holds something different.
   The stage tradeoffs weigh the alternatives.
   History records what the files' past changed in the plan.
   Consequences records what the chosen alternative costs.
   Gaps holds what is still undecided.
   Rollout and monitoring stay out of the plan (**Altitude**, below).

   **Size the plan** by how much design the implementer still has to do, the same way capture sizes a task body.
   Most plans are normal, which means the full shape above.

   A plan is small when the work is already decided, which means all of these are true:
   - You know where the change goes.
     For a feature, the task says so.
     For a bug or a refactor, the task's _Root cause_, this run's debug brief, or a single `file:line` from the investigation brief names it.
   - It touches one area.
   - No other competent engineer would make a different call on it.
   - There are no gaps.
   - The plan rests on no task claim that the brief marked failed, unchecked or unmeasured.

   If you are unsure about any of them, the plan is normal.
   A spike is never small, because its `## Question` has to spell out the decision and the evidence.
   Neither is a refactor without test coverage, because writing the characterization tests is a stage of its own.

   A small plan keeps the header lines and cuts the rest down to a few parts.
   First comes the brief in a few lines, then one stage that names the change, its files and its test.
   Then come `## History`, `## Consequences - none` and `## Gaps - none`.
   For a bug, the `## Reproduction` section shrinks to the root cause at `file:line`, the expected behavior against the actual one, and the failing test.
   A refactor's `## Invariant` stays as written.

   A plan is large when it bundles tasks, cuts across the codebase, or has a boundary worth fencing off.
   It has the normal shape, with the stages arranged around that boundary.

   Once the plan is saved, its size changes only when a judge's change is folded into it.
   That change rewrites the `Size:` line and adds the sections a normal plan has.
   A decision the implementer meets while building goes in the implement step's hand-off, as it does for any plan, and does not resize the plan.

   **Altitude: write as a senior engineer who knows this codebase, not as a code generator.**
   - **Prose, no code.**
     Name the file, type and function, and say *what* changes and *why*.
     Use a signature or a one-line pseudocode sketch at most, and only when words leave the intent unclear.
   - **No effort estimates.**
   - **No process boilerplate**, such as deployment checklists, rollout or monitoring sections, or speculative feature flags.
     Include it only when the task calls for it, and then in one line.
   - **A handful of stages.**
     A small plan has one.
     When a plan reaches eight, collapse them.
     The tradeoffs are real ones, not filler risk tables.
3. **Save the plan.**
   The plan file is this step's deliverable.
   `Write` it to **`<storage root>/plans/<TASK-ID>.md`**, because `/f10:ship` reads this exact path.
   Take the root verbatim from the load's `storage root:` line.
   `<TASK-ID>` is the exact tracker id, uppercased, as in `<storage root>/plans/ABC-2049.md`.
   A bundle uses its lead's id.
   A plan with no task id uses a short kebab slug instead.
   Create `plans/` if it is missing.
   With in-repo storage under stealth, keep `.f10/` listed in the exclude file that `git rev-parse --git-path info/exclude` names.
   With **out-of-tree storage** (`~/.f10/<project>/`), write **nothing** inside the project directory.
   - **The main agent writes the file**, not a subagent.
   - **An existing plan is archived, never edited.**
     Run `mkdir -p <storage root>/plans/archive/` and move the old plan to `archive/<TASK-ID>.<N>.md`, where `<N>` is the next integer.
     Then `Write` the new plan, with no `Read` first.
     A `Write` error is a real failure, never a sign that the file is "already written".
   - **In plan mode or read-only mode, never stop silently.**
     Call `ExitPlanMode` to present the plan and get the go-ahead, or ask the user to leave plan mode with shift+tab.
     Then write the file.
   - **Lore** (`docs/lore.md`): once the file is on disk, a plan with a task id records its intent with `f10 lore add intent --change <change> -m "<text>"`.
     `<change>` is what `f10 lore change` prints.
     That is the task id (a bundle's lead) for the task's first PR, and `<id>.<n>` for its `n`-th.
     So a follow-up PR's intent never replaces the first PR's.
     A plan with no task id writes no intent.
     The body is two to four sentences on what the change does and why, for someone reading it beside the code later.
     It gives the domain reason, with no plan, stage or f10 vocabulary.
     A spike's intent states the question and what its answer decides.
     A replan is a run that archived a plan above.
     A replan supersedes the standing intent with `--supersedes <id>`, where `<id>` is the id that `f10 lore show <change> --json` lists for the `intent` entry.
     A follow-up PR's plan is not a replan, because `f10 finish` archived the first PR's plan, so it writes a fresh intent into its own change.
     A judge revising the plan file in place is not a replan.
     A second intent without `--supersedes` is refused, and the refusal names the standing one.
     A failing `lore add` is one line in the hand-off, never a failed step.
4. **Hand off.**
   Confirm the file exists and present the plan.
   Report per `conventions/report.md` with `f10 task report <id> --plan <path>`.
   Under the facts block, name the size and its reason in one line.
   Then offer to fill the open gaps (`conventions/gaps.md`).

**On failure:** when the file cannot be written for any reason other than read-only mode, put the full plan in the message, with the path it was meant for.

Overlay: a `--- overlay: plan.md ---` section in the project block above extends this step, and wins where the two differ.
