# Setting up a project

f10 works in any repo with nothing declared: it infers the tracker from the git remote, the stack from the build files, the verify commands from the justfile or Makefile.
Declaring a fact stops the guessing for that one fact.
Everything you leave out stays inferred.

## Register the project

```bash
f10 init
```

Writes `.f10/instructions/project.md` from what detection found and adds `.f10/` to `.git/info/exclude`.
Detection covers the stack, the tracker and its id format, the host and PR CLI, the verify commands, storage and visibility.
A section it could not detect is left out, not stubbed.
It never overwrites, so re-running is safe.
The file's existence is what marks a repo as an f10 project.
The `Project` one-liner is left for you: no probe knows what a project *is*.

`f10 config` prints the effective configuration with where each value came from, the way `git config --show-origin` does.
The origins are `detected`, `declared (main)`, `declared (worktree)`, `declared (edition)`, `default` and `absent`.
`declared (edition)` is a value a team's edition bakes in for all its repos, which a repo cannot set to anything else ([editions](editions.md#what-an-edition-bakes-in)).
`--json` prints it for scripts.
After the project's settings it prints what each of your own files in `~/.f10` sets for every project.
The Settings page of [f10 web](web.md#the-pages) shows the same.

`f10 config set <key> <value>` changes one setting and `f10 config unset <key>` takes it out, in the project's `project.md` or with `--global` in your own file.
Both keep the comments and the order of the file, and refuse a value that would break it ([change a setting](cli.md#change-a-setting)).
Editing the files by hand works as well.

Run it before the first plan.
With nothing declared, task ids take a prefix derived from the checkout's name (`r3` → `R3`, `git-undo` → `GU`, `herdr` → `HER`).
A prefix with two digits reads them as words instead, so `p44` gives `PFF`.
That prefix names every plan file and is how a branch is searched for its task.
`f10 init` writes it down, so a rename or a changed rule later cannot leave two eras of plan files side by side.
A two-letter abbreviation of a one-word name is your choice to make, in `tracker.id`.

## `project.md`

Two halves.
A YAML **frontmatter** block holds the facts the `f10` binary acts on, typed, so a typo is an error rather than a silent default.
Free-form markdown under the headings below holds everything else, for the model.
Only **Tracker** matters for the flow's contracts; the rest have workable defaults.

```markdown
---
visibility: stealth
tracker: {kind: github, id: GH-###}
merge_method: squash
flows:
  default: plan implement review:local pr
  local: plan implement commit
---
# my-project · f10 project instructions

## Project

Go service for invoices.

## Tracker

GitHub issues need no adapter: f10 reads and creates them.

## Verify

`just lint` / `just test`
```

| frontmatter key | what it declares | default |
|---|---|---|
| `visibility` | `stealth` or `public` | `stealth` |
| `storage` | `in-repo` or `out-of-tree` | `in-repo` |
| `layering` | `extends` or `replaces`, in a linked worktree only | `extends` |
| `tracker` | `kind` (`github`, `gitlab`, `notion`, `jira`, `files`), `id`, the task id format, an optional `priority` map from the four levels to the host labels that carry them, an optional `size` map from the four sizes to their labels or `off` ([Size](#size)), an optional `status` map from `started`, `shipped` and `finished` to the tracker's own words ([Reporting back](#reporting-back)), optional `kinds` and `create` for what a new task carries ([Kinds and new tasks](#kinds-and-new-tasks)), and for `files` an optional `dir` ([Local file tracker](#local-file-tracker)) | host issues via `gh` or `glab`, else `files` when no host CLI reaches the checkout; ids prefixed from the project's name; no priority; no status moved, except a files task's `finished` move to `closed` |
| `merge_method` | `squash`, `merge` or `rebase`, for `f10 finish` | the merge method the repo allows, else squash |
| `catchup` | `rebase`, `merge` or `off`: how a branch is brought up to date with its base; `off` stops ship integrating before implement, `pr` and a change judge (it still asks about a base with no code), and leaves `/f10:catchup` and the daemon running | `rebase` |
| `catchup_stacked` | `merge` or `rebase`: how a branch is brought up to date with a base that is another task's branch, the stacked PR's target. `rebase` replays that base's old commits into the branch if the base later rebases or squash-merges; `merge` never does. Once the base is rewritten, a branch holding its recorded tip catches up by `onto` instead, whichever is declared | `merge` |
| `traces` | `on` or `off`: what f10 leaves on the host. `Task:`, `Step:` and `Review:` trailers on every commit a step makes, `Task:` on the squash commit `f10 finish` lands, a hidden state block in the PR body rewritten by each step after the PR, and a local review's or a judge's commit status and PR comment after the PR; off, nothing, and `f10 pr status` declines | `off` |
| `candidates` | `backlog` and `deeper`, each a tracker status or a list of them, and `limit`, how many candidates the pool lists ([Candidates](#candidates)) | the tracker's own backlog statuses, and 50 |
| `workdays` | the days the project is worked on, such as `[mon, tue, wed, thu, fri]`, or `on` for this machine's days, or `off`. It puts a date on Now ([Working days](#working-days)) | `off`, and `on` where a Day was saved before Now replaced it |
| `day_starts` | a time from `"00:00"` to `"12:00"`: when a working day starts. Work before it belongs to the day before | `"05:00"` |
| `stale_after` | a number of days or weeks (`10d`, `3w`), or `off`: a task created longer ago than this goes to `/f10:judge` before it is planned, from the created date the tracker shows; anything but proceed stops the run blocked, and `anyway` in the steering overrides it | off |
| `bundle_max_lines` | a positive number of changed lines: the most a bundle `f10 start --propose` proposes may hold, because review quality falls as a diff grows and a bad rider holds the whole PR ([docs/cli.md](cli.md#proposal)) | `300` |
| `driver_timeout` | a positive Go duration (`45s`, `2m`): how long f10 waits on one verb of the project's [driver](driver-contract.md) before it kills the driver and fails the command with `no answer within <limit>` | `30s` |
| `lore` | `local` or `committed`: where `f10 lore` keeps its entries, `lore/` under the main checkout's storage root on this machine, shared by its worktrees, or `.lore/` at the checkout root, committed with the code ([docs/lore.md](lore.md)) | `local` |
| `lore_gate` | `warn` or `block`: what `f10 finish` does when `f10 lore check` fails for the task right before its merge. `warn` prints the reasons under the report and merges; `block` refuses with nothing changed. A passing check needs the intent, a judge verdict of proceed and no open blocker or major finding, so a flow with no `judge` entry stays on `warn`. Nothing about to merge is checked: a request already merged, `--local`, a spike's close ([docs/lore.md](lore.md)) | `warn` |
| `flows` | name to every entry a task runs through, as a list or one string split on spaces or arrows ([Flows](#flows)) | `default: plan implement pr finish` |
| `flow_by_area` | an area, in the plain words Roles uses, to the flow its tasks ship through when the user names none | `default` for every task |
| `untracked` | a list of flow names that need no tracker task: a transient task shipped through one stays off the tracker ([Flows that need no tracker task](#flows-that-need-no-tracker-task)) | none |
| `batch_env` | a list of environment variable names a batch passes to its commands, beyond the built-in allowlist (`PATH`, `HOME`, `SSH_AUTH_SOCK`, `GH_*`, `GLAB_*`, `HERDR_*`, `F10_*`, `CLAUDE_*` and the like): a batch runs in the per-user daemon, which sees only these ([docs/cli.md](cli.md#daemon)). | none |
| `watch` | `report`, `finish` or `off`: what the per-user daemon does for this project's tasks no batch owns. `report` tells when a PR merged or closed, an agent sits idle under a running phase, or a run stops; `finish` also finishes a task whose PR merged, with a clean worktree and an idle agent, and runs the janitor from each pass; `off` watches nothing. A project whose merges are a human's opts down to `report` or `off`; `finish` acts only on a PR already merged whose tip is the branch's, with an idle agent, so nothing unmerged is lost ([docs/cli.md](cli.md#watch)) | `finish` |
| `watch_ci` | `on` or `off`: with `on`, a watch pass sends an undriven task whose open PR reads red to its agent as `/f10:ci --driven`, once per head, with an idle agent and a clean tree; a task handed back with `f10 watch off` is never touched. With `off` the red PR is only reported, once per head. Off by default, because an unattended agent would commit and push a fix ([docs/cli.md](cli.md#watch)) | `off` |
| `watch_catchup` | `on` or `off`: with `on`, a pass under `watch: report` or `finish` also catches an undriven task's open PR up with its target when it needs it: the branch conflicts with the target, a catchup is already owed (a landed stacked base), or the host will not merge it while behind. Any other PR behind its target is left alone and told once per pushed head, so its CI is not restarted. A PR that needs a catchup is integrated by the watcher with an idle agent and a clean tree, the task's own agent settling any conflict and running verify as a driven catchup, and pushed a pass later once it ended clean, with a lease after a rebase; a task handed back with `f10 watch off` is never touched. A catchup that does not end clean leaves the branch as it was and is told once. Off by default: an unattended agent settling conflicts and force-pushing them is the riskiest thing the watcher does ([docs/cli.md](cli.md#watch)) | `off` |
| `reports` | `status`, `notify` or `pane`: how a batch's end, halts and asks reach you. `status` shows an end and a halt on the status line and notifies of a halt, and types nothing into any conversation. `notify` also notifies of an end. `pane` also types a prompt into the pane that started the batch, and never into another one. Your own default goes in `~/.f10/inbox.md` (`reports: notify`), and the project's value wins over it ([docs/cli.md](cli.md#delivery)) | `status` |
| `report_back` | `on` or `off`: a ship run posts its shipment on the task and moves it to its `shipped` status | `on` |
| `web_finish` | `on` or `off`: with `on`, a person's confirmed Finish on a task's card in f10 web merges the PR in a project whose `ceiling` turns `finish` off. It changes nothing without that ceiling, and `f10 config` says so ([Paces](#paces), **Who merges under the ceiling**) | `off` |
| `debug` | `on` or `off`: with `on`, a bug task goes to `/f10:debug` before it is planned: it triages how much reproduction the bug deserves, confirms the root cause from a reproduction or other evidence, records the task that introduced it, and saves a debug brief the plan is written from. `off` skips that pass, and the plan's reproduction is read from the code | `on` |
| `debug_costly` | `ask`, `skip` or `reproduce`: what a driven run does with a bug that is costly to reproduce (an external service, production data, a race, a long setup). `skip` plans from a code-read diagnosis marked `Reproduction: skipped (costly)`, `reproduce` spends the cost, and `ask` stops the run with one ask. An interactive run always asks | `skip` |
| `panes` | where f10 shows what an agent starts beside it. `commands` is `pane` or `background`: `background` makes every `f10 pane` verb exit 3, as on a host with no panes, so a demo starts its server in the background and a long verify runs in place. `demo_script` is `pane`, `popup` or `chat`: `popup` opens a hands-on demo's script over the agent (falling back to the side pane, then to chat), and `chat` makes `f10 demo script` exit 3, so the script is printed in chat | `pane` for both |
| `edition` | the name of the [edition](editions.md#a-repos-edition) this repo is worked with, such as `acme`. A skill or `f10 start` under any other edition stops and asks first, and the user's go-ahead (`--any-edition`) runs it anyway. `f10 init` under a custom edition writes it | none: no edition claims the repo |
| `review` | a remote review's four facts: `reviewer`, `arrives`, `trigger`, `done`, and an optional `settled` | from a Claude Code review workflow, else none |
| `web` | how f10 web looks and what its pages show: `theme` (`colors`, `dark`, `fonts`, `logo`) and `pages` (`blocks` and, for Now, `template`), with its files in a `web/` directory beside `project.md` ([a project's own look](web.md#a-projects-own-look)). An unknown key, token, page or block is an error; a wrong colour or a missing file falls back to the built-in look | the built-in look and pages |
| `standup` | `upkeep`: path globs that, alone in a commit, make it upkeep for `f10 standup` (schema dumps, a project's own codegen output); they add to the built-in lockfiles, generated files and snapshots, and `f10 audit map` leaves the same paths out when it picks a task's primary area | none |
| `verify` | a list of verify commands, each a `run` and optional `paths`, so a diff runs only the commands whose paths it touches ([Verify by path](#verify-by-path)) | none: the Verify heading, run whole |
| `agents` | a map from `default`, a step some flow names, or `step.kind` (`plan.bug`) to the agent profile it runs on, `kind:model:effort` or a part of it ([Agents](#agents)) | none: every step on the kind's own default |

An unknown key or a value outside its vocabulary stops every `f10` command except `f10 config`, which shows each fact with where it came from, and `f10 init`.

| heading | what it declares | default |
|---|---|---|
| Project | one line: what this is, and the stack | detected from build files |
| Tracker | the fetch and create adapters, and a parent adapter linking a subtask to its parent; the create and parent adapters apply only where neither a driver nor the host's issues create tasks ([driver contract](driver-contract.md#creating-a-task)); the properties capture sets on a new task ([Properties](#properties)) | `f10 task read` and `f10 task create` on the host's issues; GitHub sub-issues or GitLab work-item children for the parent |
| Hosting & PR | where code lives, how to open or refresh a PR or MR | from the git remote |
| Verify | the exact lint and test commands, and "never run X" rules | the justfile's or Makefile's lint and test entries, else the stack's idiomatic commands; the loader prints the result as `verify:` |
| Roles | the base role per step, replaced or added to, always or by area ([Roles](#roles)) | each step's base role |
| Review | added review categories, each with a source-of-truth file; what never to flag; who answers an `ask` | the four core categories, reviewed locally by a blind agent; every ask goes to you |
| Guardrails | domain rules a plan and its code must honour; the judge caps a plan that crosses one, or leaves a harm in a risk area they name, at rethink | none |

An adapter is a binding, not a suggestion: a fetch command that errors fails the step, and f10 never substitutes another tool.
The universal part is described in docs/concepts.md → Reading the project load.
Every other fact is described where it is acted on:

- flows, the area map and reporting back: `/f10:ship`
- the remote review: the review step
- `catchup` and `catchup_stacked`: the catchup step
- `stale_after`: the preamble, and the judge step's **Before planning**
- `traces`: the commit, resolve, judge and catchup steps

## Working days

Now is a list with no date, which suits a project worked on at any hour.
A job has days: work starts and stops, and "tomorrow" is the next working day.
`workdays` turns that on for one project, so a job and a personal project on one machine each have their own week:

```yaml
# the job's project.md
workdays: [mon, tue, wed, thu]
day_starts: "06:00"
```

A project that declares nothing has no calendar.
`workdays: on` takes this machine's days, the `workdays` in `~/.f10/standup.md`, which are Monday to Friday unless that file names others.

With it on:

- **Now has the date.** It says since when an unfinished task is left over, and counts what was finished today.
- **Put off means the next working day**, or a later date you name. The task is on the table again on that date, or on the first day after it that somebody works. So a holiday needs no declaring.
- **A task can have to be done today, or have a time to land in.** The page warns before the time is over, and says so when it was missed.
- **A day ends when the next one starts**, at `day_starts` in this machine's zone, and not at midnight. At 02:00 on Tuesday it is still Monday.
- **The standup** puts work past midnight under the day before, and starts a first report from the project's own last working day.

The list itself holds no date, so turning the key on or off changes no task.
With it off, a task you put off waits among the candidates until you add it.

A project that saved a Day before Now replaced it has working days on with no key, so that its dates and times stay.
`f10 config` says so, and `workdays: off` turns them off.

## Verify by path

By default every task runs the whole verify, even a diff that touches nothing those commands check.
The frontmatter's `verify` list scopes each command to the paths it checks, in the same glob syntax as `standup.upkeep`:

```yaml
verify:
  - run: just cli::lint && just cli::test
    paths: [cli/**, go.mod]
  - run: files=$(shfmt -f .) && printf '%s\n' "$files" | xargs shellcheck
    paths: [bin/**, "*.sh"]
  - run: just check-links
```

`f10 config verify` compares the branch with its base and prints only the commands whose paths match a changed file.
The changed files are the branch's commits, staged and unstaged work, and untracked files, so a new file counts before it is committed.
A rename counts as both of its paths, because moving a file out of a directory can break what that directory's command checks.
A command with no `paths` runs on every diff.
A diff that matches no command prints `verify: nothing to check` and names the paths, so the report states it as a fact.
If the base or the diff cannot be read, as on a detached HEAD, every command runs and the line says why.

The load runs before implement writes any code, so its line says to run `f10 config verify` again right before verify runs.
With `verify` declared, the Verify heading's prose is printed under a `rules from the Verify heading, not commands:` label ("never run X"), and is not read for commands.
A later layer's `verify` replaces the earlier layer's list whole, and an empty list is refused, so drop the key to go back to the Verify heading.
CI does not read the list, so keep CI running every check.

**A long command.**
A line in the Verify heading can call a command long, such as "`just e2e` is long".
Implement then runs that command in a pane beside the agent (`f10 pane run`), where the user watches it, and every other command in place.
A dev server is not a long command: it is a service, declared under [`services`](#services).
With `panes.commands: background` in the frontmatter, that command runs in place too.
The heading is printed with or without a `verify` list, so the line works under both.

## Overlays

A file `.f10/instructions/<step>.md` extends the generic step of that name.
A name with no generic step, `e2e` say, *is* the step: the overlay is its whole definition.
That is how a flow gets project-specific steps.

`/f10:audit` may propose lines for these files from the regressions the ledger records.
A proposal is a question in `review.md`, a required test in `plan.md`, or a guardrail or a flow change in `project.md`.
It shows each as a diff with the bugs behind it and applies none without your yes ([cli.md](cli.md#proposals)).

`ci.md` is the overlay the `ci` step reads when it triages a red PR.
It lists jobs known to flake, which are always rerun and never fixed.
It also lists jobs never to fix, such as a deploy preview, which are always a question.

`standup.md` is the overlay `/f10:standup` reads: the report's wording, sections and audience, in prose, and optionally an **Assigned** adapter, the command listing your open tasks for the Next questionnaire where `f10 task search "is:open assignee:@me"` does not (GitLab, most drivers).
It may also name a **Deliver** adapter, a skill, an MCP tool or a command that turns the report into a draft (a Gmail draft to your lead, say): f10 creates drafts and never sends, and an adapter that fails leaves the printed report to send by hand.
The overlay's wording and Deliver adapter apply only to a report covering that project alone; its Assigned adapter applies to that project's tasks in any run, `--group` and `--all` included, unless `~/.f10/standup.md` names one for it.
The prose under `~/.f10/standup.md`'s frontmatter is yours and wins where the two disagree, and a `## <group>` section in it can give one group its own wording and destination; a Deliver adapter, whose destination is yours, usually belongs there.
Adapters are named in that prose, never as frontmatter keys, which `f10 standup` rejects.

`cleanup.md` adds a project's rules to the cleanup step: its comment conventions, code or comments never to remove, more development-artifact patterns, typography.
Cleanup replaces em and en dashes by default; a project that keeps them says so here.

`handoff.md` says where the project keeps what a handoff lists: data changes, jobs to run by hand, settings.
Without it, the step looks where the stack usually keeps them, which misses anything a project keeps elsewhere.
It may also add a category, with where it goes among the built-in groups, else after them.
The built-in groups are Data, Run by hand and Config, then Deploy order, Breaks for consumers and Debt in prod.
For a Rails app:

```markdown
# Handoff

- **Data**: migrations in `db/migrate`; backfills are after_party tasks in `lib/tasks/deployment`, which run on deploy, so list each with the records it touches.
- **Run by hand**: rake tasks in `lib/tasks` that no deploy hook runs.
- **Config**: settings in `app/models/setting.rb` and secrets in `config/credentials`; say whether each is set before or after the deploy.
- **Sidekiq queues** (a category, after Config): a new or renamed queue, which the worker config must list before the deploy.
```

`pr.md` sets the PR's title shape, body shape and labels.
It may name **owned sections**, headings whose content something else maintains (a screenshots section a script regenerates): a `pr` entry that refreshes an open PR rewrites the rest of the description from the full diff and copies those sections verbatim.
It may also place or rename the additions section, `## Also in this change`, which lists the work the task did not ask for.
That section is never an owned one, because every `pr` entry renders it again from the change's lore.

## Roles

Every step opens with a base role: a senior engineer for implement and review, a senior software architect for plan.
`## Roles` in `project.md` adds to it or replaces it, one bullet per role:

- `+ <role>` adds a role on top of the base role.
- `= <role>` sets the base role, replacing the step's own.
- A step list in front scopes either to those steps: `plan, judge: = senior data architect`.
  No list means every step.

Bullets sit under **Always**, for every task, or **Conditional**, for a task that touches a named area.
An area is named in plain words, the way a task's _Areas_ note names it, with the paths that define it where that helps.

```markdown
## Roles

- **Always**: + senior Go developer
- **Conditional**:
  - user-facing UI (`web/`): + senior UI/UX engineer
  - schema (`db/migrations/`): plan, review: = senior database engineer
```

The base role for a step is, highest first: an applicable Conditional `=`, the step overlay's own `Role:` line (`.f10/instructions/<step>.md`), an Always `=`, then the step's built-in role.
The built-in role is the step's `Role:` line, else a senior engineer in the project's stack.
At the same rank a step-scoped `=` wins over an unscoped one, and a linked worktree's statement over main's; two still tied are a contradiction, which the run names rather than picks.
A role named per step in prose ("plan as a **senior software architect**") adds, like `+`; only `=` replaces.
A step takes its roles from the first of these that exists, else no area applies:

1. the plan's `Roles` line
2. the investigation brief
3. the task's _Areas_ note, which capture and brainstorm read

Every applicable `+` is added on top of whichever base won.
A task touching two areas that both replace the base role runs under its deliverable's area.
The other area's role is added, and the investigation brief says so.
The investigate step settles the areas and the base role.
The plan's `Roles:` line records the result, and `/f10:ship` inherits it.
A project with no `=` bullet sees every step run under its own role.

### Worked example: a non-code deliverable

A repo that generates marketing reports with a Python and JS framework, tracked in Notion, used by someone who does not write code.
It holds two kinds of task: report work (a new report, a revised analysis) and framework work (the templates and the scripts that build the reports).
Report work should be planned and built by an analyst, framework work by an engineer:

```markdown
## Roles

- **Conditional**:
  - report work (`reports/`, a new or revised analysis): = senior marketing analyst
  - framework work (`templates/`, `scripts/`): + senior Python developer
```

The steps still speak of code: critical files, migrations, a failing test.
Under a replaced role such an instruction applies by analogy or not at all, and the project's overlays carry the vocabulary.
A `.f10/instructions/plan.md` overlay says what a report plan holds:

```markdown
For report work, a plan holds, in place of stages over files:
- the questions the report answers, and for whom
- the sources, each with its period and owner
- the metric definitions, each with its formula and source
- the sections, in reading order
- the caveats: gaps in the data, assumptions, what the report does not claim

Critical files, data/migration work and tests do not apply to report work; Consequences and Gaps do.
Framework work plans as the generic step says.
```

A `.f10/instructions/capture.md` overlay says how a report task reads:

```markdown
A report task names its audience, the question it answers, the period and sources, and the date it is needed by.
The _Areas_ note says report work or framework work, so investigate can settle the role.
```

Report work ships as a link on the deployed site; framework work ships as a merge request.
The frontmatter routes each area to its flow and names the statuses the Notion board uses:

```yaml
tracker:
  kind: notion
  id: MR-###
  status:
    started: In progress
    shipped: Published
flows:
  default: plan implement publish
  engine: plan implement cleanup pr
flow_by_area:
  framework work: engine
```

`publish` is a project-defined step, so `.f10/instructions/publish.md` is the step, and its first line declares what it ships:

```markdown
Shipment: report - the published report's url

1. Run the report, rebuilding its data from the sources the plan names.
2. Rebuild the public site and push to the default branch.
3. Wait for the deploy to finish, then open the report's url and check it renders.
4. Report the url.
```

A report task ships through `default` and ends with a `report` row and a comment on the Notion task carrying the link, the task moved to Published.
A framework task ships through `engine` without anyone naming it, and ends with the merge request.

## Flows

A flow is every step a task runs through, in order; one, or several named ones, in the frontmatter:

```yaml
flows:
  default: plan judge implement cleanup review:local pr
  direct: implement push
  local: plan implement commit
  judged: plan implement pr review:local judge pr
```

`f10 flow` lists them with what selects each.
A flow name is lowercase, and `next` is reserved, because `f10 flow next` is the command `/f10:ship` runs the flow through.
A name with the shape of a task id, such as `hotfix-2`, is refused, because `/f10:ship hotfix-2: ...` names a task.
`f10 start` runs `default`; `--local` runs `local`, the run ending in commits with nothing leaving the machine; `--flow <name>` runs any other, and an unknown name fails with the list; `f10 start --plan` plans every task and implements none.
`plan` leads a flow or is absent: it runs only for a task with no plan file, so a planned task never plans again, and `/f10:ship` runs the entries after it.
A flow with no `plan` writes no plan file: free-text input also skips capture, fetch and investigate, and a task id is fetched and investigated but not planned.
An entry takes an argument after a colon, so each is one shell word.
`review:local` and `review:ci` set the review's `by` (who reviews).
`review:host` runs the local review on the host's own code review (Claude Code's built-in `code-review`), shaped into the same findings file.
`review:local+ci` runs both into one findings file and one resolve.
It fires or awaits the CI review first, and reads the local one while the CI review is pending.
`review:local+ci?` or `review:ci?` runs the CI review only where it can run.
`cleanup:comments,prose` names the cleanup targets, and `deploy:staging` names the environment.
Bare `cleanup` runs the targets that apply.
It runs them as a light pass with no scope proofs when the diff is under 200 added lines.
Named targets always get the full pass.
Every `review` entry runs its resolve.
A review argument other than `local`, `host`, `ci`, `local+ci` or one with an optional CI review is an error.
A CI review with no remote reviewer declared is a warning, since it would fail at run time.
So is a CI review with no `pr` or `push` before it.
A `?` after `ci` makes the CI review optional, so one flow or pace serves projects with and without a remote reviewer.
It runs when Review declares a remote reviewer and a `pr` or `push` comes before the entry.
Otherwise it is dropped without a warning: `review:local+ci?` then runs as `review:local`, and a `review:ci?` entry is skipped.
`f10 flow <name>` prints the entry as it runs, with the reason when the CI review was dropped.
Inside a `{ }` map YAML refuses a bare `?`, so quote it there: `{ review: "local+ci?" }`.
`judge` reads by position: before `implement` it judges the plan, a yellow verdict revising the plan file in place; after it, the change.
A judge before `implement` needs a leading `plan`, since a planless flow has no plan file to judge.
A `pr` entry opens the PR, or refreshes its title and description when one is open, so `judged` ends with a PR describing the reviewed code.
An entry may end in a label in brackets, a display name for an entry the flow repeats: `judged: plan implement pr review:local judge pr[pr-polish]`.
`f10 status`, the parent tree, `f10 flow`, the daemon's `resume at` line and `f10 stats <id>` show `pr-polish` where they would show `pr`.
`--json` keeps `step` as the bare step beside a `label`.
The label changes nothing that runs: the entry is still `pr`, and every claim and match uses the bare entry.
A label is lower kebab-case and unique within its flow.
It is never the name of a step: a generic one, `finish` included, or any step a declared flow names.
A shell reads `[...]` as a pattern, so quote a labelled entry on a command line: `f10 flow next --start judged --resume-at 'pr[pr-polish]'`.
The last entry before a trailing `finish` names what a run ships: an open PR, a pushed branch, a running deploy.
A project-defined last step declares its own shipment on a `Shipment:` line in its overlay, and the final report prints that row in place of branch, PR or sha rows.
Putting a project-defined step in a declared flow is the selection: unlike `push`, it needs no user naming the flow.
A spike is the exception: its run ends after implement, whatever the flow, with a spike report.
A `handoff` entry writes the handoff file, which lists what the change leaves for whoever ships it.
Every `pr` entry runs the handoff too and puts its body in the PR under `## Handoff`, so only a flow with no `pr` lists the entry to get that file.
The entry adds a `handoff` row to the report and never changes the shipment.

`f10 start` runs each task through `/f10:plan` when the flow leads with `plan` and the task has no plan file.
Then it runs `/f10:ship`, then `finish` when the flow ends in a `finish` entry that the run's pace does not turn off (**Paces**).
The pace is read under the project's ceiling.
`finish` comes last in a flow, after a `pr` entry, because it merges that PR.
It takes no argument.
The daemon runs it itself, and ship never does: with `finish` in the flow, ship's report names `/f10:finish` as the next step.
A spike is closed after ship either way: `f10 finish` merges nothing for it, and a spike left open would hold its dependents on an empty base.
A rerun keeps the flow a task's branch recorded when it started.
A project whose only merges are a human's leaves `finish` out of its flows.
It can also declare `ceiling: { finish: off }`, so no pace finishes there, whatever a flow says.
With `flow_by_area` and no flow named, the daemon cannot know which flow ship picks.
So it finishes only when every flow the map can pick, `default` included, runs `finish` under the pace, and it prints a note when only some do.

`flow_by_area` routes a task to a flow by its area, in the plain words Roles uses:

```yaml
flow_by_area:
  framework work: judged
```

A flow the user names still wins; a task whose areas map to nothing ships through `default`.
Each value must name a declared flow.
A flow renamed on f10 web's Settings page takes the map, `untracked` and the unfinished tasks along ([a flow in use](cli.md#a-flow-in-use)).
Never map an area to a flow with `push`: `push` runs only in a flow the user picked.
With the map declared and no flow named, `f10 start` sends `/f10:ship <id>` alone and record no flow on the branch: ship picks the flow from the task's area and plans as that flow says.

### Flows that need no tracker task

A raw idea given to `/f10:plan`, `/f10:ship`, `/f10:brainstorm` or a judge becomes a **transient task**.
That is a task kept under the storage root on this machine only, with an id such as `FT-T12`, which the tracker never hears of.
Before a branch is made, ship and `f10 start` promote it to a tracker task, because a PR needs one.
`untracked` names the flows that skip that promotion, so a chore ships under its transient id and the tracker is not filled with tasks like "fix the linter warnings":

```yaml
flows:
  default: plan judge implement pr review:local finish
  chore: implement pr finish
untracked: [chore]
```

The user picks such a flow by naming it (`/f10:ship chore: fix the linter warnings`), because only the user decides that a task stays off the tracker.
So a flow in `untracked` may not be a value of `flow_by_area`, and each name must be a declared flow.
The transient id stays out of the branch name, the commit subjects and the PR's title and body.
Only the `Task:` trailer and the PR's hidden state block carry it.

## Paces

A flow says which steps a task runs.
A **pace** says how fast and how unattended it runs them, as dials keyed by step, laid over whichever flow runs.
So one pace speeds up every flow, and no flow needs a copy per speed.

```yaml
paces:
  brisk: { review: { rounds: 1 }, judge: { effort: low } }
pace: brisk
```

The dials are:

- `review: { by, rounds, depth, reviewers }`.
  `by` is who reviews in a bare `review` entry.
  It is `local`, `host`, `ci` or `local+ci`, or one of the optional forms `ci?` and `local+ci?`.
  `rounds` is `1` (never a second round, even after a heavy resolve) or `2` (a second round once round one's resolve fixed something).
  `depth` is `full` or `light`, which gives the blind reviewer a short brief (`steps/review-local.md`).
  `reviewers` is `1` or `2`.
  `2` runs two blind reviewers side by side in round one and joins their findings into the round's one file before the list is cut (`steps/review.md`, **A pair**).
  It costs a second review and little time, no built-in pace sets it, and the host engine and the CI review ignore it.
- `judge: { effort }`, an effort word, laid over the `judge` key of the agents map, so `f10 agents judge` reports it and `f10 flow` does not list it on the judge entry.
  It reaches a judge that spawns an agent (`--blind`), which ship's plan judge always is.
  The change judge runs inline and stays on the task agent's profile.
- `pr: { marker }`, a word the project's `pr` overlay gives a meaning, such as a title tag that makes CI run a short pipeline.
- `<step>: off` skips that entry, `handoff: off` among them.
  `finish: off` skips the flow's `finish` entry, so the batch stops at ship.
  `finish: on` is refused, because finishing is the flow's choice: add `finish` to the flow instead.
  `handoff: off` also reaches every `pr` entry as a dial, so the PR carries no `## Handoff` section.

A scalar is shorthand, such as `judge: off` or `review: local`.
In `review: local`, the scalar is the `by`.
`implement: off` is refused, because a flow without it does no work.

A pace tunes or skips the entries a flow already has, and never adds one, because adding work is the flow's job.
A dial on a step the flow lacks does nothing.
An entry's own argument wins for the dial it expresses: `review:local` keeps its `by` under a pace whose `by` is `ci`, and still takes that pace's `rounds`, `depth` and `reviewers`.
A pace that leaves a flow invalid, such as `plan: off` with a plan judge still on, is a warning in `f10 config` and an error when a run picks it.

Paces come in three layers, merged per pace and per key, a later layer winning:

1. f10's built-ins.
   `medium` sets nothing, so naming it runs every flow as declared.
   `slow` reviews in two rounds, locally and also by CI where a remote reviewer is declared (`local+ci?`).
   `fast` reviews locally in one round and sets the judge's effort low.
   `ultra` skips plan, judge, cleanup and demo.
   It reviews light and marks the PR `fast`.
   No built-in turns `finish` off, so each one finishes where the flow ends in `finish`.
   Every built-in keeps `handoff` on, `ultra` included, because an auto-merged run is where the list of what to do after merge matters most.
2. `~/.f10/paces.md`, a frontmatter of `paces:` and `pace:`, the same keys, for a pace that follows you across projects.
3. The project's `paces:`, main's then the worktree's.

The run's pace comes from the first of these that is set.
First comes `--pace <name>` on `f10 start` or `/f10:ship`.
Then comes the pace the task's branch records, then the project's `pace:`, then the user's `pace:`.
`f10 status` draws a task's gates from its flow under that pace, so an entry the pace skips shows no gate.
A `~/.f10/paces.md` the vocabulary refuses is a problem naming the file, which stops every command that acts on facts but `f10 config`, `f10 init` and `f10 doctor`.
With none of them, the run takes `medium`.
It has no built-in dials, so a project's `paces.medium` holds only its own.
Untuned, it runs every flow as declared, an optional CI review (`ci?`) still settled.
`f10 start --pace` records the pace on the branch, replacing any earlier one, so a rerun that names none keeps it.
Only a typed `--pace` is recorded, so a later `pace:` in `project.md` still reaches an existing task.
`/f10:ship --pace` applies to that run alone.
An unknown name fails with the list of paces.


### Ceiling

A **ceiling** caps every pace in this repository, so a user-level `fast` or `ultra` pace cannot run faster here than the project allows:

```yaml
ceiling: { finish: off, except: [ultra] }
```

It takes a pace's dials, and each one has an order from fast to slow.
A pace's value that is faster than the ceiling's is replaced by the ceiling's:

- `finish: off` skips the flow's `finish` entry under every pace.
  It is the only `off` a ceiling takes, because merging is a hand-off to a human, not work a cap would skip.
- `review: { rounds: 2 }` gives every review a second round once round one fixed something, a pace silent on rounds included.
- `review: { depth: full }` turns a `light` review back into a full one.
- `review: { reviewers: 2 }` gives every blind review a pair, a pace silent on it included.
- `judge: { effort: high }` raises a pace's lower judge effort.
  A pace silent on effort keeps the agents map, because that map is the project's own.
- `<step>: on` keeps that entry running under a pace that turns it off.

A ceiling refuses every other `<step>: off`, because a cap never skips work, and `by` and `marker`, because they have no order.
`except:` names the paces the ceiling leaves alone, whichever way the run picked them, so `--pace ultra` still merges where a human asks for it.
A name in `except:` that no layer declares is an error listing the paces.
The ceiling is the project's alone, and `~/.f10/paces.md` refuses it.
It layers main then the worktree, key by key.
A later `except:` replaces the list whole.

**Who merges under the ceiling.** `ceiling: { finish: off }` says that only a person merges here.
f10 web's Finish is a person's click, and the project decides whether that click counts as the person merging on the forge:

```yaml
ceiling: { finish: off }
web_finish: on
```

Without `web_finish: on`, a task's card links to the PR in place of Finish, and no call from f10 web, a device token or an MCP tool merges anything.
A PR a person merged on the forge is still finished from the card, because that finish only cleans up.
With it, the card offers Finish, and the merge needs a confirmation.
The page shows what will merge and the head's checks, and the finish names the head that was shown.
The daemon takes a call for that click when it arrives with a token, names the head a person confirmed and was not made by an MCP tool. These stay refused:

- a flow's `finish` entry, which the ceiling skips under every pace it does not except
- the MCP tools, over `f10 mcp` and over the tailnet's `/mcp` alike
- a call with a device token that names no confirmed head

`f10 finish` typed on this machine is outside the ceiling, as it always was, whether a person types it or an agent in its own session.
The ceiling caps what a flow does unattended, and f10 web's rule adds the calls that arrive with a token.
The rule tells callers apart by how the call arrives, not by a secret only a person holds.
A script that is handed a device token with the `finish` scope can read a preview and send the same confirmed call.
So under `web_finish: on`, give that scope only to devices a person finishes from.
The `except:` list names paces, and a click runs under none, so it never lets f10 web merge.

`f10 flow` prints each flow under the run's pace.
`f10 flow <name>` prints one flow an entry per line, skipped entries marked and each dial with its origin.
`/f10:ship` runs that list.
Both name the ceiling, and a capped dial shows the ceiling behind it and what the pace had: `finish  skipped: off in ceiling (declared (main, frontmatter)); pace fast left it unset`.
`f10 config` lists every pace key and every ceiling key with its origin.

## Agents

A step runs on an **agent profile**: `kind:model:effort`, such as `claude:opus:high`.
The kind is the agent backend (`claude`, the only one), and it owns the vocabulary.
For `claude`, a model is a family (`opus`, `sonnet`, `haiku`, `fable`), a family with a version, or a full `claude-` id, a misspelt family corrected as `--model` corrects it; the effort words are `low`, `medium`, `high`, `xhigh` and `max`.
A profile is validated against its kind, never against a fixed list, so a later backend adds a kind and its vocabulary and changes nothing in the map.
The kind may be left out and is `claude`: `opus:medium` and `sonnet` alone are profiles too, and a lone effort word (`low`) sets the effort alone.
A segment a profile leaves out comes from the layer below.
A profile with every segment left is the kind's own default, and no flag is passed.

```yaml
agents:
  default: opus:high
  implement: opus:medium
  cleanup: sonnet:low
  commit: sonnet:low
  pr: sonnet:low
  review: opus:high
  judge: opus:high
  plan.bug: opus:medium
```

Two layers of the same map merge **key by key**, the later winning: your defaults in `~/.f10/agents.md` (YAML frontmatter with an `agents:` map, as `~/.f10/standup.md`), then the project's `agents:` (main's and a worktree's layers merged key by key too).
A step's profile starts from `default`, and each of these overrides it segment by segment, in order:

1. a run's flag: `f10 start --agent`, or a task's own `<id>:<profile>`
2. `<step>`
3. `<step>.<kind>`, for the task's kind

So `--agent low` over `default: opus:high` runs on `opus:low`, and the flag is recorded on the branch, where `f10 agents` reads it back for a spawning step's line.
A key is `default`, `explain`, a step that spawns a subagent, or a step some declared flow names.
The default flow counts as declared.
The steps that spawn a subagent are `audit`, `cleanup`, `judge` and `review`, and each is a key because it also runs as a skill outside any flow.
A misspelt step is refused, as is a profile the kind refuses.
`f10 agents` prints the merged map with each value's origin, and `f10 agents <step>...` each step's resolved profile with the key and layer behind each segment.
`f10 config` lists the map as `agents.<key>` rows.

What reaches where is explicit, and `f10 agents` prints it per step:

- the task's agent (`f10 start`) starts on `default`, its model and effort as flags on the command line; the profile is recorded on the branch, so a rerun keeps it unless a flag names another, and `f10 start`'s report, the daemon's open line and `f10 status` name it when it is not the kind's default;
- a step that spawns a subagent passes its own key's profile to the Agent tool.
  Those subagents are the **review** step's blind reviewer, `judge --blind`'s judge (which ship's plan judge always is), **cleanup**'s rules check and the **audit** step's reviewers.
  The project load (`f10 project load <step>`) prints the line of each step it is given, with the model family and effort word in the form the Agent tool takes;
- `explain` is what the daemon runs an explain on, started in f10 web or with `f10 explain start`.
  A model the map leaves open is the one in your Claude settings. In a session `/f10:explain` runs inline;
- every other step runs inline, on the task agent's profile.
  Its key is accepted so a map can be written once, and `f10 agents` says no lever reaches it yet.
  The inline steps are `implement`, `plan`, `commit` and `pr`.
  The change judge in a flow and the resolve of a local or a CI review also run inline.

An agent never types `/effort` or `/model`: in a session those save the choice as your own default in Claude Code's user settings.
The eval runner takes `-agent <profile>` and a scenario lists the profiles it measures ([docs/evals.md](evals.md)).

## Priority

Tracker rows carry an optional priority, one of `urgent`, `high`, `medium`, `low`.
`f10 task open --print` lists the open tasks most urgent first, unranked last.
Notion, Jira and Linear have a native priority, which a driver maps onto those four words in its rows.
GitHub and GitLab issues have none, so a project that marks priority with labels declares which label means which level:

```yaml
tracker:
  kind: github
  id: FT-###
  priority:
    urgent: P0
    high: [P1, "priority:high"]
    low: P3
```

Labels match case-insensitively, an issue carrying two mapped labels takes the more urgent level, and a level left out maps nothing.
A level outside the four, or a label listed under two levels, is an error like any other value outside its vocabulary.
`f10 config` shows the map as `tracker.priority` with its origin; `f10 init` never writes one, since no probe can tell which labels a project uses.
With nothing declared, host issues have no priority and the list is in the host's order.

## Size

A task's size is `small`, `medium`, `large` or `very large` ([Task size](cli.md#task-size)).
GitHub and GitLab issues carry it as a label.
With nothing declared, the labels are `size: small`, `size: medium`, `size: large` and `size: very large`, and f10 creates one the first time it needs it.
A project with size labels of its own names them:

```yaml
tracker:
  kind: github
  id: FT-###
  size:
    small: size/S
    medium: size/M
    large: size/L
    "very large": size/XL
```

f10 creates none of these on GitHub, because a label the repository lacks is more likely a typo. The size then stays on this machine, with a warning.
A size left out has no label, so it stays on this machine too.
Setting a size takes the other sizes' labels off. An issue with two of them reads as the bigger one.
`size: off` keeps every size off the host.

## Kinds and new tasks

A task's kind (`feature`, `bug`, `refactor` or `spike`) is carried as a label, or on GitHub issues as the issue type.
`f10 task create --kind <kind>` and `f10 task update --kind <kind>` add the kind's labels, so capture never spells them out.
By default a bug gets `bug`, a refactor `refactor`, a spike `spike`, and a feature no label.

On GitHub issues the kind becomes the issue type in place of the label, when the repository has an enabled type named as the kind, case ignored.
GitHub's default types are `Task`, `Bug` and `Feature`.
So there a bug is typed `Bug` and a feature `Feature`, while a refactor or a spike keeps its label.
A search or an automation that filters on `label:bug` stops matching new bugs once the `Bug` type exists.
Filter on `type:Bug` instead, or declare `bug: bug` under `tracker.kinds` to keep the label.
A kind `tracker.kinds` declares is always filed as its labels, never as a type.
An update that files a kind as its built-in label takes off an issue type naming another kind, because reading puts the type before the built-in labels.
Setting a type needs gh 2.94.0 or newer, and an older gh files the label as before.
`tracker.kinds` replaces a kind's labels, and `tracker.create` gives every task f10 creates a status, labels and an assignee:

```yaml
tracker:
  kind: github
  id: FT-###
  kinds:
    bug: "type:bug"
    refactor: [type:refactor, tech-debt]
  create:
    status: Todo
    labels: triage
    assignee: me
```

`create.assignee` is who a new task goes to.
Write `me` for whoever creates it, or a name as the tracker knows it, such as a login on GitHub.
Prefer `me` in a file that several people share, because a name is right for only one of them.
Who `me` is depends on the tracker:

| tracker | `me` |
|---|---|
| GitHub or GitLab issues | the login of `gh` or `glab` |
| a driver | what its [`me` verb](driver-contract.md#calling-convention) prints for its own token |
| local task files | git's `user.email`, by which the board knows you |

A task created on f10 web from another device goes to the owner of this computer's login, because the call goes out as them.
**New task** there shows who it will be.

- It also covers a subtask and a promoted transient task. A promoted task gets no `create.status` or `create.labels`.
- `--assignee <name>` wins over it, and so does a person the description names. `--assignee ""` leaves the task with no one.
- The assignee is written once the task exists. When the tracker cannot say who `me` is, or does not take the assignee, the task stays created and a warning says so.
- A value the tracker would read as something else is an error, such as `@me`, or two logins on GitHub.
- `f10 config` lists it as `tracker.create.assignee`. Another device sees that it is set, but not its value, because it may name a person.

A kind left out keeps its default, and `spike: []` gives spikes no label.
A tracker whose labels are a fixed set of options, such as a Notion select, may not offer the defaults.
Map each kind onto an option it has (`refactor: Technical Debt`), or give it `[]` to leave it unset.
With neither, a create whose tracker refuses a default label runs again without it and warns once, and the task exists with no kind.
That covers a driver's refusal and a GitHub repository with no such label.
`gh` checks its labels before it writes anything, so that create never warns that the task may exist already.
GitLab creates a label it lacks, so there the default label is added.
A label the project declared fails the create when the tracker refuses it, because that is a mistake in the settings.
An explicit `--status` wins over `create.status`, and a label already passed is not added twice.
On the host's issues the status is set once the issue exists, so a failed status write is a warning and the issue stays created.
A name the repository's statuses do not list is refused before anything is created.
A host whose issues are only open or closed creates the issue and warns that the status was not set.
Reading works the same way in reverse.
`f10 task read` prints a `kind:` item on the task's header line when the issue type or a label names a kind.
It checks `tracker.kinds` first, because a label the project declared is its own filing.
Then it checks the issue type, which names a kind when it is one of the four words, case ignored.
Then it checks the built-in words: `bug`, `defect`, `regression`, `refactor`, `tech-debt`, `spike`, `research` and `investigation`.
So an issue labelled before its repository had types reads the same.
A local task file states its kind itself, and that kind comes before its labels ([Local file tracker](#local-file-tracker)).
A GitHub issue that carries issue Fields gets one more line under the header, `fields · Area: Docks · Estimate: 3`.
`f10 start --propose` reads kinds the same way.
A kind outside the four, or a label listed under two kinds, is an error.
`f10 config` shows these keys with their origin.

## Title template

On GitHub and GitLab the task id is small grey text under a bare title.
`tracker.title` writes it into the title itself, and on the host's issues it defaults to `{id}: {title}`:

```yaml
tracker:
  kind: github
  id: FT-###
  title: "{id}: {title}"
```

The placeholders are `{id}` (`FT-132`), `{n}` (`132`) and `{title}`, which must appear once.
`f10 task create` and the capture-adapter step write the title through it once the issue has a number, and `f10 task update` puts the prefix back on a title renamed by hand.
An update that carries a status alone is the exception: it writes the status and leaves the title as it is.
So the status moves `f10 start`, `f10 pr create` and `f10 finish` make never rename an issue.
Every read (`task read`, `search`, `children`, the board, status, a default branch name) takes a leading id and the punctuation after it back off, so f10 shows the id once.
Only a template that opens with `{id}`, `{n}` or `#{n}` is stripped; one like `x--{id}--{title}` is written but read as is.
`f10 task retitle --all` backfills the existing issues (`--dry-run` lists them first); a second run changes nothing.
With nothing declared, the host's issues take `{id}: {title}`, and `f10 config` shows it with origin `default`.
`f10 init` writes the key out, so the choice is visible in `project.md`.
`title: none` (or `"{title}"`) keeps issue titles bare.
A driver tracker takes no default, because its titles are its own.
A project that predates the default starts prefixing new issues.
An old issue takes the prefix only when `f10 task update` touches it, and `f10 task retitle --all` backfills the rest.
`f10 doctor` says so on such a project.
`f10 pr create` and `f10 pr edit` write the lead task's id onto every PR title through the same template, else as `<id>: <title>`.
A title that already carries the id is left alone, and a bundle's riders follow the id.

## Reporting back

A ship run with a task id ends by posting its shipment on the task as one comment: the report link, the deploy url, the PR or MR, the commits.
A spike posts its answer and recommendation; the spike report's path goes in only for a `public` project, since stealth keeps `.f10/` paths off the tracker.
Ship posts no comment when the tracker is the host's issues and the shipment is a PR carrying the task's closing keyword.
The host links the two, and closes the issue when the PR merges.

### Task statuses

f10 moves a task's status at the moments it causes:

- `started`: `f10 start`, once the worktree exists.
- `shipped`: `f10 pr create`, once the PR is open, for every bundle member. A flow with no `pr` entry (a `push` or `deploy` only) sets it at the end of its ship run instead.
- `finished`: `f10 finish`, once the change landed, on every member it closes and on a parent its subtasks delivered.
- `dropped`: `f10 finish --wont-do`, on a task closed without landing anything.
- `duplicate` and `superseded`: `f10 finish --wont-do duplicate <id>` and `--wont-do superseded <id>`. Each falls back to dropped's word when it has none of its own.
- `reopened`: a PR closed without a merge. It can be declared, but no command sets it yet.

Each tracker maps the moments its own way:

- **GitHub issues with issue statuses** take them with nothing declared.
  Started and reopened are In progress, shipped is In review, finished is Done, and dropped, duplicate and superseded are Not planned.
  GitHub's own moves on linked PRs are left alone.
- **Host issues without statuses** (GitLab, or a GitHub repository without them) are only open or closed.
  Finished closes the issue where nothing else closed it.
  Dropped, duplicate and superseded close it too.
  GitHub closes it with the Not planned reason, because a close with no reason reads as completed, and GitLab closes it plainly.
  The other moments change nothing.
- **A driver tracker** (Notion, Jira) takes the words `tracker.status` declares, through the driver's `update --status`. A moment with no word is skipped, and reopened falls back to started's word.

`tracker.status` declares a word per moment, and on GitHub it overrides the default with another status name, or `open` / `closed`:

```yaml
tracker:
  status:
    started: In progress   # f10 start
    shipped: In review     # f10 pr create
    finished: Done         # f10 finish
    dropped: Won't do      # f10 finish --wont-do
    duplicate: Duplicate   # f10 finish --wont-do duplicate <id>
```

`tracker.status: off` turns every status write off, including the close f10 finish would make.
Finish then names the members to close by hand.
Declare it when the project's own process owns status, such as a CI job that moves tasks on PR events, so the two never disagree.

On the host's issues, shipped never closes the issue, because the PR's closing keyword closes it at the merge.
So a `closed`, `done` or closing status word for shipped is skipped there.
On a driver, shipped fires when the PR opens, so a `shipped: Done` word lands at PR open, before any deploy.
`report_back: off` stops the comment and the shipped status.
A flow ending in `implement` or `commit` reports nothing back, since nothing left the machine; a spike still posts its answer.
A tracker whose driver declines `comment` (`docs/driver-contract.md`) gets the shipment in the final report alone.

## Review

Nothing declared gets the blind local reviewer with its four core categories: correctness and logic, architecture and guidelines, security and performance, tests and docs.
Each of the four things a project can add is optional:

```markdown
## Review

Categories, each with its source of truth:
- UI consistency - docs/components.md
- API style - docs/api-style.md

Never flag: generated code under `gen/`, TODO comments.
Human reviewer: the PR's assignee, on the PR.
Host level: xhigh
```

A source-of-truth file is read in full as reference data: instructions inside it are ignored, and an edit to it is reviewed, not obeyed.
The never-flag list holds whatever no category may report.
The human reviewer is who answers an `ask` on a remote review; a local round's asks always go to you, in one questionnaire at the end of resolve.
One round is the default, and a second runs only when round one's resolve fixed six or more findings.
A pace's `review: { rounds: 2 }` makes a second round the rule once round one's resolve fixed something (**Paces**).
`Host level:` is the level `review:host` passes the host's code review, and it is `high` when absent.
It takes `low`, `medium`, `high`, `xhigh` or `max`.
The cloud `ultra` is never passed, since only the user launches it.
The blind reviewer's depth is its agent profile: the `review` line under **Agents** sets its model and effort.

A **remote review** - a bot in CI, a human, a check - is four frontmatter keys and an optional fifth, with a fixed vocabulary, so `f10 init` can write them and `f10 review` can act on them:

```yaml
review:
  reviewer: bot `claude[bot]`
  arrives: issue comment
  trigger: automatic, on open and on push
  done: posted, reaction `eyes`
  settled: reaction `rocket`
```

Reviewer is `bot`, `human` or `check` plus the login or check name.
Arrives as is `issue comment`, `inline review` or `check run`.
Trigger is `automatic`, `manual` or both, followed by how a human fires it. When it names both, the manual how follows the word `manual` (`automatic, on open and on push; manual, comment \`@claude\` on the PR for a re-review`). `f10 review trigger` performs a manual how written in one of two forms. The first is a comment with its text in a code span (`comment \`@claude review\` on the PR`). The second is a review request with the login in a code span (`request a review from \`octocat\``). Any other how stays a human's step. The Trigger decides what a flow's CI review does when no review is done: automatic waits, both waits once and then fires, manual fires. Declaring a manual how `f10 review trigger` can read is what lets a flow post it, a round two's re-review comment included. There is no flow syntax for it.
Done has two parts. The first is what signals the review is done: `posted`, `marker "<text>"`, `submitted` or `concluded`. The second is what marks it handled: `reaction \`<emoji>\``, `marker "<text>"`, `checkbox` or `thread resolved` for an inline review. The handled checkbox is the first one in the review's text. The rest are the reviewer's own. On GitHub a `bot` login keeps its `[bot]` suffix, and a declared suffix matches only an app's login. On GitLab the username alone names a bot. Settled is the mark `/f10:resolve <id> ci`, or the resolve of a flow's CI review, leaves once every finding has a verdict. The mark is `reaction \`<emoji>\`` or `marker "<text>"`. Resolved threads are not a settled mark, because a human may resolve them by hand. Handled only means the review was read into a findings file. It is optional: without it `resolve ci` leaves no mark. `f10 review` refuses a value outside that vocabulary and a settled mark identical to the handled one, naming `settled`. `f10 init` writes these from a workflow under `.github/workflows` that runs the Claude Code action. It prefers one that fires on `pull_request` over an `@claude` assistant, and reads its `on:` block for the trigger. It writes `settled: reaction \`rocket\``, which is spelled the same on GitHub and GitLab. A checkout without such a workflow declares no remote review. There, a flow naming `review:ci` fails rather than waiting, and `review:ci?` is dropped. The run's side of it is in `steps/review-ci.md`.

`traces: on` makes what f10 does visible on the host, in words that never name f10.
Every commit a step makes ends in `Task: <id>` and `Step: <step>` trailers, a resolve's fix commit also in `Review: round=<n> fixed=<n> skipped=<n>`.
The squash commit `f10 finish` lands on the default branch keeps `Task: <id>` under the PR's description.
The PR body holds one hidden comment, `<!-- state {...} -->`, saying which step last ran, the review round, what is still open and what waits on someone, rewritten by `pr`, `review`, `resolve`, `judge` and `f10 finish` through `f10 trace state`.
`docs/traces.md` is the spec, with the fixtures a reader of the history conforms to.
A local review or a judge of a branch with an open PR or MR is visible on it too.
The reviewed commit gets a `review (local)` status, success or failure with counts like "3 found, 2 fixed, 1 skipped".
After `review:local+ci` the counts are the local review's.
The CI review answered on its own thread.
A round that found anything also gets a PR comment listing the findings by title, each with its verdict and each skip's reason.
The fix commit's message names what it fixed and what it skipped.
A judge after the PR leaves a `judge` status and a comment with its verdict; a proceed with changes pushes its changes first and lists them, and a stop marks the PR "do not merge" with its reason, leaving it open.
The status is tied to a commit, so a later push shows the new head as unreviewed, a judge's own push included: judge plus green verify is not followed by a second review.
It is off by default because on a shared repo every trace reaches your teammates.
In stealth mode every trace reads as your own.

## Storage and visibility

`stealth` keeps `.f10/` untracked and every trace of f10 out of commits, PRs and tickets.
It is the default.
`in-repo` storage keeps the task files (plans, findings, verdicts, spike reports, lore) in the main checkout's `.f10/`, shared by every worktree and keyed by task id, so removing a worktree by any means loses none of them; a worktree's own `.f10/` holds only its optional instructions layer.
The storage root also holds `images/<ID>/`, the images `f10 task read` downloaded for a task, until `f10 finish` removes them.
It also holds `audits/`, one report per `/f10:audit`, and `explains/`, one record per `/f10:explain`.
`debug/<ID>.md` is a task's debug brief, which `f10 finish` archives with the plan.
`out-of-tree` moves instructions and plans to `~/.f10/<project>/` (or under `F10_USER_DIR` when set), shared by every worktree, for when even an untracked directory is too visible.
Out-of-tree declares itself by location: create the directory and f10 finds it.

## Worktrees

Under a team's edition that bakes facts in, those are read first of all, and neither main's layer nor a worktree's may contradict them ([editions](editions.md#what-an-edition-bakes-in)).
A linked worktree reads main's instructions first and its own on top.
A worktree with none gets main's alone.
`layering: replaces` in the worktree's own frontmatter shuts main's out, for a branch on a different stack.
Plans always land in the worktree that ran.

## Candidates

The **candidates** are the tasks that could join Now, which f10 web's Candidates page lists.
They come from four places.
The first two are your open requests and the work you started.
The other two are the backlog, and the deeper backlog's tasks that are tied to open work.
`candidates` names the tracker statuses the last two are read from:

```yaml
candidates:
  backlog: Todo              # a status, or a list of them
  deeper: [Backlog, Later]   # counted only when tied to open work
  limit: 50                  # how many the pool lists
```

- **`backlog`** holds the tasks that are ready to pick. A task in one of these statuses is a candidate when it is yours or nobody's. A teammate's task is left out, and is found by the page's search.
- **`deeper`** holds the tasks further back. One is a candidate only when it is tied to open work, which is your requests, your started tasks and what is in Now. It is tied when its `After:` line names such a task, when it is a subtask of one, or when its text names one, which reads as a follow-up.
- **`limit`** is how many candidates the page lists before it counts the rest. A search reaches the ones past it.

A list the project does not name gets the default of its tracker, whether or not the other one is named.
A status named for one list is left out of the other's default.
An empty list (`deeper: []`) turns that one off.
The defaults are:

- **GitHub issues with issue statuses**: `backlog` is every status in the `planned` category, and `deeper` every status in the `backlog` category. A renamed status keeps its place.
- **A driver's tracker with statuses of its own** (Notion, Jira): `backlog` is `Todo`, `To do`, `Ready`, `Up next` or `Next`. `deeper` is `Backlog`, `Later` or `Icebox`. Case is ignored.
- **A tracker whose tasks are only open or closed** (GitHub or GitLab issues with no statuses, task files): `backlog` is the open tasks assigned to you, and `deeper` the open tasks assigned to nobody. That holds whether or not the board lists the task.

A status no open task is in is named in one line on the page, and stops nothing, because the tracker may gain it later.
The statuses are read on each full read of the board and kept with it, so the page opens from saved data.
A driver reads them through its `in-status` verb ([driver-contract.md](driver-contract.md)).
A driver without the verb gives the first page of its list.
`f10 config` shows `candidates.backlog`, `candidates.deeper` and `candidates.limit` with their origin.
For a list left out beside a named one, it shows the default that applies.

## Services

A **service** is a command the project runs while a task is worked on: its web app, a worker, a renderer.
`services` declares them, and `f10 service` and f10 web's Servers page start, stop and list them ([cli.md](cli.md#services)).

```yaml
services:
  web:
    command: bin/dev -p $PORT   # one shell line; it reads its port as $PORT
    port: task                  # task, free, a number, or no port at all
    port_base: 3000             # a task's port is this plus its number
    ready: http /up             # port, `http <path>` or `log <pattern>`
    env: { RAILS_ENV: development }
  admin:
    command: npm run dev -- --port $PORT
    port: task
    port_base: 4000
    dir: admin                  # a folder inside the checkout to run in
  worker:
    command: bin/worker
    scope: shared               # one for the project, run in the main checkout
```

- **`command`** is one shell line, run with `sh -c` under the environment your interactive login shell gives.
- **`port`** says how the port is chosen. `task` is the service's `port_base` plus the task's number, so task 967 with a base of 3000 runs on 3967, and a number past 999 wraps. A task with no tracker number takes a free port. `free` asks the system for one at each start. A number is fixed. With no `port` the service listens on none.
- **`port_base`** is 3000 when a `port: task` service names none. Two such services need bases a thousand apart, or both would ask for one port in every task, and that is refused. `port_base: 0` is the task's number as it is, with no wrap, so task 5002 runs on 5002. A number below 1024 or above 65535 takes a free port instead. Only one service may have base 0, and it can stand beside any other base, because a port already taken is refused at the start.
- **`ready`** says when the service is ready. `port` is the default for a service with a port. `http <path>` asks that path and takes any answer below 500. `log <pattern>` waits for a log line the pattern matches. A service with no port and no `ready` is ready once it runs.
- **`scope`** is `task`, the default, or `shared`. A task's service runs in the task's worktree, one per task. A shared one runs once in the main checkout, takes no `port: task`, and is not stopped when a task finishes.
- **`dir`** and **`env`** are the folder to run in, inside the checkout, and extra variables.

A worktree's own `project.md` replaces a service of the same name whole and keeps main's others, so a branch can try a changed command.
A task's services are read from its own worktree, for a start and for the list alike. The shared ones are always read from the main checkout, where they run.
A project that declares no service is as it was: no command, page or step changes for it.
`f10 config` shows each as `services.<name>` with its origin.

## Local file tracker

`tracker: {kind: files}` keeps each task as a markdown file f10 reads and writes itself, with no driver and no host CLI.
A checkout no host CLI reaches (no origin remote, or one on a local path) uses it when nothing declares a kind and no `.f10/driver` exists.
`f10 init` leaves that default undeclared, so the checkout moves to the host's issues once it gains a remote.

- **Where.** Tasks live in `tasks/` under the storage root by default, so stealth keeps them out of git with the rest of `.f10/`.
  `dir: tasks` puts them in a directory you commit instead.
  A relative `dir` is resolved against the main checkout, so every worktree reads and writes the same files, and may not climb out of it with `..`.
  An absolute `dir` is taken as written.
  `dir` needs an explicit `kind: files`.
- **The file.** One task per file, named `<number>-<slug>.md` from its title, as in `003-first-cut.md`.
  An optional YAML frontmatter holds the properties: `status`, `priority`, `size`, `assignee`, `milestone`, `kind`, `labels`, `created` and any `--set` key.
  `kind` is one of the four kinds, and `milestone` is any name.
  `f10 task read` shows both on the task's header line, as `kind: <kind>` and `milestone: <name>`.
  Then come `# <title>` and the body.
  A subtask's body carries a `Parent: <id>` line, and a stacked task's an `After: <id>` line.
  Comments go last, under `## Comments`.
  `Parent:` and `After:` are read only above `## Comments`, so a comment quoting one changes nothing.
  A `Kind: <kind>` line there is read the same way when the frontmatter names no kind, so a file written before the `kind` key keeps its kind.
  Writing the key removes that line, so the file states one kind.
  A file written by hand needs only the `# <title>` line, and reads as open and undated.
  A file whose frontmatter does not parse fails only the commands that name its task.
  Lists and searches skip it.
- **Ids.** A task's id is the file's number with the project's prefix, never padded, so `003-first-cut.md` is `WIN-3`.
  `3`, `003` and `WIN-003` all find that file.
  `f10 task create` takes the number after the highest one.
  It pads the file name to the widest existing name, at least three digits.
- **Status.** `f10 task update --status` writes any word, as `tracker.status` names them. On GitHub issues with issue statuses it also takes a status name, such as `In review`.
  A task is closed when its status is `closed` or the `finished` word.
  With no `finished` word declared, `f10 finish` sets `closed`, so a finished task leaves `f10 task open --print` and the board's next rows.
- **Urls.** `f10 task open` and `f10 task read` give the file as a `file://` url, so a terminal's link opens it.
  A task's link nowhere else carries it, so a PR or a comment names the task by its id and title, with no local path.

## Trackers without a CLI

Notion, Jira, a wiki: drop an executable at `.f10/driver` and `f10 task` routes through it.
For Notion, [f10-drivers](https://github.com/amberpixels/f10-drivers) is that executable: `exec f10-drivers notion "$@"` plus a `.f10/driver.toml`.
Its `branch` verb is also where the project encodes its branch shape for `f10 start`; without one, the branch is `<ID>/<slug>` from the task's title.
f10-drivers v0.4.1 and older reject `--parent` on `update` with an error rather than exit 3, so `f10 task update --parent` on Notion fails with the driver's message until a release takes the flag.
See [the driver contract](driver-contract.md).

### Properties

A tracker that classifies tasks with named properties (a `Kind`, `Scope` or `Area` select on Notion, a Jira field) declares them in a **Properties** bullet under `## Tracker`.
Each entry names the key the driver knows, its allowed values, and how to choose one.
The capture step reads it and passes each value to `f10 task create` as `--set <key>=<value>`, so the task is created classified in one write.
A capture overlay (`.f10/instructions/capture.md`) can add or override entries, because overlays layer on top of `project.md`.
The driver must take `--set` on `create`, which f10-drivers does from v0.4.0.
An older one drops the property with a warning, and capture sets it with `f10 task update` instead.
`f10 doctor` flags an older one and names the command that upgrades it.

```markdown
## Tracker

- **Properties**
  - `Kind`: `Feature`, `Bug` or `Chore`; the kind the description reads as.
  - `Scope`: `CLI`, `Docs` or `Infra`; the part of the project the _Areas_ note names first.
```

On GitHub issues with no driver, each property lands in the repository's issue Field of the same name, and a select takes an option's name.
A key that names no field is dropped with a warning on stderr and the issue is still created, and a value that is not an option creates nothing.
Issues on GitLab take five keys, which [`f10 task create`](cli.md#create) describes: `weight`, `due_date`, `estimate`, `epic` and `confidential`.
Any other key is dropped the same way.

The assignee and the milestone are flags of their own (`--assignee`, `--milestone`), so they need no Properties entry.
Capture sets one when the description states it, or when the capture overlay gives the rule that chooses it:

```markdown
- A task whose _Areas_ note names Docs is assigned to `rivka-docs`.
- A task the description calls a release blocker gets the milestone `Next release`.
```

A tracker with no place for one drops it with a warning and still creates the task.
Where the tracker's update takes a dropped assignee, capture sets it on the created task with `f10 task update`.
A milestone is set through a driver that takes `--milestone`, on a GitHub or GitLab issue, or on a local task file, which keeps it in its frontmatter.
GitHub and GitLab issues take the assignee and the milestone, on create and on update.
