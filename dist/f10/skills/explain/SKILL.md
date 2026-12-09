---
name: explain
description: "f10 explain skill - explain a change (what it was, what it is now) or a concept, file, package or function, to a peer who knows the project. Use when the user says \"/f10:explain <this branch | PR | task-id | concept | path | symbol>\", asks what a branch or a PR is about, asks what some term, module or function in this codebase is, or wants catching up without running anything."
allowed-tools: Bash, Read, Grep, Glob, Write, Edit
argument-hint: "<PR | task-id | this branch | concept | symbol> [--paced]"
---

# f10 · explain

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--paced`: follow `modes/paced.md`, which shows the explanation one beat at a time.
  It reads in a side pane beside the chat when the agent host (Herdr today) can open one, else one beat per turn, and everything below still runs.
- `<subject>`: a change or a concept, path or symbol; the step's **Route** paragraph reads it.
- No argument: the current branch against its base.
  Say in one line which branch and base you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" explain`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then comes the explain step.
   Each included file opens with a `=== <path> ===` line.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **explain** step.

**Exit**
- Stay in the conversation, talking normally: a follow-up question is a question, not a request to explain again.
  Under `--paced` in chat, a `.`, an empty prompt, `q` or a question goes to the paced run until it reports its record.
  A paced run in the reader pane hands the chat back at once, and a reply typed in chat meanwhile is a normal follow-up.
  When the pane closes, its background command wakes the session, which prints the settled note.
- Next: `/f10:judge` for a doubt about the shape, `/f10:review` for a bug worth confirming, `/f10:demo` for a thing worth seeing run.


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

=== modes/paced.md ===

# Mode · paced - an explanation one beat per turn

A **paced** explain prints the explanation in short pieces, one per turn, and waits.
The reader can ask about a piece before reading the rest.
The answer then reshapes the rest, because an early answer can make a later piece wrong or redundant.
The content follows the **explain** step's rules as written, so only the delivery changes.

## Activation

The token **`--paced`** in an `/f10:explain` argument turns paced mode on.
Strip the token, then read the rest of the argument as the subject.
Only explain takes it.

## The key and the files

The **key** names the run's files.
It is the task id when the subject is a task, or a change whose PR or branch names one.
Otherwise it is a short kebab slug of the subject, such as the branch name for `this branch` or the term for a concept.
Every `/` in the key becomes `-`, so each file sits directly under `explains/`.

- The **draft** is `<storage root>/explains/<key>.draft.md`, the whole explanation, written before the first beat.
- The **record** is `<storage root>/explains/<key>.md`, what the reader saw, written at the end.

Create `explains/` if it is missing.
Take the storage root verbatim from the load's `storage root:` line.

## The draft

Write the whole explanation to the draft before printing anything, and never print the draft.
A draft left by an abandoned run on the same key is stale, so remove it with `rm -f` before the `Write`.
The draft opens with a `# ` title line naming the subject, then the subject that the explain step reports first.
That subject is the facts block for a task id or a PR url, else its one line of prose, such as the branch and base taken.
Then come the **beats**, each under a `## <n>` heading, numbered from 1.
A beat is one claim and its evidence, at most three lines in the terminal.
A beat is never a lone sentence and never half of a list, because a fragment gives the reader nothing to ask about.
A bug noticed while reading (the explain step's one line) becomes a beat of its own, last.

## The reader pane

Once the draft is written, run `f10 explain open --wait <draft>` as a background command.
Inside an agent host with side panes (only Herdr today), the command opens a **reader pane** that shows the next beat with no model turn.
That pane is why the command runs in the background.
The pane opens as a split beside the chat, so the chat stays usable while it is open.
It runs `f10 explain read`, which shows a beat per Enter.
It sends a question to a fork of this session and rewrites the unread beats from the answer.
At the end it writes the record as **The end** says, and the background command exits.

- **Starting it**: a background command returns at once, with none of its output yet.
  Print one line, `reading beside the chat: Enter next, a question asks, q closes`, and end the turn, because the pane owns the run from here.
  A reply in chat while the pane is open is a normal conversation, so a `.`, `q` or question typed in chat does not go to the pane.
- **The command's end** wakes the session with its exit code and output.
  - **Exit 0** prints `record: <path>` once the pane closes.
    Read the record, then report as **The settled note** says.
  - **Exit 1** means the pane closed without writing a record, or the wait was stopped.
    Print the error line it gave, which names the draft when one is left.
  - **Exit 3** comes within a second or so: there is no agent host here, or it has no side panes or refused the pane, so nothing opened.
    Say so in one line, then deliver the beats in chat from the first one, as the rest of this file says.

A host with no background commands runs the command without `--wait` and ends the turn.
The settled note then waits for the next reply, which reads the record first.

## The settled note

The settled note says what the read changed, so nobody has to ask in chat afterwards.

- **No question**: a record with no `> Q:` line gets one line, `read to the end, no questions`.
  A record that ends with `_Read <n> of <total> beats._` stopped early, so the line is `read <n> of <total>, no questions`.
- **Questions**: print a **Settled** note of two to four bullets:
  - what the answers changed in the original explanation
  - decisions the reader made in a question or a comment
  - points still open or unconfirmed

  Each bullet is one line, written from the record's questions and answers alone.
  Append the same bullets to the record under `## Settled`, because a later reply about this explanation reads the record first.

## A beat turn

The sections from here to **The end** are the chat route, taken when `f10 explain open` exits 3.

Print the next beat as `<n>/<total>` followed by its text, and end the turn.
`<total>` is the draft's current beat count, so it changes when a question rewrites the draft.
The first beat's message carries two more things.
Above the beat goes the draft's subject, the text between its title and `## 1`.
Under the beat goes one line: `.` continues, a question asks, `q` stops.
Later beats print nothing else.

A continue turn makes no tool call, because a turn with a tool call takes longer and the reader is waiting.
The last printed `<n>` is the position in the draft, so read it back from the chat when unsure.

## The reader's reply

- `.` or an empty prompt prints the next beat.
- `q` or `stop` ends the run now, as **The end** says.
- Anything else is a question.

## A question turn

1. Answer in two or three lines.
2. Edit the draft's beats after the last one printed.
   Cut what the answer made redundant, add a beat for what the question showed was missing, and rewrite what the answer changed.
   Renumber them after the last printed beat.
   Leave the printed beats as they are, because the reader already read them.
3. Keep the question and the answer for the record, placed after the beat they followed.
4. End the turn at the answer, and wait for `.` before the next beat, because the reader may ask a follow-up.

## The end

After the last beat, or on `q`, write the record:

- a `# ` title line naming the subject
- the printed beats in order, without their `<n>/<total>` prefix
- each question as `> Q: <question>` with its answer under it, after the beat it followed

If `explains/<key>.md` already exists, move it to `explains/archive/` first, so a second paced run on a subject keeps the first.
It takes the first free name of `<key>.md`, `<key>.1.md`, `<key>.2.md` and so on, the names `f10 explain read` uses too.
Then delete the draft.
Report per `conventions/report.md`: the `task` and `title` rows when the key is a task id, then an `explain` row with the record's path.
A beat left unprinted after `q` is dropped, and the report says how many.
When any question was asked, the report ends with the settled note, and the record gets its `## Settled` section, as **The settled note** says.

After the report, a reply is a normal follow-up again, as the skill's Exit says.

=== steps/explain.md ===

# Step · explain - what one thing is, to a peer

Role: the engineer **who knows this thing**, explaining it to a peer who knows the project.
Input: a change or a thing.
A change is a branch, a PR/MR, a task's branch, a commit range or the working tree.
A thing is a concept, a file, a package or a function.
Output: a few sentences in chat, or under `--paced` one beat per turn (`modes/paced.md`).

The step gives no verdict, hunts no bugs and collects no evidence.
The reader already knows the product, the domain and the codebase.

## Which kind of subject

The subject is a change when it is one of these:

- nothing at all, or `this branch`
- a PR/MR number or url
- a task id or a tracker url
- a sha, an `<a>..<b>` range, or "last N commits"
- `local`, `staged` or `uncommitted`

Anything else is a thing.
An existing path is a file or a package.
A word or a phrase is a concept or a symbol.

Words around the subject, such as "very short" or "is it just a day off?", frame the question.
They are not part of the subject's name, and the answer honours them.

## A change: what it was, and what it is now

The reader knows the codebase but not this change.
So cut every sentence that would still be true without this diff.
For example, "The service caches responses in Redis" goes if Redis was already there, but "The cache moved from in-process to Redis" stays.
Keep a fact only if the reader would get the change wrong without it.
Name identifiers, such as a column, a method, a flag or a package, and leave out what they are *for*.

1. **Gather the diff.**
   What to read depends on the subject:
   - **No argument**: the current branch against its base, which `f10 pr base` prints, through `f10 pr diff` and `f10 pr view --comments`.
   - **A PR/MR**: `f10 pr diff` and `f10 pr view --comments` with its number or url.
     Also read the task that the view's `task:` line names, and that task's plan.
   - **A task id**: `f10 task read <id>`, its plan at `<storage root>/plans/<TASK-ID>.md` if one exists, then `f10 pr diff <id>` and `f10 pr view --comments <id>`.
   - **A sha or a range**: `git show` or `git diff`.
   - **`local`, `staged` or `uncommitted`**: `git diff` and `git diff --staged`.

   On the branch checked out here, `f10 pr diff` includes the working tree, so a branch with no commits yet still shows its uncommitted work.
2. **Read the old behaviour from the `-` lines**, such as a removed validation, a deleted method or a dropped default.
   The task and the commit messages say what was *intended*.
   If they disagree with the diff, follow the diff and say that they disagree.
3. **Lead every item with both sides**: what it was, and what it is now.
   - Good: **"The cache moved from in-process to Redis."**
   - Bad: **"Adds a Redis cache."** or **"Caching improvements."**

   For something new, name the absence: "there was no retry at all; failed calls now retry three times".
   Under each lead, write at most two sentences: the mechanism, and the reason a reviewer would ask for.
4. **Write one item per change the reader would notice.**
   Write two to five items, and keep them to one screen at most.
   Group the items by decision, never by commit.
5. **If nothing outside the code behaves differently, say that the change is invisible.**
   For example: "Nothing behaves differently; the retry logic moved from each caller into `transport.Do`."
6. **Mention rollout only if deploying needs something.**
   That is a migration, a sequence of two deploys, a backfill and what it skips, a population that stays degraded until it is touched, or debt left knowingly.
   If the change is drop-in, write one line saying so, or nothing.
7. **Mention review only if one ran**: one line per finding that changed the code, worst first.
8. **Report the subject first, then the items.**
   For a task id or a PR url, the subject is a facts block (`conventions/report.md`).
   For any other subject, it is the first line of prose.

## A thing: what it is

Write three or four sentences, or five if the thing is really two things.
Cut every sentence that would still be true if this thing did not exist.

1. **Find it in the code.**
   For a path, read the file, or the package's entry points and its callers.
   For a word, grep for the type, table, function, constant or enum value it names, then read the definition and two or three of its uses.
   If a README or a comment disagrees with the code, the code wins, and say that they disagree.
2. **Say what it is in one sentence**, such as "A grace period is the window after an invoice is due before it counts as overdue."
3. **Say what the name hides**, because this is the sentence that matters most: what the thing triggers or touches, and the state it leaves.
   For example: "It is not just a delay: entering it pauses reminders and opens a dunning task for each unpaid line."
   If nothing is hidden, say that the name is the whole story.
4. **Point to the one place to look**: the identifier the reader would grep for next.
5. **Stop.**
   Leave out history, motivation and rejected alternatives.
   If the question was framed, such as "is it just X?", answer it directly: yes, or no and what else it is.

## Either kind of subject

If you notice a bug while reading, give it one line.
That line points at `/f10:review` to check whether the bug is real, or at `/f10:judge` to check whether the shape is right.
Never hold back the explanation because of the bug.

The user may ask you to post the explanation on the PR or the tracker.
Posting is outward-facing, so confirm the target first.
The posted text carries no f10 traces (`conventions/context.md`).

**On failure**, such as an unknown task id, an unreadable PR, or a word that matches nothing in the code, say what you searched.
Never explain something you could not find.
**An empty diff is not a failure**: say that the diff is empty and name the base.

Overlay: a `--- overlay: explain.md ---` section in the project block above extends this step, and wins where the two differ.
