# The `f10` binary

A lookaround, and the commands that start, reach and finish tasks.
The lookaround verbs explain the loaded configuration and read the things it points at, changing nothing.
Seven verbs act.
`init` registers a checkout and never overwrites.
`start` takes one task or a list, creates the branch and worktree each task is worked on in, opens them in Herdr and runs the task through its flow.
`forward` hands a command to the agent a task already has.
`resume` goes on with a stopped batch, which is the tasks one `start` started.
`stop` stops a batch.
`finish` merges the task's PR (or a branch never pushed, locally) and removes what start created.

The plugin requires the binary and ships it as `bin/f10`, a shim that runs the build matching the plugin's runtime version.
That version is the `runtime:` line of a build's `.edition` marker, else `plugin.json`'s version.
The marker comes first because an edition built from a manifest versions its plugin apart from the f10 release it runs on ([editions](editions.md#building-from-a-manifest)).
The skills and the binary are one contract: the skill text describes the flags the binary takes.
The shim resolves the binary in this order, caching under `~/.claude/f10/bin/` (`~/.claude/<edition>/bin/` for another edition):

1. **Cache:** this checkout's own build (`f10-<version>-<checkout key>`), else the release binary (`f10-<version>`).
2. **Download:** the `cli/v<version>` release asset for this OS and CPU (darwin or linux, amd64 or arm64), fetched with `curl` from this repo's public release with no auth, checked against the release's `checksums.txt`. A checksum mismatch fails; it never falls through to a build.
3. **Build:** the download failed and Go is installed, so `go build` of the plugin's `cli/` with the version stamped in.
   The binary embeds [f10 web](web.md) and the lab page, so `scripts/build-web.sh` builds them first when their source changed, which takes Node.
   With no Node the binary is built without them, and its page says so.
   Only a source checkout run as the plugin has `cli/`. The installed plugin is the `dist/f10` build, which has none, so it has the download alone.
4. **Neither:** one line on stderr saying what is missing and how to fix it (install `curl` or check the network, or install Go where there is a `cli/`), exit 1.

A SessionStart hook runs the resolution in the background, so the first real call rarely waits, and shows the same line when neither `curl` nor Go is there.
It also puts the plugin's `bin/` first on the session's PATH (through `CLAUDE_ENV_FILE`), so an older `f10` in `~/go/bin` cannot shadow the shim.
Builds are keyed by the checkout they came from, so a worktree's build never replaces the one another checkout of the same version runs.
The hook rebuilds a checkout's build once its `cli/` or the source of f10 web is newer.
When f10 web cannot be built, a change in `cli/` is still built, over the old pages, and a later session tries the pages again.
A checkout running the release binary has no build of its own: after editing either there, run `just install` once, and the hook keeps that build current from then on.
That holds for a source checkout run as the plugin (`claude --plugin-dir <checkout>`).
The installed plugin is a copy of `dist/f10`, which no checkout key matches, so it always runs the release binary for its version: a version installed before its `cli/v` release exists has no binary at all.

```bash
f10 --version   # always the plugin's version through the shim
just install    # dev: rebuild this checkout's f10 web and cli/ into the cache slot (bin/f10 --shim-rebuild) and $GOBIN (go install)
```

`--version` prints the version stamped at build time (`-X main.stampedVersion`), as the shim and the release workflow build it.
`just install` fails when f10 web cannot be built from a changed source, because the binary would carry the old pages.
An unstamped build prints the module version for `go install ...@vX.Y.Z`, or the commit and its date for a plain checkout build.
A binary from `go install ...@vX.Y.Z` has no f10 web, because the built pages are not committed.
Pushing a `cli/vX.Y.Z` tag runs `.github/workflows/release.yml`, which attaches the four binaries and `checksums.txt` to a GitHub Release. `just release` pushes that tag beside `f10--vX.Y.Z`.
The workflow builds f10 web first, and compiles with a build tag under which a missing page is an error.
A `flag provided but not defined` from `f10` means some other `f10` ran in place of the shim: `f10 doctor` names it.

### Edition

One binary serves every edition of the plugin, and it learns at startup which edition it runs as.
The edition is the plugin manifest's `name`, which Claude Code also makes the skill prefix.
The shim reads it from `plugin.json` beside the version and exports it as `F10_EDITION` to every binary it runs.
Every visible name comes from it:

- the skill prefix that the daemon types into agents and that next-step hints print (`/f10:ship`, `/acme:ship`)
- the CLI name in help and errors
- the status-line badge

These stay the same for every edition: the repo's `.f10/`, the protocol formats and the other `F10_*` variables.
The protocol formats are the trailers, the PR state block, commit statuses, the ledger and lore.

A process no shim starts takes the edition from the global `--edition NAME` flag, given before the command, as in `f10 --edition acme mcp`.
Without the flag it reads `F10_EDITION`, and without that it runs as `f10`.
The daemon is one per machine and serves every edition, so it never takes its first client's edition:

- Every API call carries its caller's edition in the `F10-Edition` header, from the local CLI and from `f10 mcp` alike.
- A batch records the edition it started under in its record (`edition:`), and a resumed batch keeps it, whichever client resumes it.
- The watcher reads a task's edition from the run state its session wrote.
- A call with no header, such as a remote device's, takes the edition the service was installed with (`f10 remote install` passes `--edition`).

An edition may cut skills and commands ([editions.md](editions.md#what-an-edition-keeps)).
The shim also exports `F10_PLUGIN_ROOT`, and the binary reads the cuts from the root's `.edition` marker:

- A cut command is hidden from every help and fails with `<cmd> is not part of the <edition> edition`.
- A flow that runs a cut skill is an error when `project.md` loads.
- A batch records its cut skills (`cut_skills:`), from the `F10-Edition-Cut-Skills` header, and halts a task rather than prompt a cut skill.
- The daemon and the processes it starts never inherit a client's `F10_PLUGIN_ROOT`, and the daemon passes a batch's cut skills to the process running it in `F10_EDITION_CUT_SKILLS`.

Per-user state is named for the edition, so two editions on one machine never read each other's sessions, asks or history:

| what | `f10` | edition `acme` |
|---|---|---|
| run state | `~/.claude/f10/state` | `~/.claude/acme/state` |
| inbox | `~/.claude/f10/inbox` | `~/.claude/acme/inbox` |
| binary cache | `~/.claude/f10/bin` | `~/.claude/acme/bin` |
| status-line link | `~/.claude/f10/statusline` | `~/.claude/acme/statusline` |
| plugin root record | `~/.claude/f10/state/f10.plugin-root` | `~/.claude/acme/state/acme.plugin-root` |
| ledger | `~/.f10/f10.db` | `~/.f10/acme.db` |

These stay shared by every edition:

- the repo's `.f10/` and every out-of-tree storage root under `~/.f10/<project>/`, because they are the project's files
- the daemon's run dir with its socket, pid file, locks and logs, because there is one daemon per machine
- your own files in `~/.f10`, such as `inbox.md` and `atlas.md`

`F10_STATE_DIR`, `F10_INBOX_DIR`, `F10_LEDGER` and `F10_BIN_DIR` still override these paths, for every edition at once.
The daemon serves every edition, so its watcher reads the state dir of each edition it finds under `~/.claude/`.

## Commands

`f10 help` lists the commands in four groups, and this section follows the same order.
The groups are headings only, so a command's name never carries its group.

### Workflow

The commands a task's life runs through: tasks, plans, PRs, reviews, lore, starting and finishing tasks, and the views of what happened.

```bash
f10 task read [id]       # the task as markdown; a bundle (id+id) reads every member
f10 task current         # the id a bare skill call stands for: the branch's task, else this session's (exit 1: none)
f10 task ref <id>... [--md] [--fresh]   # `<id> (<title>)` per task, a markdown link with --md, `[closed]` after a closed one; from what f10 already read
f10 refs check|link <file>   # name, or link in place, the first mention of each task id left bare in a markdown or HTML file
f10 task report <id>... [--children] [--plan p] [--branch] [--commit sha]... [--pr url] [--handoff p] [--checks s] ...   # a report's facts block: one task's rows, else a row per task, a parent's subtasks under it; then, for one task, a row per file kept for it, and a row per artifact flag, in the report's order, paths made absolute, empty flags dropped
f10 task stale [id] [--created YYYY-MM-DD]   # whether a task older than stale_after still needs a judge: fresh, judged <verdict file>, needs judge or undated
f10 task brief <id> [--from PATH]   # where the task's debug brief is saved; --from moves a raw report's brief to the task made from it
f10 task regression [id] --repro R --confidence C [--commit SHA --lines PATH:A-B ...] [--type T --qualifier Q --trigger G --question LINE] [--unreviewed REASON]   # record a bug task's origin task and how review let it through
f10 task regression [id] --claimed ORIGIN [--text PHRASE]   # record the origin a task's own text names
f10 task regression [id] --backfill [--type T --qualifier Q --trigger G --question LINE] [--unreviewed REASON]   # add the pattern and the reason to a regression recorded before they existed; with no id, list the ones to do
f10 task open [id]       # in the browser, no id the task list (--link writes the url, --print the item or the list's first page, ranked by priority)
                         # on a files tracker every task verb answers from the markdown files, and open opens the file (project-setup.md, Local file tracker)
f10 task search <query>  # rows, not a picker
f10 task children [id] [--json | --plain] [--open]   # the task's open subtasks, in After: order
f10 task create [--kind k] [--status s] [--priority p] [--label l]... [--assignee a] [--milestone m] [--parent id] [--after id] [--size z [--size-by skill] [--size-why text]] [--set k=v]... < task.md   # through the driver, else as a host issue, with the kind's labels (on GitHub its issue type, where one has that name) and tracker.create's status, labels and assignee; prints the new id; the body's first bare mention of each task id is linked
f10 task create --transient [--text t] < idea.md   # keep the text as typed as a task on this machine only, FT-T12; the tracker is not called
f10 task promote <transient id> [--assignee a | --as id | --clear] [< task.md]   # create the tracker task from the draft on stdin, else from the transient's text; its plan, verdicts and lore move to the new id
f10 task comment [id] [--closed] < comment.md   # a comment on the task; prints its url when the tracker gives one; a closed task needs --closed; the first bare mention of each task id is linked
f10 task rewrite [id] --preview | --approved <token> < text.md   # replace the task's text, the original kept in a callout on top; --preview prints the whole new text and a token and writes nothing, --approved writes that text; exit 3 where the tracker takes no rewrite
f10 task update [id] [--status s] [--priority p] [--label l]... [--kind k] [--assignee a] [--milestone m] [--parent id] [--after id | none] [--size z [--size-by skill] [--size-why text]] [--set k=v]...   # absolute values
f10 task retitle [id | --all] [--dry-run]   # write tracker.title onto the host's issue titles
f10 plan read [id]       # the plan saved for that task; a bundle planned member by member prints each member's plan in order, under a `=== plan <id>: <path> ===` line
f10 plan open [id]       # in your editor (--link writes the path, a file:// link on a terminal)
f10 spike save [id] < report.md   # write the spike report to <storage root>/spikes/<ID>.md (a bundle's lead), creating spikes/ on first use; prints the path
f10 demo open [id]       # the demo report, in the browser: the local page, else the published url in report.url (--link writes it)
f10 pane run --label L [--below] [--replace] -- <cmd...>   # run a long command (a test run, or a dev server in a project that declares no services) in a Herdr split beside the agent's pane, named L, where the user sees it; the argv runs as given, so a pipeline goes through sh -c; a label still running refuses without --replace; exit 3 outside Herdr, with no agent pane to split, or under `panes.commands: background` (so do wait, read, close and list), so the caller runs it in place
f10 pane wait L [--until RE] [--timeout 9m]   # exit with the command's code after `L: exit N`; --until returns 0 once its output matches RE (never the typed line), or the exit code if it ends first; exit 124 with `L: still running` at the timeout, so wait again; a command whose own code is 124 prints `L: exit 124` instead, so read the line, not the code
f10 pane read L [--lines 200]   # the pane's recent output, from its scrollback: a long log is cut to it, and a closed pane has none
f10 pane close L | f10 pane list   # close the pane and forget the label; the labels beside this agent with running, exit N or gone
f10 skill start audit [since <ref | yyyy-mm-dd> | all]   # open an agent for a skill that needs no task, in a worktree of its own; its questions come to the inbox, and one run of a skill goes at a time
f10 skill list [--json] | f10 skill close <skill>   # where each started skill stands, and why it stopped; close ends one that is over
f10 service start [name...] [--task ID] [--wait] [--timeout 2m] [--no-pane]   # start the project's declared services for the task: the named ones, else every service of the task and every shared one; one that already runs is answered as it is, so a person, an agent and f10 web get the same entry, and each line ends in `started` or `already up`; --wait returns once each is ready, or refuses with its state and its log's end; a port something else holds is refused with what holds it
f10 service stop [name...] [--task ID] | f10 service restart [name...] [--task ID] [--wait]   # stop the task's running services, or the named ones (a shared one only by name); restart starts each again on the port it had
f10 service list [--task ID] [--json]   # every task's services with state, port and address, the shared ones, and the servers started outside, found by their listening port and folder, with no coding agent among them
f10 service logs <name> [--task ID] [-f] [--lines 200] | f10 service show <name>   # print a service's log, -f through a restart too; show follows it in a pane beside the agent, where closing the pane stops nothing (exit 3: no pane here)
f10 demo script [id]     # a hands-on demo's script.md in a Herdr split beside the agent's pane (40% wide), or over it as the plugin's popup under `panes.demo_script: popup` (a refused popup falls back to the split), redrawn within a second of each edit; a second call beside the same agent reuses the open pane; exit 3 outside Herdr, with no agent pane to split, when Herdr or the herdr-f10 plugin refuses, or under `panes.demo_script: chat`, so the step keeps the script in chat
f10 pr open [n | id]     # the PR or MR: a number is one, a task id its open one, else its last; none, their list; gh or glab decided by the remote (--link, --print as for task)
f10 pr base [PR | id] [--origin]      # the base: the open PR's target, else the recorded stacked base, else the default branch
f10 pr diff [PR | id] [--name-only]   # the change against that base: here with uncommitted work, else the open PR's diff, else the branch
f10 pr checks [PR | id] [--json]      # the open PR's head checks: green, red, pending or none, the sha, each failed job with its log url; exit 1 on red, 8 on pending
f10 pr checks [--brief | --triage | --log]   # one line; or with what a triage decides by: the first real failure, that job on the default branch, what was tried; or that failure's log
f10 pr checks --rerun | --record fix|left  # rerun a red head's failed jobs, record a fix round, or record a head left red; each refused once spent (see Checks triage)
f10 pr view [PR | id] [--comments]    # branch, base, task and open PR (head sha, target, mine, the head its text describes and whether a person edited it) with its description; says so when there is no PR
f10 pr create --title T --body-file F [--label L]... [--assignee A]... [--draft]   # open a PR for the branch here against pr base; prints its url, or an open one's; the title carries the task id in the tracker.title form (else `<id>: `) unless it already does, and a bundle's names its riders after the lead id; the body's first bare mention of each task id is linked; a new PR moves every member to its shipped status (In review on GitHub)
f10 pr edit [PR | id] [--title T] [--body-file F] [--over-edits | --patch]   # rewrite the open PR's title or body; a title or body a person changed since it was last written is refused (exit 3) unless --over-edits says they agreed or --patch says the body is the current one with lines added; base, labels and assignees stay; the title gets the task id and a bundle's riders as pr create's does, and the body is linked as pr create's is
f10 pr part [PR | id] [--left LINE] [--undo]   # declare that the open PR delivers part of its task: the merge then leaves the task open, finish does not close it, and its bar shows part 2 with LINE as what is left; writes the PR's state block, and on a host that closes issues by keyword turns `Closes #n` into `Part of #n`; --undo takes it back; a merged or closed PR is refused, and so is a body with neither a state block nor a keyword (exit 3)
f10 pr comment [PR | id] [--reply-to URL [--quote T]] < text    # comment, or reply in a review's thread; prints the url, never posts the same text twice; the first bare mention of each task id is linked
f10 pr status [PR | id] --name N --state S -m TEXT [--sha SHA]   # a commit status on the open PR's head; one set the same way is left alone; declines (exit 3) while traces are off
f10 pr catchup [--guard implement|pr|judge] [--no-fetch] | --mark '<key> <value>'   # what a catchup of the current branch brings in: base, how found, method and why, the conflict mark; --mark writes that mark on the branch
f10 review pick [n] [--latest] [--json]               # the latest unhandled remote review, as markdown
f10 review wait [n] [--budget 10m] [--every 20s]      # poll it to done within a budget
f10 review ack [n] [--id <id>]                        # leave the declared handled marker on it, or on the review --id names
f10 review settle [n] --id <id> --revision <rev>      # leave the declared settled marker, unless it was rewritten
f10 review round [task-id] [--snapshot] [--json]      # the findings directory, its latest round and the next, or the decline (exit 3)
f10 commit --step <step> -m <subject> [-m <body>]... [--merge <base>] [--task <id>] [--round n --fixed n --skipped n]   # git commit, or git merge with --merge, ending in the step's trailers; git's output and exit code pass through; nothing commits when the trailers cannot be read; it then writes its sha under the findings it fixed (**Fix commits**, below)
f10 trace trailers --step <step> [--task <id>] [--round n --fixed n --skipped n]   # the Task:, Step: and Review: lines a step's commit ends in; nothing with traces off
f10 trace state --step <step> [--round n] [--open n] [--asks n] [--task <id>] [--body-file <file>] [--text [--over-edits]]   # rewrite the hidden state block in the branch's open PR body, or put it into a drafted body; --step pr records the head the text covers, and --text the text the PR holds as last written, which is refused (exit 3) for text a person edited unless --over-edits says a skill just wrote it; nothing with traces off
f10 status [id] [--all] [--json | --plain] | --batches [--all] [--json] | --follow | --next [id] [--pr N]   # --follow: follow every batch running in this project until the last exits, with each report and the highest exit code; --next: the closing line of a driven ship f10 finishes, read from the batch records here: the daemon's finish while a running batch holds the task with its row open, else `f10 resume <id>` or `/f10:finish <id>`; --batches: the newest 20 batches, each running, stopped, done or cancelled (--all: every one); else where the run is: a task's in its worktree (bare: the session's task, else the branch's, with that output's --json shape; in the main checkout, a `launched here` tree of what the session started that is still live, nested by `After:` as a parent's children are, task rows under --json), else this session's, every live one, or a row per child of a parent
f10 standup [--since <time> | --week] [-C <checkout>]... [--group <name>]... [--all] [--json]   # your commits and PRs since your last standup, grouped by project and task
f10 standup mark --since <time> [--at <time>]      # record a standup as reported: the next one starts where it ended
f10 board [<window> | --since <window>] [--state] [--remote] [-C <checkout>]... [--group <name>]... [--all] [--detail] [--by person] [--json | --html] [--out <path>]   # what changed today (else the last working day); --state: where every task stands; one project or several
f10 web [-C <checkout>] [--link] [--now]   # open f10 web in the browser at the project's Tasks page, signed in: its tasks, each opening a page with its plan, verdicts, findings, demo and PR; --now opens at Home, with the tasks on the project's table, instead; --link prints the link and opens nothing
f10 now [--json] | inputs --json | propose <file | -> | add <task> | put-off <task> [--reason <text>] | remove <task> [--reason <text>] | finished [<date> | <from>..<to>] [--day <date>] [--zone <name>] [--json] | candidates [<query>] [--hidden] [--json] | hide <task> | unhide <task> | pick <open|wait|answer|cancel>   # Now: the few tasks on the project's table, one standing list with no date; `finished --day` prints a Day saved before it
f10 bundle [--of <task>]   # the tasks one request delivers, a line each: its id, how far it is by itself, who has to accept it and its title; --of names the bundle by its lead or any member, else it is the bundle of the branch checked out here
f10 bundle add <task> [--of <task>]   # record a task as shipping with the bundle: run by the agent that brings its work into the branch, or by a person
f10 bundle remove <task> [--of <task>]   # take a task out of the bundle; the lead stays, and so does a task whose own request merged into the branch
f10 bundle sync [--of <task>]   # add the tasks of the requests merged into the bundle's branch, read from the host
f10 bundle signoff <task> --by <person> | --none | --given | --withdraw   # say who has to accept a task, that nobody has to, that they accepted it, or that the acceptance is taken back
f10 atlas [-C <checkout>]... [--group <name>]... [--all] [--json] [--out <path>]   # your public projects: what ~/.f10/atlas.md declares and what their git history says
f10 stats [--since 30d] [<id>]   # active minutes per task by step group, with size and density; a median row; an id adds its steps
f10 history <path>... [--since 180d] [--task <id>] [--json]   # what the tasks that touched these files went through, in at most 15 lines
f10 explain list [--task <id>] [--subject <text>] [--limit <n>] [--json]   # the saved explains, newest first, each with how far the code has moved since it was written
f10 explain show <name> [--paced] [--json]   # print one by the name list gives it; --paced reads it a beat per Enter; neither calls a model
f10 explain start <subject> [--asked <words>] [--again] [--detach]   # explain a task, a PR (#12), a path, a symbol or a concept with a model that can only read this checkout, wait, and print the explain; one that still answers is printed instead, and --again explains anyway; --detach prints `run: <id>` and leaves it to the daemon
f10 explain stop <run>   # stop one, which then saves nothing
f10 explain save --subject <text> [--asked <words>] [--task <id>] [--path <path>]... [--change <PR | id>]   # save the explanation on stdin, its beats under ## 1, ## 2, and print `record: <path>`; --draft <file> --read <n> ends a paced run read in chat
f10 explain draft --subject <text> [the same flags]   # save a paced explanation on stdin as the draft its reader opens, and print `draft: <path>`; drafts abandoned for a week become records
f10 explain open <draft> [--wait]   # open a paced explain's draft in a Herdr split beside the agent's pane (45% wide, F10_EXPLAIN_WIDTH sets 20-80), running explain read; --wait blocks until the reader exits and prints `record: <path>` (exit 1: it closed without a record); exit 3 outside Herdr or when Herdr refuses, so the skill reads in chat
f10 explain read <draft> [--session ID]   # show the draft a beat per Enter; a line typed asks a fork of the session, whose answer rewrites the unread beats; q, the end or Ctrl+C writes the record
f10 demo show <script.md>   # what the script pane runs: draw the script, then redraw it when the file or the pane's width changes, until Ctrl+C or the pane closes; a missing file shows a waiting line
f10 audit list [--subject <text>] [--limit <n>] [--json]   # the audit reports, newest first, each with how many findings it has and how far the code has moved since
f10 audit show <name> [--json]                          # print one by the name list gives it
f10 audit link <report> --task <id> --finding <id>...   # tie a task to the findings of a report it was made from, in the report's Tasks section
f10 audit window [since <ref | yyyy-mm-dd> | all] [--json]   # where an audit's window starts and what it holds, with the range audit map takes; since the last audit, else the last tag, when none is given
f10 audit map <range | all> [--json]                    # churn, tasks and pain per area over a range, for /f10:audit to partition from, and the process proposals the regressions support
f10 audit accept <range | all> --key <key> --file <path> --instruction <text> [--report <file>]   # record an accepted process proposal on the ledger, with the rows behind it
f10 audit changes [--json]                              # each recorded process change, with its regression rate before and after
f10 start <id | id+id>[-suffix][@<base>...][:profile]... | <id>,<id>... | <id> -- <id> [--plan] [--flow <name> | --local] [--pace <name>] [--after <id> | --base <branch>] [--agent <profile> | --model <model>] [--parallel <n>] [--answer [<id>=]<text>] [--every 30s] [--foreground] [--follow] [--after-refresh] [--any-edition]   # each task in a worktree, a Herdr workspace and an agent, run through the flow as one batch, which the daemon prompts
f10 start <id | parent> [<id>...] --discuss [note...] | <PR url | #n> [--plan] [--task <id>] [note...]   # one agent in one worktree, prompted once, that reads the tasks and waits
f10 start <parent | id | id+id>[:profile]... --propose [--flow | --local | --pace | --agent | --parallel] [--facts F] [--json | --hint]   # print a proposal of what to bundle, run in parallel and order; starts nothing
f10 resume [<id>] [--answer [<id>=]<text>] [--every 30s] [--parallel <n>] [--flow <name>] [--foreground]   # go on with the stopped batch holding the task, or the one stopped batch in the project; bare in a task's own worktree, hand that task back to the daemon
f10 stop <id>   # stop the batch holding the task, running or stopped; nothing more is prompted
f10 forward <id>[-suffix] <text...>   # hand a command or a steering note to the agent working on the task
f10 inbox [list [--json] [--all] | answer <task> [N=VALUE ...]] [--all]  # the questions driven agents wait on in this project; bare walks them in a terminal
f10 finish [<id>[-suffix]] [--yes] [--merge | --local | --keep | --discard] [--ignore-checks] [--ignore-text] [--ignore-signoffs] [--close <ids|all|none>] [--close-parent | --keep-parent]   # no id: the branch's task; merge the PR (a branch never pushed: here), pull main, archive the plan, close the workspace, remove the worktree; a spike with no PR closes without a merge; a parent whose subtasks are done closes; the last open subtask offers to close its parent
f10 finish --wont-do [duplicate | superseded] [<id>] [<other-id>]   # close the task without landing it: its open PR closes with a comment naming the reason, the task closes on the tracker (Not planned on GitHub), the plan is archived saying why, and the worktree, branch and workspace go, if it has any; duplicate and superseded take the other task's id last
f10 lore add <kind> --change <id> [--anchor path:line[-end][@commit][#symbol]]... [--supersedes <id>] [kind flags] [-m <text> | -F <file> | stdin]   # write one lore entry, print its id
f10 lore change [<task-id>]         # the change the task's current PR writes to: <id>, or <id>.<n> for its n-th PR
f10 lore show <change> [--json]     # the change's effective entries, the intent first; a task id lists each PR's change
f10 lore why <path:line> [--json]   # the change behind a line: intent, latest verdict, entries on the line
f10 lore lessons <path> [--json]    # the lessons to read before editing a file
f10 lore findings <path>... [--json]   # findings settled without a fix on these files, with their reasons and lines at HEAD
f10 lore check <change>             # exit 1 naming why the change does not pass its gate
f10 lore validate [<change>]        # lint entries against the schema
```

### Workbook

The procedure a run follows: the commands each skill and step runs, and which steps a flow runs.
It also covers the profile each step runs on, and what a skill loads before its first turn ([skills and steps](skills-and-steps.md)).

```bash
f10 agents [<step>...] [--kind KIND] [--agent PROFILE] [--pace NAME] [--json]   # the merged agents map with each value's origin, or each step's resolved agent profile and what runs on it; the run's pace lays its effort dials on top
f10 flow [<name>] [--pace NAME] [--json]   # the declared flows under the run's pace and the project's ceiling, each with what selects it; with a name, that flow an entry per line with its dials and a labelled entry as written (`pr[pr-polish]`), an optional CI review (`ci?`) settled with the reason, the list /f10:ship runs; a dial the ceiling capped names the ceiling and what the pace had
f10 flow next [--start <flow> [--pace NAME] [--task <id>] [--kind <kind>] [--resume-at <entry> [--entry <n>]]] [--driven] [--again | --show <unit>]   # ship's loop: the next unit of the flow (its step, overlays and procedure), the badge moved to it, the checks and the catchup guard read where the entry needs them; `flow: done` after the last; refuses to move on from a stopped ship; --again and --show move nothing
f10 workbook [<skill> | <step> | step:<name>] [--task <id>] [--kind <kind>] [--driven] [--flow <name>] [--pace <name>] [--json]   # the procedure for a skill or a step: the commands to run, with their flags, in order, filled in from this repo's facts; no name lists the names (## Workbook)
```

### Workshop

Building and checking f10 itself: editions, the lab, and the evals, which run from their own `f10eval` binary ([evals](evals.md)).

```bash
f10 edition build [--name NAME] [--skills LIST] [--commands LIST] [--source DIR] [--out DIR] [--check]   # render the plugin source into a plugin directory for an edition; fails on a skill over its size cap (editions.md)
f10 edition build --manifest FILE [--source DIR] [--out DIR]   # build the edition a team's manifest describes, on the f10 release it pins: another release's binary fetches the pinned one and hands it the build (editions.md#building-from-a-manifest)
f10 edition publish --manifest FILE [--push [--stable]] [--bump patch|minor|major | --version X.Y.Z] [--source DIR]   # build the edition and make its repo a marketplace; --push versions, commits and pushes it, --stable moves the stable branch (editions.md)
f10 lab <run or set folder> [--port N] [--link]   # browse an eval run's files and diffs in the browser, on localhost until Ctrl+C
f10 lab <task-id | PR> [--port N] [--link]   # browse a task's or a PR's change the same way: the branch's work since its fork point from the base `pr base` names, read from the task's worktree when one is checked out (uncommitted work included), else at the branch's head, else at the PR's head; the transcript comes from the Claude Code session logs of that worktree, and a run with none says why; reads git and the logs, writes nothing; an existing folder of that name still opens as a folder
f10 lab skills [<release tag>] [<plugin dir>] [--print] [--port N] [--link]   # each built skill against what a release loaded at run time, split by source file: the release defaults to the installed one, the plugin dir to dist/f10; --print prints a row per skill with its built word count against the size cap and the words a workbook procedure produces, and exits 1 when the build dropped a file the release loaded or a skill is over its cap; the built side carries a workbook.md of the passages the workbook produces (docs/evals.md)
```

### System

The machine f10 runs on: registration, configuration, the daemon and its remote access, and upkeep.

```bash
f10 init                 # register this checkout: write project.md from detection
f10 config [verify] [--json]   # the effective configuration, with the origin of every value; verify: the one verify line the loader prints
f10 config get <key> [--global] [--json]   # one setting's value in force, written as set takes it; --global: what your own file says; --json: where it comes from, its default and its kind too
f10 config set <key> <value> [--global] [--yes] [--json]   # write one setting to the main checkout's project.md, or with --global to your own file; --yes agrees to a change that asks first
f10 config unset <key> [--global] [--yes] [--json]   # take one setting out of its file, and say what applies now
f10 completion <shell>   # the completion script for bash, zsh, fish or pwsh; --flow completes the declared flows
f10 help [--all | --agent]   # the human commands; --all adds the plumbing the steps call; --agent prints one line per command for an agent's context
f10 doctor [--json]      # check the plugin, the binary and the environment; changes nothing
f10 ledger dump [--json] [--project p] [--task id] [--session s]   # the recorded events, oldest first
f10 ledger schema        # the JSON Schema of each event kind's payload, by version (docs/ledger.schema.json)
f10 daemon status | stop [--now] | logs [<id>] [-f]   # the per-user process batches run in; logs <id>: the log of the batch holding the task
f10 remote on [--port N] [--mcp] | off | token add <name> --scope <scopes> | token list | token revoke <name> | install | uninstall   # serve the daemon's API to your other devices on the tailnet
f10 mcp [--scope <scopes> | --token <name>]   # the daemon's API as MCP tools over stdio, for Claude Desktop and other MCP clients
f10 janitor [--dry-run]  # remove task branches whose PR merged or closed outside finish, locally and on origin; start and finish run it every 6 hours
```

A verb means one thing under every noun.
`read` writes content, `open` follows an address, `search` finds by description.
The matrix stays sparse where a verb has no meaning for a noun.

`f10 --help` lists the commands a person types, under the four groups: workflow, workbook, workshop and system.
The verbs that steps and skills call, such as `f10 trace`, `f10 review` and `f10 task ref`, are plumbing.
`f10 help --all` adds them: top-level ones in their group, and subcommands by their full path under `PLUMBING SUBCOMMANDS:`, grouped the same way.
`f10 help --agent` prints one line per command, generated from the command definitions, under a `<group>:` line per group.
No skill includes that output any more: a run reads `f10 <command> --help` when it needs a flag, so the CLI's text costs nothing until it is used.

`f10 preamble <skill>` is what a step-running skill's `` !`...` `` facts line runs, before the model sees the skill.
It runs the forward check for plan, ship and ci.
It reads the task for plan, ship, judge and debug.
It prints the task with its facts ([Ready input](#ready-input)), then the project load.
The project load is `f10 project load` with the steps the built skill carries, so it prints their overlays.
The preamble calls it in process, so a skill start runs no second command for it.
The preamble reads those steps from the skill's `=== steps/<name>.md ===` lines.
For ship, the load also names each flow entry with no step of its own, whose overlay is the whole step.
After the project load it prints the skill's procedure, so the mechanics load with the skill and cost no turn.
The procedure is `f10 workbook <skill>` with the task, `--driven`, and ship's flow and pace.
The built skill itself carries `conventions/core.md`, its modes and its steps (docs/editions.md), so the preamble prints none of them.
The preamble writes little run state itself.
It records the task and its url once read, except for brainstorm, which opens no run, and sets `plan running` for plan given a task.
It clears the state after a forward.
When it fails, it writes `failed` with a note.
That `failed` marks the session's running phase, else the phase the skill opens, so a driven agent reads as failed, not stalled.
Every other badge call is the skill's.
It reads the skill's arguments from `<session>.args`, which `f10 hook` writes on the skill's start, because Claude Code pastes `$ARGUMENTS` into the line's shell command as text, where a chained `&&` would run.
Words after `--` stand in for them when run by hand.
When no hand-over reached it, the preamble runs as for no argument, skips the forward check and says so, telling the model to rerun it as `f10 preamble <skill> -- <args>`.
A task given as a number or a url is recorded under the id `f10 task read` prints, so its saved plan is found.
An `f10` binary older than the plugin has no `preamble` verb, so the line prints `f10`'s usage with "flag provided but not defined".
`f10 doctor` then says how to update the binary.
Text up to 29,000 characters is printed inline, because Claude Code spills longer injected output to a file with a 2KB preview.
Only overlays can make it longer, so past that limit the preamble prints the facts alone and names the steps whose overlays the model reads where they are.
A failure prints the failure block `conventions/core.md` gives, and the skill stops on it.
Claude Code 2.1.340 also runs the line for a skill the model invokes through the Skill tool.
A host might show the command instead of its output, so the skill's Run block tells the model to run it then.

`f10 project load <step>...` prints the project load: the repo's facts and the overlays of the steps it is given, never the steps' own text.
A subagent brief runs it as its first call, because no skill's facts line ran for the subagent.
With no step it prints the facts alone.
`--overlays` prints only the steps' overlays, which the standup step uses to read another checkout's.
It never fails, because absence is a result, and a flag it does not know is noted and dropped.
Golden files in `cli/internal/projectload/testdata/load` hold its text, one per layering case.
The binary may interpret `project.md` prose, and it shows what it cannot place as `unrecognized`.

### Ready input

A skill does one job on a task that is ready for it, so the preamble decides readiness before the skill's text is followed.
Under the task it prints a `task facts` section:

| line | what it states |
|---|---|
| `lead`, `riders` | a bundle's lead, which names the plan, the branch and the verdicts, and the tasks that ship in its PR |
| `base task` | the task this one builds on, from the steering (`f10 start --after`) or the body's `After:` line, with its saved plan's path |
| `kind` | `bug`, `feature`, `refactor` or `spike`, from the steering (`as a bug`), a debug brief or a label, in that order |
| `stale_after` | `judged <verdict file>`, `undated` or `needs judge`, when the project declares `stale_after` |
| `debug brief` | the saved brief's path, its reproduction outcome, its cause and its `regression of` line |

A plan run, and a ship run with no saved plan, need a prepared task.
Two facts are checked, both files under the storage root:

- **A task older than `stale_after`** needs a verdict file that says proceed on the task, written within `stale_after`.
  `anyway` in the steering writes that file as the user's override.
- **A bug** needs a debug brief at `<storage root>/debug/<ID>.md`, when the project has `debug: on`.
  The kind is a bug by its label or by `as a bug`, and `as a feature` skips the check.

A task that fails a check is not ready.
The preamble then loads no overlays and no procedure, and prints one command, such as `/f10:judge task FT-12 && /f10:plan FT-12` or `/f10:debug FT-12 && /f10:plan FT-12`.
The session runs it with the Skill tool: the preparing skill saves its file, and the chained skill then finds the task ready.
A stale task is checked before a bug, because a task not worth doing needs no debugging.
A judge verdict other than proceed stops the chain blocked.

A bug that no label marks is recognised only by the model, in the investigate step, which hands it to debug the same way.
The brief debug saves makes the kind a fact, so the task is handed over once.
Debug writes a brief for every outcome on a task, `not a bug` included, and a task it cleared is planned as a feature.

When `task read` cannot read the tracker, the preamble prints how to read the task with the project's fetch adapter.
It then asks for `f10 preamble --adapter [--created <YYYY-MM-DD>] [--kind <kind>] <skill> -- <args>`, which prints the task facts alone from the date and the kind the adapter read, each left out when the task shows none.

`f10 preamble --facts <skill> -- <id>` prints a task and its facts alone, with no project load and no procedure.
A skill runs it for a task it took after its own preamble printed: one capture just made, or the branch's task.

Debug reads its first word as a task only when it carries the project's id prefix, because an error code such as `ERR-500` has an id's shape.
A judge gets the `before planning:` line only when a skill is chained after it, so a judge typed by hand on an old task keeps its discussion.

## Doctor

`f10 doctor` runs every check below and prints one row per check: `ok`, `problem` or `not needed here`, with the evidence.
Under each problem an `→` line names the remedy, a command to run or a file to edit.
It changes nothing, so it is always safe to run; `-C` points it at another checkout.

| check | what it reads | a problem's remedy |
|---|---|---|
| `version` | the plugin's `plugin.json` version against `f10 --version`; an unstamped dev build is not compared | run the plugin's `bin/f10` in place of the `f10` earlier on PATH, or, outside a session, the command that updates the copy that ran; `claude plugin update f10@<marketplace>` when the plugin is the one behind |
| `scripts` | every file in the plugin's `bin/`, the `f10` shim included: executable, and inside a Claude Code session resolved from that `bin/` on PATH | `claude plugin update`, or restart the session; for a shadowed `f10`, remove the copy PATH reaches first |
| `hooks` | the plugin enabled in `settings.json` (a plugin loaded on the session's PATH counts as enabled) and its `hooks/hooks.json`; "registered but needs a restart" when the install changed after this session started (the `<session>.started` marker the SessionStart hook writes), or, outside a session, after the last session start anywhere | `claude plugin enable`, or restart Claude Code |
| `statusline` | `statusLine` in `settings.json` runs `~/.claude/f10/statusline` (the edition's own link for another edition), and the link resolves; scoped to the status-line segment | add the segment from [the status line](statusline.md), or start a session to relink it |
| `herdr` | `herdr` on PATH, with the `herdr --version` output (a fork build reads `-fork.<date>`) and whether the `amberpixels.f10` herdr plugin is linked, both information only; scoped to `start`, `forward` and `finish` | install Herdr |
| `remote` | the tailnet listener's setting, this machine's Tailscale address, the address and f10 web URL the running daemon bound (asked of a running daemon, never starting one), whether it serves HTTPS, the MCP endpoint when `--mcp` turned it on, and the service file with the program it runs; `not needed here` while the listener is off and no service is installed; scoped to `remote` | `tailscale up`, `f10 daemon logs`, enabling HTTPS certificates in the tailnet's admin console, or `f10 remote install` again when the service's program is gone |
| `host` | the `gh` or `glab` the remote routes to, installed and `auth status` green for the host; `not needed here` without a remote | `<cli> auth login --hostname <host>` |
| `driver` | the `f10-drivers` the `.f10/driver` shim runs (the shim itself, or the path or bare name its text gives): its `--version` against the oldest release this binary works with, v0.4.0, the first that takes `--set` on `task create`; a too-old one, or one that predates `--version`, is scoped to `task create --set`; a custom driver is not compared; a tracker that reads only through a driver (Notion, Jira) with no `.f10/driver` is a problem scoped to `task` and `start`, and a host-issues tracker without a driver gets no row | `go install github.com/amberpixels/f10-drivers/cmd/f10-drivers@latest`, or add the shim per [the driver contract](driver-contract.md) |
| `project` | `project.md` frontmatter and the user's own files in `~/.f10` (`agents.md`, `paces.md`): no unknown keys or values; `not needed here` outside a project when the user's files are clean | edit the named file; `f10 config` shows every fact |

Inside a session the plugin judged is the one on the session's PATH (a directory marketplace or `--plugin-dir` included); outside one, the install `installed_plugins.json` records.

It exits 1 when any check that every command needs has a problem.
A scoped problem (`herdr`, `statusline`, `remote`) is printed but affects only what it names.
`not needed here` never fails.

`--json` emits an array, one object per check:

| field | meaning |
|---|---|
| `name` | the check, as in the table |
| `status` | `ok`, `problem` or `not_needed` |
| `scope` | what a problem affects, commands or the status-line segment; `[]` means every command |
| `detail` | the evidence, one line |
| `remedy` | the command or file edit; empty unless `status` is `problem` |

## Config

`f10 config` prints a project's effective configuration, each value with where it came from ([project setup](project-setup.md)).
It then prints **this machine**, which is your own files in `~/.f10`.
They are `agents.md`, `paces.md`, `inbox.md`, `board.md`, `standup.md`, `atlas.md` and `remote/config.json`.
Each comes with its path, what it sets and the defaults of what it leaves out.

- A problem in one of these files is printed under it. Only one in `agents.md`, `paces.md` or `inbox.md` can also stop other commands, because only those are part of every project's settings.
- What needs the checkouts under `F10_ROOTS`, such as an `atlas.md` project that matches none, is left to the command that reads them.
- `--json` holds the same view. Each entry of `facts` has `about`, what the setting does, and `file`, where it is written. `layers` names each `project.md`, and `machine` holds your files.
- The output holds commands, paths and people's names, so read it before you paste it somewhere.

### Change a setting

```bash
f10 config get merge_method
f10 config set merge_method squash
f10 config set flows.default "plan implement pr"
f10 config set agents.review opus:high --global
f10 config unset agents.review --global
```

**The key** is the one `f10 config` prints.
A setting with several entries takes the entry's name after a dot, such as `flows.default`, `agents.plan.bug`, `paces.fast.review`, `services.web`, `tracker.status.started` or `review.reviewer`.
Keys that stand only in `board.md`, `standup.md`, `atlas.md` or `remote/config.json` take the file's name in front: `board.groups.work`, `standup.groups.work`, `atlas.projects.widgets`, `remote.port`.
The exceptions are `notify`, and your own `workdays`, which `--global` tells from the project's.

**The value** depends on the setting:

- a flow is one string of steps
- a list has commas between its items
- a YAML list works too, so `'[]'` is an empty list and `'[a, "b, c"]'` holds an item with a comma
- a service, a list of checks or the changes of a pace are YAML: `'{command: bin/dev, port: task}'`

A wrong value is refused in the words `f10 config` would use for it in the file.
What `get` prints for a single setting can be given to `set` again.

**The place** is the project's `project.md`, and with `--global` your own file in `~/.f10`.
`agents`, `paces`, `pace`, `reports` and `workdays` can stand in both, and the project's value wins there.
Any other setting has one place and needs no flag.
From a task's worktree, the write goes to the main checkout's `project.md`.
When a worktree's own `project.md`, the project or the edition still decides the value where you are, the command says so.

**A write** changes that one value and leaves the comments, the order and the text of the file alone.

- The whole new file is checked before it takes the old one's place. A file that has a mistake in it already is not written to: correct it by hand first.
- Some values cannot be changed in place, such as a bracketed list with comments between its items, or a value behind a YAML anchor. The command refuses those and names the file to edit.
- A file of yours that is missing is made. A project with no `project.md` needs `f10 init` first.
- `edition` and `layering` are changed by hand.

**Some changes ask first**, because they act with nobody watching, let a device in or show in public:

- `visibility: public`
- `watch: finish`, `watch_ci: on` and `watch_catchup: on`
- `remote.enabled` and `remote.mcp` turned on
- any change of a flow, a pace or the ceiling after which a run can merge its PR by itself and could not before

An unset asks as well when the default is such a value.
On a terminal the command asks and takes anything but a yes for a no.
With no terminal it writes nothing, says what the change does and exits 1, and `--yes` agrees to it.

#### A flow in use

A task's branch records the flow it runs, and so does its batch.
`f10 config unset flows.<name>` looks at both, and so does a rename on f10 web's Settings page:

| what names the flow | a rename | taking it out |
|---|---|---|
| `flow_by_area` or `untracked` | changes with it | is refused |
| the branch of a task no running batch holds | the record changes with it | asks first, because the task then goes on with the flow of its run, else the one its area picks or `default` |
| a batch that is neither done nor stopped for good, or a task that a running one holds | is refused | is refused |
| the name is `local` | is refused, because `--local` takes it by name | asks first |
| the name is `default` | is refused, because a task that names no flow takes it | brings the built-in steps back |

An edit by hand goes past all of this.
A comment above a flow, a server or a model you take out stays in the file, and the answer names it.

### Change a setting over the API

`ChangeSetting` sets or unsets one setting through the same code, for a page or a program on this computer.

- **What there is to change** is in `entries` of `GetSettings`. It lists every setting there is, set or not. One that both the project and you can hold is there twice.
  Each entry says what the setting does, what it may hold and what its default is. It has the value as `set` takes it, and what a change asks first. It also says whether you can change it, or why not.
  For a page it has the section and the title it stands under, its choices in words, and why it changes nothing now, such as another setting that is off. `fallback` is what an unset brings back and whose it is. `no_control` marks a setting that has several parts, is changed by hand only, or has no control designed yet.
- **A value in parts.** A flow, a model and a server come in `parts_json` too, as JSON that `value` takes back. A flow is a list of `{step, arg, label}`. A model is `{model, effort}`, and a server is its fields. `steps` says what a flow can be made of, with each step's options and whether it stands first or last. `keys` says which steps the models map can name.
- **Trying a change.** `CheckSetting` takes the same change and writes nothing. It gives what is wrong, what would be asked and what would be noted. Each mistake has the setting it is about, which can be another flow, and its step or field. A refused `ChangeSetting` has the same list in its detail.
- **A new name.** `rename` gives a flow another name, alone or with new steps, by the rules of [a flow in use](#a-flow-in-use).
- **The mark.** `marks` has one mark per settings file, made from its content. A change sends back the mark of the file it writes, and gets the new one in the answer. Two changes of one file therefore go one after the other.
- **A file that changed since** refuses the change with `aborted`, so an edit made by hand is never undone unseen. The error's `SettingRefused` detail has the setting as it is now and the file's mark.
- **A change that asks first** is refused with `failed_precondition`, and the detail has the words to ask. Send it again with `agreed` once a person said yes.
- **A wrong value or name** is `invalid_argument`, in the words `f10 config set` prints.
- **Undo** is a second change with the old value from the answer, or an unset when `was_set` is false.
- **Only this computer.** It answers on the socket and in the browser `f10 web` opened. A device token is refused whatever its scopes, and it is no MCP tool.

**A `settings_changed` event** says which settings files changed, by a call, a command or by hand.
The daemon looks every two seconds, and only at a project a page has open: one that called `GetSettings` or `Follow` in the last 75 seconds.
A page that comes back later is told what changed while it was away.

### When a changed setting counts

| what runs | when it takes the change |
|---|---|
| a watch pass | the next pass. A running one keeps the settings it started with. A change the daemon sees asks for a pass at once |
| `watch` turned on after `off` | at once when the daemon sees it, else at the next `f10 start` |
| a running batch | not at all. It reads its settings when it starts, and again when it resumes after an ask or moves to a newer daemon |
| a task in ship | its steps are the ones its ship began with. Every other setting is read by each command as it runs |
| the listener for your devices | `enabled` and `port` at once when the daemon sees the change, else within a minute, and `mcp` from the next request |
| the port of `f10 web` | when the daemon starts again, because an open page is served on it |

"The daemon sees it" means that the change came through the API, or that a page had the project open.

### Settings on another device

`GetSettings` gives the same view over the API, and f10 web's Settings page draws it.
A call from this machine's user, over the socket or in the browser `f10 web` opened, gets all of it, with the `--json` document in `view`.
A device token gets less, whatever its scopes:

- **The name** of each setting comes with what it does and whether it is set. For a set one it also says the layer and the file's name, but not its path.
- **The value** comes only where it is a plain word. That covers switches, numbers, flows, paces, agent profiles, the tracker's words and the look of f10 web. `services` is included, because `ListServices` already gives those commands. Their `env` is not.
- **No value** comes for the rest, which are marked `withheld`. Those are people, paths, repositories, environment variable names and the text of `project.md`. Commands outside `services` are withheld too, such as `verify`, `notify` and the one that asks for a remote review.
- **A count** stands in where the names say as much as the values. Those are groups, the projects in `atlas.md` and a project's own headings.
- **A problem** comes with the file it is in and no message. That file's values are withheld until it is fixed, because a refused value can be anything. A default pace that nothing declares is withheld too.

A setting nobody has marked as plain is withheld.
`entries` follows the same rules. It has the words of every setting, but no value for one with several parts, such as a flow or a service, and `marks` is empty.
A device changes no setting.

## Agents

`f10 agents` prints the merged agents map, `~/.f10/agents.md` under the project's `agents:`, one key per line with its value and origin.
The run's pace lays a `judge: { effort }` dial over the `judge` key, and that key's origin reads `pace <name>` ([Paces](project-setup.md#paces)).
The pace is `--pace`, else the branch's record, else the project's or the user's `pace:`.
`f10 agents <step>...` prints each step's resolved profile: `review: claude:opus:high  (model: default (declared (user, ~/.f10/agents.md)), effort: review (declared (main, frontmatter)))  Agent tool: model opus, effort high  - the blind reviewer, a subagent`.
A step scoped by task kind (`plan.bug`) prints a line per kind unless `--kind` picks one.
`--agent <profile>` lays a run's profile over `default` as `f10 start --agent` does, and `--json` emits the same lines.
`f10 project load <step>...` prints this for the steps it loads, which is where a spawning step reads the Agent tool form.
A key or a profile the vocabulary refuses is a problem naming the file, as a `project.md` fact is.
It stops every command that acts on facts, except `f10 config`, `f10 init` and `f10 doctor`, which report it.

**Your file**, `~/.f10/agents.md`, YAML frontmatter then free prose, holds the `agents:` map every project starts from (`docs/project-setup.md` → Agents).
`F10_USER_DIR` names another directory than `~/.f10` for it, the other user files, the ledger and out-of-tree project roots.
The eval runner uses it to keep a measured run off your own map.
It moves the daemon's run dir too, unless `F10_RUN_DIR` or `XDG_RUNTIME_DIR` names one (**Daemon** below).

## Start

`f10 start 42` is the three hand-offs of starting a task as one command, and the [batch](#batches) that runs it through its flow after.
It derives the branch name (the driver's `branch` verb, else `<ID>/<slug>` with the slug cut from the task's title, else the bare id with a note when the host returns no title), creates the worktree beside the main checkout - through `wt switch` when [worktrunk](https://github.com/max-sixty/worktrunk) is on `PATH`, so the project's hooks keep firing, else with `git worktree add` at the same sibling path - opens it as a Herdr workspace and starts a claude agent in its root pane.
Then the daemon prompts that agent one skill at a time.
It sends `/f10:plan <id>` when the flow leads with `plan` and no plan is saved, then `/f10:ship <id>`, then finish when the flow ends in it.
Several ids, a bundle, a range or a parent start the same way, each task once its base has code, or under `--plan` once its base's plan is saved.
The command follows the batch until it ends, an agent asks, or a task halts.
Ctrl+C stops only the following, and the batch goes on in the daemon.
Each task joins [Now](#now) as its agent opens.

What the start does, case by case:

- each prompt is closed by `--driven` ([driven mode](../modes/driven.md)).
  The marker tells the agent it is prompted from outside, so every question goes through run state and every gap takes its default.
  `--plan` plans every task and implements none.
  A later start of the same tasks without `--plan` ships the saved plans.
  `--flow <name>` ships through that declared flow, as `/f10:ship <name>: <id>`.
  `--local` is `--flow local`, so nothing is pushed.
  A checkout with no origin remote needs no `--local`: it runs the project's own flow, which `f10 flow` prints rewritten for it.
  Each `pr` entry commits instead of opening a PR, because the branch itself is what finish lands.
  `push`, `deploy`, `ci` and a CI review are skipped.
  A host review becomes the local review.
  Each change carries the reason `no origin remote`.
  The flow's `finish` still runs, and merges the branch into the local default branch.
  A flow with no leading `plan` sends ship alone, and so does a pace that skips `plan`.
  `--pace <name>` is recorded on the branch, where ship's `f10 flow` reads it, so the prompt does not carry it.
  `--plan` with `--flow` or `--local` is refused, since `--plan` stops before ship, which runs the flow
- `--discuss` opens one worktree and one agent, prompted once, and starts no batch.
  The agent waits for you in its own pane, so the prompt is plain text with no `--driven` marker.
  - One task: the agent summarises it and waits.
  - A parent: the worktree is the parent's. The agent prints the subtask tree, each row marking what it waits on, a draft and a finished subtask, then the [proposal](#proposal) that `/f10:start <ids> --propose` prints. That skill reads the tasks against the code first. Then the agent waits.
  - Several ids (`f10 start A B C --discuss`): the worktree is the first id's. The agent reads every task, shows how they depend on each other, shows the same proposal, and waits. A listed id with subtasks also gets its tree.

  The leading words shaped as task ids are the tasks, and the note starts at the first word that is not one.
  A note is what the agent acts on after its summary and before it waits (`f10 start 42 --discuss "/f10:judge it first"`), so quote a note that starts with an id.
  A note goes only with `--discuss` or a PR pickup, because a driven run takes its instructions from the task.
  `--discuss` is exclusive with `--plan`, `--flow` and `--local`, and takes none of a flow start's flags; with several ids, `--after`, `--base` and a range are refused too, because one base cannot belong to several tasks.
  The command returns once the prompt is submitted, and the [watcher](#watch) looks after the task.

  The discussion's branch records `branch.<name>.f10-discuss`.
  A flow start run inside that worktree (`/f10:start A+B C`, typed in the agent's pane) continues the conversation there:
  - its first group takes the worktree and the agent. When the group's lead is not the task the worktree opened for, the branch is renamed to the lead's (`git branch -m`, its recorded facts moving with it), and the agent and the workspace are renamed to the lead's. Another lead starts without the discussed task's recorded base, flow, pace and agent profile. A lead that already has a branch, or one with subtasks, is refused before anything changes, and so is another lead when the discussion's branch was built on a base task's branch. A batch the daemon refuses puts the whole discussion back. The worktree's directory keeps its name, because every lookup goes by branch.
  - the other groups get worktrees of their own.
  - the command returns once the daemon has the batch, instead of following it, because the daemon prompts that same agent. The daemon holds the first skill until the agent's turn ends, then clears the mark. `--foreground` is refused there.
- a start whose every task is closed, none with a branch, opens a discussion instead of a batch, because a batch would run nothing.
  A note says so first, and names the flags the discussion drops: `--plan`, `--flow` and `--pace`.
  It also names any other task's `:profile` as dropped, because one agent opens.
  The first task's `:profile` is the discussion's agent unless `--agent` or `--model` names one.
  The agent's report names the commits that shipped each task and the release that holds them.
  It also names any open task whose id is one digit off, in case the id was mistyped.
  A resume, a range or `--answer` goes on with a batch already agreed, so it is never switched.
- the flow is recorded on the branch as `branch.<name>.f10-flow` in local git config, for `f10 status` and a rerun of `f10 start`.
  With `flow_by_area` declared and no flow named, nothing is recorded and the prompt is `/f10:ship <id>` alone, because ship picks the flow from the task's area
- a plan the main checkout saved for the task (`.f10/plans/<id>.md`, written by `/f10:plan` after a discussion there) stays in place: every worktree's storage root is main's `.f10/` (or the out-of-tree root), so the worktree's agent reads it there.
  The agent ships it, because the first prompt is `/f10:ship <id>` (`/f10:ship <name>: <id>` with `--flow` or `--local`).
  `--plan` ends at once, saying the plan exists and that `/f10:plan <id>` in the task's pane plans it again.
  `--discuss` names the plan's path.
- the agent is started with an `--add-dir` for each dir of the storage root an agent writes to: the task-file dirs and `audits`, created if missing.
  `tasks/` is added only for a files tracker whose dir is the storage root's `tasks/`, so no other project gets that dir.
  `spikes/` is never added, because `f10 spike save` writes the spike report and creates the dir on first use.
  This happens whenever that root lies outside the worktree, so its writes there ask no permission.
  `instructions/` and `driver/` are left out, so a worktree's agent cannot change what every checkout loads.
- `--after <id>` bases the branch on that task's existing branch, local or on origin, and records the dependency on the new branch in local git config (`branch.<name>.f10-after`, the task; `branch.<name>.f10-after-branch`, its branch), so it never leaves the machine.
  The prompt names the base task and the path of its plan as the contract to design against, not the checkout, with no fallback for its absence.
  The path is in the shared storage root, and a note beneath the report says when the plan is not written yet.
  A base still at the default branch's commit is noted as a task with no code yet.
  The lines below cover a base with no branch, or whose branch merged with nothing past it.
  Such a base is finished when its issue is closed, even with its plan still live.
  On a tracker with no state, it is finished when its plan is archived, or when a request of it merged after its live plan was last written.
  A task closed outside `f10 finish` can leave its plan live.
  The start archives that plan as `f10 janitor` would, with a line each beneath the report.
  A plan written after the base's request merged is a re-plan, so it stays live.
  A finished base is no base, so a task not yet branched starts from the default branch, and a line beneath the report says the base landed.
  A task already branched keeps its branch whatever its base became, because the base matters only before the task branches, and a line beneath the report says so.
  For a task not yet branched, such a base that is not finished fails the start before anything is created.
  With no branch, the error names the missing branch and what held the base back.
  The cause it names is the tracker stating it open, its live plan by path, or nothing showing it finished.
  With a branch merged and nothing past it, the error says to start without `--after`, because a branch cut from that stale head would land the base's commits again.
- with neither `--after` nor `--base`, the task body decides: a line `After: <id>` (alone on its line, the last of the body by convention) is read as `--after <id>` when that task has a live branch, and noted beneath the report.
  A branch whose request merged, with nothing past its head, is not live, even while origin keeps a copy.
  A base with no branch is finished by the same rule as for `--after`.
  A finished base puts the branch on the default branch, with a note, and its leftover plan is archived.
  An unfinished one makes start refuse before creating anything, naming what held it back.
  A body that cannot be read is a note, never a refusal
- a parent task with subtasks is never started itself.
  Its subtasks run instead, in `f10 task children` order, as if listed.
  An open subtask labelled `draft` is left out with a line naming it, because a draft is an idea not ready to plan.
  List a draft to run it.
  A finished subtask stays in, so a rerun reports it as finished.
  The expansion is skipped for a parent that already has a branch (started on its own) and for a tracker with no parent link.
  `/f10:start` asks which subtasks to run only when a draft is among them
- `--base <branch>` bases the branch on a git ref instead: the local branch, else the one on origin (`origin/main` typed as such is also accepted).
  It fails before creating anything when neither exists, and notes beneath the report when the base sits at the default branch's commit, since a base that changes nothing is otherwise invisible.
  Exclusive with `--after`
- `--agent <profile>` starts the agent on that profile, `kind:model:effort` (`claude:opus:high`), `model:effort` or either alone, laid over the `default` the agents map resolves (your `~/.f10/agents.md`, then the project's `agents:`; `docs/project-setup.md` → Agents).
  The kind's flags go on the agent's command line (`--model`, `--effort`).
  The profile is recorded on the branch as `branch.<name>.f10-agent`, so a rerun on the branch starts its agent on it again unless a flag names another.
  The report gains an `agent` row when the profile is not the kind's default.
  `--model <model>` is the model-only form, exclusive with `--agent`, and reads a model only: a lone effort word is refused.
  The model is passed to claude as `--model`.
  A family (`opus`, `fable`) passes as the alias; a family with a version is rebuilt into the full id (`opus5-5`, `Opus 5.5` and `opus-5.5` all become `claude-opus-5-5`); a full `claude-` id passes as typed.
  A family misspelt by up to two letters is corrected (`fabel` to `fable`) with a note.
  A name that is no family falls back to claude's own default (the `model` in `~/.claude/settings.json`) and the first line beneath the report is a `!!!` warning naming it.
  Only families are checked, so a real family with a version that does not exist reaches claude, which refuses it at the agent's first prompt.
  A workspace whose agent is already running keeps it, and the model is noted as ignored
- the default branch is `<ID>/<slug>`: the title fetched through `gh` or `glab`, lowercased, non-alphanumerics collapsed to single hyphens, cut at 40 characters on a hyphen (`F10-8/default-task-ids-from-the-project-name`).
  The id stays in front, so the branch is still searched by its task.
  A project with its own shape encodes it in the driver's `branch` verb; no title, or a title with no ASCII letters in it, leaves the bare id and says so beneath the report
- a new branch never takes a name a merged or closed PR used as its head.
  Finish, the watcher and a running batch look PRs up by head branch, so each would read that PR as the new branch's and finish the task at once.
  The task's next PR gets `<name>-2`, `-3` and so on, and a note beneath the report says so.
  A flow start typed with no suffix exits **3** first when the task's own PR merged and no branch of the task is live here.
  The message names the PR and the two commands that go on from it.
  `f10 finish <id>` closes the task, and `f10 start <id>-2` opens the follow-up PR.
  Typing the suffix is the answer, so that start is not asked again.
  A resume, a range and a batch's own open number the branch without asking, and a `--discuss` start tells its agent the PR merged.
  A local branch at a merged PR's head with nothing past it is refused, naming the PR and `f10 finish <id>`, which archives that PR's plan with the branch.
  A branch whose only commits past the head are main merged in, or one recreated at main's tip, has nothing past it.
  A suffixed attempt whose plain name landed resumes its newest numbered branch (`<name>-rest-2`) instead of making another.
  Origin's copy of one is left alone, and a branch whose PR closed without a merge is reused, because it holds the only copy of that work
- a suffix glued to the id (`42-attempt2`, `42_v2`) salts the branch and the agent name, so a second worktree for one task can live beside the first
- the agent is named `<id>` lowercased, with the suffix, then six hex characters hashed from the worktree path (`gh-12-3e78d4`): Herdr's agent names are one namespace across every project, so the same id in two repositories never collides
- `f10 start <PR url | #n>` picks up a PR someone else opened: the task is in the tracker, the branch and the PR are on the remote, and nothing is local.
  A url with `/pull/<n>` or `/merge_requests/<n>`, or GitLab's `!<n>`, names a PR; on GitHub, whose issues and PRs share one counter, a bare `#<n>` is asked of the host as a PR first, and one the host knows as no PR is read as a task id, as before; on GitLab `#<n>` stays a task id.
  Any other host error on that lookup is the error.
  Start reads the PR through `gh` or `glab`, runs `git fetch origin`, creates the local branch tracking origin's (`git branch --track`), and puts the worktree on it.
  A local branch already there is fast-forwarded to origin's when it is behind and checked out nowhere; behind in a worktree, or diverged, is a note.
  The task id comes from `--task <id>`, else a closing keyword in the PR body (`Closes #12`, or an issue url of this repo) where the tracker is the host's issues, else an id in the project's format in the body, the title or the branch name.
  None found: start exits **3** having changed nothing, and `/f10:start` asks for the id and reruns with `--task`.
  The branch is linked to its task in local config, `branch.<name>.f10-task=<id>`, beside `f10-after`.
  The agent is prompted plain text, with no `--driven` marker: it reads the task, `gh pr view <n> --comments` and `gh pr diff <n>`, summarises the task, the PR's state and its diff, and waits.
  `--plan` prompts the plan instead, with the PR's diff as the starting point; nothing ships a picked-up PR unread.
  The report gains a `pr` row.
  A PR from a fork, `--local`, `--after` and `--base` are refused before anything is created.
  A **merged or closed** PR is picked up too, for a post-merge review.
  Its branch is usually gone from the host, so the worktree is created at the commit it landed as: the merge or squash commit, or the head of a PR closed unmerged, fetched through `refs/pull/<n>/head` or `refs/merge-requests/<n>/head`.
  The branch is local, named for the task as a task start names it, and tracks nothing: origin's branches are not looked at, so a stale copy of the PR's branch there is left alone, and a branch the task already has here is reused as it is, at its own tip.
  A branch this start made is handed back from the watcher at once (`branch.<name>.f10-watch=false`, **Watch** below), so the merge is never reported as news; `f10 watch on <id>` undoes that, and a reused branch keeps its watch.
  The agent is told the PR's state (merged by whom and when, or closed without a merge) before the diff, and the report says the branch is local only.
  `--plan` is refused: going on from a landed PR is a task of its own, started by its id.
  `/f10:finish --local` removes the worktree.
  A landed commit origin does not hold after the fetch (its base branch deleted since) fails the start, naming the sha
- every lookup of a task's branch (start, resume, forward, status, finish, `--after`) reads the `f10-task` link and the `f10-tasks` riders first and falls back to the name patterns (`<id>`, `<id>/...`, `<id>-...`, `<id>+...`), then, for local branches only, to the id past a prefix (`feat/<id>-...`), as `f10 task read` reads a branch; a task read with no id in a picked-up worktree finds its task through the same link.
  With no local branch, start also finds the one task branch on origin (`refs/remotes/origin/`) and creates the local branch tracking it rather than a second branch from main.
  It reads what the last fetch saw; for a branch pushed since, run `git fetch` or pass the PR link
- a task that already has a branch gets its worktree reused, or created when the branch has none, and `--base` is noted as ignored since the branch keeps its base - `--after` likewise for the base, while its dependency is recorded all the same; a workspace Herdr already shows is adopted rather than opened again, keeps its agent, and nothing is prompted twice.
  Where several workspaces show the checkout, the one with an agent is adopted, else the first, and each other one is named in a note with the command that closes it; none is closed.
  One with no agent in its root pane (a start that failed earlier) gets one started and prompted when that pane is an idle shell; a pane running anything else is left alone
- a fresh pane whose shell is still running its rc files refuses the agent as busy; start retries every 200ms for up to 5s before failing with Herdr's error, and prints a line to stderr at least every second while it waits
- `--flow` and `--local` refuse before creating anything when `project.md` declares no such flow, printing the list `f10 flow` prints, since ship never picks a flow unasked

**Order.**
The command line can order its entries itself, with three marks read left to right:

- `A,B` stacks B on A, and `A,B,C` is a chain: it means `A B@A C@B`.
  A start typed with a comma prints first what it stacked, such as `B is stacked on A (the comma); A B runs them side by side`, because the stack is made in the first seconds, while stopping it still costs nothing.
  The start neither asks nor changes what was typed, because a comma is also the deliberate way to stack.
  An entry of a chain may be a bundle, so `A1+A2,A3` stacks A3 on the branch that holds A1 and A2.
- `C@A` names A as C's base.
  It says two things a chain cannot.
  One is two entries on one base (`A,B C@A`), and the other is an entry with several bases (`C@A@B`).
- A space means no dependency, so `f10 start A1,A3 B1,B2 C1@A3@B2` is two independent chains and one entry after both.

An entry reads `<id>[-suffix][@<base>...][:profile]`.
The profile comes last because it is the entry's, never a base's, and `C:opus@A` is refused with the right spelling.
A base is a task id or a bundle, with no suffix and no profile.
A bundle's rider named as a base is waited for as the bundle, by its lead.
A url takes no order, so a `,` or an `@` and a task id typed around one is refused, and the refusal says to use the task's id.
No part of the notation needs quoting in bash or zsh, extendedglob included.

One base is a stack, the same as `--after` or a body's `After:` line.
The entry branches from the base's branch and opens at the base's first commit, or under `--plan` once the base's plan is saved.
Its PR targets the base's branch.
Several bases are a **join**, because a branch has one base.
A join waits until every base has merged, then branches from the default branch and records its bases as `branch.<name>.f10-join`.
Under `--plan` it opens once every base's plan is saved, and its plan prompt names each base with its plan's path.
A flow that does not end in finish refuses a join before anything is created, because nothing would merge its bases.
So does a base outside the list that is not finished, under `--plan` one with no saved plan.
A base that halts, or ends at its PR without merging, halts the join before it opens, while a base on an ask keeps it waiting.
A join started under `--plan` keeps those rules on a later run, because its branch exists before its bases merge.

A typed base wins over the body's `After:` line, and is never written to the tracker.
A task's bases are settled once, before anything is created, and the same answer decides what the batch waits for and what the branch records.
Once a task has started, its branch's record wins over a typed order and over the body, for a stack and a join alike.
A note names what it overruled.
So a branch never records both a stack and a join.
`--after` and `--base` are the exception: they restack the one task they name, so they win over its branch's record.
The order is kept in the batch's record until an entry starts, and on its branch after, so `f10 resume` brings a stopped batch back in the same order.
A parent cannot be ordered or named as a base, because its subtasks keep their own `After:` order: name the subtasks.
`--after` or `--base` beside an `@` on the same entry is refused, and so is an order on a range.
`--propose` and `--discuss` refuse the notation too, because a proposal and a discussion set the order themselves.

**Bundles.**
`f10 start ABC-1+ABC-2` ships several tasks as one branch, one worktree, one agent and one PR.
The first id is the **lead** and keeps everything keyed on a task (plan file, findings, verdicts, agent name, run state, ledger); the others are **riders**.
The branch is `ABC-1+ABC-2/<slug>`, the slug from the lead's title, and start records `branch.<name>.f10-task` (the lead) and `branch.<name>.f10-tasks` (the riders, space-separated) once it exists.
Every other command takes any member's id and acts on the bundle: `f10 finish ABC-2` finds the ABC-1 branch.
A bundle's plan is the lead's file when its header carries a `Bundle:` line.
Members planned one by one instead keep a plan file each.
Ship builds those plans in member order, and finish archives the plan of each rider it closes.
A bundle branch fetched from origin has no local record; start reads its riders from the branch name and records them.
Before anything is created, start refuses a parent among the members, a rider already on another branch (naming it), a branch that exists with other riders (riders are fixed at start) and a suffix.
The bundle's base is the one `After:` its members name outside it; a line naming another member is dropped, and two different bases are refused.
A batch takes a bundle as one entry; a task `After:` a rider waits for the whole bundle.
The members ship in one PR, and nothing orders the work inside it: `A+B` does not mean A then B.
A bundle's PR title names the riders after the lead id, up to two and then a count (`ABC-1 (+ABC-2, ABC-3, 2 more): <title>`), because GitHub cuts long commit subjects from the end.
`f10 pr create` and `f10 pr edit` add that tag to the drafted title, and replace one already there.
The board shows such a PR under its lead with the lead's title.
A batch's finish and the watcher ask no riders question, since a resume carries only the latest answer.
They follow the PR body instead.
A rider under `Closes #n` closes.
A rider under `Part of #n`, or not named at all, stays open.
The report names the riders left open.
A bundle merged without a PR has no body, so its riders stay open.

A recorded dependency is read back by the ship, pr and catchup steps, not by this binary.
Before implement, where a base is recorded on the branch, ship's catchup guard brings the base in by the method `f10 pr catchup` prints, unless `catchup: off`: `merge`, `rebase`, or `onto` for a base that was squash-merged or rebased, which replays only the branch's own commits. A recorded base whose branch has no code yet gets one question instead, wait or proceed on the plan's assumption, even under `catchup: off`; a driven run waits.
A conflict there stops ship, marks the branch for the base that conflicted (`f10-landed`, or `f10-base-moved` for a recorded base), and hands off to `/f10:catchup`, which settles it with both sides kept.
Ship also catches up with the base, or the default branch when none is recorded, before every `pr` entry and a change judge, unless `catchup: off`; once the branch is on origin these are merges, so the push never forces.
The pr step opens the PR or MR against the base branch, so it is stacked and the base's finish retargets it to the default branch; a base not yet on origin stops that step rather than pushing another task's branch.
`f10 finish` on the base task clears the record from every dependent, since the base's code is in the default branch from then on.
It also records the base commit each dependent was built on, so the dependent's catchup drops the base's pre-squash commits (`f10 pr catchup`, `method: onto`).

It runs inside a Herdr session only.
Outside one it stops before touching anything and points at https://herdr.dev.

After its report, start runs the [janitor](#janitor) when its last run is 6 hours old or more; its lines follow on stderr, prefixed `janitor:`, and a janitor failure is one warning line that never fails the start.

## Resume

`f10 resume [<task-id>] [--answer [<id>=]<text>]... [--every 30s] [--parallel <n>] [--flow <name>] [--foreground]` goes on with a stopped [batch](#batches).
Bare in a task's own worktree, it hands that task back instead ([below](#handing-a-task-back-from-its-own-worktree)).
A batch is the tasks one `f10 start` started, kept as a record.

- **Any task id of the batch names it**, a bundle's rider included, and a task typed with a suffix by its plain id too.
  The newest record holding the task decides.
  A live one is resumed, and one that `f10 stop` ended is refused as stopped for good, even when an older batch still holds the task.
- **With no task id**, the one stopped batch in the project resumes.
  When several are stopped, it resumes none and exits **1**.
  It prints one line per batch, `f10 resume <id>   batch <n>: <its tasks>`, where `<id>` is a task id that names that batch.
  When none is stopped, it says so, names `f10 status --follow` for the running ones, and exits non-zero.
- **It resumes wherever each task stopped**, the finish included.
  Each task's position is read from its own branch and run state, so a batch whose tasks all shipped has only its finishes left to run.
  That is why resume is a command of its own and no flag of `start`, which opens tasks.
- **A batch still running is followed**, as rerunning its `f10 start` line follows it.
- **A task halted in a batch still running goes back in play**, named by its id.
  The command writes the request into the batch's record and prints `batch <n> takes <id> back, with the tasks halted on it`.
  The batch reads it at its next tick, which the command wakes.
  The batch then runs the task again from where its branch and run state stand, as a resume of a stopped batch does.
  The tasks that halted or waited only because of it come back with it, each with a `resumed with its base <id>` line in the batch's log.
  The other tasks are not touched, and the task opens under `--parallel` like any other.
  A stop its run still reports halts it again, so settle the halt first.
  A task halted on its base is not resumed by its own id: the command names the base to resume and writes nothing.
  A task that is not halted is only followed.
  A request written as the batch ends is not lost, because the batch reads its record once more before it leaves.
  A daemon batch that already left starts again for it.
- **The flags** are the ones that change how a batch runs, never what it runs.
  `--answer` answers the batch's open asks, `--every` sets how often the tasks are polled, `--parallel` rewrites the cap, and `--foreground` runs the batch in this process.
  Any other flag is refused, because a resume runs the batch's own tasks, flow and agent profiles.
  So is a second task id.
- **A halted task that runs outside its batch** is still not finished by it.
  `f10 status`, `f10 status --batches`, the board and f10 web show such a task as running.
  They also say that its batch does not finish it, and name `f10 resume <id>`, which takes it back in.
  Another attempt at the task (`<id>-b`) keeps its own halt.
- **A ship that waited on a base finished since** goes on, at the entry it stopped at.
  A run that lost that entry goes on from where its branch stands.
  Until then `f10 status`, the board, f10 web and `f10 watch` say that the base is finished and name `f10 resume <id>`, in place of the wait.
- **A batch stopped for good** with `f10 stop` is never resumed: its `f10 start` line starts a new one.

The exit codes are a start's (**Batches**, point 7).
The daemon's API has the same call as `Resume`, and MCP as `resume`, so a client resumes by task id too.

### Handing a task back from its own worktree

A task can end up outside the daemon's hands: it was started with `--discuss` or `--local`, its batch halted or stopped, or its skills were run by hand.
`f10 resume` with no task id inside that task's linked worktree hands it back to the daemon.
A typed task id, the task's own included, resumes its batch as above, on that batch's flow.
`/f10:resume [<flow>]` runs it from the task's pane.

- **The task** is the branch's, or a discussion's one task.
- **The flow** is the project's default, or the one `--flow <name>` names.
  The branch's recorded flow (`branch.<name>.f10-flow`) is rewritten to match, so `f10 status` and later runs agree.
  The last skill an earlier batch saw done (`f10-drive`) is dropped, because it counted on that batch's flow.
- **The place** is read from the branch when ship is sent.
  The plan file counts as plan done.
  Ship resumes at the entry after the last one the branch proves.
  The evidence is a plan judge's or change judge's verdict, the task's own commits with a clean tree, an open PR with origin at the local head, or a review round.
  An entry with no evidence of its own, such as `cleanup`, counts as done once a later one is proven.
  A second `pr` proves nothing.
  So a saved plan with commits and no PR continues at `pr`, and a branch that proves every ship entry goes on to finish.
  The exception is a project that picks the flow by area with no `--flow` typed.
  There ship picks the flow itself, so the daemon has no entries to place it on, and ship starts from the top.
  A stopped or interrupted run left in the pane neither halts the task nor holds it as stalled, because handing the task back is the answer a halt would wait for.
- **The agent and the worktree** stay the same.
  The command marks the branch (`f10-handing`) and gives the batch to the daemon without following it.
  The daemon's first prompt waits for the turn that ran the command to end.
  A batch that leaves the task before that turn ends clears the mark.
  A discussion's worktree is handed over as a start typed there would be.
- **It decides from the batch records**, read in this process:
  - A running batch holds the task with its row open: one line says so, and nothing changes.
  - The task's row waits on an ask: one line says to answer it in the pane or with `/f10:inbox`, and nothing changes.
  - A stopped batch holds the task, no `--flow` was typed, and that batch runs the default flow: that batch resumes.
  - A running batch halted the task, no `--flow` was typed, and that batch runs the default flow: that batch takes the task back.
    The tasks halted on it come back too, and the batch prompts this pane once the turn ends.
  - A running batch halted the task because its base halted: one line names the base to resume, and nothing changes.
  - Anything else starts a batch of its own for the task.
    That includes a task a running batch halted when `--flow` was typed or that batch runs another flow, because a batch keeps one flow.
    One line then says that the tasks waiting on it in that batch stay halted.
- `--foreground` is refused, because the daemon must prompt the agent after this turn.
  `--flow` outside a task's own worktree is refused, because a stopped batch resumes on its own flow.

In the main checkout, a bare `f10 resume` still goes on with the project's one stopped batch.

## Finish

`f10 finish 42` is the inverse of start, in the order that keeps the local side honest.
It finds the task's branch the way start does (the branch linked by `f10-task` or `f10-tasks`, else the exact name, else the one `<id>` / `<id>-*` / `<id>+*` branch, else the one local branch carrying the id past a prefix, like `feat/<id>-slug`) and the checkout that has it checked out; without either it stops, since finish removes only a branch it can tie to the task.
Before an open PR merges, finish reads the checks on its head, as `f10 pr checks` does, and refuses with nothing changed unless they pass.
On GitHub the target branch's required checks count when it declares any, else all of them, because a branch with no protection would otherwise gate on nothing.
On GitLab the head pipeline decides, because GitLab marks no check as required.
Green, or no checks at all, merges.
The merge is pinned to the head that was read, so a push since then makes the host refuse.
Red refuses, naming each failed job with its log url.
Pending waits up to 20 minutes, reading the checks again every 15 seconds.
Past that, it refuses, saying the checks were still running.
A host that cannot answer the read refuses too.
`--ignore-checks` merges anyway.
`--yes` does not imply it, because `--yes` answers only whether finish may close the workspace it runs in.

**A description behind the head.** An open PR whose head holds commits newer than its title and body is not merged unasked, because a squash writes that body into history.
The PR's state block records the head the text was written for ([traces](traces.md)).
Finish fetches, then counts the branch's own commits past that head, so a merge of the base counts nothing.
`f10 finish` then asks what to do, as one of its choices (exit 9).
The options are to refresh the PR, or to pass `--ignore-text` and merge it as described.
`--yes` does not imply `--ignore-text` either.
A batch's finish never asks, since a flow that pushes after its last `pr` entry would halt every time: it merges, and the report says `merged with a description 2 commits behind`.
A count that cannot be read is a note on the report, never a refusal.
A PR with no state block, or a block from before the record existed, is merged as before.
A batch's finish does not wait itself.
Instead the batch holds the task as `waiting for CI` and tries again each poll, for up to 20 minutes per head.
On red it sends `/f10:ci` to the task's agent and shows the task as `triaging checks` (**Checks triage** below).
A batch that runs no `finish` holds a shipped PR the same way before it ends the task, so a head that turns red is triaged first.
The watcher finishes only merged PRs, so its finish never waits on checks.
Its own read of an open PR's checks is under **Watch** (**red**).

### Checks triage

A red head is triaged by the `ci` step, which `/f10:ci` runs on its own and ship runs before its next entry.
It reads the first failed job that was not cancelled (`f10 pr checks --log`) and runs verify locally.
It also reads how the same job last ended on the default branch (`f10 pr checks --triage`).
Red verify is the change's own failure, so it gets one fix round.
Green verify with the job green on the default branch is a flake, so the failed jobs are rerun once (`f10 pr checks --rerun`).
Green verify with the job red on the default branch is always a question, because the default branch needs its own fix.
The limits live on the branch as `branch.<branch>.f10-ci`, local and never pushed.
A fix round counts for the branch, because it pushes a new head, and a rerun counts for its head.
Any read that finds the head green clears the record.
`--record fix` and `--rerun` refuse an action already spent, so a second red ends in a question.
A batch sends the step to the agent when finish meets red, and halts the task when a triage leaves the same red head with nothing new recorded.

For a bundle, finish needs `--close`: the riders the PR delivers, comma-separated, `all` or `none`.
Without it, finish exits **7** before changing anything, naming the riders the PR body closes as the default, and the finish skill asks.
When another choice is open too, the riders come back with it as one question (exit **9**, step 1).
`--close` overrides the body.
Before an open PR merges, each rider left open has its closing keyword in the PR body turned into `Part of #n`.
Each rider chosen to close has its `Part of #n` turned back into `Closes #n`.
After a merge that already happened, each rider left open that the body closed is reopened instead, and each rider chosen to close that the body left open is closed.
A tracker that is not the host closes nothing on merge, so finish settles the riders with the lead (**The tracker**, step 2).

**The whole bundle.** Before the riders question, finish reads from the host the requests merged into the branch and adds their tasks to the bundle, so they close with it.
A task merged in after the PR's description was last written has no line there.
Its own request's `Closes #n` or `Part of #n` then says whether the bundle delivers it, and finish writes the missing `Closes #n` into the body before the merge.
Every member the merge closes gets a finish in the ledger, not the lead alone. A rider left open gets none.

**A sign-off owed.** Finish refuses to merge a PR, or to land a branch never pushed, while somebody still has to accept a task it delivers.
It exits **10** before changing anything and names each task with its person: `GH-1 waits for a sign-off: GH-2 (Ann)`.
`f10 bundle signoff GH-2 --given` records the acceptance, and `--ignore-signoffs` merges without it.
`--yes` does not imply it. A PR already merged has nothing to wait for, so its cleanup goes on.
A batch's finish holds the task instead, with no time limit, since nothing on the host ends this wait.
It reads the sign-offs again on every poll, and `f10 status` shows the task as `waiting for a sign-off: GH-2 (Ann)`.

**A task absorbed by another branch.** A task whose own PR merged into a branch that has not landed is not finished ([board.md](board.md#bundles)).
Its finish cleans up the worktree and the branch, archives the plan, and records the task in that branch's bundle where the branch is on this machine.
It leaves the tracker alone and writes no finish in the ledger, and its report says which task it now ships with.
The merge of that branch's PR finishes it. A PR merged into a branch that has already landed closes its task as before.
The notes also carry one line on the change's lore (`docs/lore.md`): its intent, decisions and lessons counted, each named when missing, so a change that reached finish without a ship run shows it left none.
Additions are counted too when the change has any.
That checkout is a worktree start created, or the main checkout itself for a task shipped from main with no worktree.
A finish that stopped halfway is finished by a rerun: a task with no branch whose plan is in the archive reports `already finished` and exits 0, and a branch whose worktree is gone but whose PR merged is cleaned up without one (dependents released, default branch pulled, plan archived, only the branch deleted, no workspace closed).
A branch with no worktree and no merged PR is still refused.
A plain finish refuses a task nobody started, because there is nothing to finish.
`--wont-do` closes such a task (**Won't do**, below).
A parent task delivered through its subtasks has no branch or plan of its own, so finish checks its subtasks instead.
Once every one is closed with no branch left, here or on origin, it closes the parent on the host's issues.
It names the subtasks in the report.
On any other tracker it only checks them, and the note says to close the parent there.
A subtask still open or still holding a branch is named in the refusal, and the parent stays open.
With `--wont-do` the same checks run, and the parent closes for the reason instead of as finished.
A finish of the subtask that leaves its parent with nothing open offers to close the parent too, so no separate finish of the parent is needed.
Before anything lands, finish reads the subtask's parent.
On GitHub it reads the issue's sub-issue link, and on a driver its optional `parent` verb.
A batch started from the parent uses that parent where the tracker names none, which is the case on GitLab and with a driver without the verb.
Any other finish there skips the check.
It then checks that every other subtask is closed with no branch left, as above, and that this finish leaves the subtask closed.
A merge whose body only says `Part of #n`, or a branch that adds nothing and never landed, leaves the subtask open, so nothing is offered.
While the riders question is open, every rider counts as finishing, so the parent question comes in the same round.
The question is a choice like the others (step 1).
`--close-parent` closes the parent after the landing, the way `f10 finish <parent>` would.
`--keep-parent` leaves it open.
With every subtask closed as won't do, nothing was delivered, so nothing is offered and a note says that the parent stays open.
A batch and the watcher have nobody to ask, so they close the parent themselves, after the landing.
They leave it open when something says that work is left, and the finish's notes name each reason:

- a subtask that is open, or closed with a branch left
- a branch or an open request of the parent's own
- a box in the parent's text that is not ticked
- a read of any of these that failed, or a tracker with no finished status to write

A box in a code block does not count, and neither does one that names only a closed subtask.
The batch's report repeats every reason but an open subtask, because such a parent is just not done.

A parent of a parent closes by the same rule, and so does the parent of a rider.
A person who closes a parent was not asked about the parent above it, so that one is named with its `f10 finish <parent>` and listed as left open.
A request that delivers only part of its task leaves the task open, so its parent is left alone.
A pull request the batch left open does the same.
Two finishes at once close the parent once.
Each takes a lock for the check.
A subtask that another finish recorded in the last ten minutes counts as closed, because the host closes it some seconds late and its branch goes last.
The batch's report and the [status line](statusline.md) name the parent as closed.
There is no setting for this.
The ledger's `parent_delivered` row holds what became of the parent.
`f10 board --state` lists one left open with every subtask closed, with `f10 finish <parent>` as its next move.
The [janitor](#janitor) closes it once nothing holds it any more.
A parent that could not be checked, such as when the host did not answer, is recorded for the janitor to try again.
`--keep-parent` records that a person kept the parent, because that person expects more subtasks.
The board then does not list it, and the janitor does not close it.
A parent read that fails is a note in the report, never a refusal.
Once a finish succeeds, it marks the task finished in the record of every stopped batch that lists it, so `f10 status --batches` is right without resuming the batch.
It takes each batch's own lease without waiting, so a running batch's record is left to that batch.
Only the attempt finish acted on is marked: the suffix typed, else the one its branch ends in, so finishing `<id>-b` leaves an `<id>` row as it was.
There finish merges as usual, brings the default branch up to the merge, switches main to it, deletes the local branch, and leaves main's workspace open; the report says the checkout was main's and was switched, not removed.

1. **Refusals, then one question, before anything changes.**
   Finish first reads everything it decides from, and changes nothing while it reads.
   That covers the branch's request and whether the branch was pushed, its own commits and the task's earlier landing.
   It also covers the tracker's state, lore, the PR's author and the riders its body closes.
   It then decides once.
   Every refusal comes back before any question, so a confirmed finish is never refused afterwards, and the checks are read last.
   The choices left are someone else's PR, the riders, closing the workspace finish runs in, and closing a parent whose last open subtask this is.
   They take `--merge` or `--local`, `--close`, `--yes`, and `--close-parent` or `--keep-parent`.
   One choice alone exits with its own code: **3** for someone else's PR, **7** for the riders, **9** for the workspace or the parent.
   A sign-off owed is a refusal and no choice, with a code of its own, **10**.
   Several exit **9** together, numbered, and `/f10:finish` asks them in one question and reruns with every answer.
   A task a batch holds (its lease, **Batches** below): `GH-12 is owned by batch 3 (pid 4242)`, with `f10 stop GH-12` named.
   Finish takes the same lease for its own run, so two finishes of one task never run at once; a batch's own finish runs under the lease the batch already holds.
   A dirty worktree, named file by file, with no `--force`: commit or discard first.
   A cwd inside the worktree being removed, or a `HERDR_WORKSPACE_ID` naming its workspace, is a question (exit **9**) unless `--yes` was passed.
   The message says the command would close its own workspace.
   It is asked once every refusal has passed, and only when a merge, a spike's close or a `--local` cleanup would follow.
   With the PR already merged and a Herdr workspace on the worktree, typing finish is the confirmation, and the workspace closes after the report.
   Finish finds that workspace by its path, or by the id `HERDR_WORKSPACE_ID` names.
   A `--wont-do` is its own confirmation in the same way.
   With the PR merged and no workspace, the message says it would remove the worktree and branch this shell is in, because nothing visible closes to warn the user.
   With the branch checked out in main, nothing closes, so this refusal does not apply.
   Outside Herdr, as start does.
2. **The merge.**
   `gh pr view <branch>` / `glab mr view <branch>` by the branch.
   Open: merged through `gh pr merge` / `glab mr merge`, never with `--admin`; when the host refuses (red CI, a required review, conflicts) its reason is the error and nothing has changed.
   Already merged: confirmed.
   A branch that holds commits made after the merged head, ones the default branch lacks, is refused before anything moves.
   The refusal names the first commit, so a follow-up is never deleted.
   Closed without a merge: a refusal.
   `f10 lore check` runs on the change the merge closes (`<id>`, or `<id>.<n>` for the task's `n`-th PR).
   It runs right before an open request merges, or before a branch never pushed lands (below).
   Under `lore_gate: warn`, the default, its reasons are a note under the report and the merge goes on.
   Under `block` they are the error, with nothing changed.
   A passing check needs the intent, a judge verdict of proceed and no open blocker or major finding, so a flow with no `judge` entry stays on `warn`.
   A request already merged, `--local` and a spike's close merge nothing and are not checked; a lore root this clone lacks reads as `no entries`, which `block` refuses too.
   A PR whose base is not the default branch is a refusal too: finish the task that base belongs to first, and its finish retargets this PR.
   **Someone else's PR.**
   An open PR whose author is not the signed-in host user (`gh api user`) is not merged unasked.
   With neither flag finish exits **3** having changed nothing, or **9** beside another choice.
   `/f10:finish` then asks whether to merge it or clean up locally.
   `--merge` merges it as above.
   `--local` cleans up here and leaves the PR open, for a review handed back: no merge, no remote branch deleted, no pull, no dependents released; the plan is archived and the worktree, local branch and workspace go as in step 8.
   It refuses first when the local branch has commits `origin/<branch>` lacks, since deleting the branch would lose them.
   A closed PR is cleaned up only with `--local`.
   **A branch never pushed.**
   No PR, no `origin/<branch>` and no upstream recorded for the branch: the branch merges into the local default branch instead, by the merge method below, built in memory (`git merge-tree`, `git commit-tree`) so no checkout is touched.
   The merge is built on the local default branch, or on `origin/<default>` when the local one only lags it, so origin's commits never fold into the merge; the two diverged is a refusal.
   A squash's subject is the task and its title, its body the branch's commit subjects and, with traces on, the `Task:` trailers; a merge writes a two-parent commit; a rebase lands only a fast-forward.
   On a host-issues tracker such as GitHub or GitLab, the squash or merge commit also carries a `Closes #<n>` line for the task and each rider `--close` names.
   It carries them whatever `traces` says, so the issue closes when the commit reaches origin's default branch and never before.
   The default branch then moves: `git merge --ff-only` when the main checkout is on it, else `git update-ref`.
   A checkout with no origin remote takes this path for every branch, since it has no host to read requests from and nothing to fetch.
   Its default branch is the first local one of `init.defaultBranch`, `main` and `master`, else the branch the main checkout has out.
   An undeclared merge method is squash, and no `Closes` line is written, since no host's issues are the tracker.
   Only the task's own commits land.
   They begin at the base tip `f10 start --after` recorded, else at the merge base with the recorded base branch.
   Without either, they begin past the branch's leading commits whose `Task:` trailer names another task, when the default branch already carries those commits.
   The default branch carries a commit when merging that commit changes nothing, or when a landing of the commit's task was committed after it.
   So a branch cut from a sibling's head before the sibling squash-merged lands only its own work, and the sibling's commits never land twice.
   Commits of the sibling's later PR, which never landed, stay in the range, so their code is never dropped.
   Such a branch lands only by squash, because a merge commit or a fast-forward would carry the sibling's commits into the history.
   Those methods refuse and name `/f10:catchup`.
   A branch whose recorded base has not landed is refused, as a PR stacked on another task's branch is: finish that task first.
   A conflict, or a rebase behind the default branch, is refused with nothing changed and `/f10:catchup` named.
   A branch whose own commits add nothing to the default branch lands nothing, in one of two ways.
   When a commit there names the task the way a landing does, the task landed before: finish reports `landed: <sha>`, that commit, and never the default branch's tip as a merge.
   A landing names the task in the commit's subject, its `Task:` trailer, its closing line or the merge's own subject.
   The branch's tip being in the default branch proves nothing, because a branch with no commits of its own is there too.
   Either way it merges nothing, asks no `--yes` from the task's own workspace, and runs no lore gate or rider question.
   Any other branch that adds nothing belongs to a task closed without code, such as one dropped after a discussion.
   Finish merges nothing for it and names no merge sha, because the default branch's tip is not the task's merge.
   It reports `nothing of <id> landed`, archives the plan and removes the worktree, branch and workspace.
   It needs no `--yes` from the task's own workspace, because nothing is left to confirm.
   The note to close the task on the tracker is dropped when the tracker states the task closed.
   A batch's finish refuses such a branch with nothing changed (`<branch> adds nothing to <default>`), because there it means the agent produced nothing, and the task halts for a person to finish by hand.
   Nothing is pushed, pulled or deleted on origin, and no PR closes the task, so the notes say who does.
   When the commit carries the closing lines, the task closes once the default branch reaches origin.
   An attempt at a task that landed before says the same when an unpushed commit there carries those lines.
   Otherwise the task stays open until it is closed on the tracker.
   That covers another tracker, one a driver reads, a rebase, and a branch that landed without the lines.
   A branch built on an earlier attempt's commits, after that attempt landed squashed, lands only by squash too.
   A merge commit or a fast-forward would land the old commits again, so either is refused.
   The refusal names the earlier landing and the `git rebase --onto <default> <own base> <branch>` that replays only the branch's own commits.
   A catchup would merge the old commits back in.
   **A task closed on the tracker.**
   The tracker may state the task closed while nothing of it landed.
   A branch never pushed that still holds its own commits is then refused: reopen the task to land them, or pass `--discard`.
   `--discard` removes the worktree, branch and workspace and lands nothing.
   Its note names the `git branch` that brings the commits back, and it is refused on any other branch.
   An open PR on a closed task is refused the same way, naming `--local`.
   A merged PR, or a task that landed before, is finished as usual, because a merge's closing line closes the issue too.
   A pushed branch with no PR is a refusal: open one, or delete origin's copy to merge here.
   So is a branch with an upstream origin lacks (a request the host merged may no longer be listed by branch), and `--local`, which merges nothing.
   **The tracker.**
   After every outcome that ends the task's work, finish closes on the tracker what nothing else closed.
   Those outcomes are a merge, a local landing, an earlier landing and a spike's close.
   On the host's issues finish closes a spike.
   It also closes the lead when the PR's body closes it but the PR merged into another branch that has landed, where the keyword does not fire.
   A PR merged into a branch that has not landed closes nothing: the task ships with that branch (**A task absorbed by another branch**, above).
   A local landing's closing line closes the task once the default branch reaches origin.
   A body with no closing keyword for the lead (`Part of #n`) delivers part of the task, so the issue stays open.
   An empty attempt of a task that landed before names the issue to close rather than closing it, because that landing may have been partial.
   Each close goes through the tracker's finished status (`docs/project-setup.md` → Task statuses).
   That is Done on GitHub issues with statuses, a plain close without them, and `tracker.status.finished`'s word on a driver.
   A driver tracker cannot say a PR delivered only part of the task, so a task shipped in several PRs gets the word at its first finish.
   Otherwise, and under `tracker.status: off`, one note names every member the tracker does not state closed.
   A PR left open, a discarded branch and a task that never landed close nothing.
   Such a task is only named, because an empty branch may be work redone elsewhere.
   **Won't do.**
   `--wont-do` closes a task abandoned without landing.
   It takes an optional reason first: `duplicate` or `superseded`, each followed by the other task's id, and with no reason it is a plain won't do.
   So `f10 finish --wont-do duplicate GH-12` closes the branch's task as GH-12's duplicate, and `f10 finish --wont-do GH-7` closes GH-7.
   - An open PR closes unmerged with a comment naming the reason (`Closed without merging: duplicate of #12.`), and its branch is deleted on origin.
   - A branch never pushed is discarded, and the note names the `git branch` that brings its commits back.
   - Every bundle member still open gets a comment with the reason, then the reason's status (`docs/project-setup.md` → Task statuses).
     On GitHub that is Not planned, on GitLab a plain close, and on a driver `tracker.status`'s word for the reason, else dropped's.
     A tracker with no word keeps the comment, and a note names what to close there.
   - The archived plan gets a `Closed: <reason>, not built (<date>)` line under its title, and the `task_finished` row carries the reason.
   - The worktree, branch and workspace go as for any finish, with no `--yes` from the task's own workspace, because the flag is the answer.
   - A task never started, with no branch here or on origin, closes the same way, and the report says that there was no branch to remove.
     Finish fetches origin and reads the open requests first, and refuses when it cannot, because work it did not see would be abandoned.
     When the task's plan is already archived, finish reports `already finished`, unless the tracker states the task open.
     A tracker that fails to close the task stops the finish before the plan is archived or the finish recorded, because the close is all there is to do.

   It refuses, with nothing changed:
   - a merged PR or a task that landed before, because nothing was abandoned;
   - a spike, which closes without a merge on a plain finish;
   - someone else's open PR, naming `--local`;
   - a branch other open PRs are based on, because retargeting them would carry the abandoned commits to the default branch;
   - a branch other local branches were started on (`--after`), for the same reason;
   - a task with no branch here that has one on origin, a bundle's included, naming the branch;
   - a task with no branch here that an open request delivers, whoever opened it, naming the request;
   - a task with no branch here whose subtasks are not all done;
   - a task with no branch and no plan here that the tracker already has closed;
   - `--merge`, `--local`, `--keep`, `--discard` and `--close`.

   The other task must be on the tracker, so a transient one is refused.
   `--drop`, which closed only an empty branch never pushed, is now a hidden alias of a plain `--wont-do`.
3. **The merge method** comes from `project.md → Hosting & PR` when it carries `merge method: squash` (or `merge`, `rebase`, in any case).
   Absent, the repo's settings decide: on GitHub the one method allowed, else squash with a note beneath the report saying the default was taken and how to declare one; on GitLab the project's squash option, since GitLab fixes the strategy per project.
4. **The remote branch is deleted** when origin still has it, through the host's API (glab's `--remove-source-branch` usually did it already).
   Its local copy, `refs/remotes/origin/<branch>`, goes too: left behind, it reads as a branch, and a start or a resume would reopen the finished task.
   Before the delete, every open PR or MR based on the branch is retargeted to the merged one's base (`gh pr edit <n> --base` / `glab mr update <iid> --target-branch`), a note each: a branch deleted through the API closes the PRs still based on it.
   A failed retarget stops finish with the branch left on origin, so the stacked PR stays open; a rerun finds the request merged and retries.
   A branch the merge already removed (glab's `--remove-source-branch`, GitHub's automatic delete) leaves nothing to retarget: the host did it.
5. **Main is pulled** with `--ff-only` when the main checkout is on the default branch, else the default branch is fetched into without touching the checkout, and a note says so.
   A main checkout on the task's branch has the default branch fetched into without a note, and stays on the task's branch until after the report, so a failure before then leaves a rerun the same checkout to find.
   Either way the merge commit must then be in the local default branch.
   Finishes that share a main checkout pull one at a time: a finish waits up to two minutes for another's pull.
   A pull or fetch that loses a ref's lock to another git retries for a few seconds, because the ref is busy only while that git runs.
   A stale remote-tracking ref in the way of a new one says the same words but is not retried, because only a prune clears it.
   A pull that still fails does not stop the finish, because the merge is already on origin.
   It becomes a note naming the cause and the command that settles it.
   A local default branch with commits origin lacks is settled by `git -C <main> switch <default> && git -C <main> rebase origin/<default>`, or by pushing them.
   A stale origin ref in the way is settled by `git -C <main> remote prune origin`.
   The other causes it names are a ref lock, a busy pull, or git's own error.
   Finish never rebases or resets the default branch.
   The deferred pull is recorded in `<storage root>/state/pending-pull`.
   A later finish retries it until the merge commit is in the default branch.
   So does each tick of a batch that ran a finish, and each pass of the watcher under `watch: finish`.
   A pending pull keeps the project watched until it lands.
6. **Dependents are released.**
   A branch another task started with `--after` on this one has `branch.<name>.f10-after` and `.f10-after-branch` in local config.
   Both are cleared, since the base is in the default branch now and the dependent's pr targets it from here.
   The dependent branched before that code existed, so it is marked `branch.<name>.f10-landed` with the base task's id.
   `/f10:catchup`, or its next ship unless `catchup: off`, brings the default branch in before anything else runs and clears the mark.
   A note names each dependent.
7. **The plan is archived**: `<storage root>/plans/<ID>.md` moves to `<storage root>/plans/archive/<ID>.md` (`<ID>.<N>.md` when taken), within main's `.f10/` or the out-of-tree root.
   No plan is a note.
   A plan that cannot be moved keeps the worktree and its branch, since a rerun finds the task by its branch.
   **The handoff is archived** the same way: `<storage root>/handoffs/<ID>.md` moves to `handoffs/archive/` with the plan's numbering, so the task's next PR writes its own.
   A merge reports the archived path as a `handoff` row.
   On a terminal, the `plan`, `handoff` and `spike` rows link their path to its `file://` url (OSC 8).
   `f10 start`'s `plan` row and the `wrote` row of `f10 init` link the same way.
   So do the `plan`, `handoff`, `judge` and `review` rows of `f10 status <id>`.
   A batch's copy of the report links when the batch writes to a terminal.
8. **The report**, then the worktree and its local branch are removed - through `wt remove` when worktrunk is on `PATH`, else `git worktree remove` and `git branch -D` - then the Herdr workspace closes (the agent goes with it).
   When the closing workspace is the one in focus, main's workspace is focused before the close so the user lands at home.
   A user looking at another workspace keeps their focus, because Herdr leaves it alone on a close.
   A finish from inside the worktree runs only with `--yes`, with the PR already merged, or with `--wont-do`.
   There the close ends the process, which is why it comes last.
   With the branch checked out in main, main is switched to the default branch (`git switch`) and only the local branch is deleted (`git branch -D`, worktrunk or not), and no workspace closes.
   A merge prints the handoff's body under the report.
   Finish reads the file before the merge, while the branch's tip still exists to compare its `head` with.
   A handoff written at an older commit gets a line saying it does not cover the later commits.
   A missing handoff gets a line naming what to check before deploying, and `/f10:handoff` for the next finish.
   Neither line refuses the finish.
   A PR left open and a spike's close ship nothing, so they archive the handoff without printing it.

Once the merge has landed, a failing step does not stop the ones after it.
Releasing dependents and archiving the plan, the reviews and the handoff each run, and finish then exits non-zero naming every step that failed.
A rerun finds the task by its branch.
So a failure in any of these steps keeps the worktree and branch, leaves the workspace open and leaves the records of stopped batches unmarked.
The error ends in `rerun f10 finish <id>`.
Each step finds its own work done on that rerun, so it completes the rest.
Archiving the plan and copying a spike report out matter twice over, because the worktree may hold the only copy.
Once the worktree and branch are removed, a rerun reads the task as finished.
So a failure after that ends in "settle what failed by hand" instead.
Such a failure is archiving a spike report kept outside the worktree, or focusing or closing a workspace.
A finish run inside its own workspace closes it with `--yes`, a merged PR or `--wont-do`.
It leaves that workspace open when a step failed, so the error stays on screen.

Before the merge lands, finish also measures the branch for `f10 stats`: lines added plus deleted against the base it forked from (its `--after` base branch, else `origin/<default>`, else the local default branch for a branch never pushed), lockfiles, generated code and snapshots left out, with the markdown share.
Measured after landing, a local merge would read zero.
The size goes to the ledger once the merge landed; a branch with nothing to measure records none.

**A spike.**
A task whose spike report (`<storage root>/spikes/<ID>.md`, or a legacy worktree's own `.f10/spikes/<ID>.md`) exists and whose branch has no PR, no copy on origin and no upstream is closed without a merge.
A plan without a `Kind: spike` line overrides the report: a report left from an earlier spike under the same id never closes a task planned again as something else.
Its worktree may hold the experiment uncommitted, so the dirty refusal of step 1 does not apply to it; in the main checkout, whose tree may hold anything, it still does: discard the experiment by the paths the report names first.
Nothing is merged, pulled or measured; dependents are released as in step 6; the plan is archived as in step 7 and the report beside it, as `plans/archive/<ID>.spike.md` (`<ID>.spike.<N>.md` when taken), which counts a spike planned with no plan file as finished too.
The report moves once the worktree is gone (a legacy worktree's own, before), so a rerun after a failed removal still closes the spike.
After the report the experiment is discarded (`git reset --hard`, `git clean -fd`, ignored files left), its paths listed in the notes, with a branch commit's recovery command when the branch had commits of its own; then the worktree, branch and workspace go as in step 8.
`--keep` keeps the experiment instead: in a linked worktree it is committed onto the branch (`--no-verify`) and the worktree is removed; on the main checkout, which is refused dirty, only the branch's own commits are kept. Either way the branch moves to `kept/<name>`, its name with the task ids taken out (in any case, dash or not), so no task lookup, the janitor or a batch finds it and the task reads as finished.
`--keep` on a task with no spike report, or with a PR, is a refusal.
A spike branch with a PR finishes the normal way, clean tree required, and its report is archived with the plan.
Nothing closes the task on the tracker: the notes say so.

Run twice, finish changes nothing it already did: the PR reads as merged, the plan is already archived, there is no workspace to close, and only what is left is removed.

Out of scope: closing the tracker issue (the PR body does that with "Closes #n"), a pushed branch whose PR was never opened, and worktrees f10 did not start.

## Janitor

`f10 janitor` clears the task branches that outlived their task: a PR merged in the host's UI or by `gh pr merge`, a worktree removed by `wt remove`.
`f10 finish` cleans up after itself; the janitor catches everything that went around it, without relying on a host setting such as GitHub's automatic head-branch deletion.
There is no schedule: `f10 start` after its report, `f10 finish` once its own cleanup is done and each watch pass under `watch: finish` (**Watch** below) run it when the last run is 6 hours old or more, `f10 janitor` runs it by hand, and `f10 janitor --dry-run` prints what it would remove and changes nothing.

It considers local branches and origin's (one `git ls-remote --heads origin`) tied to a task id by the rule finish reads a branch with: the `f10-task` link or recorded bundle, else the bundle the name spells, else the id it carries.
On origin that last rule counts only the shapes start creates (`<id>`, `<id>/<slug>`, `<id>-<suffix>`, `<id>+...`), so a colleague's `revert-<id>` is never read as a task branch.
A transient task's branch carries no id, so it is read through its link alone.
Other branches and the default branch are never touched, and neither is a branch any checkout holds, main's included; those are dropped before the host is asked anything.
For each remaining branch the host lists its requests (`gh pr list --head` / the GitLab MR API by source branch), and the branch goes only when all of these hold:

- no request for it is open, and the newest one is merged, or closed without a merge, an abandoned task;
- its tip, locally and on origin, is the request's head sha, or has nothing beyond it that the default branch lacks by patch (`git cherry`, which skips merge commits), so a tip that merged main in, a follow-up that landed another way, or a tip behind a head a colleague pushed is clean, while a commit made after the last push keeps the branch, with the line naming it.
  A head the clone never fetched is fetched by sha first;
- no open request is based on it (`gh pr list --base` / `glab mr list --target-branch`), since deleting a stacked PR's base closes it on the host;
- for a closed request, no local branch was started `--after` it.

A branch with no request, or any branch when the checkout has no host CLI, goes only as finish would merge it as never pushed: no copy on origin, no upstream recorded, and its changes already in the local default branch.
A host that fails to answer for a branch keeps it, with a line.

Removal, per branch: a merged request's dependents are released as finish releases them; origin's copy is deleted through the host's API with its local tracking ref, but only for a request the signed-in user opened (someone else's keeps its origin branch, with a line, and one only on origin is not touched); then the local branch (`git branch -D`).
Once every branch of a task is gone, a bundle's riders included, its plan moves from `plans/<id>.md` to `plans/archive/` with finish's numbering.
Its handoff moves to `handoffs/archive/` the same way, and its images are dropped.
A task with another branch left, such as a second attempt still in a worktree, keeps both, with a line; so does a plan written after the request merged or closed (for a branch never pushed, after its last commit), since the task was planned again.
A step failing keeps that branch, with a line, and the run goes on to the next.

The output is one line per removal and per branch kept for a reason worth knowing; a branch whose request is still open is kept without one.
`nothing to clear` when nothing was.
The janitor also archives an idle idea: an open transient task with no saved plan and no linked branch, whose file nobody touched for 30 days.
Its status reads `expired`, it leaves `task search` and the board, and it still reads by id.
After the branches it settles the parents a finish left open though every subtask was closed ([Finish](#finish)).
It closes each one that nothing holds any more, and names what holds the others.
A parent closed by hand since is only recorded, and one a person kept open with `--keep-parent` stays.
On a tracker with no finished status it leaves the parents alone, because nothing there says that one was closed.

The last run is the mtime of `state/janitor.stamp` in the shared storage root (main's `.f10/`, or the out-of-tree root).
The stamp moves before the run, so starts in quick succession run it once; `--dry-run` leaves it alone.
Finish runs it before any workspace closes, since closing its own workspace ends the process; its lines go to stderr, as start's do.
A batch opens and finishes its tasks without the start and finish commands, so it never runs the janitor.

## Forward

`f10 forward 42 "/f10:ship 42"` hands a command to the agent already working on a task.
The plan and ship skills run it first whenever their argument is a task id, because a task started with `f10 start` has its branch, its plan and its agent in a worktree of its own, and running the command anywhere else would run it on the wrong branch without the plan.

1. **The lookup.**
   The task's branch, found the way start and finish find it (the exact name, else the one `<id>` / `<id>-*` branch, else the one local branch carrying the id past a prefix); the worktree that has it checked out; the Herdr workspace showing that worktree; the agent under the name start gave it (below), or under `<id>` lowercased with the suffix alone, the name an agent started by an older f10 carries.
   A task started with a suffix is forwarded to with the same suffix.
2. **Three outcomes.**
   Exit 0: the command was submitted, and the report has three rows - `task`, `workspace`, `sent`.
   A note under them says where the text landed.
   It names the open ask the text answers.
   For an agent idle (or done) while its run says running, it names that run instead, since the text resumes its turn.
   The command returns at submission, since Herdr's prompt call does, and the outcome lands in that tab; nothing here waits or tails.
   Exit 3: the task is in this checkout (its branch is checked out here, or nowhere, or it has no branch) and the command runs locally; a one-line reason says which.
   Anything else is a failure.
   Outside Herdr, it fails with start's own refusal.
   It also fails when no workspace shows the worktree, or when Herdr refused the prompt.
   It fails for an agent idle while its run says running that has a dialog open, because a permission dialog there would take the text's Enter as its answer.
   The hooks' records decide first: a turn that ended takes the text with no look at the pane.
   So a menu opened in the pane after that turn, such as `/model`, which no hook reports, would take the text.
   A permission dialog or a question the hooks recorded is checked on screen, because one dismissed with Esc leaves its record open.
   The text is sent when the pane shows the input box again.
   An agent with no hook records, such as one started without the plugin, is checked on screen alone.
3. **The marker.**
   Text that begins with `/f10:` and does not already carry `--driven` gets it appended, so the agent knows from its first turn that it is driven ([driven mode](../modes/driven.md)).
   Plain text, an answer or a steering note, is sent as it is.
4. **Idle and not reporting.**
   When Herdr lists the workspace's agent as `idle` while a live run recorded against the worktree still says `running`, the agent is waiting on something f10 cannot see - a Claude Code permission dialog in its pane, a question asked outside driven mode.
   Forward names the agent, the workspace and the step, and sends nothing; a prompt submitted behind that dialog would wait with it.
   An idle agent on a `blocked` run is the driven state this verb exists for, and is sent to.

The answer path: `f10 status 42` reads the run the worktree's agent reports, its `ask` row included; `f10 inbox answer 42 1=proceed 2="keep ours"` writes the answers through the inbox, which sends them as that agent's next prompt and closes the ask for every session.
`/f10:status 42` does both in one go, with the question put to you in between.

Judge, demo, handoff and explain are never forwarded, because they can read another worktree's branch and write nothing in it.

Out of scope: more than one task or more than one command per call, tailing the remote agent's output, and answering Claude Code permission prompts.

## Status

`f10 status 116` on a parent prints a tree: a heading with a count per stage, then a row per child, closed ones included, in `f10 task children` order, on box-drawing lines down each `After:` chain:

```
FT-116  2 done · 1 halted · 1 reviewing
├─ ✓ FT-117     done       finish  󰘭 #128 merged
│            trailers + traces switch
├─ · FT-118     reviewing  review  󰓂 #129
│  │         PR state block
│  └─ ✓ FT-120  done       finish  󰘭 #131 merged
│               look-around + f10 board
└─ ✗ FT-121     halted     ship
             sidebar icons
       halt  agent gh-121-1a2b3c in workspace w3 is idle while its run says ship running: implement
```

A row is a glyph for the stage (`✓` done or shipped, `✗` halted, `?` asking, `·` anything else), the id, the stage, the current or last step, and the PR with its state when it is not open, an open or merged PR's number after a Nerd Font icon (`F10_STATUS_GLYPHS` replaces the icons on a terminal without the font).
A task's run block gains an `agent` row, the profile its branch records (`opus:high`), when that is not the kind's default; `--json` carries it as `agent`.
The title goes on the line beneath, cut to fit; the ask, the halt reason and what unblocks it (`next`) follow as labelled lines.
Each row reads the child's live run in its worktree, else the ledger's last record of it, which outlives the worktree `f10 finish` removes.
The PRs come from one host search for every row.
A row reads its PR on its own only when the search missed it, by its branch or by the url the ledger kept.
On a terminal the id and the PR are links (OSC 8).
`--plain` prints the same tree with no color and no links.
So every row carries its task url on a `url` line, and its PR's url on a `pr` line, under the title.
The gates go on a `gates` line after the `url` and `pr` lines.
Titles, halt and next lines are cut to `$COLUMNS`, else 100, but an ask or a url is never cut.
A parent and `launched here` print a tree whatever the count, and a child's files are one call away in `f10 status <child-id>`.
A skill relays it in a fenced block: relayed text shows an OSC 8 link's escape bytes, and a markdown table is reflowed at pane width.
It applies only to the tree; a run's block prints as without it.

| stage | when | color |
|---|---|---|
| `done` | finished (the issue closed; for a tracker that reports no state, finish ran or the plan archived) or the PR merged | green |
| `shipped` | the ship pipeline ended, the PR not merged yet | faint green |
| `asking` | a driven run stopped on a question; the `ask:` line under it holds the question | red |
| `halted` | a phase failed, partial or blocked, or its batch halted the task itself (an idle agent, a refused finish) after its run's last word; `halt:` and `next:` lines under it | red |
| `implementing` | ship running any step but the three below | yellow |
| `reviewing`, `resolving` | ship running review, resolve | orange |
| `judging`, `planning` | ship running judge; capture or plan under way | blue |
| `planned` | the plan is saved, ship not begun | faint blue |
| `daemon`, `agent` | its running batch has a step on record, taken by f10 or by the agent, with the step in words and its age, such as `testing before the push, 2m` ([below](#steps-the-daemon-takes)); it comes before every other stage but `asking` and a finish on record. A `slow:` line under it says what to look at | blue |
| `waiting` | a join its batch has not opened, its step naming the bases not merged yet (`for <id> and <id> to merge`), or under `--plan` the bases whose plan is not saved (`to save a plan`); or no run yet, its `After:` base is not done, and a running batch lists it (a bundle's riders included), so the batch holds it for that base; or the record of a running batch this session launched says it parked the task for its base's code or its push (step `on <id>`) or holds its finish until the base is through (step `to finish after <id>`) | faint |
| `not started` | nothing recorded; a task no batch lists keeps `after <id>` as its step while its base is not done | faint |

Color is off when stdout is not a terminal or `NO_COLOR` is set.

A task's run block opens with the ship report's facts block, so a shipped task's facts can be printed again after the conversation moves on.
So does the `run none for` block of a task whose checkout's agent is on something else:

```
task:          FT-414
title:         Show the shipment facts block in f10 status and relay it as yaml
url:         ↗ https://github.com/amberpixels/f10/issues/414
branch:        FT-414/show-the-shipment-facts-block-in-f10
pr:          ↗ https://github.com/amberpixels/f10/pull/416
commit:        1a2b3c4
plan:          /home/me/code/f10/.f10/plans/FT-414.md
judge plan:    /home/me/code/f10/.f10/verdicts/FT-414/1.md
review 1:      /home/me/code/f10/.f10/reviews/FT-414/1.md
```

A row with no value is left out.
Every row but one is read locally.
The title and the url come from the task refs f10 already read, so a run that lost its url gets it back from there, in `--json` too.
The head's short sha shows once the branch has a commit of its own.
The plan, the handoff and the demo report show when their files exist.
The demo row is the local page (`demo/<id>/report.html`), else the published url that `demo/<id>/report.url` holds.
The PR comes from the ledger's `pr_opened` event.
A project whose PR adapter runs a script around `gh` leaves no such event.
So for a task the ledger saw pushed, status asks the host for the PR by branch.
Each judge verdict and each review findings file gets a row of its own after `plan` and `handoff`.
A verdict's row is `judge <subject>` (task, plan or change), with the file's number added when a subject was judged twice.
A findings file's row is `review <round>`.
Verdicts from before the open series are an earlier PR's and stay out, as the judge gate drops them.
`--json` carries the same files as `verdicts`, each with `subject` and `path`, and `reviews`, each with `round` and `path`.
`--json` also carries the whole block as a `shipment` object.
It sits on each run entry, repeated per run as `agent` is, and on the no-run block.
Its keys are `task`, `title`, `url`, `branch`, `pr`, `pr_state`, `checks`, `commit`, `plan`, `handoff`, `demo`, `verdicts` and `reviews`.
Each is left out when empty, except `task`.
`pr_state` is there only when the host was asked.
`checks` holds an open PR's head checks, as `f10 pr checks --json` prints them, when the host answered.
The flat keys a reader written before the object relies on stay beside it.
A run entry keeps `verdicts` and `reviews`, and the no-run block keeps those plus `plan`, `pr` and `pr_state`.
A run entry's own `plan` key is the plan phase's status, not the plan file.
A listing of live runs, `--all` or one checkout's, gives each run a `shipment` with `task`, `title` and `url` alone.
They come from the refs f10 already read, never from the tracker, so a run whose task f10 never read has no `shipment` there.
The run's step rows go on under it as `label: value`, in the same value column, so the whole block reads as one table, and `--plain` prints the same block.
With a run under it, the plan file's row is `plan file`, because the run's `plan` row holds the plan phase.

A finished task, its branch gone, prints the same block, read from what `f10 finish` archived.
It shows the newest archived plan and handoff.
It then shows a `review <round>` row per findings file of the series its last PR closed (`reviews/archive/<id>.<n>/`).
It then shows a `judge` row per verdict written since the series before it closed, and the demo report.
`pr state` and the gates as step rows follow, and `--json` still prints its one `done` row.

The `pr state` row shows whenever the host was asked about the branch's PR, a live run included.
It holds the PR number and its state.
For an open PR it adds its head's checks as `f10 pr checks` reads them, such as `#128 open · checks red (lint)`.
Before them it says when the description is behind the head, such as `#128 open · description 2 commits behind, edited by hand · checks green`.
It reads this clone only, so a head it has not fetched reads `head moved`.
The failed jobs are named in parentheses, or the running ones while the checks are pending, and `--json` carries the whole read as `checks` on the shipment.
The host reads stop half a second short of a caller's deadline, such as the status hook's.
So a slow host leaves the row without its checks, or leaves the row out, and the rest of the block still prints.

`f10 status <id>` lists the task's **gates** under the `ship` row, while the run is going and after it finished.
The block of a task with no branch left prints them as step rows under `pr state`:

```
ship:           running: review:local
  implement:    done
  cleanup:      done
  pr:           done
  review:       local: round 1 running (in ship) · remote: upcoming
  judge:        change: upcoming
  pr:           upcoming
```

- **The flow** is ship's entries as `f10 flow next --start` recorded them.
  Without those, it is the entries after `plan` of the flow the branch records (`branch.<name>.f10-flow`).
  Without that, it is the flow of the newest batch holding the task that is neither cancelled nor done.
  A stopped batch's record counts only while the task has no branch.
  Else the flow is `default`.
  It is followed by `finish` when the branch carries the finish record a batch writes (`branch.<name>.f10-finish`, below).
  The flow is read at the pace the branch records (`branch.<name>.f10-pace`), else the pace of the batch holding the task, else the default.
  An entry that pace skips is no row.
  A `judge` before `implement` is the **plan** judge, any later one the **change** judge, and `plan` and `resolve` are no rows of their own.
- **A plain step** is `done` before the step ship is on.
  The step ship is on takes the run's status, such as `running` or `blocked`.
  The rest are `upcoming`: in this run's flow, not reached, and nothing running or waiting.
  Once ship is done, a step it never entered is `skipped`.
  A driven ship parked on its base (`f10 state wait`) reads `waiting on <id>` at that step, and the parent's row `waiting` with step `on <id>`.
- **Review** has a local and a remote review.
  Each reads `upcoming`, `running`, `open`, `settled` or `unknown`.
  `running` shows its round, and `in ship`, `driven` or `manual`.
  It reads `resolve running` while a resolve settles it.
  In `review:local+ci` it reads `round N in, waiting for the other review` once its own findings landed.
  `open` reads `N open of M found`, or `open (not handled)` on the host.
  `settled` reads `3 found (2 fixed, 1 skipped)` or `clean`.
  A review, resolve or judge started outside ship counts from its `run_started` on the task's branch or checkout.
  It counts until its outcome lands, its session stops or starts another skill, or the state TTL passes.
  `ci` in its arguments makes it the remote review's.
  Inside ship, that review reads `resolve running` once a round lands after ship entered the review.
  The remote review is in the flow when an entry names it, or when Review declares a reviewer and the flow opens a PR.
  An entry names it as `review:ci`, or as both in one `review:local+ci`, which shows both on the one review row.
  A `ci?` entry names it only where it would run.
  Its host is asked under a 5 second timeout.
  Past that it reads `unknown (timed out)` and the rest still prints.
- **Finish**, on a branch a batch finishes, reads `upcoming` until ship is done, then `queued (batch)`.
  It reads `running (batch): <action>` while the batch's finish works, such as `merging #204`, `pulling main` or `removing worktree`, and then `done`.
  A finish held for its base reads `queued (batch): waiting for <id>`.
  A finish whose pull was deferred is `done` and the task `finished`, with the note under it in the batch's report.
  A batch that ran a finish retries the pull each tick and prints a cause once.
  The batch records this on the branch as `branch.<name>.f10-finish`: `queued` or `running: <action>`.
  The record's presence is what puts the finish row there, so a batch that stops short of finish sets it back to `queued` rather than removing it.
  Whether the batch still runs is read from the task's lease (**Batches**, below), never from the record.
  Without the lease only the record's presence counts, so a halted or killed batch leaves the row `upcoming`.
  A parent's row puts the same text in its step column while the task is `shipped`, and `f10 board --state`, once the task's ship run is done, names it as the next move (`batch: merging #204`, `its batch finishes it`) in place of `f10 finish`.
- **Judge** reads `upcoming`, `running`, or its outcome and reason.
  After the outcome, in parentheses, comes what the ship run did with it, read from the verdict file's `decision:` line.
  Examples are `proceed with changes (2 built) - <reason>`, `(folded into plan)`, `(refactor built)`, `(blocked)` and `(waiting on an answer)`.
  `continue`, or a file with no `decision:` line, adds nothing.
  `--json` carries the `decision` and the `changes` count.
  A judge, or a local or CI review, that the flow does not declare shows once one ran.
  Otherwise its row reads `not in this flow`.
  The **task** judge is the one a task older than `stale_after` gets before it is planned, and any verdict whose subject is the task.
  It is in no flow, and shows nowhere until it runs.
  It leads the gates once it has run, or while the plan phase is on it (`running`, `blocked`).
- **Outcomes** come from lore (`docs/lore.md`), when lore is at least as new as the files and holds the latest round's findings.
  Lore gives findings by `source` and verdicts by `judged`.
  Otherwise the files answer, as after a missed lore write or for a run from before lore.
  Each `reviews/<id>/<round>.md` is counted by its verdict lines: `fix`, `skip`, and open for one still waiting.
  Each block counts for the review its `source:` names, else for the header's.
  The header's is remote when `reviewer:` names only a remote identity, so a file naming both (`local, claude[bot]`) counts once for each review.
  The newest `verdicts/<id>/<n>.md` gives the judge's outcome.
  It counts as the task or plan judge's when its `subject:` is the task or a plan.
  A task with a branch reads its open series only: lore's `<id>.<n>` change, and the verdict files written since its previous PR's series closed.
  A task with no branch left reads the newest change lore holds.

A parent's rows carry the same gates as one column after the step (a `gates` line under `--plain`), such as `󰚔 L 3/4 · R open · 󰊛 J proceed`.
`L` and `R` are the local and CI reviews, each as fixed of found, `N open`, `clean` or `ok`.
`TJ`, `PJ` and `J` are the task, plan and change judges.
`-` is a review the flow does not run, `…` is running, and `?` is unknown.
A review or judge the flow leaves out is left out of the column.
The icons are Nerd Font `md-*` glyphs, the only range Claude Code's output keeps one cell wide.
`󰚔` goes before the reviews and `󰊛` before each judge.
In the PR column, `󰓂` goes before an open PR and `󰘭` before a merged one.
An open PR whose description is behind its head reads `description 2 commits behind` beside its number.
The board marks its row the same way, and names the refresh as the row's next move once commits were counted.
An open PR whose head is red reads `checks red` beside its number, from the rollup state the request search already returns, so the column costs no extra host call.
That rollup counts every check, while finish counts only the required ones where the target branch declares any, so finish may still merge a PR the column marks.
`F10_STATUS_GLYPHS` replaces all four, in that order (open PR, merged PR, review, judge), for a terminal without the font: `F10_STATUS_GLYPHS='PR MR rv jd'`.
`--json` holds them in a `gates` array, on a run and on a row.
`--json` prints the rows as an array.
Each row has `id`, `title`, `url`, `depth`, `after`, `stage`, `step`, `pr` and `pr_state`, and `checks`, `note`, `next` and `ask` where set.
`checks` is an open PR's head rollup: `green`, `red` or `pending`.

A task with no children reports as before: its live run, else its plan and PR.
A task with no branch left (`f10 finish` removed it) prints its facts block (**Status**, above) once it finished.
It counts as finished when the ledger, the tracker or the plan archive says so.
Then `--json` prints a one-row array.
Otherwise it fails as before, with `no run to read`.
A task whose checkout has its branch is read from there first, so only a task with no run to read asks the host for children.

## Batches

A batch is the tasks one `f10 start` started, kept as a record so it can be stopped and resumed.
Every `f10 start` that runs the flow starts one: `f10 start 42 43` runs both tasks from the main session.
A task with one base waits for that base to have code, and a join, a task with several bases, waits for every one of them to merge.
Every task released that way runs at once.
The batch's process exits when every task is through, one needs a human, or nothing else can move.
That process is this binary rather than a Claude session: ordering, prompting and polling are deterministic, and a session polling an agent pays a round trip and a slice of context per check.
It runs in the per-user [daemon](#daemon), not in the process that typed the command.
Typed in an agent pane, one with `HERDR_PANE_ID`, the command returns once the daemon has numbered the batch.
It ends with a line saying where the batch reports: the status line, or that pane under `reports: pane` ([Delivery](#delivery)).
A batch that refuses before it has a number prints why and exits with its code, as a followed one would.
From a plain terminal, or with `--follow`, the typed command prints the batch's log as it grows and exits with the batch's exit code.
Closing or clearing the session that ran it still leaves the batch running.
`--follow` is the client's alone, and the record never holds it.
Right after `batch <n>`, a batch in the daemon prints that the shell printing it only follows the batch.
The same line says that stopping that shell or restarting the session leaves the batch running.
Ctrl+C stops only the printing, naming `f10 status --follow` to follow it again.
Rerunning the same command follows the batch already running instead of starting a second one.
`--foreground` runs the batch in this process, as the daemon itself runs each batch; it is for tests and debugging, and on a platform without unix sockets it is how every batch runs.
A start sent while the daemon hands its batches over to a newer f10 is queued, and that release's daemon starts it ([daemon](#daemon), **A newer client**).
Such a start prints `handing over from f10 <old>: the batch starts on <new> in a few seconds`.
`--after-refresh` is accepted and ignored, so a command line written for the older behavior still parses.
The record never holds it.
f10 refuses a start in a repo whose project.md names another edition (`edition: acme`), before anything opens ([editions](editions.md#a-repos-edition)).
The start exits **3** and names that edition's `/acme:start`.
`--any-edition` goes on anyway, because every edition shares the repo's `.f10/` files.
The record never holds it either, and `--propose` and the daemon's own `--foreground` child are never refused.

A user never needs a batch's number, because any of its task ids names it, a bundle's rider included: `f10 stop <task-id>`, `f10 resume <task-id>` and `f10 daemon logs <task-id>`.
The words around a batch (entry, bundle, base, stack, chain, level, proposal) are defined in [concepts](concepts.md#start-vocabulary).

**The record.**
Every batch writes its record under the storage root and prints `batch <n>` first.
The record's path is `<storage root>/state/batches/<n>.yaml`.
The record holds the command line without `--answer`, `--every`, `--parallel`, `--resume` and `--foreground`.
It holds the tasks with their `:profile`, the flow, the run-wide profile and the cap (`parallel`).
It holds the answers given and not yet taken, and each answer taken with its task, skill, text and time.
Per task, it holds the skill in flight and its outcome: its report row and exit code.
Rerunning the same command line picks up the newest record started with it that is neither cancelled nor done (every task through with code 0).
[`f10 resume <task-id>`](#resume) picks up the newest such record holding that task, and takes only `--answer`, `--every`, `--parallel` and `--foreground`.
A rerun and a resume keep the record's cap, unless they pass `--parallel`, which rewrites it.
A batch still running reads the new cap at its next poll.
An answer kept in the record, because the batch stopped before an agent took it, is given again on the resume, unless the resume gives that task another.
The branch's `f10-drive` and `f10-flow` keys stay what position and flow are read from (`f10-drive` is a stored name, so it keeps its spelling).
The record keeps what a branch cannot.

**The lease.**
Before anything opens, the batch takes an exclusive, non-blocking `flock` on `<storage root>/state/batches/locks/<id>.lock` for every task not already finished, its pid and batch number written into it, and one for itself (`drive-<n>.lock`, another stored name).
The key is the task's lead id, so two attempts at one task share it.
A task whose lease another process holds ends at once with the row `owned by batch 3 (pid 4242)` (or `owned by f10 finish (pid …)`, `owned by the f10 watcher (pid …)`), and its dependents halt with it.
A task's lease is released when the task ends, so a halted task can be finished by hand while the batch runs on; the kernel releases every lease when the batch's process ends, however it ends.
A second process on a record whose batch still runs is refused, naming `f10 stop <task-id>`.
Readers (`f10 status`, `f10 board`) probe the lease with a shared lock for an instant; the batch retries a held lease for about 200ms to absorb that.
On a platform without `flock` nothing is exclusive.
Lock files are never deleted.

**List and stop.**
`f10 status --batches` prints the newest 20 batches (`--all` for every one, `--json` for the records), each with its number, its time, `running (pid …)`, `stopped`, `done` or `cancelled`, its command line, and a row per task: its outcome, else `queued`, `running <skill>` or `<skill> stuck: <why>` while its batch runs, else `stopped at <skill>` or `not reached`.
A halted task whose run went on after the halt reads `running outside the batch`, with the `f10 resume <id>` that takes it back in.
A halt recorded before batches kept its time stays as it is.
A join not opened yet reads `waiting for A and B to merge`, or under `--plan`, `waiting for A to save a plan`.
A running batch that no client follows reads `running (pid …), not followed: f10 status --follow follows it`.
A client is a start, a resume, `f10 status --follow` or `f10 daemon logs -f`.
Each client marks the run log it tails with a `flock` on `<log>.follow-<pid>`, and removes that file when it stops following.
The kernel drops the lock of a client that is killed, so a killed client never reads as following.
`--json` prints a row per batch with its `number`, `args`, `state`, `started`, `tasks` and `followed`.
`tasks` holds the batch's tasks as typed, and any of them names the batch to `f10 stop`, `f10 resume` and `f10 daemon logs`, so a reader needs no number.

**Follow.**
`f10 status --follow` follows every batch running in the project when it starts, with no task ids, until the last one exits.
It is how a session gets its batches' reports back after the shells that started them stopped, such as after a restart.
It waits through asks and upgrades as a start's follower does, and never resumes a batch itself.
With one batch, it prints exactly what that batch's start prints.
With several, each progress line starts with `batch <n>`.
Each batch's report is its facts block, notes and `<id> handoff:` lines.
It is printed once, whole, under a `batch <n> exited <code>` line.
The report comes from `<log>.report`, a file the batch writes beside its run log before it writes the report into the log.
That file holds the log offset where the report starts, so the follower leaves the report out of the streamed progress.
It exits with the highest code any batch exited with.
`no batch running in this project` exits 0, and Ctrl+C stops only the following.
It takes no task id, `--batches`, `--next`, `--json`, `--plain` or `--all`.
A batch that is not running, a cancelled one included, has each row not yet finished checked against its task.
The check is the rule a running batch and `f10 status` use.
A task with no branch here or on origin reads `finished` when its issue is closed, even with a plan left live.
For a tracker that reports no state, a live plan keeps it pending and an archived plan finishes it, because an open issue may ship another PR.
A finish the ledger recorded counts the same way, so `f10 status` never calls a task done while `f10 start` would open its next PR.
The tracker is asked only when no branch decides.
On a tracker with no state, a base that a start or a batch builds on is also finished by a merged request of it.
The request must have merged after the base's live plan was written.
That check costs a host query, so the rows above do not run it.
Finish's own `already finished` is narrower, because it asks whether finish got as far as archiving the plan.
The corrected row is saved when the batch's lease is free, and only shown when another process holds it.
A row only ever moves to finished, because only a resume knows a batch's next step for a halt settled halfway.
`f10 stop <task-id>` stops the batch holding that task: the running one that holds its lease, else the newest stopped one whose record lists it.
It marks the record cancelled and names every task it stops.
A running batch stops at its next poll, after any finish it is in the middle of.
It ends every task still going with the row `cancelled` and exits **5**.
Nothing more is prompted, and worktrees, branches and agents stay as they are.
A cancelled record is never picked up again: the same command line starts a new one.

1. **The arguments.**
   Task ids first, or a range `42 -- 47` (every id between, inclusive, at most 50).
   The flow is `default`, or the one `--flow <name>` or `--local` names; an undeclared name fails with the `f10 flow` list.
   It gives the skills the batch prompts, which are never typed and never stored.
   They are `plan` when the flow leads with it, then `ship`, which runs every other entry.
   Then comes `finish`, when the flow ends in a `finish` entry that neither the run's pace nor the project's ceiling turns off.
   A task whose ship ended as a spike (its spike report written) is closed right after ship, whatever the flow says, since the close merges nothing.
   Its branch gains the finish record, and a dependent then starts on the default branch.
   `--flow`, `--local`, `--agent`, `--model`, `--parallel`, `--answer`, `--every` and `--foreground` go anywhere.
   The command parses its own arguments, so the range's `--` survives.
   `--agent` starts every agent on that profile, read as start reads it, and `--model` is its model-only form; `<id>:<profile>` starts one task's agent on its own, which wins (`42:sonnet:low 43 --agent opus`).
   The profile starts at the first colon with no slash after it, so a url keeps its own and `42:claude:opus:high` reads whole.
   A range takes the run-wide `--agent` only.
   Each profile is resolved once over the agents map, and any correction or `!!!` fallback is printed before the first task opens.
   The open line names a task's profile when it is not the kind's default, and a rerun keeps the one its branch records unless a flag names another.
2. **Validation, before anything is created or prompted.**
   Outside Herdr it refuses as start does.
   Every task is looked up on the tracker.
   In a range, a pull request (GitHub numbers both alike) or an unknown number is skipped with a note; listed by hand, either is an error.
   A task with no branch whose issue is closed, or whose plan sits in main's `plans/archive/` on a tracker with no state, is finished and skipped.
   An open issue is never finished, so a task that ships in several PRs starts its next one.
   A listed parent with no branch is replaced by its subtasks (the parent bullet under **Start**).
   A bundle member with unfinished subtasks is refused, since one branch would ship the whole umbrella.
   `--after` and `--base` set one task's base, so a list, a range or a parent that expands to several tasks refuses them.
3. **The graph.**
   Each task except a join has at most one base.
   It is the `branch.<name>.f10-after` its branch recorded once started, else the base typed on the command line, else the `After:` line in its body.
   A join's bases are its branch's `f10-join`, else the typed ones, and it is ordered after all of them ([Order](#start)).
   Where the two disagree, the branch wins, with a note.
   The map is rebuilt on every run, and nothing about it is stored.
   A base outside the list is stacked on when it has a branch, and is refused when it has none and is not finished.
   Tasks that wait on each other in a circle are refused too, both before anything is created.
   A task stacked on a base outside the list ends at its PR with a note, because finish refuses a PR stacked on an unmerged branch and only a listed base parks it until that base lands.
   Within the list the graph sets the order: a base runs first wherever it is listed, and among tasks ready at once the one listed first goes first.
4. **Per task.**
   A task starts once its base releases it.
   That happens when the base's branch has a commit of its own, or when the base is through: finished, or every one of its skills run.
   Its own commits are what its branch has beyond the default branch, `origin/<default>`, its own base's branch, and the commit it was created at (its oldest reflog entry), merges left out, so a lagging local default branch, a squash-merged grandparent or a catchup merge never releases it early.
   `f10 pr catchup` prints the same answer as its `code:` line, so ship's guard and the batch agree.
   Implement never commits, so a first commit means a commit or pr step ran with verify green; the batch reads it from local refs on each poll, so a branch never pushed counts.
   A `--plan` run never commits, so there an opened base releases its dependents once its plan is saved, even if it halted after saving it.
   A dependent's own `finish` still waits until its base is through, so a dependent never merges before its base; while it waits its row reads `waiting for <id>`.
   Every task that is ready starts in the same pass, up to the cap.
   `--parallel <n>` caps the tasks running a skill at once, by default half the CPU cores, from 2 to 8.
   A task keeps its slot from one of its skills to the next.
   It frees the slot once it asks, waits for its base's first commit, or waits at finish for its base.
   Open agents are capped too, at twice the cap, because an idle session still holds its memory.
   The agent limit counts the tasks under way and the tasks asking, including agents an earlier run of the batch left open.
   A done or halted task's agent does not count, because the batch is finished with it.
   Counting it would also stall a batch that runs no `finish`, whose done tasks keep their agents open, so no task past the limit would ever start.
   A task past either limit shows as `queued` in the report, `f10 status --batches` and `f10 status`, and starts in the batch's order as slots free.
   A task whose agent an earlier run left open goes first, because it adds no session.
   A turn already running when the batch reaches the task is tracked and counted even past the cap, because the batch cannot stop it.
   The worktree, workspace and agent are opened as `f10 start` opens them, with the body's `After:` as the base: a base still on its branch stacks the new one on it, and a finished base leaves it on the default branch.
   A plan the main checkout saved for the task is read in place under start's rules.
   A checkout Herdr already shows, as an earlier `f10 start` leaves it, is adopted: its workspace, its agent, or a new agent in its idle shell.
   Run state recorded before the batch started that new agent was written by one that is gone, and halts nothing.
   From then on the task's workspace is the one opened, by id, whatever else shows the same checkout.
   Nothing is prompted at open.
   The skills run from the task's position.
   The position is the last skill the batch saw finish, recorded on the branch as `branch.<name>.f10-drive` in local git config.
   Else it is what the task's run state proves, such as plan done or ship done.
   Ship counts as done only when a ship turn wrote the run (its `skill` is `ship`) and the branch carries what the flow delivers.
   That is commits of the branch's own past its base, not counting merges and `Step: catchup` commits, and an open PR when the flow has `pr`.
   A spike's report counts in place of both.
   Anything less sends ship.
   A plan the worktree reads when the batch starts its agent counts as plan done, so the task goes straight to ship rather than planning again.
   A task whose branch already records a flow (`branch.<name>.f10-flow`) keeps it, with a note when the run named another; a recorded flow `project.md` no longer declares gives way to the run's.
   `finish` runs in the batch, exactly as `f10 finish` would from the main checkout.
   It records what it is doing on the branch as `branch.<name>.f10-finish` for `f10 status` (above).
   On any other end, an interrupt included, the batch sets it back to `queued`.
   A PR someone else opened is the batch's own ask at finish, `[local | merge]`, answered with `--answer` like any other.
   Finish takes a keyed answer only for that question.
   An answer to the agent's own question goes to the agent as its `ci` turn, and finish runs again once the triage reports.
   The agent's own question is one its run carries as an ask, as a ci triage's does.
   Each finished task's handoff, the body finish printed under its report, repeats beneath the batch's report as `<id> handoff:` with the body indented.
   So the session that started the batch relays every merged task's list at once.
   Every other skill is prompted to the agent, marked `--driven`, which takes every gap on its default and reuses a saved plan.
   A dependent task's plan and ship name the base task and its plan.
   Ship names its flow unless it is `default`.
   With `finish` among the skills, ship's prompt ends with `f10 finishes it after ship and removes this worktree`.
   So the agent's report ends with that next step.
5. **Catchup when the base or the target moves, after finish, and before it.**
   On each poll, a running dependent whose branch lacks its base branch's head, read while the base agent is not working, is marked `branch.<name>.f10-base-moved` with that head; a dependent mid-catchup is not marked.
   A mark the base branch no longer holds, because the base was replayed after it was set, is moved to the base's new head before the catchup goes out.
   Before a task's next skill, when its branch is on origin, the batch fetches once and marks the branch if its pull request's target moved past it, so an open PR never sits behind.
   The mark is `f10-landed` with the default branch's name when the PR targets it, `f10-base-moved` with the base's head for a base branch no task in the batch owns.
   A branch already marked, one its target is already in, or one never pushed is left alone, and a fetch that fails skips the poll.
   The catchup follows `catchup:`, or `catchup_stacked:` for a base branch.
   Once it ends clean the batch pushes a branch origin has, plain after a merge and `--force-with-lease` against origin's tip when it sent the catchup after a rebase or an `onto`, so the PR carries the integration before the next skill runs; a rejected push halts the task with the branch caught up locally.
   A branch origin moved on while the catchup ran is not pushed: the task halts, saying to bring `origin/<branch>` in and run `/f10:catchup` there, since the rebased branch lacks what was pushed meanwhile.
   The batch saves what it read when the catchup went out in its record, so a resumed batch leases the push the same way.
   With nothing saved, a rewritten branch is never force-pushed, and the task halts instead.
   A catchup that brought in commits origin does not hold yet, a base merged from its local branch, is not pushed: the next `pr` entry or finish pushes it, so another task's unpushed work never rides into this PR.
   `finish` marks each branch that depended on the finished task `f10-landed`.
   Before a marked task's next skill, the batch catches the branch up itself, never interrupting a turn.
   It fetches, merges or rebases by the method `f10 pr catchup` prints.
   Then it runs verify, clears the marks and pushes as above, with no agent turn.
   It runs verify when the frontmatter declares a `verify` list, when verify is detected, or when the Verify heading is backticked commands joined by ` / `, as `f10 init` writes it.
   With a heading in any other prose, the batch still integrates, and verify becomes the agent's turn.
   The batch prompts `/f10:catchup --driven` and says the base came in cleanly.
   It asks the agent to run verify, fix a red by the branch's intent, and clear the marks once verify is green.
   The batch says once why the agent verifies.
   It reads the cleared marks as verify green.
   A PR whose base on the host is not the base the task was started on (retargeted by hand) is never caught up.
   The task halts naming the PR and its base.
   A PR whose base cannot be read on a poll, because the host did not answer, is not marked on that poll.
   A conflict leaves the merge or rebase in progress and prompts `/f10:catchup --driven` naming the base and the conflicted files.
   A red verify after a clean integration prompts it naming the failing command and a log of its output.
   After that turn git decides whether the catchup settled.
   It settled when no merge or rebase is in progress and no conflict marker is in a path the branch changes.
   The branch must also hold its base, and verify must be green when the batch runs it again.
   Anything left is a failed attempt, so the next prompt names what is left, such as a rebase still at commit 2 of 3.
   Before a task's own `finish`, the batch fetches and tries origin's copy of the branch against `origin/<default>` in memory (`git merge-tree`), as the host will; a branch origin does not have is tried against the local default branch, where finish merges it.
   A conflict, as a sibling that merged first leaves one, marks the branch `f10-landed` with the default branch's name and sends the same catchup.
   Once it ends clean, the push above reaches origin and then finish merges.
   A catchup attempt's fingerprint is the target sha plus the conflicting paths with each side's blobs.
   It leaves out the head, because a merge moves the head without making progress.
   A branch that conflicts again after a catchup is a failed attempt naming the files.
   If the target moved or other files conflict, the fingerprint differs, so the count starts over and the batch catches up again.
   The third catchup in a row with the same fingerprint halts the task.
   After a catchup the caught-up local branch is what is tried, since origin's copy is the tree before it.
   A ship stopped by its catchup guard gets the same catchup.
   The guard marks the branch and records the stop as the guard's (`f10 state stop guard`).
   Then ship is prompted again at the entry it stopped on (`resume at <entry>`).
   Its dependents wait, and a second guard conflict counts by the same fingerprint.
   The batch keeps its own copy of that stop's entry and place on the task's record (`guard:`) until ship is prompted again.
   So it resumes there even when the run file no longer carries the guard's kind.
   The copy counts only while the run is still stopped at that entry and place, so a later stop elsewhere is not read as the guard's.
   A ship that failed for another reason under a mark is not the guard's stop, and halts.
   The catchup's end is the `done catchup` signal its report writes into run state (`f10 state done catchup`), dated after the prompt.
   Git, not the signal, says whether it settled.
   A catchup writes no phase.
   From its skill's start to its turn's end, the hooks record the turn on the run (`turn catchup`).
   In that window `f10 state` refuses `set` and `stop` with exit 1, and the Stop hook promotes no running phase.
   An idle agent without it is a stall after the same grace a ship or plan turn gets, and is never read as done.
   A catchup git shows settled goes on to verify.
   Any other catchup halts, as a stalled ship or plan turn does.
   The batch's own catchup resumes the task once git shows it settled and the batch's verify is green.
   The batch clears the marks then.
   A red verify the agent's turns do not fix counts as a failed attempt, so the same command red against the same target three times halts.
   When the agent verifies (a prose Verify heading), the task resumes only on a clean end.
   A clean end has the signal there and the mark cleared, which catchup does once verify is green.
   It also has no merge or rebase in progress, and a clean tree.
   A driven catchup never asks.
   It settles an ambiguous conflict by the task's intent.
   It records each choice as a lore decision and as a line under a Catchup heading in the PR body.
   A catchup that fails, or makes no progress, counts as a failed attempt.
6. **Waiting.**
   It looks once a run file, prompt mark or open wait about one of its worktrees is written (a step boundary, a turn's end, a prompt taken), or its record is (a cancel), checked every second; other sessions' writes to the shared state dir do not wake it. A nudge from the daemon makes it check at once (**Nudges**, under **Watch**). It also looks and every `--every` (30s by default) regardless; each look reads two signals once for every task in flight: Herdr's workspace list, and the live runs, the newest one recorded against each worktree.
   A turn has begun once Herdr shows the agent working, the run reports after the prompt, or the agent's session left a prompt mark after it: the `UserPromptSubmit` hook writes `<session>.prompted` beside the run file, naming the checkout and the time, so a turn that began and ended between two looks still counts as taken once the mark is five seconds old.
   Herdr's `done` lasts from the previous turn until someone looks, so it proves nothing.
   No sign within two minutes halts the task, because a prompt never taken may sit under a startup dialog that typing it again could answer.
   A workspace that still shows no agent status by then halts it too.
   Once the agent is idle again, or its reported turn has surely ended with only a shell or a monitor left running, the run says how the turn ended:
   - **blocked with an ask** - the question is printed with its options and kept in the inbox (**Inbox** below), naming this batch.
     The batch keeps prompting every other task: a guard stop still gets its catchup, a base still releases its dependents.
     Once nothing else can move (every other task ended, asking, or held on its base), it prints every task's ask and the command that answers them all, and exits **4**;
   - **blocked waiting on its base** - the task parks, with no ask and no halt, and its row reads `waiting on <id>`.
     This is `f10 state wait`: a driven ship that found its base without code before `implement`, or not on origin before `pr`.
     A wait for code ends once the base is released and its branch head has moved past the one the ship found.
     Then ship is sent again with `resume at implement`, and the same head never sends it twice.
     A wait at `pr` ends once the base's branch is on origin or the base has finished, and ship is sent again with `resume at pr`.
     A base another batch runs, or none, is waited on the same way.
     It is read from the `f10-after-branch` that its dependent's branch records, and on origin when that base has no local branch.
     It is through once finish marks the dependent landed, or once its branch is gone.
     The batch keeps running while it waits, and a resumed batch parks a ship whose run already waits before sending it.
     The task halts with the run's note in three cases: its branch records no base, its base in this batch is already through, or its outside base merged and ship stops again;
   - **blocked without one** - a decision, not breakage, such as a judge stop or a stale task's verdict.
     The task halts with the run's note and next, since sending the skill again would only roll the decision again;
   - **failed** or **partial** - the batch reads the branch, since the turn may not be the one it sent (a ship typed by hand while it followed plan).
     Each skill the branch shows done is recorded and passed, so a ship stopped by its guard gets its catchup.
     A stop the branch does not get past is a failed attempt of the skill in flight;
   - **still running** under plan or ship, or a catchup with no `done catchup` signal since its prompt, a minute after the agent went idle - the agent stopped without reporting.
     An agent whose session launched background work its hooks still count as pending is not idle.
     Such work is a background command, a Monitor or a subagent.
     The agent reads as working for up to 30 minutes from that launch, so a long verify or a wait on a subagent is no stall.
     Past that, or with no background work, the batch reads the branch the same way.
     A branch with its plan, commits of its own, a settled tree and an open PR carrying them counts as shipped.
     Anything less is read from what the hooks saw.
     A turn the hooks saw end with no prompt since is a failed attempt, when the pane also shows Claude's input box.
     The hooks see a normal end through Stop, and an end on an API error through `StopFailure`.
     The skill then goes again under the attempt rule.
     Anything else halts the task naming the workspace, because the agent may be waiting on a dialog in its pane, and typing the skill again could answer it.
     A catchup keeps its own route, which halts only on a recorded dialog.
     Found at prompt time, a run still running halts the same way and says how to leave a cancelled run.
     Quit that agent and rerun, and a new one is started in its place;
   - anything else - the skill is done, recorded on the branch, and the next one is sent.

   **When a turn fails.**
   A failed attempt sends the same action again at the next look.
   Three failures in a row of one action, with nothing changed between them, halt the task with the last reason and a line per attempt.
   The things compared are the branch, origin's copy, the marks, a merge or rebase in progress, the plan file, the PR, the review rounds and change verdicts, and the run's phases.
   The halt and its attempts go to the ledger.
   A failure after which any of those moved starts the count over, and so does a step that goes through.
   A catchup's attempts compare the conflict it leaves instead, because a catchup that merges moves the branch every time.
   Only the entry it guarded going through clears them, not a clean catchup.
   A catchup turn that leaves the tree unsettled is counted apart from them.
   So a red verify and an unsettled turn that take turns do not start each other's count over.
   A halted task halts every task that waits on it.
   One not started yet never starts, and one already running halts before its next skill, its work left on its branch.
   Every other task runs on, and the batch exits **5** once nothing can move.
   `f10 resume <id>` on the halted task brings it and those tasks back while the batch runs ([Resume](#resume)).
   The count lives in the running batch only, so a rerun or a resumed batch starts it over.

   **Every prompt checks first.**
   An agent working is attached to, not prompted.
   A `plan` or `ship` its run already shows `done` (or `prior`) is counted done and recorded with no prompt, as when a batch stopped mid-ship and the agent finished the step before the rerun saw it.
7. **The report.**
   Progress lines as it goes, an end included: a halt or an ask is printed the moment the batch sees it, not only beneath the report.
   Then one row per task in graph order: `already finished`, `finished`, `done: <skills>`, `waiting on <id>` (parked for its base's code, or for its branch on origin), `waiting for <id>` (its finish waits on its base), `asked at <skill>`, `halted at <skill>`, `halted: base <id> halted`, `owned by batch <n> (pid …)`, `cancelled`, `not reached`.
   Exit 0 when every task went through its skills, 5 when any halted, else 4 when any task asks.
   Exit 6 is a batch stopped for a daemon upgrade, and exit 8 a batch asking its daemon to start it again.
   Only the daemon and the command following it see them.
   The command following a batch does not end on a 4, because a rerun would only stop on the same asks again.
   It prints that the batch waits on its asks.
   It then follows the run an answer resumes, which it finds through the daemon's log index.
   It ends with 4 when the batch was stopped while it waited.
   It also ends with 4 when the daemon never learned the batch's number, because no resumed run can be found then.

Rerunning the same command, or [`f10 resume <task-id>`](#resume), is the resume: the record is picked up, and each task's position is read from its own branch and run state.
With `--answer "1. … 2. …"`, the first task stopped on a question gets the text as its agent's next prompt, plain, the way `f10 forward` sends an answer, and the batch polls that turn as it would any other.
Several asking tasks take one answer each, keyed by id: `--answer "42=1. proceed" --answer "45=1. no"`, each sent to its own task's agent.
An answer sent closes the task's ask in the inbox. An answer the inbox already holds for a task goes first: one typed in the agent's pane is followed as the turn it started, with nothing sent; any other is sent as an `--answer` would be, and an `--answer` for the same task goes unused with a note.
A batch whose task was answered after it last looked, while it still held its lease, runs again once it has stopped.
In the daemon it exits 8, and the daemon resumes it in its place.
Outside the daemon, or under a daemon too old to restart it, it prints `f10 resume <task-id> takes the answer`.
`f10 stop <task-id>` closes the batch's open asks.
An agent found mid-turn is attached to rather than prompted again.
The turn is read by what it reports: one that turns out to be a catchup is followed like a catchup the batch sent, so a clean one resumes ship at the entry its stop names.
Two kinds of task are prompted again on a rerun once a catchup settled the branch.
One is a ship the catchup guard stopped before `implement`, `pr` or a `judge`.
That stop is told by the `stop guard` kind its run records, never by the wording of its next.
The other is a driven catchup left `failed`.
The branch counts as settled by the same checks as point 5: no mark, no merge or rebase in progress, and a clean tree.
The prompt carries `resume at <entry>`, so ship starts where it stopped.
A branch still marked gets the catchup first.
A task halted for another reason stays halted until its run changes.
Settle it in that workspace, send steering through `--answer`, or hand it back with `/f10:resume` in its pane ([Resume](#resume)).
None of these waits for the batch's other tasks to end.

`/f10:start` runs the command in the foreground and returns at `batch <n>`, so its session holds no background shell. The batch's end and its halts show on the status line, and a halt and an ask notify ([Delivery](#delivery)). Only under `reports: pane` do they also come back into that pane as prompts. A delivered ask names `/f10:inbox`, because a reply typed in the starting pane never reaches the asking agent.

What a program reads is renamed with no alias, because the plugin's skills are its readers and ship with the binary:
- the proposal's `--json` keys `proposal` and `levels`
- the `batch` key of `f10 inbox list --json`
- `batchEnv` in `f10 config --json`
- the `batches` key of `f10 standup --json`, which came with schema 3
- the MCP tools `list_batches` and `stop_batch`.
  The old `drive` tool has no successor of its own: `start` starts a batch, and `StartBatch` stays an API method for a local client and is no tool.

More changes a project or a program meets after the upgrade:
- A flow label `propose`, as in `pr[propose]`, is now refused, because `propose` became a step's name and a label may not be one.
- A project's `.f10/instructions/propose.md` now loads as the propose step's overlay.
- In the proposal's `--json`, `tasks[].buildsOn` and `tasks[].afterEdit` are lists, where each was one id.
- An MCP tool's result no longer carries a deprecated field, so `start` answers `batch` and no `drive` beside it.

### Steps the daemon takes

Between an agent's last word and the merge the batch works by itself, and the task's pane is idle.
So the batch writes each such step on the task's record (`work:`), with the time it began.
It clears the step when it ends, however it ends.

| step | in words |
|---|---|
| brings the base in | `bringing in main` |
| runs the project's verify after that | `testing before the push`, or `testing the branch` where origin lacks it |
| pushes | `pushing` |
| reads whether the request can merge | `checking that it can merge` |
| waits for the checks on the head | `waiting for CI`, counted from the checks' own start where the host gives it |
| merges | `merging` |
| removes the worktree and closes the task | `cleaning up` |

The agent's part of a catchup has words of its own: `settling a conflict with main` and `fixing what the tests found`.
So do the waits, such as `waiting on <id>`, `waiting for Ann to accept <id>` and `queued`.

The same words show in the [status line](statusline.md) of the task's own checkout, `f10 status`, `f10 status --batches`, the board and f10 web.
A step counts only while its batch runs, so one that a killed batch left shows nowhere.
The batch that takes the task up again clears it.
The watcher's own pushes and finishes are not on a batch's record, so they show nowhere.

**A slow step** is one that takes over twice the median of the project's last 10 runs of it, and over 5 minutes.
Only runs that ended well count, which the ledger keeps as `batch_step` rows.
With fewer than 3 of them, tests and CI are slow after 15 minutes and any other step after 3.
A slow step says so and names what to look at: the tests' own output, which is written as they run, or the CI run.
It is no halt, and nothing is notified.

### Upgrading from 0.77.0

What a project or a machine meets on the first release after 0.77.0:

- **The load scripts are gone.** `bin/f10-load-project.sh` and `bin/f10-load-conventions.sh` were removed, because the binary prints the load itself.
  A project overlay or a script that still calls `f10-load-project.sh <steps>` gets `command not found`, so change it to `f10 project load <steps>`.
- **The convention files are one file.** `conventions/context.md`, `failure.md`, `gaps.md`, `latency.md` and `report.md` became `conventions/core.md` in the source, and a built skill carries its text.
  A project file that names one of the old paths names a file that no longer exists.
- **Status writes are on by default on GitHub.** `f10 start`, `f10 pr create` and `f10 finish` move the issue through its statuses (In progress, In review, Done) where the repository has them.
  `tracker.status: off` in the frontmatter turns every status write off.
- **The installed plugin cannot build its binary.** The marketplace installs `dist/f10`, which carries no Go source, so the shim downloads the release binary and has no build to fall back on.
  A source checkout still builds its own.
- **Client and daemon versions are locked.** A client older than the running daemon is refused with how to update the copy that ran, unless it runs inside a batch.
  A newer release takes the daemon's batches over at their next tick, and a start sent meanwhile is queued for it ([Daemon](#daemon)).
  So `f10 start` no longer exits 9, and `--after-refresh` does nothing.
- **State files moved into `.f10/state/`.** The first command in a project moves the storage root's state files there by itself, and warns about any it could not move.
- **The service names its binary.** The login service `f10 remote install` writes runs the binary it was installed with.
  After an upgrade, run `f10 remote install` again so the service starts the new one, and `f10 doctor` says when the service's program is gone.
- **`next` is a reserved flow name**, because `f10 flow next` is the command a ship run walks its flow with.
  A flow named `next` in the frontmatter is an error naming the fix.
- **A flag error exits 2.** An unknown flag or a missing value now exits 2 with the usage, where it exited 1.
- **A raw idea is no longer put on the tracker.** `/f10:plan <text>`, `/f10:ship <text>`, `/f10:brainstorm` and a judge on free text keep the idea as a transient task on this machine, with an id such as `FT-T12`, where 0.77.0 created an issue.
  `/f10:capture <transient id>` puts it on the tracker, and so does the first ship or start that needs a branch, unless its flow is listed in `untracked` ([Flows that need no tracker task](project-setup.md#flows-that-need-no-tracker-task)).
- **Plan and ship no longer debug a bug or capture an idea themselves.** The preamble names the skill that makes the input ready, such as `/f10:debug <id>` for a labelled bug with no saved brief, or the judge for a stale task, and the run continues after it.
  `/f10:debug` ends at its brief, saved as `<storage root>/debug/<TASK-ID>.md`, and names the plan command, where 0.77.0 went on to plan.
- **A custom edition's scripts carry its name.** A build writes `bin/<name>` and `<name>-state.sh` in place of `bin/f10` and `f10-state.sh`, so an edition built before this release must be rebuilt ([Editions](editions.md)).
  The default edition's names do not change.
- **The plugin root record moved** from `~/.claude/<edition>/plugin-root` to `<edition>.plugin-root` in the edition's state directory, and the next command from a session of the installed plugin writes it.

### Proposal

`f10 start <parent | id>... --propose` prints a proposal of how to start the tasks: the bundles, the order and the one command to run.
The command spells the order in the start's own notation, such as `A,B`, `C@A` or `C@A@B`.
So running the command is the whole of accepting the proposal, and nothing is written to the tracker.
It starts nothing.
`/f10:start <ids | description> --propose` gets a proposal with the facts sheet filled, in the current session.
It reads each task against the code, writes the sheet, runs this command and stops.
`--hint` alone asks for the proposal's one line, so it needs no `--propose` beside it.
`--facts` or `--json` without `--propose` is refused, because they only shape a proposal.
A proposal takes ids or a parent, and the flags that shape the proposed command: `--flow`, `--local`, `--pace`, `--agent`, `--model` and `--parallel`.
It refuses a range and every other start flag.
It opens nothing, writes no record, takes no lease, starts no daemon and changes no task.
So the daemon, a hook or a status line may call it.
A parent expands into its open subtasks in `f10 task children` order, a `draft` child left out with a line naming it.
A closed task is left out the same way.
A typed bundle stays bundled.

For each task it reads, cheapest first, the `After:` line and the labels from the tracker.
Next it reads a saved plan's `Kind:`, `Areas:` and `Design:` header lines. A plan saved before the `Design:` line has `Size:` in its place, which reads the same.
A small plan counts as a quarter of `bundle_max_lines`, marked estimated, because it is one change in one area.
Next it reads the flow `flow_by_area` maps the first mapped area to.
If `--flow` or `--local` names a flow, all tasks share that one.
Last it reads the task's `:profile` and the facts sheet `--facts` names.
A label's kind wins over a plan's, and a plan's over the sheet's, as investigate settles it.
The labels `bug`, `defect` and `regression` read as a bug, and `refactor` and `tech-debt` as a refactor.
`spike`, `research` and `investigation` read as a spike.
The labels `migration` and `risky` mark a task risky.

The rules, in order, each leaving a one-line reason on every task and bundle:

1. **Alone**: a task stays alone when it is a spike, because a spike merges nothing.
   A risky task stays alone, and so does a task with no size (`alone: not sized`).
   A task over `bundle_max_lines` stays alone, and so does a task the user kept alone.
2. **Bundle**: tasks of the same flow, the same agent profile and the same kind class share a bundle when they share a file or an area.
   The kind classes are bugs, and features with refactors, so a regression fix keeps its own PR.
   A bundle carries one set of bases outside itself, so a task joins only a bundle with the same outside bases, or one holding every base it has.
3. **Cap**: a bundle stops at `bundle_max_lines` changed lines, in the parent's order, and the task left out says `split: N lines with <id>'s group, over the cap of M`.
4. **Order**: an entry may take several bases.
   They come from its `After:` line and from the tasks the sheet says it builds on.
   They also come from earlier entries it shares a file with but cannot bundle with, such as a bug and a feature, because side by side they would conflict.
   The shared files are walked nearest entry first, and an entry already reached through another base adds nothing.
   So three tasks on one file make a chain, not a join.
   The user's `after` in the sheet replaces all of them.
   Several bases make a join, which waits for every base to merge and needs a flow that finishes.
   Two bases in one bundle are one base, the bundle's lead.
   When the run's flow does not finish, an entry keeps its first base, and the others print as dropped with the reason.
   The start refuses a join on an unfinished base outside the list, because nothing in the batch would merge it.
   So that base is kept alone, and the others print as dropped.
5. **Levels** are each entry's depth in the base graph, the way a batch releases them: every base of an entry sits in an earlier level.
   `--parallel` is the widest level, capped by the `--parallel` given, else by a start's default.

It prints the levels, one row per entry, the first row of each labelled `level 1`, `level 2` and so on.
Under them an `order` block gives one row per base with its reason, such as `FT-47 after FT-44   builds on FT-44's code`.
Then it prints the `f10 start` command that runs the proposal, with the start flags given carried onto it.
An entry whose one base ends a chain joins it with `,` (`FT-44,FT-47`), and every other base is `@` and the lead of the base's entry (`FT-50@FT-41`).
Every base is spelled, an entry's own `After:` line included, because a typed base makes the start stop reading that entry's body.
It prints `saves about N CI waits and M finishes against starting them one by one`.
When anything is bundled, it prints once that a bundle is one PR, one revert and one review over a mixed diff.
It adds that a later bug is traced to its lead with the riders named.
`--json` prints the same for a program, under the keys `schema`, `command`, `proposal`, `tasks` (the gathered facts), `notes` and `saving`.
No skill reads it: the propose step prints the text.
`schema` is 1, and it goes up with every change that would break a reader of the old keys.
The proposal holds its rows under `levels`, and each entry holds its bases under `bases`.
`--hint` prints one line when the rules alone save at least one CI wait, and nothing otherwise.
Over a typed order with a comma, `--hint` prints instead the line a start prints first, such as `B is stacked on A (the comma); A B runs them side by side`, because a typed order leaves nothing to propose.
A bundle the user typed or named with `with` is not counted.
The line names the start command that saves the waits, and `/f10:start` prints it under the tree.

**The facts sheet** is a JSON object keyed by task id, written by the propose step from a short read of each task against the code.
An unknown field is refused, so a misspelt one never reads as not sized:

```json
{
  "FT-41": {"areas": ["cli ui"], "files": ["cli/internal/ui/table.go"], "lines": 20},
  "FT-47": {"areas": ["status"], "lines": 40, "buildsOn": ["FT-44"]},
  "FT-50": {"lines": 50, "risky": "migration"},
  "FT-45": {"alone": true},
  "FT-46": {"with": "FT-45"},
  "FT-48": {"after": "none"}
}
```

`kind`, `areas`, `files`, `lines`, `buildsOn` and `risky` are what a read of the task found.
`lines` is marked estimated in the reasons.
`alone`, `with` and `after` are the user's edits to the proposal.
`with` bundles with that task, whatever the rules say.
`buildsOn` and `after` are lists of ids, and a single id reads as a list of one.
An id typed with a `-suffix` is one attempt of its task: it stays alone, and the command prints the suffix.
A closed task is left out with a note, typed alone or inside a bundle, and when it led the bundle the first open member leads.
A bundle the user typed stays whole whichever member is typed first.
A typed `--parallel` is printed on the command, a cap of 1 included, and `--hint` carries the typed start flags as the text and `--json` do.
`after` replaces every base the rules would give, and `none` drops them all.
The start reads the body's `After:` line of an entry with no typed base.
So a dropped order that the body still states prints a line under the order block, naming `f10 task update <id> --after none`, which drops it from the task.

## Delivery

The daemon tells the user of three events of a batch.
They are the batch's end (`batch_ended`), a task it halted (`task_halted`) and the batch's ask (`ask_raised`).
One router in the daemon reads those ledger rows every 15 seconds.
It reads every edition's ledger, because a batch records into its own edition's.
The batch only writes the rows, so a new event or a new carrier is added in one place.
Per-task progress is never delivered.

Nothing is typed into a conversation unless the project's `reports` mode says so.
A prompt starts a turn, and an idle pane with an empty input box is also how a pane looks while its user reads or thinks.

- **The mode.** `reports: status | notify | pane`, `status` unless set.
  Your own default goes in `~/.f10/inbox.md`'s frontmatter, beside `notify`, and a project's `reports:` in `project.md` wins over it ([project setup](project-setup.md)).
  The batch keeps the mode on its record each time it is started or resumed, so a changed setting applies from the next resume.
  - `status`: the status line carries a batch's end and its halts, and a halt also notifies.
  - `notify`: a batch's end notifies too.
  - `pane`: the daemon also types a prompt into the pane that started the batch. It is for a session that only waits for its batch.
- **The status line.** Every daemon batch writes a notice per halt and one for its end, which the [status line](statusline.md) adds up over every waiting batch: `✗ FT-12 stopped` or `✗ 2 tasks stopped`, then `✓ 4 tasks done, 3 tasks planned`.
  A clean end replaces the batch's notices. An end that carries the halt code keeps its tasks' halts, and is a halt of its own only when none shows.
  A batch stopped with `f10 stop` shows as `✓ FT-12 cancelled`, because the user stopped it.
  Your own status read in the main checkout clears the project's `✓` notices: `f10 status`, with or without `--plain` or a task id, and the hook's answer to `/f10:status`.
  `--next`, `--follow`, `--batches` and `--json` never clear, and neither does a read in a task's worktree, because agents and scripts run those.
  A task's halt stays until the task runs again or is finished, so a resume for another task's answer or a daemon handover leaves it showing.
  A task runs again once its batch takes it up, even for a finish that waits for checks.
  It also runs again once any session writes one of its phases as running with `f10 state set <phase> running`, as a skill typed in its pane does.
  A catchup writes no phase, so a catchup alone leaves the halt.
  A batch's end leaves out a halted task that runs again by then.
  Anything left is dropped after a day, at the next session start.
  An ask is already there as the inbox segment.
- **The notification.** A halt notifies when it happens, in every mode, and never waits for a pane or for the batch's end.
  A halt with a `task_halted` row is notified by the router when it reads the row.
  A halt the run itself reported and a refused lease write no row, so the batch shows and notifies those itself.
  A batch's end therefore never notifies of a halt, and neither does a batch the user stopped.
  A clean end notifies under `notify` alone.
  An ask is never notified here: the hook that raises it runs `notify` once, at once and with no daemon needed, so one ask never notifies twice.
  All three go through the same notifier ([Inbox](#inbox)): your `notify` command, else Herdr's notification when Herdr is reachable and takes it, else the desktop's.
- **The prompt**, under `pane` only, goes to the pane that last started the batch without `--follow`, which the batch record keeps as `pane`.
  A resume keeps the recorded pane.
  A delivery waits for that pane to be idle with an empty input box, because a prompt typed into a draft would submit the draft with it.
  A pane blocked on a questionnaire or a permission dialog counts as busy.
  No other pane ever gets the prompt.
  Once the pane is gone, or 30 minutes past the event while it stays busy, the delivery is dropped, and the status line, the inbox and the notification have already carried it.
- **Once.** A prompt is claimed in `deliveries.json` in the run dir before it goes out, and so is a notification.
  So a daemon restart sends neither twice.
  A prompt that fails is put back, and three failures drop it.
  The router starts at each ledger's tail the first time, so history is never replayed.
- **One prompt per event.** A halt's prompt waits 30 seconds, and a batch end that lands meanwhile folds it into the one report. An ask answered before it is delivered is dropped. An ask the Stop hook raised before its batch merged in is matched to the live batch holding its task.
- **The prompt's text** opens with a marker line, `f10 · batch <n> ended`, `halted <id>` or `asks <id>`, which the ask hook reads as injected.
  So it is never taken for the answer to the receiving pane's own ask.
  The report's facts follow as plain `key: value` lines.
  The last line asks for one line saying what happened, with no analysis unless the user asks.
- **The daemon stays up** past its idle time while a prompt waits.
  A prompt past its pane's wait is dropped, so this never holds the daemon forever.
- `f10 status --batches` reads a running batch started from a pane as shown on the status line, or as reporting to its pane under `pane`, not as one nobody follows.

## Daemon

`f10 daemon` is one process per user that runs batches, so a batch outlives the session that typed it, and watches the projects tasks were started in (**Watch** below).
Nothing registers it as a service.
Every control-plane command below starts it when none listens.
It exits after ten minutes with no batch running, no project watched and no call.
Its socket serves the control-plane API over Connect ([proto/README.md](../proto/README.md)).
`f10.v1.DaemonService` serves its own lifecycle.
The rest of `f10.v1` and `agents.v1` serve tasks, runs, the board, events and agents.
`WatchEvents` opened with `tail` and no cursor starts at the ledger's newest row, and its first response carries only the cursor to resume from.

- **Where.** The run dir is `F10_RUN_DIR`, else `$XDG_RUNTIME_DIR/f10`, else `run` in the user's f10 dir. The user's f10 dir is `~/.f10`, or `F10_USER_DIR`. The run dir is kept `0700` and refused when another user owns it. It holds the socket `daemon.sock` and the daemon's own `daemon.log`. It holds a log per batch run under `logs/`, with its `.exit` file and an `index`, and finished ones are pruned after seven days. It holds the locks under `drives/locks/` (a stored name), and `drained.json` between an upgrade's two daemons. While a handover runs, it holds `refresh`, which the status line reads as `<version> <batches>`. It also holds `queued.json` (`0600`), the starts and resumes queued for the newer daemon and the release they wait for. Each keeps its storage root, directory, arguments and environment. A resume also keeps its batch's number. It holds `watch.json` (`0600`) for as long as each project is watched: the watched projects with the environment their passes run with, tokens such as `GH_TOKEN` included. Each watched project gets a `logs/watch-<hash>.log`.
- **Starting one.** A client dials the socket; with nothing listening it takes the `start` lock, dials again (another client may have started one), else starts `f10 daemon` detached in its own session and waits up to 5s for it to listen. The daemon holds its own `daemon` lock for life and exits at once if another holds it, so two clients at once get one daemon.
- **A batch.** The client sends the command line, its directory and an allowlisted copy of its environment. The copy holds `PATH`, `HOME`, `USER`, `LOGNAME`, `SHELL`, `TMPDIR`, `LANG`, `LC_*`, `TERM`, `SSH_AUTH_SOCK`, `XDG_*`, `GH_*`, `GITHUB_TOKEN`, `GLAB_*`, `GITLAB_TOKEN`, `HERDR_*`, `F10_*`, `CLAUDE_*`, and the keys the frontmatter's `batch_env` lists. The daemon reads the storage root from that directory. It runs `f10 start --foreground <command line>` in it with exactly that environment, its output going to the batch's log. `F10_BATCH_FILE` names a file the batch writes its record number to once the record is open, and `F10_BATCH_RESUMES` tells the batch its daemon can start it again. When the batch ends, the daemon writes `<log>.exit` with the exit code and the batch's number. For exit 6 or 8 it also writes the reason. The reason `upgrade` means the next daemon resumes it. `stopped` means it waits for `f10 resume`. `resumed` goes with exit 8 and means this daemon runs it again. A request for a batch already running in the same storage root (the same command line, or a resume of it) with no `--answer` follows that batch's log instead.
- **Versions.** A client says hello first, with its version and its binary's path, and reads the daemon's version and API version from the reply. A daemon kept whose API version differs from the client's is an error naming both versions, never a decode error. A development build, or any version the client cannot order against its own, uses the daemon running and says which version it runs.
- **An older client** is refused, because it would run work on a release it was not built for. In a Claude Code session on the plugin's own copy, the message says `this f10 is 0.80.0 and the f10 daemon runs 0.82.0: restart this Claude Code session to load 0.82.0`. In a terminal, or in a session where another copy comes first on PATH, a restart does not help. The message then names the path of the copy that ran, and the command that updates it: `just install` in the checkout it was built from, once that is at the release, or `go install <package>@v0.82.0`. For any other copy it names the path alone. A caller that is neither, such as a cron job, gets the two versions alone. Two older clients are served all the same. One is a client inside a batch: an agent a batch runs (`F10_DRIVEN` set), or a client whose checkout is on the branch of a task a live batch holds, for the calls that read or finish that task (`f10 task`, `f10 status`, `f10 finish`), which covers a pane handed back with `/f10:resume` and an agent that takes no settings. Such a client is still refused a `f10 start` or a `f10 resume`, because those run new work on the daemon's release. Its batch started on the older release, and it must still finish. The batch may have moved to the newer daemon in a handover, or resumed there after an ask. With a marketplace install, a running session keeps its versioned plugin until it restarts. So after a handover, every agent of a moved batch is such a client. The other is a client released before this rule. Only its own code could refuse it, so it keeps the daemon for this one release.
- **A newer client** makes the daemon hand every batch over to its release at once. So an install never holds a start back while the longest batch runs. Its hello records the refresh only when it comes over this machine's socket. A tailnet caller's hello records nothing, so no token can make the daemon exit. A daemon with no batch exits once its calls in flight have ended, and the client starts its own binary's daemon. A daemon with batches drains them. Each batch stops at its next tick, after any finish it is in the middle of. It ends no task, releases its leases and exits 6. The daemon writes it to `drained.json` (`0600`) for the newer daemon to resume. Its agents keep working in their panes, because only the batch's daemon side moves. A catchup's verify running at that moment is stopped and runs again after the resume. Meanwhile `f10 daemon status`, `f10 status` and the [status line](statusline.md) show `refresh pending: 0.82.0, after 2 batches`. A client keeps the stopping daemon rather than waiting for it, and it still serves every call. A new batch or a resume sent meanwhile is queued in `queued.json`. `f10 start` then prints `handing over from f10 0.80.0: the batch starts on 0.82.0 in a few seconds` and returns. A start that follows its batch waits for the newer daemon and follows the batch there. The same start queued twice is kept once, `f10 daemon status` lists the queued starts, and `f10 stop <task-id>` drops the one that names the task. Once the batches drained, the daemon waits ten minutes at most for the calls in flight that end by themselves, such as a finish that waits for CI. It never waits for a stream, such as a followed service log or the events an open page reads. It cuts those as it goes. If it drained batches, it keeps its socket one more second for a client that kept it a moment ago, then exits. If it drained batches, watched a project, queued a start or had the tailnet listener on, it starts the newer client's binary as it goes. It does the same after it cut a stream from a command on this machine, because that command only asks again. No client may come to start it then. Otherwise the next f10 command starts the newer release. The binary comes only from a local client's hello, never from a tailnet caller's. That daemon resumes the drained batches, starts the queued ones and takes the watches over. A batch that has not stopped after ten minutes is stopped outright and not resumed. Rerunning its command resumes it. A command that has to wait for the stopping daemon says so once on stderr after a second and a half, and goes on by itself with the next one. For an upgrade the line reads `the f10 daemon is upgrading to 0.82.0 once the work in flight ends: f10 daemon status shows it`. `f10 daemon stop` is how to replace a daemon at once by hand.
- **A rebuilt binary** at the same version is a refresh too. The daemon records its own executable when it starts, and checks it on every hello and every five seconds. `just install` and the shim's build replace the file at that path. Once that happens, the daemon hands its batches over to that same file the way it does for a newer release, showing `refresh pending: 0.82.0 (rebuilt), after 2 batches` meanwhile. A build in another checkout's cache slot is a different file, so it never replaces the daemon.
- **Upgrades from a daemon that waits.** A daemon from 0.78 to 0.109 waits for its batches to end before it refreshes, and refuses a new batch meanwhile. A newer `f10 start` meeting one sends its start to be queued there, asks it to drain for an upgrade, and returns at once. It leaves behind a daemon of its own release that waits for the lease, then resumes the drained batches and starts the queued one.
- **Upgrades from a daemon released before the refresh.** Such a daemon cannot wait for its batches, so a newer client drains it, once. A client following a batch never starts a daemon while another drains. The replacing client starts the next one. A follower starts one only when none has listened for 5s after the old one is gone. A replacing client asks the old daemon to drain. Each batch stops at its next tick, after any finish it is in the middle of, ends no task, releases its leases and exits 6. The old daemon writes those batches to `drained.json` (`0600`) and exits. Each entry holds the batch's storage root, directory, number and environment. The client then starts its own binary's daemon, which resumes each drained batch. Every client that was following one follows it into the new daemon, whatever its version. A batch that has not stopped after ten minutes is stopped outright and not resumed. Rerunning its command resumes it.
- **The CLI as a client.** `start`, `forward`, `status`, `inbox` (its list, `answer` and the terminal walk), `stop`, `status --batches`, `finish`, `board`, `task create` and `task read` parse their flags, call the API and print the reply. So a remote client gets what the terminal gets, from one implementation. `f10 start` runs its batches in the daemon, and a discussion or a pickup through the same API.
  Their output, `--json` shapes and exit codes are what they were in process, with one difference in timing. A write prints what the daemon wrote for it: its stdout, then its stderr. So the lines a command reports while it works, such as `f10 finish` waiting on checks, print once the call returns, not as they happen. A read renders the model the daemon read, with the command's own renderer. A refusal carries its exit code and what the command printed before it failed.
  Each call passes where it runs: its directory and `-C` checkout, its Claude session and its Herdr workspace. It also passes its environment, and whether its output is a terminal, for links. The daemon honors that only on the socket.
  `GetBoard` takes a `freshness`. Unset, it reads every source, as `f10 board` does. `BOARD_FRESHNESS_SAVED` returns the board as last read and saved, at once, with the time of that read in `generated_at`, and reads in full when none is saved. The reply's `saved` says which it was. A client draws a saved board with its age, then asks again with `freshness` unset and replaces it. Two full reads of one project asked for at the same time share one read. Only a checkout's own two views over their default window are saved (`docs/board.md`, **Sources**).
  A state board's rows carry `mine`, true for a row of this machine's user. The user is the person their git `user.email` in the main checkout and their host login resolve to. Both resolve through the same `people` map that groups the rows, so a row the map claims is never marked for one person and grouped under another. A row whose request the login authored is theirs too, and so is each row under their tracker name, which is learned as **Your tracker name** says. The login is read beside the board's sources and saved with them. The Board JSON does not carry the mark.
  `GetTaskCard` returns everything about one task in one call, each part absent when it does not exist. It returns the task's ref, its PR with checks and review state, and the PRs of its earlier review series. It returns its demo, which is a local page, a published url or both. It returns its plan, its verdicts with what the run did with each, and its findings by round. Each finding has the reviewer's text and the fix it proposed. It also has what resolve wrote: the verdict and reason, what was changed, and the question with its answer. The commit is there once one was recorded. A round also has the task's rules and the file's other sections. It returns its handoff. It returns the tasks it waits on, each with its title. It reads the saved board first, then the ledger's task refs, and asks the tracker only for a task neither knows. Its `files` are every file kept for the task, in the order to list them. Each has its name, a short note such as "Cause confirmed", and whether a newer one replaced it. A new kind of file shows up there with no change to a client. `ListArtifacts` gives the same files, what finish and a re-plan archived included, marked `archived`. A file's kind is the word in `kind_name`, and the older `kind` enum takes no new value. `BrowseArtifacts` lists the files of every task of a project, with its explains and audits, the newest first. Its `filter` is `demo`, `plan`, `findings`, `explain`, `audit`, or `other` for every kind but those. The words of its `query` are looked for in the title, the task and the kind. It reads no file's whole text and never asks the tracker. `GetArtifactNotes` then gives the short note on each of up to 100 of those files. A kind whose own call the token may not make is in neither answer. No list has the files a demo report shows, such as screenshots. `GetArtifact` reads those by the path the report gives. An archived file has a name the live one cannot have: `archive/FT-12` or `archive/FT-12.1` for a plan, a debug brief or a handoff, and `FT-12.1/2` for round 2 of a findings series. The card's `board_at` is when the saved board behind its stage, PR and review state was read. The card's `explains` are the saved explains about the task. `ListRecords` lists a project's saved explains and audit reports, newest first. It can filter them by kind, by task or by a part of the subject. `GetRecord` opens one with its beats and the questions under them. An audit has its `bugs` and `findings` counts, each left out when part of the report could not be read. It opens with its `sections`, which hold each finding with its state, severity, places and tasks. The sections give any other piece of the report as text. Both read the files at each call and call no model. A record is opened only by a name the list gives, and never through a link. Its `moved` is the commits since on its branch, or only those that touched its `paths` when it has any. When the branch is gone or was rewritten, it says so in place of a count. A record with `paths` whose branch is gone is still counted, on the default branch. When nothing can be told, as in a shallow clone, it gives the reason. `FindTasks` lists the tasks this machine has read whose id and title hold every word of a query, in any order. The task the query is the id of comes first, then ids that start with it, then the rest, each the one read last first. It reads the ledger alone, unless `tracker` is set. The reply's `tracker` is the tracker's name for a sentence, and `unread` is the full id the query names when this machine has never read that task. An id with another project's prefix is only words. With `tracker` set, such an id is read by itself, and a task the tracker does not have is an empty reply. Anything else goes to the tracker's own search, which finds open tasks. An address counts only when the task read has that address.
  `GetFindingFix` says where the commit that fixed a finding is now, and returns its diff. It takes a round and a finding, never a sha. It looks in four places, and the first that has a commit is the answer. The first is the recorded commit, when a branch of origin has it. Next it looks on origin for the one commit with the same author, author time and subject, because a rebase keeps all three. Next comes the commit the task landed in, when the archived series ended on the default branch. Last, it looks for the recorded or the rewritten commit on local branches. Such a commit is not pushed yet, or its branch left origin after a squash merge. When none is there, the answer is that it was not found. Only a commit that origin has gets a link.
  The diff is read from the recorded commit while this clone has it. It is cut to the files in the finding's `where:`, and to 256 KB. It starts at the round's `snapshot:` when the commit was made straight from the tree the review read.
- **Explains.** `ExplainService` runs a model over one checkout of the project. Each run costs model use.
  - `StartExplain` takes a task, a request's number, one of a task's files, or text. The text may be a concept, a symbol, a path, a task id or `#12`. `asked` is what the reader wants to know. It reads the diff, the task and the plan first, then answers with the run it started. A run that already explains the same thing is returned in its place.
  - When a saved explain still answers, it returns that as `current`, unless `again` is set. It still answers when it was asked in the same words, what it was made from has not changed, and the checkout holds no uncommitted work. A request is compared by its head on the host.
  - `AskExplain` answers a question under one beat of a saved explain, or with beat 0 about the whole, and saves it there. A question about the whole stands under the last beat.
  - `StopExplain` ends a run. `ListExplainRuns` lists the last week's, each with its state. One that failed or was interrupted has the reason too. The states are `running`, `done`, `failed`, `stopped` and `interrupted`.
  - **What a run may do.** It has the tools Read, Grep and Glob and no other. Claude Code's `--restricted` keeps them inside the checkout and a folder with what it was given. A link that leads out is not followed. The same flag leaves out your settings and hooks, and others leave out MCP servers and skills. The run cannot open `.env` files, private keys or stored credentials. A Claude Code without that flag is refused, and nothing runs. The project's `explain.md` overlay applies, and your own `CLAUDE.md` does not.
  - **Whose account.** Yours, as your newest session or your shell has it. `ANTHROPIC_API_KEY` is passed on only when the project's `batch_env` names it. A sign-in set through Claude's own settings file is not seen.
  - **Limits.** Two run at once on the machine, questions included, and a third is refused. An explain ends after 8 minutes and an answer after 5. A daemon that is being replaced takes no new one and waits for those that run.
  When the daemon cannot start, the command fails with the daemon's error. Off unix, where no daemon runs, the commands serve the same API in their own process.
  `f10 finish` run from the task's own workspace closes that workspace itself, after it printed the report, because a close inside the daemon would end the command before it printed anything.
- **Left in process.** The step plumbing that runs inside an agent's worktree stays local, because routing it through the daemon adds a failure point to every step. That plumbing is `trace`, `lore`, `pr create`, `pr edit`, `review round`, `task ref` and the like.
  `f10 inbox hook` and the status the Stop hook prints stay local, because a daemon start would break their time budget.
  `f10 start --foreground` is the batch the daemon runs, so it cannot call the daemon. `f10 resume` resolves its task id in the caller and then takes the same road as a start. `f10 start --propose` and `f10 janitor` stay local too.
- **Herdr from the daemon.** A call from a local command runs its `herdr` commands in that command's own session, so two sessions calling at once never cross, and keeps that session as the newest. The other handlers that reach agents run `herdr` with the environment of the newest local call, batch or watch registration made inside Herdr. That environment is kept in `session.json` (`0600`) across restarts. With none kept, they answer that no Herdr session has registered.
- **A crash or a reboot.** The daemon keeps the batches running now in `live.json` in the run dir. A daemon that goes away without a clean stop leaves that list behind. That covers a crash, `kill -9`, a reboot or logout, and the system ending it. The next daemon resumes each batch on the list from where its tasks stand, and logs one line for each. A batch that ended on its own has left the list, so it stays as it is. That covers `f10 stop`, a halt and an ask. A batch resumed 3 times within an hour of each other is left stopped, so a batch that takes the daemon down cannot loop. `f10 resume <task-id>` still runs it. `f10 status --batches` shows when a batch was resumed after a daemon restart.

`f10 daemon status` prints the pid, version and start time.
For a daemon that is stopping, it prints since when and until when at the latest.
Under that it prints each call the daemon still waits for and when it began, such as `waits for RunService/Finish, since 2027-01-02 18:29:04 (2m0s)`.
When **Remote** below turned the tailnet listener on, it prints the listener's address, or why it is not listening.
Then it prints each batch with its project, number, pid and log, and each task's standing from its record.
Then it prints each watched project: the pass running now and since when, else its last pass and that pass's exit, and its log.
`f10 daemon stop` drains the daemon the same way but keeps no drained list: each batch stops at its next tick, a client following one ends with `batch <n> stopped with the f10 daemon: f10 resume <task-id> goes on`, and nothing resumes until someone runs that. `--now` stops each batch at once, and cuts a drain in progress short: the daemon keeps answering `status` and `stop` until its batches are gone.
`f10 daemon logs` prints the daemon's log. `f10 daemon logs <task-id>` prints the newest log of the batch holding that task in this project, a finished batch's included. `-f` follows it until the batch exits.

### Remote

`f10 remote` serves the daemon's API to your other devices on the tailnet, through the same handlers as the socket.

- **The listener.** `f10 remote on [--port N]` turns it on (port 7410 by default) and starts the daemon. `f10 remote off` turns it off. The setting is `remote/config.json` in the user's f10 dir. The daemon binds only this machine's Tailscale IPv4 address. On Linux that is an address in 100.64.0.0/10 on `tailscale0`. On macOS it is an address in that range on a `utun` interface that also holds a Tailscale IPv6 address in `fd7a:115c:a1e0::/48`. The range alone is not enough, because it is also carrier-grade NAT space that a Wi-Fi interface or another VPN's `utun` can hold. Nothing listens on any other interface. It closes any connection whose peer is outside that range before reading a byte, because macOS accepts a packet for a local address on any interface. It checks the setting and the address when it starts and every minute after. So it binds once Tailscale comes up after login, rebinds when the address changes, and closes when the setting goes off. A connection idle for a minute is closed.
- **HTTPS.** The listener serves HTTPS with this machine's Tailscale certificate, because a browser installs a web app, runs its service worker and shows notifications only over HTTPS. WireGuard already encrypts the traffic either way. The daemon finds the `tailscale` CLI on PATH, else inside `/Applications/Tailscale.app`. It reads the machine's MagicDNS name from `tailscale status --json`. It runs `tailscale cert --cert-file - --key-file -` and writes the pair it prints to `remote/tls/` (`0600`). The pair comes on stdout because the App Store build's sandboxed CLI cannot write outside its own container. It renews the certificate 30 days before it expires without rebinding, and retries a failed fetch at most once an hour. While a failure waits, the reason names when it failed and when the next try is due. `f10 remote on` asks the running daemon to fetch the certificate now. It prints the `https://` address, or the fresh error. So a setting just turned on in the Tailscale admin console takes effect at once. Until a certificate exists, or when the tailnet has HTTPS certificates turned off, it serves plain HTTP. The admin console's DNS page turns them on. `f10 daemon status`, `f10 remote on` and `f10 doctor` say why.
- **Device tokens.** `f10 remote token add <name> --scope read,answer` prints a token once. `remote/tokens.json` (`0600`) keeps only its SHA-256 hash, its scopes and when it was made. `f10 remote token list` shows names and scopes, and `f10 remote token revoke <name>` deletes one, which refuses that device's next call without a restart. Every call on the tailnet carries `Authorization: Bearer <token>`: a missing or unknown token is refused `unauthenticated`, and a token without the method's scope `permission_denied`, naming the scope.
- **Scopes.** A method missing from this table is refused on the tailnet. The socket keeps full access, because only the local user can open it.

  | scope | methods |
  |---|---|
  | any token | `Hello` |
  | `read` | `GetDaemonStatus`, `GetTask`, `FindTasks`, `GetRunStatus`, `GetBoard`, `GetNow`, `GetFinished`, `GetDay`, `ListDays`, `WatchEvents`, `ListAsks`, `ListWorkspaces`, `ListAgents`, `GetAgentStatus`, `ListArtifacts`, `GetArtifact`, `GetTaskCard`, `GetFindingFix`, `BrowseArtifacts`, `GetArtifactNotes`, `ListRecords`, `GetRecord`, `GetAuditWindow`, `ListSkillRuns`, `ListExplainRuns`, `ListProjects`, `ResolveProject`, `GetDashboard`, `GetDashboardFile`, `GetSettings`, `ListBatches`, `ListServices` |
  | `answer` | `AnswerAsk` |
  | `steer` | `SendText`, `Forward` |
  | `start` | `Start`, `StartBatch`, `Resume`, `StopBatch`, `CreateTask`, `GetNewTaskDefaults`, `StartSkill`, `CloseSkill`, `StartExplain`, `AskExplain`, `StopExplain` |
  | `finish` | `Finish`, `CloseWorkspace` |
  | `day` | `ProposeNow`, `EditNow`, `PutOff` |
  | `servers` | `StartService`, `StopService`, `RestartService`, `WatchServiceLogs` |
  | socket only | `StopDaemon`, `WatchProject`, `Nudge`, `RetryCertificate`, `OpenDashboard` |
  | this computer only: the socket, or the browser `f10 web` opened | `ChangeSetting`, `CheckSetting` |
  | local listener only, no token | `ExchangeDashboardCode` |

  `Drive`, `ListDrives` and `CancelDrive` are the old names of `StartBatch`, `ListBatches` and `StopBatch`.
  They stay in the schema under the same scopes, marked deprecated, and answer `unimplemented`.
  `ProposeDay`, `EditDay` and `MoveTask` stay too, and answer that Now replaced the Day.
  The `drive` fields beside `StartResponse.batch` stay in the schema too.
  The daemon status no longer fills its old `drives` list.
  A remote call's environment fields are ignored, because a remote client has no local session to pass.
  `Hello` returns the caller: its token's name, scopes and the procedures they allow, so a client hides what it cannot call.
  `Finish` takes two fields for a client that confirms before it merges.
  `preview` reads what the finish would do and changes nothing. The reply holds the outcome in a word, the PR, its head and the questions the finish would still ask. It also holds that head's checks, from one read that never waits. A refusal is the error the finish itself would give.
  `confirm_head` pins the landing to the commit a person was shown. A head that moved is refused, and so is one whose checks failed or still run. Both are refused at once, where a finish without `confirm_head` waits on running checks.
  In a project whose `ceiling` turns `finish` off, a finish that would merge is refused for every caller but this machine's unix socket, unless the project declares `web_finish: on`. With the declaration it lands only for a call that carries a token, names a `confirm_head` and was not made by an MCP tool. Every MCP tool call carries the header `F10-Via: mcp`, set by the server on both transports, and the API reads it. A finish that merges nothing is never refused by this rule: a PR already merged, `MERGE_MODE_CLOSE` and a won't-do.
- **f10 web.** The listener also serves f10 web at its address, `https://<machine>.<tailnet>.ts.net:7410/`, which `f10 remote on` and `f10 daemon status` print.
  Its files load without a token, because they hold no data. Every API call still carries one, and a screen or button that the token's scopes do not allow is hidden.
  [f10 web](web.md) describes signing in and every page.
- **MCP.** `f10 remote on --mcp` also serves the API as MCP tools at `/mcp` on the listener's address, beside f10 web (**MCP** below). A bare `f10 remote on` turns that off again. Each request carries a device token as above. The tools it lists are the ones that token's scopes reach, read again on every request. So a revoke or a narrower token applies at once. With the setting off, `/mcp` is not served.
- **Always on.** With the listener on, the daemon does not exit when idle. `f10 remote install` writes and loads a launchd agent (`~/Library/LaunchAgents/io.github.amberpixels.f10.daemon.plist`) on macOS, or a systemd user unit (`~/.config/systemd/user/f10-daemon.service`) on Linux. That service runs `f10 daemon --service` at login and restarts it whenever it exits, `f10 daemon stop` included. So with the service installed, a stopped daemon comes back within seconds. `f10 remote uninstall` stops the service and removes it. Like `f10 daemon stop`, each batch stops at its next tick, and `f10 resume <task-id>` goes on with one. The service manager waits up to 11 minutes for that before killing what is left.
  The service runs the `f10` the installing shell's PATH finds, which is the plugin's shim in a session, else the running binary. It carries that shell's `PATH`, `HOME`, `F10_RUN_DIR`, `XDG_RUNTIME_DIR` and `F10_USER_DIR`. So it uses the same run dir and finds the same tools. A shim under a versioned plugin directory stays on that release after an upgrade, and `f10 doctor` flags it as older than the binary running doctor. Run `install` again after an upgrade like that, or after any of the others moves. Installing drains the running daemon as an upgrade does before the service restarts, so the restarted daemon resumes its batches.
  A `--service` daemon never idles out, and while another daemon holds the lease it waits and takes over when that one exits. A client that replaces an older daemon writes its version to `newest` in the run dir first, and again once the old daemon has drained. For two minutes after that, a service older than it keeps waiting. So the service manager restarting an old binary cannot take the drained batches from the daemon that client starts. Past those two minutes an old service serves again, and the next newer client replaces it as usual.

### MCP

`f10 mcp` serves the daemon's API as MCP tools over stdio, for Claude Desktop and local agents, with no network involved. Claude Desktop runs it from its config, by the absolute path `command -v f10` prints, because Desktop does not start servers with your login shell's PATH:

```json
{ "mcpServers": { "f10": { "command": "/Users/you/.local/bin/f10", "args": ["mcp", "--scope", "read,answer"] } } }
```

Another edition passes its name first in `args`, as in `["--edition", "acme", "mcp", "--scope", "read,answer"]`, because Desktop starts the binary without the plugin's shim.

- **One tool per method.** Every unary method of `f10.v1` and `agents.v1` is a tool named after the method in snake case (`list_asks`, `answer_ask`, `get_run_status`). Its description is the rpc's comment and its input schema the request message, in proto field names. Both are generated from the proto schema by `protoc-gen-f10-mcp` into `cli/gen/mcptools`. So `just proto::gen` after a new method is all it takes to add its tool. The plugin refuses an rpc with no comment. A deprecated method is no tool and a deprecated field is no argument, and a tool's result leaves the deprecated fields out as well.
An rpc whose comment holds a sentence opening `Not a tool:` stays an API method and is no tool, which keeps `StartBatch` for a local client.
So a batch's tools are `start`, `resume`, `list_batches` and `stop_batch`.
- **Scopes.** The tools offered are the methods the **Remote** scope table places under the scopes given. `--scope` names the scopes. `--token <name>` takes the scopes of the device token with that name, and is refused once that token is revoked. The socket checks no token, so its secret is never needed here. With neither flag, the scopes are `read` and `answer`. `Hello`, `StopDaemon` and `WatchProject` are never tools. Neither is `WatchEvents`, because it streams and a tool call returns once, so poll `get_run_status` instead.
- **Calls.** Each call starts the daemon when none listens, so a client that stays connected past the daemon's idle exit keeps working. A result is the response as JSON. A refused call, such as an ask already answered or a misspelled field, is a tool error naming why.

## Inbox

A driven agent's ask (`f10 state ask`, `modes/driven.md`), and a batch's own finish question, wait in one per-user inbox until the first answer from any way in.
`f10 asks` and `/f10:asks` were its names until v0.67.

- **Where.** `~/.claude/f10/inbox/`, or `~/.claude/<edition>/inbox/` for another edition (`F10_INBOX_DIR` overrides), beside the run state and outside every project: one YAML file per open ask, `<root hash>-<TASK>.yaml`, naming its task, url, storage root, main checkout, worktree, herdr pane, batch number (none for an agent no batch holds), skill, the ask's text, its context and its parsed questions. The context is the background given as `f10 state ask`'s second argument, plus any prose before question 1. A project is its storage root, shared by every worktree of a repo, and the root hash at the front of the file name names it. The first answer moves it to `answered/` with the answer, the way in (`pane`, `asks`, `skill`, `drive` for `--answer` on a start or a resume, `cancelled`) and the time, through a rename only one caller wins; a later one is told who answered and when. At each session start, answered asks older than a week are pruned, and so is an open ask whose worktree is gone.
- **With no task.** The ask of a started skill (**Started skills**) names the skill, such as `audit`, wherever another ask names its task. So `f10 inbox answer audit` answers it. `f10 inbox list --json` gives it under `run`, with `task` empty.
- **Raised.** `f10 state ask` records the ask in the run state. The `Stop` hook raises it when the agent's turn ends. The raise writes the inbox entry and sends the notification. Inside Herdr, it also shows the pane blocked. The raise waits for the turn's end because the agent prints the banner as its last message, so the user is never told before the question is on screen. A reply typed in the pane before that raise still answers the ask, because the prompt hook puts the ask in the inbox first, without notifying. The batch that sees the ask adds its number. The same text is one ask, so the user is told once.
- **Shown.** `f10 state ask` prints the ask as a banner, and the asking agent prints it verbatim as its last message (`modes/driven.md`). It warns on stderr when a question lists its choices in its text, as "Options: 1) ... 2) ...", instead of in brackets. It still records the ask. `f10 inbox list` draws the same banner. The banner is plain text wrapped at 76 columns, so a code fence shows it as drawn. It draws an ask the way the inbox walk does. A header names the task, the step and the time asked. The context follows, one sentence per line. Each question comes next, with its options lettered and the default marked. A footer says what to type in the asking agent's pane. A reply typed there that picks options is stored as the options it names. The agent is then told those options as context on that prompt. A lone question takes a letter, a number or an option's text (`b`, `2`, `merge now`). Several questions take a numbered reply (`1. a 2. b`). In it, a free-text question takes its words, and a question with options that the reply leaves out takes its default. One letter per question (`b a`) works too, but only when every question has options. Any other reply is stored as typed. Inside Herdr, the `Stop` hook's raise reports the agent's pane blocked (`herdr pane report-agent --source f10:inbox`). The first answer from any way in releases the pane (`herdr pane release-agent`), which hands it back to Herdr's own detection.
- **Told.** The status line shows the task id of the session project's first open ask and a count of the rest, after the F10 keycap: ` 󱊴 󰚇 FT-12 +2` (`docs/statusline.md`). The first ask is in file name order, and the segment shows with or without a run. The id links to its ask's file, and `+N` links to the inbox directory. So Ctrl+click opens the question without entering any conversation. Outside git it shows every project's. No session is told an ask in its conversation. The `SessionStart` hook (`f10 inbox hook`) only prunes the inbox and records the session's project for the status line. The desktop notification stays global, because it never enters an agent's context. And `notify` runs per new ask, and per halt and batch end the daemon notifies of ([Delivery](#delivery)): `~/.f10/inbox.md` frontmatter, `notify: ntfy publish f10 "{task} {event}: {question}" {url}`, run through `sh -c` for up to 10s, with `{task}`, `{event}` (`asks`, `halted` or `ended`), `{question}` (an ask's first question, a halt's reason, an end's one line) and `{url}` standing for the shell variables `${F10_ASK_TASK}`, `${F10_ASK_EVENT}`, `${F10_ASK_QUESTION}` and `${F10_ASK_URL}`, so an agent's text is never run as shell; quote them as any variable. A command that spells "asks" itself reads wrong for a halt, so use `{event}`. `notify: off` runs nothing, and absent it is Herdr's notification inside Herdr, else a desktop one (`osascript` on macOS, `notify-send` on Linux when installed). The same file holds your default `reports:` mode.
- **Answered.** Typed in the agent's own pane, the prompt is the answer: the agent goes on, and its batch, if stopped, is resumed to follow the turn. `f10 inbox answer <task> 1=b 2=8080` answers questions by option letter, number or text; free text only for a question with no options, and every question not named takes its default (one with no default must be named). `<project>:<task>` picks between two projects' asks. `answer` finds an ask in any project. Bare `f10 inbox` in a terminal walks this project's open asks (`--all` every project's). Each ask shows a header with its task, step and age. Its context follows, dimmed and wrapped, with urls linked and shas shortened. Each question is bold, with its options lettered and the default marked. A letter, a number or the option's text answers a question. Enter takes the default, and `s` skips the ask. Under `NO_COLOR`, the same layout prints unstyled. Outside a terminal, bare `f10 inbox` is `f10 inbox list`. `/f10:inbox` asks them in one questionnaire and runs `f10 inbox answer --by skill`.
- **Delivered.** An answer to a batch's task goes to its batch: a stopped batch is resumed through the daemon (from its main checkout, with the answering process's allowlisted environment), and a batch still running takes it as it stops. An answer to an agent no batch holds is sent to the agent, as `f10 forward` would; one that cannot be sent is printed to type in its pane.

`f10 inbox list` prints this project's open asks, oldest first, each as its banner, then every answer of the last day, two of one task included.
`--all` lists every project's asks, each banner naming its project, and so does a list outside git.
`--json` prints `{open: [...], answered: [...]}`, and an ask of a batch's task carries the batch's number under `batch`.
The API's `ListAsks` takes the storage root as `project`, and MCP's `list_asks` passes it on.
An empty `project`, which f10 web sends, lists every project.

## Started skills

`f10 skill start <skill>` and f10 web's **Run an audit** open an agent for a skill that needs no task.
`audit` is the only one that can be started so far.
The daemon refuses any other name, and it types only arguments that it parsed itself, so a caller cannot add a second command.

- **Where it runs.** The agent gets a worktree beside the main checkout, on a branch such as `audit/20260102-1530`, made at the default branch as origin has it. The main checkout's workspace usually holds your own session, and its files can change under a long run.
- **One at a time.** A run that works, asks or stopped refuses a second start of the same skill in the project. A finished one is closed first, and so is one you stopped at its question.
- **Where it stands.** The record is under the storage root's `state/runs/`. The state is read each time from the agent host, the inbox, the agent's hooks and the saved report.

  | state | meaning |
  |---|---|
  | starting | its agent is being opened |
  | working | a turn runs, or its subagents do |
  | asking | a question waits in the inbox |
  | reported | the report is saved and the last turn ended normally |
  | stopped | it ended before that, or waits in its terminal. `list` says at which part and why |
  | unknown | the agent host cannot be reached |

  A run is tied to its report by the report's `branch:` line. A run that stops during the capture has its report already, and stays `stopped`.
  `f10 state step <name>`, which the skill's procedure prints, is how a run says which part it is at.
- **Closing.** `f10 skill close <skill>` closes the workspace, then removes the worktree and the branch. A worktree with changes or commits of its own is kept and named.
- **Process proposals** stay `undecided` in the report of a started audit, because a yes edits the instructions that every later agent follows.

An audit typed in a session of your own is not a started skill: it is not listed, and it holds back no start.

## Watch

The daemon watches every project `f10 start` ran in, for the tasks no batch owns: a task started by hand whose PR merged on the host, an agent left idle, a run that stopped with nobody looking.
`watch: finish` is the default, and under it a pass also finishes a task whose PR merged.
`watch: report` only reports, and `watch: off` watches nothing.
`watch_catchup: on` lets a pass also catch an open PR up with its target when it needs it (**catchup**, **left** and **behind** below).
`watch_ci: on` lets it send a red PR to its agent (**red** below).
Owning is the task's lease (**Batches**): a task a batch or a finish holds is never looked at, and the watcher's own finish takes the lease first, so a batch started later is refused with `owned by the f10 watcher`.

- **Registering.** After its report, a discussion or a pickup hands the daemon the project's storage root, its main checkout and the same allowlisted environment a batch gets. A flow start does the same before it follows its batch. It never replaces or waits on a running daemon: a daemon of another version is used as it is, and one that is stopping is skipped with one line, so the next `f10 start` hands the project over. A failure is one `watch: warning:` line, never a failed command. The project stays watched across daemon restarts and upgrades (`watch.json` in the run dir, which keeps the newest registration's environment, tokens included), and leaves the list once a pass finds no task worktree left (under `watch: finish`, no local task branch either, since its janitor still has work), once its main checkout is gone, or after ten passes in a row fail. A registration that arrives while a pass runs gets one more pass after it, so a task started meanwhile is seen. `watch: off` in the frontmatter registers nothing.
- **Nudges.** The agent's own processes tell the daemon when its run moves, over the socket only. The `Stop` hook does so at every turn's end in a session with a run. So do the `f10 state` writes that stop, ask or wait. Those are `ask`, `wait`, `stop` and `done`, and `set` to `done`, `failed`, `partial` or `blocked`. The daemon sends `SIGUSR2` to each batch of that project that has written its number. That batch then looks at its files at once instead of within the second. A batch still starting is never signalled, because the signal's default action would end it. A nudge also asks for a pass when the run stopped or finished, because a pass reports nothing about a run still going. The daemon runs that pass at once, at most once per 30 seconds per project. A nudge inside that window runs on the first minute's tick past it. Each nudge waits at most 300ms and is dropped on any failure. It never starts a daemon, so with none running, the polling above and below works as before.
- **A pass.** A nudge that asks for a pass runs one at once (**Nudges**, above). Every 3 minutes, and at once on registering, the daemon runs `f10 watch --pass` in the main checkout with that environment, its output appended to the project's watch log. A pass runs in its own process group. A pass still running after 15 minutes is stopped with its children and counted as a failed pass, so a fetch hung on a dead connection cannot freeze the project's watch. The stop sends SIGTERM, then SIGKILL 10 seconds later. A drain that waits on a pass logs which one and for how long. Every git fetch, push, pull and ls-remote f10 runs uses ssh keepalives, so a connection a sleeping machine left dead fails within about a minute. Your own `GIT_SSH_COMMAND`, `GIT_SSH` or `core.sshCommand` wins over them. A fetch or ls-remote is also bounded at 5 minutes. A push or pull is not, because it runs your hooks. For each task worktree whose lease nobody holds and that `f10 watch off` did not hand back, it reads the PR (`gh pr list --head`, one call per branch), the newest run reported from the worktree and the agent's status, and says at most one thing, in this order:
  - **merged**: the PR merged on the host. Under `watch: finish` it is finished when the branch's tip equals the PR's head and the agent is not working. The pass takes the task's lease, then reads the agent's status and the branch's tip again. It finishes the task as `f10 finish` would: the worktree removed, the workspace closed, the plan archived and main pulled. Its finish refuses anything but a merged PR, so the watcher never merges. A refusal, such as a dirty worktree or someone else's PR, is reported with `f10 finish <id>` to run by hand. A bundle's riders are closed as the PR body says (**Bundles**). A branch with commits the PR lacks is only reported.
  - **closed**: the PR closed without a merge; reported, never cleaned up.
  - **stalled**: the agent idle while its run says plan or ship is running and the run has not changed for 10 minutes: the test a batch halts on, with a longer grace, measured from the run's last write since a pass keeps no memory between runs.
  - **stopped**: the run ended `blocked` (with its question), `failed`, `partial`, or ship `done`.
  - **red**: the open PR's head checks failed, told once per head with the first failed job that was not cancelled. A head that read green is not read again until it moves, so a quiet PR costs no call. Under `watch_ci: on`, an idle agent with a clean tree and no background work gets `/f10:ci --driven` once per head, under the task's lease. A task handed back with `f10 watch off`, or one a batch holds, is never sent one. Off by default, because an unattended agent would commit and push a fix.
  - **stale**: the open PR's head holds commits newer than its title and body. It is told once per head, with the count and the first such commit's subject. The report also says when a person edited the text. The count is the branch's own commits past the head its state block records, so a head that moved only by a merge of the base is not told. Nothing is told while the task's run is under way, because a flow pushes between its `pr` entries and its last one refreshes the text. The count is kept per head, so a quiet PR costs no fetch. The pass refreshes nothing itself: `next` names the `pr` step for the task's agent. The pass also lists the project's stale tasks for the [status line](statusline.md).
  - **catchup**, **left** and **behind**, under `watch_catchup: on` only. When any undriven task has an open PR and an idle agent, or a catchup in flight, the pass fetches origin once. It reads what each such branch targets as the catchup step does: the branch it was started after, else the default branch. It cross-checks that against the PR's base. A target that moved past a branch whose tip is origin's is caught up only when the move matters to the branch, because a catchup's push restarts the PR's CI. It matters in three cases. The branch conflicts with the target, checked by an in-memory `git merge-tree`, which touches neither the worktree nor the index. A catchup is already owed: an `f10-landed` or `f10-base-moved` mark is on the branch, or a failed catchup is on record. The host will not merge the PR while it is behind: GitHub's `mergeStateStatus: BEHIND` under a require-up-to-date branch protection, or GitLab's `need_rebase` under a fast-forward merge method. **left** is any other behind PR. It merges into its target clean, so it is left alone and told once per pushed head. Another clean move of the target is silent, and a leave after a catchup is told again. A branch that needs a catchup, with an idle agent and a clean tree, is marked with the batch's marks, `f10-landed` or `f10-base-moved`. A mark already there, left by a finish, a ship guard or a failed catchup, is set again. The branch is then integrated by the same engine the batch uses, under the task's lease. The agent is then prompted with a driven catchup for what is left: the conflicts git stopped on, then verify. The watcher always leaves verify to the agent, so a pass stays short. A prompt that cannot go out puts the branch back where it was. A later pass reads the end from git. The end is clean when the mark is gone, no merge or rebase is open and the target is held. There must also be no conflict marker and a clean tree. The pass then pushes the branch under the lease, plain after a merge and `--force-with-lease` after a rebase. The push is against the origin tip the catchup started from. So a commit pushed to the PR meanwhile is never overwritten, and such a catchup is told once as not pushed. One that did not end clean is told with `/f10:catchup` to run in the worktree, and the branch is left as it is. It is sent again only once its fingerprint moves: the target, or what the branch conflicts on. **behind** is a PR the watcher will not catch up. It has no agent in its workspace, was retargeted to a branch the task was not started on, or has a tip that is not origin's. A working agent or a dirty tree waits for a later pass. So does an agent whose input box holds a draft someone typed and has not sent, because the prompt's Enter would submit the draft with it. The pass checks the box before it integrates, so the branch stays untouched, and it tells the wait once. An idle agent whose last turn launched background work also waits, for up to 30 minutes from the launch. No catchup is sent to it then. During that wait, a catchup in flight that did not end clean is not failed, while one git shows clean is still pushed. A task a batch holds, or one handed back, is never touched.

  A pass lists only this checkout's branches, so it asks the network nothing before the host, except the one fetch `watch_catchup: on` needs. An agent whose status cannot be read (no listing from Herdr) is never finished. A host that does not answer for a task's PR leaves the task out of the pass, and the pass says so in one line naming the error and the tasks left out, every pass until the host answers; `f10 watch` shows it under `host`.
  Each fact is told once: `state/watch.yaml` in the storage root keeps the last report per task and every fact told for it (the PR's state, the run's update time), so a fact is never repeated, even after another, and a newer one is told. Under `watch: finish` the janitor then runs if it is due; under `report` it never runs from a pass, since it deletes branches.
  A pass exits 7 when nothing is left to watch, which drops the project from the daemon's list.
- **Telling.** A pass reports through its own output, one line per report, into the project's watch log. `f10 watch` prints the last report per task, except a stop whose run went on since, which the next pass drops. Each report is also recorded once, when first told, as a `watch_reported` ledger row, which `WatchEvents` streams. The host trouble a pass repeats every pass is recorded only when it starts.
- **Handing a task back.** `f10 watch off <id>` sets `branch.<branch>.f10-watch` to `false`: no pass reports on the task, finishes it or catches it up. A mark git cannot read (a lock, a broken config) counts as handed back for that pass, with a line naming the branch and the error. `f10 watch on <id>` removes it. `f10 start` on a merged or closed PR sets the same mark on the branch it creates, since the PR landed before the branch existed. Typing in the task's own pane needs nothing: a working agent is never stalled.

## PR catchup

`f10 pr catchup` decides what a catchup of the current branch brings in and how, so the catchup step, ship's guard and the dry run read one answer; settling conflicts stays the step's.
It fetches origin first (`--no-fetch` reads the refs at hand) and prints `key: value` lines, an empty value left out:

| key | meaning |
|---|---|
| `branch` | the current branch |
| `base`, `sha` | the ref to integrate and its sha; with `f10-base-moved` set (not before `pr` or `judge`), the commit the mark names, printed as a sha |
| `upstream` | with `method: onto` only: the base's old tip, from `branch.<name>.f10-base-tip` |
| `found` | `f10-landed`, `f10-after-branch`, `f10-after-branch gone` (its task finished: unset both after keys) or `default branch` |
| `how` | how the base was found, in a sentence |
| `method` | `merge`, `rebase`, `onto` (the base's history was rewritten: `git rebase --onto <base> <upstream>`), `none` (the base is already in the branch) or `skip` (a guard with nothing to do) |
| `why` | the frontmatter key that set the method (`catchup:`, `catchup_stacked:`), or that it is the default |
| `mark` | the key and value a conflict sets (`f10-landed <default>`, `f10-base-moved <sha>`), written with `--mark` |
| `code` | for an `f10-after-branch` base: `yes`, or `none` when it has no commit of its own, merges not counted |

`--guard <entry>` decides as ship's guard before `implement`, `pr` or `judge`: before `pr` and `judge` every base is read from origin, a branch already on origin is merged so its push never forces, and `catchup: off`, the default branch itself, no recorded base before implement or a base not on origin yet before `pr` print `method: skip`.
`--mark '<key> <value>'` writes the `mark` row on the branch and prints the branch and the mark.
It decides nothing, fetches nothing and takes no `--guard`.
The branch is the one checked out, or the one a stopped rebase is rebasing, since a rebase detaches HEAD.
With neither it fails.
It refuses a key that is not `f10-landed` or `f10-base-moved`, and an `f10-base-moved` value that names no commit.
A guard that stops on a conflict marks the branch this way, never with `git config` by hand.
Under a stopped rebase, `git config` writes the key under an empty branch name that git then refuses to read.
`f10-base-moved` overrides the local-first order of an `f10-after-branch` base because the batch's and the watcher's push gates check that sha against origin, so a newer local tip would carry commits neither checked; a marked sha the base branch no longer holds fails, naming the key to unset.
A batch is the exception for a base that one of its own tasks owns.
Before it sends the catchup, on a retry too, it moves such a mark to the base's new local head.
It does so whoever rewrote that branch, because git cannot tell the batch's own replay from a rebase by hand.
The catchup then rebases `--onto` that head from `f10-base-tip`.
A base is rewritten when the branch holds the recorded `f10-base-tip` and the base does not, as after a squash merge or a rebase of the base.
`onto` then replays only the branch's own commits, whatever `catchup:` or `catchup_stacked:` says; the guard still merges a branch on origin.
`f10 start --after` records the tip, `f10 finish` records it again for each dependent before deleting the base branch (a spike closed without merging clears it instead), and the catchup step refreshes it once green.
`f10 pr base` prints the same `found: f10-after-branch gone` line for a finished stacked base.
No `origin/HEAD` fails with its remedy, as `pr base` and the batch do.

## Review

`f10 review` reads the remote review a project declares under `project.md → Review` - four facts: who posts it, where it arrives on the PR or MR, what triggers it, what signals done and marks it handled ([project setup](project-setup.md#review)) - off the current branch's request, or the one `[n]` names.
Nothing declared, or a fact outside the vocabulary, is a refusal naming the line to fix; `pick` says `the trigger is manual (<how>)` when it finds nothing on a manual project, and whether `trigger` can perform it.

- `pick` writes the newest review by the reviewer that nobody handled: a title, a meta line (url, the sha it reviewed, posted at, done, handled, settled, its revision), the body verbatim.
  `--json` emits the struct.
  `--latest` takes the newest review whatever its state, for `/f10:resolve ci` to tell a settled one from one to read in.
  A settled review counts as handled, so plain `pick` never returns it.
  The revision fingerprints the reviewer's text without f10's own marks: a sticky comment rewritten by a re-review keeps its id and sha, but not its revision.
  An issue comment stores no sha, so its sha is the request's last commit before it was posted; an inline review carries its own, a check run its head.
  `stale` marks a review whose sha is not the request's head: commits landed after it (an issue comment is judged at its last edit, since a re-review rewrites the sticky comment).
  `triggerable` says `trigger` can perform the declared manual trigger.
- `wait` polls `pick` every `--every` until the review is done, and gives up at `--budget` (10 minutes by default) with the last reason quoted.
  `--since <RFC3339>` counts only a review posted or updated after that time, so an older review left unhandled is not taken for the one a trigger asked for.
  It returns within the budget whatever the host does, so one agent call covers it.
- `ack` leaves the declared handled marker: a reaction, a marker appended to the text, the first checkbox ticked, or the inline review's threads resolved.
  It, `settle` and `trigger` are the verbs here that write to the host.
  A review already handled is confirmed, not marked twice; a check run has no marker and ack says so.
  A reaction counts as handled only when it is newer than the review's last edit, so a sticky comment re-edited by a re-review reads as unhandled again.
- `trigger` performs the declared manual trigger: a how reading `comment \`<text>\`` posts the text as a comment on the request, `request a review from \`<login>\`` requests that review; the login must sit in a code span, so a word guessed from prose never reaches a real account.
  It prints the host's time for the comment (the local clock for a request), what it did and the url; the time is what `wait --since` takes.
  An automatic-only trigger, or a how in neither shape, is a refusal naming the Trigger line, and nothing is posted.
- `settle` leaves the declared settled marker on the review `--id` names: a reaction or a marker.
  It refuses when the review's revision is no longer `--revision`: a re-review rewrote it, and its findings are unread.
  Already settled is confirmed; a check run has no marker; no `settled` declared is a refusal naming the fact.

Both CLIs are spoken: gh's issue comments, pull reviews and check runs; glab's notes, discussions and pipeline jobs.

`f10 review round` is the one local verb: it reads the storage root's findings files and needs no remote review declared.
The directory is `reviews/<task id>` (a bundle's lead), else `reviews/<branch>` with `/` as `-` for work no task names.
The task comes from the argument or the branch, never from the task this session's run recorded.
A directory holds one series of rounds, and a series belongs to one PR, named on each round's `pr:` header line.
For a branch checked out here, the command checks whether the series has ended before it counts rounds.
A series ends when the latest round's PR merged or closed on the host.
A round that names no PR ends its series when HEAD cannot reach its `reviewed:` sha.
An ended series moves to `reviews/archive/<id>.<N>/`, and the next round is 1.
`f10 finish` and the janitor archive the directory the same way.
A merge they see ends the series even when it had no rounds: it leaves an empty `reviews/archive/<id>.<N>/`, because the archive counts a task's PRs for its lore change (`docs/lore.md`).
Each archived series holds a `closed` file naming its PR, its head and when it closed.
So finishing the same PR again, or the janitor after it, closes nothing more.
A series that ended only because a rebase left its `pr: none` rounds unreachable is marked `restart: yes`.
Those rounds belong to the PR still to come, so it counts as no PR for the lore change.
A host that cannot be read keeps the series going, with a line on stderr, because archiving by mistake would hide findings that `/f10:resolve` still needs.
It prints `dir:`, and `archive:` when a series moved.
It prints `latest:`, the highest round's file, absent with none.
It prints `pr:`, the branch's open PR for the next header, `none` without one.
Then it prints the next round's `round:` and `path:`, and under `--snapshot` its `reviewed:` and `snapshot:` lines last.
Three cases decline, exit 3, with a `decline:` line and the findings behind it instead of the next round:

- A branch whose work its base already holds by content, as after a squash merge ("already merged, nothing to review").
- `1.md` holding a finding without a verdict.
- `2.md` present, the last round, naming each finding whose latest block is an `ask` or still waits for a verdict.

`--snapshot` keeps the tree the next round reads, and prints the round's `reviewed:` and `snapshot:` header lines.
The local review and the host review pass it.
Resolve, handoff and the CI review run the command as a lookup without it, so a lookup writes nothing.
On a clean tree it pins HEAD under `refs/reviewed/<sha>` and prints `reviewed: <sha>`.
On a dirty tree it writes a commit of the working tree on HEAD, pins that the same way, and prints `reviewed: <sha> dirty` and `snapshot: <commit>`.
The commit holds the tracked changes and the untracked files a review reads: text, not ignored, and no larger than 300 KB.
It is built through a copy of the index, so the index, the working tree and the stash stay as they were.
The same tree always gives the same commit.
A ref is named by its commit, so it never moves, and a squash merge or a deleted branch cannot take the reviewed tree away.
No default push sends it, but `git push --mirror` does, and a dirty round's commit holds uncommitted and untracked work.
Nothing removes these refs: they stay for the life of the clone, because a regression can be traced to a round long after its task closed.
`git for-each-ref refs/reviewed` lists them, and `git update-ref -d` drops one.
A decline, or a branch checked out elsewhere, keeps nothing.
`--json` emits the same.

### Fix commits

`f10 commit` writes a `commit:` line with its sha under each finding it fixed, and pins the commit under `refs/reviewed/` too.
So a fix's diff can still be read after a squash or a rebase replaced the commit.
It looks only at findings whose verdict is `fix` and that name no commit yet, in the open series of the branch's task.

- With `--step resolve`, a finding gets the commit when the commit changes a file its `where:` names.
  When no tracked change is left after the commit, every other fix of the `--round` gets it too.
- With any other step, and for the fixes of another round, the fix must have been waiting in the tree since the review.
  So each commit since the reviewed sha has to be named by a finding, or be one this command made for a step other than resolve.
  The rule for every other fix then holds for a round that read uncommitted work, and for a fix marked `commit: working tree`.
  Resolve writes that mark under a fix it does not commit, and the sha takes its place.
- A merge names nothing, and neither does a plain `git commit`.
  f10 web then falls back to the commit the task landed in.

The findings file keeps its modified time.
When it cannot be written, the commit stands and a line on stderr says so.

## Standup

`f10 standup` reads what you did over a period: your commits from git, your PRs or MRs, and other people's you reviewed or merged.
It groups them by project, then task, and gives each task where it ended the period.
It changes nothing and does not fetch: local and remote-tracking branches are read as they are, while PR states come fresh from the host.

**Host reads** come in two passes, so a busy repository answers in seconds.
The searches run first.
Then your PRs' commits and force-pushes are read, eight at a time, only for the PRs updated since the period starts.
A push always moves a PR's update time, so a PR updated earlier has nothing in the period.
With no stored standup, the start is settled from git and the searches before the second pass, and settled again after it.
A host 5xx is retried once per call.
A login or a search that still fails fails the command, because without them the report has no PRs.
A PR whose commits still fail becomes a `warnings` line, and the report prints without them.

**The scope** is this checkout, or the union of:

- `-C <path | name>`, repeatable; a path always works, a name once `F10_ROOTS` is set.
- `--group <name>`, repeatable: a group from `~/.f10/standup.md`.
- `--all`: every checkout under `F10_ROOTS`; with it unset, an error.

Each checkout is read with its own `project.md`: tracker, id format, host.
Checkouts of one repository (a main checkout and its worktrees) share their history, so the repository is read once, from the first of them given.
A checkout that fails (a broken `project.md`, a host CLI that errors) fails the run, named.

**Projects.** A host's issues (GitHub Issues, GitLab work items) belong to their repository, so each such repository is its own project, named after it: `GH-12` in two repositories is two issues.
Any other tracker (a driver, or a declared kind other than the host's issues) is shared: repositories with the same tracker kind and id prefix form one project, named by the prefix, and the same task id in several of them is one task (`ACME-1: svc-a#12, svc-b#40`).
Projects are listed in the order their first repository was given.

**The period** runs since the last standup you reported, in any checkout, so two scopes run the same morning agree.
The report lists the days that had activity (`days`), so Friday to Monday, a working Saturday or a holiday Monday need no calendar.
In a project with working days, work past midnight is under the day before.
Activity is a commit by its author date, a PR of yours opened or merged, a force-push of yours, and a review or merge of someone else's PR.

- A standup reported earlier today gives its own start again: a second report the same day covers the same span, not an empty one.
- With no standup stored, the period starts at local midnight of the last working day before today with activity, looked for over the last 14 days.
  A project with [working days](project-setup.md#working-days) of its own is read on those, and its day starts at its `day_starts`. Over several projects the latest day found is the start.
  With none there, it starts at the previous working day.
- `--since` takes an RFC 3339 time or a `YYYY-MM-DD` date (local midnight) instead.
- `--week` starts at local midnight of last week's Monday and runs to now: the last-week summary for a Monday.

Only `f10 standup mark --since <time> [--at <time>]` moves the stored standup.
`--since` is the `since` the reported standup showed; `--at` is when it was read (default now), and the next standup starts there, so work done between reading the report and marking it is not lost.
The `/f10:standup` skill calls it once it has printed a report over the default period; run it by hand when you report some other way.
Until something marks a standup, every run starts at the last working day.
`f10 standup`, with or without `--json`, never marks, so a script reading the data does not shift the next report's period.

**Your files**, in `~/.f10/`, per person rather than per repo:

- `standup.md`: your settings, YAML frontmatter then free prose.
  `workdays` lists the working weekdays as `mon` to `sun`, default `[mon, tue, wed, thu, fri]`.
  A run with no standup stored reads it, and so does a project whose `workdays` is `on`.
  `groups` maps a name to the checkouts `--group <name>` reads: absolute paths or globs, `~/` expanded.
  A glob keeps the checkouts it matches and skips anything else; a path that is not a checkout is an error.
  Only a run with `--group` reads `groups`.
  An unknown key is an error.
  The prose is for `/f10:standup`, and is where your wording and Deliver adapter are named, and an Assigned adapter where yours should win over a project's.
  A `## <name>` heading naming one of your `groups` starts that group's section, which runs to the next group heading or the end of the file; keep person-wide prose above the first one.
  A section applies on top of the person-wide prose when that group alone is the scope: no other `--group`, no `-C`, no `--all`.

  ```yaml
  ---
  workdays: [mon, tue, wed, thu, fri]
  groups:
    work: [~/code/acme/*]
    oss: [~/code/github.com/amberpixels/r3, ~/code/github.com/amberpixels/k1]
  ---
  ```

  The prose below that frontmatter, with a section for `work`:

  ```markdown
  Keep it short: one line per task, no commit counts.

  ## work

  Write for my lead, outcomes first.
  Deliver: a Gmail draft to lead@acme.example.
  ```

  `--group work` drafts a mail in the lead's wording; `--group oss`, with no section, prints the report in the person-wide wording.
- `standup.json`: the last reported standup, `{"at", "since"}`, written by `mark`.
  It is f10's state, not for editing; delete it to start over from the last working day.

**You** are your git `user.email` and your host login (`gh api user` / `glab api user`), never a name.
A commit is yours when its mailmapped author email equals yours, in any case.
It is in the period when its author date is: a rebase or a `git merge main` replay moves the committer date, not the author date.
A checkout with no host CLI reports commits only.
A host CLI that fails (not logged in, no network) fails the command; it never falls back to commits only.

**Grouping.**

- A commit belongs to the PR whose commit list or merge/squash commit names it.
  A commit on the default branch belongs to the merged PR listing a commit with its author date and subject, which is what a rebase merge keeps.
  Otherwise it belongs to an open PR whose head is the branch it was reached from.
- A PR's task id comes from its head branch, then its title; a commit's from its branch, then its subject, read with the project's id format.
  No id puts the PR or commit in `other`.
- A PR whose base is another of your PRs' head chains under it, listed root first.
  The base `f10 start --after` recorded wins over the host's, which the base's finish retargets to the default branch.
  A chain crossing tasks gives the dependent task `after`.
- Your own PR is reported when you opened or merged it in the period, or it carries a commit of yours from it.
- Other people's PRs go to `reviewed` when you reviewed them or merged them in the period.
  On GitHub a review is any review you submitted.
  On GitLab it is an approval or a comment on an MR that lists you as a reviewer: an MR's notes are read only for those, since reading every MR updated in the period costs a call each.

**States**, least advanced first: `started` (open, no changes yet), `in progress` (a draft), `in review` (open and ready), `shipped` (merged), plus `closed` for a PR closed unmerged.
A task takes the least advanced state among its open PRs and its PR-less commits on a branch other than the default (`in progress`).
With nothing open it is `shipped` when a PR merged or a commit landed on the default branch, else `closed`.
A task merged across repositories combines their states by the same rule, each repository read against its own default branch.

**Work and upkeep.**
Every commit and force-push in the period is `work` or `upkeep`, decided from git and the host, never from a commit message.
Upkeep is:

- `base-merge`: a merge whose second parent is on the first-parent line of the default branch, or of the base `f10 start --after` recorded.
  A merge made on the default branch, pushed or not, or of any other branch, is work.
- `rebase`: a force-push to your PR whose old and new commits, each taken against the PR's base, pair up with the same patches (`git range-diff`, every pair `=`).
  Without the old commits in the local object store it is work: standup never fetches them.
- `files`: a commit touching only lockfiles (`go.sum`, `package-lock.json`, `yarn.lock`, `Gemfile.lock`, `Cargo.lock` and the like), generated files (`*.pb.go`, `*_gen.go`, `*.gen.*`, `zz_generated*`, anything marked `linguist-generated`, Go files with the `Code generated ... DO NOT EDIT.` header) or snapshots (`__snapshots__/`, `*.snap`, `*.golden`), plus the project's `standup.upkeep` globs.
  A manifest such as `go.mod` or `package.json` is work.
- `ci-fix`: a commit touching only test files, at most 30 lines added plus deleted, whose parent's CI was red and finished before the commit's author date.
  It needs a host; with none, or with a parent the host never saw (an unpushed commit), it never applies.

Anything else is work: hiding a real change costs more than listing a small one.
A task is `upkeep` when its period holds at least one upkeep item and no work item; opening or merging a PR in the period is work.
The text report folds upkeep tasks into one `kept up to date` line.
Your own PR is also reported when its only activity in the period is a force-push of yours: a rebase keeps author dates, so it leaves no commit in the period.

**The ledger half.**
The ledger (`~/.f10/f10.db`, [ledger.md](ledger.md)) adds the work that leaves no commit, and what each task waits on.
It is read once per repository: the project's sessions active in the period, by the scoped read.

- **Whose work**: a row counts when it was recorded in one of the repository's checkouts (the main checkout or a worktree of it).
  It also counts when it was recorded in the worktree `f10 start` makes for the row's branch, still matched after `f10 finish` removed it.
  A row no checkout recorded counts when its task is one your commits or PRs already name.
  A batch counts, because its agents run in your worktrees.
  A teammate's clone elsewhere on the machine does not.
- **Period**: a row counts by its time, in the same period as commits, so `--since`, `--week` and the stored standup apply unchanged.
  A task with ledger rows in the period but no commit or PR is reported too, its state `started`.
- **Per machine**: the ledger is local, while git and the host are not, so on a second machine the ledger half is partial and `ledger.scope` says so.

**JSON**, schema 4.
The same history gives the same bytes in the same zone: no run timestamp, every time in UTC (`days` are local dates), every list in a fixed order.
A breaking change bumps `schema`.

```json
{
  "schema": 4,
  "since": "2026-10-14T00:00:00Z",
  "period": "last_standup",
  "days": ["2026-10-14", "2026-10-15"],
  "projects": [
  {
  "name": "svc-a",
  "tracker": {"kind": "GitHub Issues", "prefix": "GH"},
  "repos": [
    {"name": "svc-a", "checkout": "/path/to/checkout", "host": "gh",
     "user": {"email": "you@example.com", "login": "you"}}
  ],
  "tasks": [
    {
      "id": "GH-12",
      "title": "the root PR's title, empty with no PR",
      "state": "in review",
      "class": "work",
      "after": "GH-11",
      "days": [{"date": "2026-10-14", "class": "work"}, {"date": "2026-10-15", "class": "upkeep"}],
      "prs": [
        {
          "repo": "svc-a", "number": 40, "title": "...", "url": "...", "state": "in review", "draft": false,
          "head": "GH-12/x", "base": "GH-11/y", "base_pr": 38,
          "created_at": "...", "merged_at": "...",
          "commits": [{"sha": "...", "subject": "...", "at": "...", "branch": "GH-12/x", "parents": ["..."],
                       "class": "upkeep", "upkeep": "base-merge", "repo": "svc-a"}],
          "force_pushes": [{"at": "...", "before": "...", "after": "...", "class": "upkeep", "upkeep": "rebase"}]
        }
      ],
      "commits": [],
      "blocked": {"kind": "ask", "since": "...", "text": "1. Refactor as agreed? [yes | stop]", "later_commit": "..."},
      "activity": [{"at": "...", "kind": "review", "text": "round 1: 3 fixed, 1 skipped"}],
      "stage": "review round 2",
      "driven": 12,
      "active_minutes": 95
    }
  ],
  "other": {"prs": [], "commits": []},
  "reviewed": [
    {"repo": "svc-a", "number": 41, "title": "...", "url": "...", "state": "shipped", "author": "them",
     "actions": [{"kind": "reviewed", "at": "..."}, {"kind": "merged", "at": "..."}],
     "days": ["2026-10-15"]}
  ],
  "batches": [{"repo": "svc-a", "number": 12, "tasks": 5, "shipped": 4, "needs_you": 1}],
  "put_off": [
    {"id": "FT-12", "title": "...", "reason": "users are on",
     "stage": "ready", "next": "only the merge is left", "at": "..."}
  ]
  }
  ],
  "ledger": {"scope": "this machine only", "contributed": true},
  "warnings": []
}
```

| field | meaning |
|---|---|
| `period` | how `since` was chosen: `last_standup`, `last_working_day`, `since` (the flag) or `week` |
| `days` | the local dates (`YYYY-MM-DD`) with any of your activity in the period, across every repository, ascending |
| `projects` | one per tracker, in the order their first repository was given |
| `projects[].name` | the repository's name, or a shared tracker's id prefix |
| `projects[].tracker` | its `kind` and id `prefix` as `project.md` gives them |
| `repos` | the repositories read for the project, in the order given |
| `repos[].host` | `gh`, `glab`, or `null` with no host CLI (then `user.login` is absent and that repository adds nothing to `reviewed`) |
| `repos[].user` | your git email and host login there; either can differ per repository |
| `repo` | on a PR, a commit or a reviewed PR: the repository it is in; a PR number names a PR only within it |
| `tasks` | by id prefix, then number; a task id seen in several repositories of a project is one task |
| `tasks[].state` | combined across repositories, each read against its own default branch |
| `tasks[].after` | the task its root PR is stacked on; absent when none |
| `tasks[].days` | the local dates with the task's activity, ascending, each with the class of that day's activity alone: a task worked on one day and only caught up with its base the next is `work`, then `upkeep`; a task merged across repositories has the days of all of them |
| `reviewed[].days` | the local dates of your actions on that PR in the period, ascending |
| `tasks[].prs` | per repository, in the order given; within one, chain order: a root, then the PRs on it; roots and siblings by number |
| `tasks[].commits`, `other.commits` | commits on no PR of yours, by author date, then sha |
| `other.prs`, `reviewed` | per repository, in the order given; within one, by number |
| `prs[].base_pr` | the PR whose head this one's base is; absent at a chain root |
| `prs[].merged_at` | absent unless merged |
| `prs[].commits` | your commits on it in the period, by author date, then sha |
| `commits[].at` | the author date |
| `commits[].branch` | the branch it was reached from, remote prefix dropped; the default branch (origin/HEAD, else the host's) for anything it reaches |
| `commits[].parents` | parent shas; two or more is a merge commit |
| `class` | on a task, a commit or a force-push: `work` or `upkeep` |
| `upkeep` | on an upkeep commit or force-push: `base-merge`, `rebase`, `files` or `ci-fix`; absent on work |
| `prs[].force_pushes` | your force-pushes to it in the period, by time, then after-sha |
| `reviewed[].actions` | by time, then kind |
| `tasks[].blocked` | what the task waits on when the period ends, and `since` when: `ask` (an ask with no answer yet, the question in one line), `halt` (its batch halted it after its run's last word, with the skill and reason) or `failed` (its run stopped `failed` or `partial`, with the step and the note, such as a red verify or CI); absent when nothing |
| `tasks[].activity` | the steps run in the period, by time, each once a day: `plan` (saved or superseded), `debug` (cause found, cause unconfirmed, or run), `spike` (report saved), `review` (`round 2: 3 fixed, 1 skipped`, or `round 2 opened`) and `judge` (the verdict and its subject) |
| `tasks[].stage` | where the run left the task, in words: `planned, not started`, `planning`, `review round 2`, `waiting on CI`, `waiting on <base>`, `shipping: <step>`; absent when the run has nothing `state` lacks, as after a finished ship. `state` keeps its values, because the carry-over and the classes read them |
| `tasks[].driven` | the number of the newest batch that lists the task and ran in the period; absent when none |
| `tasks[].active_minutes` | the task's active minutes in the period, counted as `f10 stats` counts them, waits on you left out; always present. The `/f10:standup` skill renders it only when your `standup.md` asks for it |
| `tasks[].blocked.later_commit` | on an `ask`: the sha of the task's first commit authored after it, which may have settled it while the ledger still holds the ask open; absent when none |
| `batches` | each batch that ran in the period (created in it, or with a task your ledger rows show active in it), with its number, its task count, the tasks shipped and the tasks that ended needing you; a task the report shows `shipped` counts as shipped whatever its outcome in the batch, because a batch that stops before finish ends non-zero on a PR merged later. Schema 2 named this key `drives` |
| `put_off` | per project: the tasks taken off [Now](#now) in the period and still off it, the newest first. One put off earlier is among the candidates alone, unless its date is still ahead. In a project with working days an entry also has `back_on` (the date it is on the table again), `day_named`, `window`, and `back` once that date came. `reason` is the person's, empty when they gave none, and `at` is when. `stage` and `next` are how ready it was. A task the report itself reads as `shipped` or `closed` is left out. `title` is empty for a task with no activity of yours in the period. Always present. Schema 3 named this key `moved` |
| `warnings` | one line per PR whose commits or force-pushes the host did not return after a retry, such as `svc-a#40: commits not read: gh: HTTP 504`; the report printed without them. Always present |
| `ledger` | present when a ledger exists: `scope` is always `this machine only`, and `contributed` says whether the ledger added anything to the report |

## Board

`f10 board` has two views.
The default is **the feed**: what changed in a calendar window, one row per request or task in one of five groups, `started`, `updated`, `reviewed`, `finished` and `new tasks`, and one line counting the open requests with no commits, reviews or status changes in the window.
`--state` is where every task of the project stands: done lately, in progress at which stage and who owes the next move, and what comes next.

**The window** is the argument (`f10 board yesterday`) or `--since`, never both: `today`, `yesterday`, `last-workday`, `this-week`, `last-week`, a `YYYY-MM-DD` date (that day), or an RFC 3339 time (from then until now).
[years](https://github.com/amberpixels/years) reads each one; weeks start on Monday, and working days are the `workdays` in `~/.f10/standup.md` (Monday to Friday by default), read only by the default and `last-workday`.
With no window the feed shows **today**, or the last working day while today has no activity yet, so a Monday-morning run shows Friday; the header names the span and says when it fell back.
Over a scope every project shares the span.
With `--state` the window sets where `done` rows start, seven days back without one.

On GitHub the feed asks the host once per repository: one GraphQL search for the requests updated since the window's start, each with its newest 100 timeline events since then (commits with their parent count, force pushes, reviews, ready for review, review requests, merges, closes), paged as needed, and the count of open requests nobody touched.
On GitLab it lists the merge requests updated since and the open ones nobody touched, then reads the commits, notes and versions of the touched ones alone, eight at a time.
The earlier requests of the tasks a request started in the window are read to tell a follow-up from a first request: one more GraphQL call on GitHub, searching titles and head branches; one list per task on GitLab, whose search reads titles only.
`docs/board.md` holds the groups' rules.

Each view reads three sources, each failing on its own: the host (the feed's activity; for `--state`, open requests and the ones merged in the window, their commits, reviews, checks and mergeable state), the tracker (open tasks through the driver's `list`, else the host's issues, up to 100), and this machine (for `--state`: live runs, worktrees, branches, plans, findings, verdicts, the ledger, Herdr's workspaces; the feed skips it).
A failed source is printed first with its error, and every other row still renders.
A checkout with no origin remote is **local only**: no host, no tracker but a driver, and the line says `local only` instead of two failures; its feed is its branches committed in the window.
It writes nothing to the host.

**The scope** is this checkout, or the union of `-C <path | name>` (repeatable), `--group <name>` (repeatable, a group in `~/.f10/board.md`) and `--all` (every checkout under `F10_ROOTS`, with it unset an error, plus the `repos` the file watches), as `f10 standup` takes them.
Each project is collected on its own, a few at a time: one that cannot be read (a `project.md` that does not parse, a host CLI that errors) shows every source failed with the error, and every other project renders.
Checkouts of one repository are read once, from the first given; a repository named outright that a checkout already covers is dropped.

- `--all` or `--group` prints one line per project. The feed's line counts its rows per group and the quiet requests, under one header naming the shared span; `--state`'s is `<n> in flight` (rows under `in progress`), `<m> waiting on you` (those whose next action is a command: an ask to answer, a review to resolve, a merge to finish, a plan to ship), `oldest <key> <age>` (the in-flight row with the earliest `last_activity`), then any failed source; `nothing in flight` where that is so, and `failed` with the error for a project nothing could read.
- `--detail`, or a scope of more than one `-C` with no `--all` or `--group`, prints every project's rows under a heading with its name; one `-C` prints the board as this checkout's.
- `--by person` prints rows grouped by `who.person` across projects, a heading per person, the unresolved last under `nobody`, each row naming its project.
- `--json` over several projects (`--all`, `--group`, more than one `-C`) prints a JSON array of Board documents, one per project in scope order, each the version 4 document `docs/board.md` specifies; one project, this checkout or one `-C`, prints one document. A server run every few minutes reads each board's `sources[].took_ms` for the cost of a run.

**Your file**, `~/.f10/board.md`, YAML frontmatter then free prose, an unknown key an error:

- `groups` maps a name to what `--group <name>` reads: absolute paths or globs (`~/` expanded) as `standup.md` has them, and repositories with no checkout written as `host/owner/repo` (`github.com/acme/widgets`).
  Each file owns its `groups`; the board never reads `standup.md`'s.
- `repos` lists repositories watched with no checkout, read with `--all`: a string `github.com/acme/widgets`, or `{repo: ..., prefix: WID}` where the name derives the wrong task id prefix.
  `github.com` is read with `gh`, `gitlab.com` with `glab`; another host says which with a `gh:` or `glab:` prefix (`glab:git.example.com/acme/widgets`), and a GitLab host off gitlab.com needs `GITLAB_HOST` for its API calls.
  Such a repository renders from the host and its issues alone, its local source skipped, as `--remote` reads.
- `people` maps one person to the identities the sources know them by: `{name: ann, tracker: Ann Lee, host: annl, emails: [ann@acme.example]}`, every key but `name` optional.
  A row's `who.person` is the tracker assignee's person, else the request author's, else the first committer's; without a map, or with none matching, it is that identity as the source spelled it, so a tracker name and a host login stay two names until the map joins them.
  Where the tracker is the host's issues the assignee is a login, which `host` claims as well, so `tracker` is for a tracker of its own.

  **Your tracker name** is learned where the map does not give it, so your own work is known with no map. It is the assignee of the open tasks whose requests your host login authored. The saved board keeps it once those requests merge, until something on the board contradicts it.
  A name another login authored a request under too is left out, and so is one the map gives to somebody else. With two names left none is taken, because a wrong one would make a teammate's whole backlog yours.
  Where nothing gives the name, the Tasks page and `f10 now candidates` say so, with the entry to write.
  When your only request is on a teammate's task and they have none of their own, their name can be taken for yours. It stays so until they author a request under it. An entry that gives the name to them (`{name: ben, tracker: Ben Kay}`) corrects it.

  ```yaml
  ---
  groups:
    work: [~/code/acme/*, github.com/acme/infra]
  repos: [github.com/acme/widgets]
  people:
    - {name: ann, tracker: Ann Lee, host: annl, emails: [ann@acme.example]}
  ---
  ```

- With `--state` the host is asked for the open and the merged requests and for every branch.
  It is also asked for the commits of the requests nothing else names a task for, and for the declared remote reviewer's reviews on the open ones.
  The commits and the reviews take a query per batch of requests and never a call per request, but for a GitLab check reviewer's jobs (`docs/board.md`, **Sources**).
  The host, the tracker and the checkout are read at the same time.
- With `--state` and no window, a source that fails shows the rows it last read.
  Its line says how long ago that was, as in `host  failed  <error>  showing what it read 12m earlier`.
  The line of the host or the tracker then says that a later `f10 board` reads it again.
- `--remote` reads the host and the tracker only: what a viewer without the checkout sees.
- `--json` prints the Board JSON, the contract every renderer reads; `docs/board.md` is its spec, the stages and their rules included, and `docs/board.schema.json` its schema.
- `--html` prints one static page: the Board JSON embedded, drawn by a renderer inlined in the page, so it opens from disk with no server and no network and can be attached or hosted as is.
  The page draws one project: over several (`--all`, `--group`, more than one `-C`) it is refused.
  The page shows the feed's span, groups and quiet line, or every row with its stage, `stage_from` and next action, and the failed sources; it draws the same rows from the same JSON as the terminal and decides no group or stage.
- `--out <path>` writes `--json` or `--html` to a file instead of stdout.

A feed row says what happened (`opened`, `3 commits, merged main`, `approved by bob`, `merged`, `abandoned`), who owes the next move where a review left one, and where the group came from: `host` for a merge, a close or an opening, `trace` for a commit's `Step:` trailer (`docs/traces.md`), `tracker` for a new task, `guessed` for the rest of the host's facts.
A task with several requests is one row, led by the latest opened, its summary naming how the others relate (`opened, follow-up to #80`, `merged (replaced #175)`, `merged in 2 PRs`) and its request column listing the parts (`#176 + #180`).
A state row's stage says where the task is (`asks-waiting`, `blocked`, `ready`, `in-review`, `pr-open`, `implementing`, `planning`, `planned`, `merged-unfinished` (merged, its worktree still on disk), `next`, `done`) and `stage_from` where the evidence came from: `local` for this machine's state, `trace` for the traces the project left on the host, `tracker` for a `next` row, `guessed` for the host's own facts alone.
On a repository nothing ever traced, read with `--remote`, every in-progress row is `guessed`.
The next action is a command where one exists (`f10 finish FT-71`, `/f10:resolve FT-71`), else a sentence.
Rows draw under `in progress`, `next` and `done`; a task waiting only on its unmerged base, with nothing of its own started, stays under `next`, after the tasks that can start now.
Inside a session, `/f10:board` runs the command with the same flags and prints its output; with `--state` it offers the rows whose next action is a command: the in-progress ones one per line, the `next` group as one line for its first task (`f10 start <id> and <N> more`), running none.

## Web

`f10 web` opens the UI in the browser at the project's Tasks page, signed in as this machine's user.
`--now` opens Home instead. `--link` prints the link and opens nothing.
The link names the project by its short name, such as `/widgets/tasks` ([Addresses](web.md#addresses)). While an older daemon is still running, it has the checkout's path in `p` instead, which that daemon's page reads.
It needs no Tailscale and no device token.
[f10 web](web.md) describes the listener, the link, the session and the pages.

## Now

**Now** is the few tasks on a project's table, and f10 web has a page of it.
It is one standing list with no date, so midnight, a week away or another time zone takes no task off it.
It holds the tasks in order, each in a group, with what must land before it, and it lists the candidates to add.
`/f10:now` proposes tasks for it from the board, the requests and the handoffs, and the page lets a person change it.

- **Working days.** A project can have them, with `workdays` in its `project.md` ([project-setup.md](project-setup.md#working-days)). Its list is then read by the day, and nothing about a day is stored in it:
  - The print starts with the date, and counts what was finished today.
  - An unfinished task of an earlier day says since when it is left over.
  - A task put off is back on the next working day, or on the date you named. It then says when you put it off and why, and is left over from the first day after that somebody worked.
  - A task can have to be done today, or have a window to land in. A window that closed on an earlier day is said to be missed, and no longer moves the task.
  - Work past midnight belongs to the day before, until the project's day starts.

  Without working days there is no date anywhere in Now, and a command that needs one is refused.
- **How a task joins and leaves.** A task joins when a proposal or a person puts it in, or when somebody starts it. It leaves in one of these ways:
  - It is finished: its request merged, or `f10 finish` closed it with no request.
  - It is closed on the tracker, or closed as won't do. That is not counted as finished.
  - It is put off. It then heads the candidates, with the reason and since when.
  - It is sent back to the candidates.

  A request closed unmerged keeps its task in Now, shown as closed, because it can be reopened.
  A task with a later part still to do stays, even before that part has a request.
  A task that is opened again after it ended is a candidate once the board was read since, and a proposal can place it.
- **A started task joins by itself.** It joins as its agent opens, whether the start came from a terminal, from f10 web or in a batch. It counts as your own choice, as `f10 now add` does.
  - Each subtask of a parent joins as its own agent opens, and the parent does not. A task still waiting for its base or for a free place is not in Now yet.
  - A bundle joins as one task.
  - A PR you pick up joins. `--plan` on a task and `--discuss` do not, because nothing would take the task off again.
  - A task you take off stays off while its run goes on. Starting it again brings it back. While its batch still runs, that works for a batch of one task. With several, the same line only follows the batch, and so does one with `--follow` or `--parallel`. `f10 now add` then brings the task back. `f10 resume` and a restart of the daemon go on with the same run, so they do not. `/f10:resume` brings it back only when it starts a new batch.
- **A proposal takes nothing off.** It adds tasks and refreshes the note, the group and the rest of the ones it names. A task it leaves out stays as it was.
  It cannot bring back a task the person put off or sent back: naming one is refused, and only the person's own add does.
- **What stands still.** Now says when nothing has happened to a task for a week, and when more than ten tasks are open. Something happened when the board saw activity on the task or f10 recorded something about it. It only says so, and takes nothing off.
- **Whose work.** Now holds the person's own tasks and the teammates' ones they took over by starting them on this machine.
  A proposal that places any other teammate's task is refused, naming the entry, unless the person added that task themselves, on the page or with `f10 now add`.
  A teammate's task that an earlier proposal placed leaves Now on the next read. One line on the page and in `f10 now` names it and whose it is.
  It stays when you added it or have a task in its bundle. It also stays once it is finished, and while the board cannot tell that it is somebody else's.
  A task nobody is named on, with no assignee, no request and no commit, is nobody else's and counts as the reader's.
  A board that cannot tell who its reader is, with no host login and no git email, counts every row as theirs.
- **The order comes from the facts.** The daemon orders the open tasks on every read, from the board as it stands:
  1. With working days, a task that must be done today comes first, the one with the earliest time leading.
  2. A task that does not wait comes before one that waits for another person or for a date.
  3. Then the least work left, by the task's step. Inside a step, a task nothing holds comes before one whose checks still run, and that one before a task an agent can settle.
  4. Then the smaller task by its [size](#task-size), one not known counting as medium, and then the smaller change.
  5. Then the proposal's own order.

  A conflict, a red check, an open finding and changes a reviewer asked for are things an agent settles. So each of them moves a task behind the clean ones of its own step and never further. The page offers to send the task's agent the command that settles it.
  Waiting is a requested review, a base, the host's merge rules or a judge's verdict. [board.md](board.md) lists them under `holds`.
  Three things hold over that order. A task never comes before one it must land after, a pinned one included, and a task that must land first is as urgent as what waits on it. The task marked next is never one that another unfinished task of Now must land before. A task marked as deploying alone keeps the place the proposal gave them. A person's own order holds against every fact, until they give it back with "Order by what is closest to done".
  So a task whose branch was caught up and turned green moves up on an open page with no new proposal.
- **The groups.** `merge now`, `settle first` and `waiting` are read from the same facts on every read, and a proposal that names one of them is read as having given no group.
  A task's group is the one the person chose. With none, it is `waiting` where the facts say so, and otherwise the proposal's own. With none of those, it is `merge now`, `settle first` or `in progress`.
  A task the board does not hold keeps its group as written.
  `to start` is a proposal's group for tasks to begin with. Proposals once called it `start today`, and Now reads that name as the new one.
- **A note that is no longer true.** A proposal can say which holds a note is about (`note_while`). Once none of them holds, the page folds the note away as no longer true and `f10 now` leaves it out. A note with no `note_while`, and one the person wrote, always shows.
- **Candidates.** The candidates are the pool of tasks that could join Now, and Now is picked from them. They come from five places, and each one says which:
  - `put off`: a task you put off. These come first, the newest at the top.
  - `open PR`: your own open requests, and the ones you took over.
  - `in progress`: a task of yours past the idea with no request yet.
  - `backlog`: a task in a tracker status the project names as its backlog, when it is yours or nobody's.
  - `waits for`, `subtask of` or `follow-up of` a task: a task in a deeper backlog status that is tied to open work.

  A task in Now, a finished one and a teammate's are left out. A task you sent back is among them again, marked as sent back.
  After the ones put off they come closest to done first, and among equal steps the higher priority leads. The pool lists 50 by default, with the count of the rest, and Now carries its first eight.
  `candidates` in `project.md` names the statuses, and a project that names none gets its tracker's default ([project-setup.md](project-setup.md#candidates)).
  The tracker's backlog is read with the board and kept with it, so the pool is built from saved data with no call to the host or the tracker.
  The page draws that saved pool at once. When the tracker was last read more than ten minutes ago, or never, it then asks for one full read of the board and draws the pool again. "Read the tracker again" asks for one by hand.
- **Not a candidate.** A person can mark a task as not a candidate. It leaves the pool and is listed apart, where it can be brought back. It comes back by itself when its priority or its status changes, or when a request opens for it. The mark is a row in this machine's ledger: nothing is written to the tracker, and a teammate never sees it.
  A proposal that places a hidden task is refused, naming the entry, unless the person added the task to Now themselves.

- **A bundle is one task.** A PR that delivers several tasks is one task of Now, named by its lead.
  It is one key or block on the timeline and one row, which opens to its members ([board.md](board.md#bundles)).
  Each member has its own bar and its own sign-off, and the row's line counts them, such as `11 tasks ship together: 9 accepted, 2 waiting`.
  A bundle is as far as its least advanced member, so with a sign-off missing it is in `waiting` and its move names the task and the person.
  A sign-off is recorded with a tick, in the bundle's opened row on Now or on the lead's page. The same two places name who has to accept a task. A task is added to the bundle there too.
  A proposal names a bundle by its lead. One that names a member, or several, reads the same.
  The lead's own entry stands for the bundle, else the first member's.
  That entry keeps its note and what it lands after.
  Nothing is rewritten for it, because a task proposed alone can join a bundle a day later.
  A change made on the page names the lead and goes to the entry that stands for it.
  When the bundle's PR merges, the task is finished and every member under it is done. A member's own PR, merged into the bundle's branch, lands nothing.

- **Where it is kept.** Nothing stores Now whole. It is folded from the ledger's `now_*` rows ([ledger.md](ledger.md#now)), so every change stays on record and every browser reads the same list.
  The ledger is this machine's, so Now is too: another device reads it through this machine's daemon.
- **From the Day to Now.** Before Now a project had a **Day**, a plan for one date. Nothing has to be moved by hand.
  Now starts with the unfinished tasks of the last saved Day and of any Day saved for a later date, with what the person had set on them. The other tasks that were put off head the candidates.
  Saved Days stay readable, and nothing writes a new one. A client from before Now is refused with what to do, whether it reads today's Day or changes one.
- **What a person changed stays.** A proposal and a person's change are different rows.
  A group, a note or a "must land before" list a person set is kept under every later proposal and while the task is put off. It ends when the task lands.
  A task they removed stays out, and one they added stays in.
  Once a person reordered the list their order holds, and a task a later proposal brings goes after the last task it must follow, else to the end.
- **`f10 now`** prints Now. `--json` prints it as the API's `Now` message.
  Each task is named title first and id second, and the open ones are numbered from 1.
  What finished since the newest proposal, or today with working days, is one line with its count.
- **`f10 now add <task>`** puts a task in Now as the person's own choice, as the page's "Add to Now" does. No proposal takes it out. With working days, `--must` says it must be done today.
- **`f10 now put-off <task>`** takes a task off, to the top of the candidates. `--reason` says why. How ready it was is kept with it.
  With working days it is back on the next one. `--to <date>` names a later date, and `--before <HH:MM>` or `--window <HH:MM-HH:MM>` says when it should land then, in `--zone` or this machine's zone. A time that would bring the task back at once is refused.
- **`f10 now remove <task>`** sends a task back to the candidates, with an optional `--reason`.
- **`f10 now finished [<date> | <from>..<to>]`** lists what landed on a date or in a range, by when it landed, and today with neither. `--zone` names the zone the dates are in, this machine's by default. With working days the dates are the project's, so a merge at 01:00 counts for the day before, and `--zone` is not used.
  `--day <date>` prints the Day that was saved for a date before Now, as it stood.
- **`f10 now candidates [<query>]`** prints the pool, each task with its bar and why it is there. A query narrows it by id, title, status, priority or reason. It also reaches the tasks past the pool's limit and the hidden ones. `--hidden` lists the tasks marked as not candidates, and `--json` prints the API's answer.
- **`f10 now hide <task>`** marks a candidate as not a candidate, and **`f10 now unhide <task>`** brings it back.
- **`f10 now inputs --json`** prints what a proposal is made from, in one call.
  `rows` are the person's own tasks on the state board and the ones they took over, marked `taken_over`.
  A row the person marked as not a candidate carries `not_candidate`, and one they put off or sent back carries `off`.
  Each has its request, checks and review counts, and the `holds` that keep it from merging.
  A row also has the path of its handoff file where one exists.
  `now` is the list as it stands, where `yours` on a task names what the person set and `held` lists what they put off or sent back.
  `candidates` is the pool the page shows. Each task has its `why`, its `rule` and its tracker `priority` and `status`. A related one also has the `related` task. No hidden task is in it, and `candidates_more` counts the ones past the pool's limit.
  It reads the board fresh.
- **`f10 now propose <file | ->`** saves a proposal read as JSON, with two keys.
  Each entry of `groups` has a `name` and a `reason`.
  Each entry of `tasks` has a `task` and a `label`, the short name the page's timeline prints where the title does not fit.
  Where they apply, an entry also has a `group`, a `note` with its `note_while`, `after` and `alone`.
  The daemon adds each task's request and the size of its change.
  It refuses a key it does not know, a task the project does not know, a teammate's task the person did not add, a task marked as not a candidate, a task put off or sent back, one that is finished or closed, a `note_while` word that is no hold, and a task named twice.
  It also refuses a `window` and `must`, because both need a date.
  A label is refused when it is longer than 40 characters, holds a line break or is the label of another task in the proposal.
  Each refusal names the entry.
- **Merged comes from the host.** A read with a check asks the host about the requests of Now's tasks and of the ones put off, in one query, and records each one that merged or closed unmerged.
  A task that ended with no merge on record, such as one the tracker closed first, stays asked about for 14 days, so its merge still counts it as finished.
  A request closed unmerged is shown as closed and stays asked about, because it can be reopened and merged.
  The daemon asks for one project at most once in 20 seconds, however many pages are open.
  An open page needs no check of its own after the first, because the daemon reads the host for it ([f10 web](web.md#how-it-stays-current)).
  The same read records what landed.
  A check asks about these requests alone, so `f10 now` with no page open never reads the rest of the board.
  A task proposed before it had a request takes the one the board found since.
  A host that fails leaves Now as it was and names the failure.
- **The page** is f10 web's Home (`/home`). [f10 web](web.md#the-pages) has what else is on it: the oldest question, Next up, Running apps and Just finished. One line under the title counts what needs you, what is with agents and what waits.
  - **The timeline** is off until you turn it on under View, or the project's [layout](web.md#layout) names it. It is the planned tasks in merge order, numbered. Colour says whose move a task is. Yours is yellow and an agent's is blue. One that waits on others is dashed, and one with no known move is plain. The next task has a ring.
    A click opens the task's page. Hover or focus shows the whole title, the size and the move. The merged tasks are one mark with their count, and a click on it goes to Just finished.
    It wraps onto more rows, so it never scrolls sideways and leaves no task out. A task whose request closed without a merge is in the list alone. A phone draws no timeline.
  - **Line** is a key per task, as big as the task. Up to three small neighbours share a stop. Small tasks show their short name, and so does every task past nine stops.
  - **Blocks** is the same order in steps. Tasks in one step can merge in any order, and a new step starts where a task has to wait.
    A step's name says for what: "After 6", or "Then" behind a task that ships alone. "Waits for 3" is a task that a hand order puts before the one it must follow.
    A column holds three small blocks, two medium or one large, and a very large one takes two columns. Past eight columns a medium block is drawn as a small one.
  - **A size** is how big a task is, not how long it takes. [Task size](#task-size) says who sets it. A bundle is very large. A task with no size is drawn as medium, and says "Size not known".
  - **View** (`V`) chooses the timeline, Off, Line or Blocks, and lists the tasks by whose move they are or in merge order. The browser remembers both choices, for every project. A project's own page has no View.
  - **The task on your move** is a panel: the first one in order whose move is yours, with its reason, its note and one key. Its tab says "Next: your move" when it is also the task marked next.
  - **The rest** is listed under Now by whose move it is or in merge order. By move, yours come first, then agents', then the ones that wait.
  - **A task's key** is the one thing to do next. It merges and finishes, starts the task, sends its agent the next command, or has the agent fix what holds it. While its agent asks something the key is "Answer" and nothing is sent, because a command sent then would be taken as the answer.
  - **Finishing** shows what the finish would do, the request, its head and its checks first, and merges only on "Confirm and merge", as on the task's page. `M` opens it for the panel's task. Where only a person merges, the key opens the request.
  - **Editing** needs the `day` scope. It moves a task up or down in the merge order, changes its group or note, puts it off with a reason, or sends it back to the candidates. "Add to Now" at the top, or `/`, adds a task by id or title.
  - **What stands still** has a line of its own on the task ("Nothing happened since 18 Dec"), and the page says when many tasks are open.

  What was finished has a page by date ([f10 web](web.md#the-pages)), where a saved Day opens as it stood and takes no change.
  The page asks the host on opening, and the daemon reads it while the page is visible.
  It reads Now again when the event stream brings a row that can change it, and when a run of one of its tasks starts, moves on, asks or stops.
  So a merge on the host and a change on another device both show with no click.
- **A device token** made before the `day` scope existed reads Now and cannot change it. `f10 remote token add <name> --scope read,day` makes one that can.

### The morning's pick

A **pick** is the question one `/f10:standup` run asks about what comes next: the tasks it offers, each with why, and its report.
It is answered once, in f10 web or in the chat, and the first answer wins.
The answer fills the report's Next section, and each ticked task goes into Now of its repo as the person's own choice, so no later proposal drops it.

- **Where it is kept.** A pick is a file under `~/.claude/f10/picks`, beside the inbox and outside every project, because one pick can span projects. `F10_PICKS_DIR` names another place.
  It is not an ask: it is not listed by `f10 inbox`, not counted on the status line, and no prompt typed in a pane answers it.
  A closed pick is kept for a week and an open one for a day. A new pick from a checkout cancels that checkout's older open one.
- **`f10 now pick open <file | ->`** saves an offer read as JSON, prints `pick: <id>` and `link: <url>`, and opens the link. `--link` opens nothing.
  The offer has `report`, the standup's text as markdown with one line `<!-- next -->` where its Next section goes, and `projects`.
  Each project has a `name`, a `heading` line for its tasks in the Next section, and `tasks`.
  Each task has five fields:
  - `task`: its `id`, `title` and `url`.
  - `checkout`: the main checkout of the repo whose Now it goes to.
  - `section`: `near` for close to done, `start` for a candidate.
  - `why`: one line on why it is offered.
  - `line`: its line of the Next section.
  The daemon adds each task's request from the saved board and ticks a task Now already holds.
  A task no source on this machine knows is taken by the title the offer gives, which the daemon remembers.
  It refuses an offer that is wrong in any of these ways, naming the entry:
  - a malformed id, or a task with no title
  - a task or a project named twice
  - an unknown section
  - a checkout that is no project
  - a report with no Next marker

  Two outcomes open no pick:
  - `page: none - <reason>`, with exit 0, means no page can open. That happens when the daemon serves none, no opener is on PATH, or the browser failed. Nothing is saved, and the standup asks in the chat.
  - `answered: <id>` means this checkout's last pick was answered on the page today and no standup has read that answer. Nothing new is opened, and `f10 now pick wait <id>` prints the answer.
- **`f10 now pick wait <id>`** blocks until the pick is answered or cancelled, reading it every two seconds.
  It then prints how the pick closed, as JSON:
  - `id`: the pick's id.
  - `state`: `answered` or `cancelled`.
  - `way`: `page` or `chat`.
  - `picked`: each a `project` and its `tasks`.
  - `text`: the report as the person left it.
  - `failed`: each ticked task Now did not take, with why.

  On a pick already closed it prints at once. It waits two minutes for a daemon that stopped, which covers a restart.
  Its reads are what the page shows as a standup waiting. Only a read over the daemon's socket counts as one, so a device that may only read a pick never marks an answer as taken.
  After an answer from the page it reads once more, up to three seconds later, so `failed` is complete.
- **`f10 now pick answer <id> <file | ->`** answers from the chat, with `picked` and `text` read as JSON, and prints the same JSON with `won`.
  `won: false` means the page answered first, and the JSON is the page's answer.
- **`f10 now pick cancel <id>`** closes an open pick with no answer.
- **The page** (`/pick?id=<id>`) lists each project's tasks close to done, then the ones to start.
  Each task is named, with its request, its reason and a checkbox. A device that may not answer sees the tasks with no checkboxes.
  "Write the report" shows the report with its Next section filled from the ticks, to edit, beside a rendered preview. "Confirm" sends the ticks and the text.
  Going back keeps an edit while the ticks stay the same, and the page says the text will be written again when they change.
  The page reads the pick again every five seconds while it is visible, because a pick writes no ledger row. An answer given in the chat then shows read-only.
  When the pick ends while a text is being edited, the page says the text was not sent and keeps it to copy.
  `/pick` with no id opens the newest open pick and stays on it. Once that one is closed, a newer pick is offered as a link.
  When no standup has read an open pick for twenty seconds, the page says nobody is waiting. An answer given then is kept for the next `/f10:standup`.
  Once a standup has read the answer, the page says the standup has it, however long ago that was.
  Home links an open pick.
- **Scopes.** Reading a pick needs `read`. Opening, answering and cancelling one need `day`.

## Bundle

`f10 bundle` prints the tasks one PR delivers and changes who they are and who has to accept them.
A bundle is a lead and its members ([concepts.md](concepts.md#start-vocabulary), [board.md](board.md#bundles)).
The list is the branch's own record, `branch.<name>.f10-tasks`.
The PR's title and body, every task lookup and finish read it, so no second list can disagree with it.
The PR's state block carries it to other machines.

- **`f10 bundle`** prints a line per member: its id, how far it is by itself, its sign-off and its title.
  The bars and sign-offs are the saved board's. Until its next read holds a change, the ids alone are printed, as the record has them.
  `--of <task>` names the bundle by its lead or any member, here and in every command below. Without it, the bundle is the one of the branch checked out here.
- **`f10 bundle add <task>`** records a task as shipping with the bundle.
  The agent that brings another task's work into the branch runs it, and so can a person.
  A member is listed once. A task another bundle lists is refused, because one task ships with one PR.
- **`f10 bundle remove <task>`** takes a task out.
  The lead stays, because the bundle is named after it. A task whose own PR merged into the branch stays too, because its code is in the branch whatever the list says.
- **`f10 bundle sync`** reads from the host the PRs merged into the bundle's branch and adds their tasks, a PR merged into a branch that was itself merged in included.
  `f10 pr view` of the branch's own PR, `f10 pr create` and `f10 finish` run the same read, so a description and a merge never miss a task.
- **`f10 bundle signoff <task>`** records who has to accept a task, or that they did.
  `--by <person>` names the person, and `--none` says nobody has to. `--given` records the acceptance, and `--withdraw` takes it back.
  `--given` on a task nobody has to accept is refused: name the person first.
  Naming another person leaves the sign-off owed again.
  A sign-off belongs to the task, so it stays when the task moves to another bundle, and a task shipped alone can carry one.
  It is kept in this machine's ledger ([ledger.md](ledger.md)), so another machine's board does not see it.
- **Scopes.** Changing a bundle or a sign-off needs `day`.

## Services

A **service** is a command a project runs while a task is worked on, such as its web app, a worker or a renderer.
The project declares its services in `project.md` ([project-setup.md](project-setup.md#services)).
`f10 service` starts, stops, lists and reads them.
Every start goes through the daemon, so a server started by a person, by an agent and from f10 web is one entry with one address and one log.

- **The task** is the branch's, or the one `--task` names. In the main checkout with no task, a start runs the shared services alone, and a service that runs once per task is refused until `--task` names one.
- **The port** is the one the service declares: a fixed number, a free one, or `task`. A `task` port is the service's `port_base` plus the task's number, or the number itself under `port_base: 0`. A second task's server therefore runs beside the first on a port that can be guessed. The command reads its port as `$PORT`. It reads as `PORT_<NAME>` the port of each other service that is up or is started by the same command. The shared services start first.
- **A taken port** refuses the start with what holds it: the command, its pid and its folder. The refusal names the task too when that folder is a task's worktree. A port f10 gave to another service of the project is taken before that service listens on it, and the refusal names the service.
- **The command's environment** is the one your interactive login shell gives, read once per start, so a tool your shell's rc file puts on `PATH` is found. It is not the environment of whoever asked for the start. A variable the service needs is declared under its `env`.
- **Ready** is the service's `ready` check: its port answering, an http path answering below 500, or a log line matching a pattern. `--wait` returns once it passes.
- **The log** is a file, at most 10 MB with one earlier file kept. A followed log asks again from where it stood when the daemon goes away, so a daemon restart or upgrade does not end it. No line is lost or printed twice across it. That holds in a terminal, in a pane and on a tailnet page. A page on this machine needs `f10 web` again, because its session ends with the daemon. The end of the earlier log can be missed when the service is started again or its log is moved aside at its limit. That is likeliest while no daemon runs. The service has no terminal, so a tool colours its output only when a variable tells it to.
- **A pane is a view.** Beside an agent, a start opens a pane that follows each new service's log, unless `--no-pane` or `panes.commands: background` says otherwise. Closing the pane stops nothing, and `f10 service show <name>` opens one for a service already up.
- **A daemon restart or upgrade** stops no service. Each one runs under a small process of its own that the daemon only starts, and the next daemon reads the same records. Under the installed systemd service that process starts in a scope of its own (`systemd-run --user --scope`), because the unit's stop kills everything left in the unit. Where no user session bus is reachable, or systemd refuses the scope, the service starts without one, and a restart of the unit then ends it. After a reboot every service reads as `gone`, and none is started again.
- **A server started outside** f10 is listed too. It is found by its listening port and its process's folder, which must be inside one of the project's checkouts. It has an address and no log, and f10 never stops it.
- **Finishing a task** stops its services before the worktree goes, and names a server started outside that still listens from it. A shared service is never stopped by a finish.
- **From another device**, listing is under the `read` scope. Starting, stopping and reading a log need the `servers` scope, which no token made before it carries: `f10 remote token add <name> --scope read,servers` makes one.

The states are `not started`, `starting`, `ready`, `exited`, `stopped` and `gone`.
`exited` carries the command's code.
`gone` is the state of a service whose process vanished with no last word.

## Atlas

`f10 atlas` prints what each of your public projects is, how it has moved and how they connect.
Each aliased private project shows as an anonymous node.
For each project it prints what `~/.f10/atlas.md` declares: role, status, tagline and links.
It also prints what the project's checkout says: language, first and last commit, and commits per month.
It adds the latest tag and the dependencies.
`docs/atlas.md` specifies the Atlas JSON and the declared file, and `docs/atlas.schema.json` is its schema.

**The scope** is the board's: this checkout, or the union of `-C <path | name>`, `--group <name>` and `--all`.
`-C` and `--group` are repeatable, and a group is one in `~/.f10/board.md`.
`--all` is every checkout under `F10_ROOTS`, and with it unset it is an error.
A linked worktree counts as its main checkout, and a group entry naming a repository with no checkout is skipped, because the atlas reads local history only.

**What is printed** follows the privacy rule in `docs/atlas.md`:
- A project whose entry says `public: true` is printed in full.
- A private project whose entry gives an `alias` is printed as an anonymous node: its alias, its kind and its edges, nothing else.
  Only its manifests are read, never its history.
  So nothing of its name, remote, path or rhythm reaches the document.
- A project with no entry, or a private one with no alias, is dropped and never read.
The declared file is checked whole on every run.
An unknown key or status, a bad or repeated alias, or a key matching two checkouts fails the run naming the entry.
With `F10_ROOTS` set, a key or a link that names no checkout under any root fails too, because it is a typo.
One naming a checkout outside this run's scope is skipped.
Two public checkouts with one id, such as two clones of one remote, fail the run naming both, because an edge could not tell them apart.

**Edges** join two printed projects in scope, never two anonymous ones.
A `depends` edge comes from the root `go.mod` (direct requirements and `replace` targets), `package.json`, gemspec or `Gemfile`.
It is matched by the name the other project's own manifest declares, never its directory name.
A `link` edge is an entry's `links` item, with its relation in your words.
An edge from an anonymous node carries no `manifest` and no `dev`, because the file would name the private project's language.
An edge to a dropped project, or to one outside the scope, is left out.

**The history** is the default branch's: origin's `HEAD`, else a local `main` or `master`, else `HEAD`.
A checkout whose history does not read gets an `error` on its node, with its path removed, and every other project still prints.
An anonymous node has no `error` field.
So a malformed manifest there prints a fixed `warning:` line on stderr under its alias, naming neither the manifest nor a path.
The node keeps its declared links but draws no `depends` edge of its own.

- With no flag, it prints a line per project, or the project's error.
  The line holds the name, status, language, last commit date and tagline.
  Anonymous nodes follow, each as its alias and `anonymous`.
- `--json` prints the document.
  Over several projects it is still one document.
- A project with edges gets a second line: `depends on:` lists what it requires or links to, and `used by:` lists what requires or links to it.
  A link shows its relation in parentheses, and a development-only dependency shows `(dev)`.
- `--out <path>` writes `--json` to a file, such as a site's data directory.

It asks no host and reads no ledger, so a run over forty checkouts takes about a second.

## Stats

`f10 stats` is how long each part of a delivery took, per task of the current project, newest first, then a median row.

- **plan**: active minutes. A `/f10:plan` run counts from its start to the plan it saves; inside `/f10:ship`, the plan step counts from entering it to entering the next step.
- **implement**: active minutes of the `implement` step, summed over its stretches (a driven run blocked on an ask and resumed is two).
- **review**: the review loop, review, resolve and judge together. A `review` entry runs both review and resolve under one claim. Review ends when the round's findings file is first written. The rest of the entry is resolve, a second round and a resolve resumed after an ask included. Under `review:local+ci` the file is first written by the local review, so the wait for the CI review counts as resolve. Every `judge` flow entry counts here, the one before implement as well. The judge an old task gets before planning counts as plan.
- **deliver**: every other step the flow names: `pr`, `cleanup`, `commit`, `push`, `deploy`, `demo` and project-defined steps.
- **glue**: the time a plan or ship run spends outside every step: loading, the fetch of a run that reuses a plan, the gaps between steps, and the work after the last step. A run's stretch ends at the first turn end after its last row (the saved plan, or `ship done`, `failed`, `partial` or `blocked`), else at the next run; a driven run resumed on an answer opens a new stretch. A stretch that never ends counts nothing.
- **size**: lines added plus deleted, with the markdown share, as `f10 finish` measured it.
- **density**: implement minutes per 100 changed lines.

`f10 stats <id>` adds that task's steps under the table, one row per step in flow order (plan, judge, implement, cleanup, pr, review, resolve, then other steps alphabetically, glue last) and a total.

Active means the window minus every wait on the user inside it: a turn ended and not yet answered, an `AskUserQuestion` open, a permission dialog open.
A turn that ended on an API error counts as ended.
The hook records each as `wait_started` and `wait_ended` in the ledger.
Tool run time (tests, lint) stays in, except for a tool that needed a permission dialog: no hook marks the approval, so its whole run counts as waiting.
Step boundaries are the `f10 state set ship running <entry>` calls; a skipped one counts the next step's time as the step before it.
A value never recorded prints `-`, never `0`, and no wall duration is printed.
Counting starts with the release that records waits: a session with no wait in the ledger, and a window a wait with no recorded end runs into, count nothing.
`--since` takes days or weeks (`7d`, `2w`) and keeps the tasks active in that span; a task id shows that task whatever its age.

## Lab

`f10 lab <folder>` serves an eval run folder, or a set of them, to a page in the browser.
The folder is one the eval runner wrote (`docs/evals.md` → Reports): a run folder holds `before/`, `after/` or a transcript, and a set folder holds the runs' `.json` reports.
A set opens on a list of its runs, unless it holds only one, and a run opens on its files.

- **Tree.** The run's files: the after tree, plus the files the run deleted, each marked added, modified or deleted. The tree's search box filters it.
- **Viewer.** A modified file shows as a diff against before, split or unified, with unchanged regions folded. Any other file shows whole, from the side that holds it. Go, TypeScript, JavaScript, JSON, Markdown, YAML, TOML, shell, CSS, HTML, Python, SQL, make and diff files are highlighted, and the rest show as plain text. Cmd+F inside the viewer searches the file, folded regions included.
- **Cmd+P** (Ctrl+P off macOS) jumps to any file by a fuzzy match on its path.
- **Search** (Shift+Cmd+F) finds text across the after tree, case-insensitively and literally, and opens a hit at its line. It skips binary files and files over 1 MB, and stops at 500 matches.
- **Compare.** In a set's list, tick two runs of one scenario and arm, such as one scenario on two agent profiles, and follow the compare link. The tree merges both runs' files and marks each with `A`, `B` or both for the runs that changed it, plus `=` when both left it the same. The open file shows each run's diff side by side. The toggle switches to one diff of A's after tree against B's, which shows only where the runs disagree. Lab refuses a pair whose reports name different scenarios or arms, or whose before trees differ, because their changes would not be about the same code. Two arms of one scenario count as different, because the eval runner prepares their fixtures differently.

The address holds the run, the file, the view and the line, so a reload or a pasted link opens the same place. A comparison's address holds the two runs (`run` and `vs`), the file, and `cmp=after` for the A-against-B view.

The server listens on `127.0.0.1`, on a free port unless `--port` names one, prints its url and opens it.
`--link` prints the url and opens nothing.
It answers only requests addressed to `127.0.0.1` or `localhost` on that port, because the API returns file contents and another site could otherwise reach them by pointing its own name at your machine.
Ctrl+C stops it.

## Workbook

`f10 workbook <name>` prints the mechanical procedure for a skill or a step.
It says which commands to run, with which flags and in which order, filled in from this repo's facts.
The facts are the ones `f10 config` reads: the tracker and its adapters, visibility, the storage root, verify, traces and the flows.
A condition the facts settle is resolved before printing.
So a GitHub tracker's capture has no exit-3 path, and a public project's PR step names no stealth rule.
A condition only the run can settle stays on the action as a `when:` line.
Judgment, such as what makes a good title, plan or finding, stays in the skills.

- A bare name that is both a skill and a step (plan, capture, review, judge) is the skill, and `step:<name>` is the step.
  With no name, the command lists every name the edition keeps.
- `--task` fills the task id in, and `--kind` picks a kind's branch: a spike's saves its report.
  `--driven` turns each question into a driven ask, and `--flow` and `--pace` pick ship's flow.
- `--json` prints the procedure as data.
  Each action carries its text, its `when`, its command lines split into parts, and the source sentences it stands in for.
- A step is part of an edition while any skill the edition keeps includes it.

The procedures are data in `cli/internal/workbook`, never templated prose.
A test checks every command and flag they name against the command tree, and every script against `bin/`.
So a renamed command fails the build instead of leaving a stale procedure.
Each action marks the sentences of `steps/`, `conventions/`, `modes/` or a skill that it replaces, by a quote that occurs once in its file.
A test resolves every quote, so editing the prose under one fails too.
`f10 lab skills` shows the marked passages per skill.

### Next lines and refusals

A command whose success has a natural next action ends with a `next:` line on stderr.
It is never on stdout and never under `--json`, because stdout carries the value a caller reads.
`task create` names `/f10:plan <id>` and `pr create` names `/f10:review <id>`.
Inside a run the flow decides what comes next.
So the line is left out while this session's plan or ship phase is running or blocked, or while a batch holds the task.
The board, the driven report's closing line and the daemon's halt lines take their commands from the same table (`cli/internal/nextaction`).

A refusal is an exit 2 (the arguments) or 3 (not here), and it ends with a `fix:` line naming what to run or pass instead.
A flag or argument the parser rejects is refused the same way, its fix the command's `--help`.

## History

`f10 history <path>...` is the brief the plan and judge steps read before choosing or ruling on an approach: what the tasks that touched these files went through.
It is a lookup over git, the ledger and lore, so the same history prints the same brief.

1. **Neighbors** are the tasks whose commits touched the paths since `--since` (default `180d`), read in one `git log` at `HEAD`.
   A directory stands for the files `HEAD` holds under it.
   A commit's task is its `Task:` trailer, where a bundle counts once, under its lead.
   Else it is its `Change:` trailer, else what `f10 task regression` would attribute it to.
   That is the closest unmerged branch, then a subject opening with an id.
   `--task`, else the branch's task, is left out, because a task is not its own history.
2. **Stale** neighbors are dropped and counted.
   A neighbor is stale when its added lines in these paths stand under 30% at `HEAD`, by `git blame`.
   It was mostly rewritten since, so its record no longer applies.
   Only the files a neighbor added lines to are blamed.
   A neighbor that only deleted lines has nothing to measure and stays.
3. **Per neighbor**, the ledger gives its kind, size and implement minutes.
   The kind is the `Kind:` line of its live or newest archived plan, and minutes count as `f10 stats` counts them.
   It also gives the review rounds, the finding categories raised and the fixed and skipped counts resolve recorded.
   Last come plans superseded, halts, judge verdicts, and the bugs later traced to it.
4. **Regressions**: the `regression_found` rows in the window whose lines are on these paths or whose origin is a neighbor.
5. **Lore**: the effective lessons and decisions anchored to the paths, a decision with its rejected options.
   A catchup's decision (its body opens `catchup:`) is left out, because which side a merge kept says nothing about the design.
6. **Statistics** print only over 3 reviewed neighbors or more, the live ones the ledger holds a review round for.
   That is because work from before the ledger has none to count.
   The statistics are the median review rounds, and each category raised in at least half the reviewed neighbors.
   A review round is a round label at one reviewed sha, so a follow-up PR's rounds add to the first PR's.
   Under 3, the neighbors are listed and no statistic is printed.

Counts and outcomes come from the ledger and reasons from lore, so a finding written to both (`finding_verdict` and a lore `finding`) counts once.
The ledger reads are the scoped ones: the sessions of the neighbors and the project's `regression_found` rows, both indexed.

The text is at most 15 lines, each citing task or lore ids, most decision-relevant first.
First come the neighbors by id with the stale count, then regressions and recurring findings.
Then come the median, decisions and lessons, and last a line per neighbor.
Lines past 15 drop from the bottom.
Every line is cut at 160 characters.
Nothing found prints `No history for these files.`

`--json` prints the whole brief, uncapped:

| key | holds |
|---|---|
| `paths`, `since` | the repo-relative paths and the window's start |
| `neighbors` | per live task: `task`, `commits`, `added`, `standing`, `kind`, `lines`, `implement_minutes`, `rounds`, `categories` (`raised`, `fixed`, `skipped` per category), `plans_superseded`, `halts`, `halt_reasons`, `judge_verdicts`, `regressions` (the bug tasks traced to it) |
| `stale` | the dropped tasks: `task`, `commits`, `added`, `standing` |
| `regressions` | `bug`, `origin` (a task, `pre-f10` or `outside-f10`), `class` |
| `aggregates` | `null` under 3 reviewed neighbors, else `n` (the reviewed neighbors), `median_rounds`, `recurring` (`category`, `tasks`), `regressions` |
| `decisions`, `lessons` | `id`, `change`, `path`, `anchors` (on the paths, in the form `f10 lore add --anchor` takes), `text`, and for a decision `chosen` and `rejected` |

A value never recorded is absent, never `0`.

## Audit

`f10 audit window` settles which commits an audit covers, for the skill and for f10 web alike.
With no argument the window starts at the `head:` of the newest report, else at the last tag.
`since <ref>` starts at that commit, `since <yyyy-mm-dd>` at the last commit before that day, and `all` takes everything.
A last audit whose commit is not on the branch, as after a squash merge, starts the window where the two part, and a `note:` line says so.
`range:` is what `f10 audit map` takes, and `commits: 0` means that nothing was committed since.

`f10 audit map <range | all>` is the map the `/f10:audit` skill partitions its reviewers from: churn, tasks and pain per area over a range.
It also lists the process proposals the recorded regressions support, which the skill words as edits to the instruction files ([Proposals](#proposals)).
`all` is the newest 300 commits, because the full history would crowd out the code.

1. **Areas** are each changed file's parent directory, repo-relative.
2. **Churn** is the lines added and deleted per area, and the commits that touched it, from one `git log --numstat`, merges left out.
3. **Tasks** are the range's commits by task, each with its commits and its areas.
   A commit's task is found as `f10 history` finds it.
   It is its `Task:` trailer (a bundle under its lead), else its `Change:` trailer, else what `f10 task regression` would attribute it to.
   A commit with no task goes to `upkeep`.
4. **The pain map** compares each area's tasks with every task of the range (the project), using the same per-task counts as `f10 history`:
   - review rounds, the median and the max, over the tasks a round was recorded for
   - halts, each with its task and reason
   - plans superseded
   - recurring categories: a finding category with a **fixed** verdict in at least 3 tasks of the area, and never one only skipped
   - regressions: the bugs traced to the area's tasks, with their class
   - implement minutes per 100 lines, over the tasks with both a size and implement time

   Medians need at least 3 tasks recording them, in the area and in the project.
   Halts, replans and regressions are compared per task.
   An area is listed only when it is over the project on at least one signal, with only the signals that put it there.
   The ledger reads are the scoped ones: the sessions of the range's tasks and of the proposals' lookback, and the project's `regression_found` rows.

The text is one block per part, and the pain block holds one line per area, each citing task ids.
With no ledger rows for the range it is `No ledger history for this range.`
With rows and no area over the project, it is `No area over the project median.`
The `proposals` block follows, one line per candidate, or `No proposal over its threshold.`

`--json` prints the whole map:

| key | holds |
|---|---|
| `range` | the range as given |
| `churn` | per area, most changed first: `dir`, `added`, `deleted`, `commits` |
| `tasks` | by id: `id`, `commits` (short shas), `areas` |
| `upkeep` | the short shas of commits naming no task |
| `pain.project` | `tasks`, `median_rounds` and `implement_minutes_per_100_lines` (`null` under 3 tasks), `halts_per_task`, `superseded_per_task`, `regressions_per_task` |
| `pain.areas` | per listed area: `dir`, `tasks`, and the signals over the project: `median_rounds` with `max_rounds`, `halts` (`task`, `reason`), `superseded` (a task per plan), `recurring` (`category`, `tasks`), `regressions` (`bug`, `origin`, `class`), `implement_minutes_per_100_lines`; then its text `line` |
| `pain.lineages` | per task of the range with bugs traced to it: `origin`, `bugs`, `classes` |
| `ledger` | whether the ledger held rows for the range's tasks |
| `proposals` | each candidate over its threshold, an empty list for none ([Proposals](#proposals)) |


### Proposals

A proposal is a change to how the project works that a run of regressions supports.
The command counts, so no threshold is an agent's judgment, and `/f10:audit` words each candidate as an edit to one instruction file that the user accepts or rejects.
Nothing is applied by the command.

A regression counts when it was found in the 90 days before now, or in the range when that reaches further back, whatever the age of its origin task.
The lookback is wider than the range because audits run days apart, and three misses of one kind would otherwise be split over three audits.
A bug attributed more than once counts by its newest row, and a row of `unclear` confidence does not count.
A row's areas are the directories of its faulty lines.

| kind | counts | threshold | the edit it leads to |
|---|---|---|---|
| `review-question` | `missed` rows with the same fault trigger, across the project | 3 rows | a question in the review overlay, from the rows' reviewer questions |
| `flow-review` | `unreviewed` rows of reason `no-review-step`, per area | 3 rows | a `flow_by_area` entry to a flow with a review |
| `review-again` | `unreviewed` rows of reason `changed-after-review`, across the project | 3 rows | the review entry moved in `flows` |
| `judge-guardrail` | `out-of-reach` rows whose trigger is in the review group, per area | 3 rows | a line under Guardrails |
| `plan-test` | `out-of-reach` rows whose trigger is in one test group, per area | 3 rows | a required test in the plan overlay |
| `lighter-flow` | tasks whose primary area it is, each at least 30 days old with a review round, none with a regression at any time, no regression on the area's own lines, and a median of no finding fixed | 10 tasks | a `flow_by_area` entry to a shorter flow |

A task's primary area is the directory holding most of its changed lines, because `flow_by_area` routes a whole task.
Paths that say nothing about what a task is about do not count toward it.
They are `testdata/`, the paths `f10 standup` treats as upkeep (lockfiles, generated files and snapshots), and the project's own `standup.upkeep` globs.
A generated mirror of the sources belongs in those globs.
A row with no fault trigger makes no `review-question`, `judge-guardrail` or `plan-test`, and reasons `review-not-run`, `no-flow` and none make no candidate.
So rows written before the fault pattern and the reason were recorded support no proposal.

In `--json`, `proposals` holds each candidate: `key`, `kind`, `areas`, `threshold`, `line`, and its `rows` (`id`, `bug`, `origin`, `lines`, `class`, `fault_type`, `fault_trigger`, `reviewer_question`, `unreviewed_reason`, `note`, `at`, and `reason_stated` for a reason the debug step gave) or, for `lighter-flow`, its `tasks`.

### Tying tasks to findings

`f10 audit link <report> --task <id> --finding <id>...` records which task a report's findings became, and prints the report's path.
`/f10:audit` runs it once per task its capture creates, and it works by hand on any older report.

- `<report>` is a name `f10 audit list` prints, or the report's path.
- `--finding` is a bug's number (`B3`) or a reviewer's id (`cart-1`), once for each.
  One the report does not have is refused, and so is an id that two findings share, with both named.

The tie is a line in a `## Tasks` section at the report's end, and the rest of the report stays as it is.
A tie it already has changes nothing.
f10 web links the task from each finding ([web.md](web.md#the-pages)).

`f10 audit list` counts the findings of each report, its bugs among them, and a cluster's finding that is one of the bugs once.
Where part of a report is in no known shape, it gives only the count of bugs, or `not counted`, because a lower number would look right.

### Accepting a proposal

`f10 audit accept <range | all> --key <key> --file <path> --instruction <text> [--report <file>]` records a proposal the user accepted as a `process_changed` row ([ledger.md](ledger.md#process-changes)).
`/f10:audit` runs it once the edit is in the instruction file.

The command builds the map of the range again and records the candidate under `--key`.
So the rows on the ledger are the rows the command counted, never a list its caller typed.
`--file` is the instruction file the edit changed, and `--instruction` is the text the edit added, as written.
`--report` names the audit report that holds the full diff, by its file name.
The audit settles that name before its first `accept` and writes the report under it.

It exits non-zero when the row cannot be read back from the ledger after the write, so the line `recorded ...` always means a row exists.

It refuses in three cases:

- The key is not a candidate over its threshold in the range.
- The file cannot be read.
- The file does not hold the instruction text.

The last check ties the row to an edit that was made.

A key recorded before with the same file and text records nothing more, and the line says `already recorded`.

It prints one line, such as `recorded review-question:logic-flow in .f10/instructions/review.md over 3 rows`.

### Measuring the changes

`f10 audit changes` lists each recorded change with the regressions of its kind per hundred finished tasks, before the change and after it.
With none recorded it prints `No process change recorded.`

A regression belongs to the period its origin task finished in, not to the day the bug was found.
A bug found after the change in code shipped before it says nothing about the new instruction.
A task's finish is its newest `task_finished` row that is not a won't-do, and an origin with no finish row is in neither period.

- **Before** is the tasks finished in the 90 days ahead of the change, and **after** is the tasks finished since.
- For `flow-review`, `judge-guardrail` and `plan-test`, the tasks are those that changed a file in the change's areas.
  A regression counts only when its origin task is one of them, so both numbers come from the same tasks.
  For `review-question` and `review-again`, which count across the project, they are all finished tasks.
  For `lighter-flow` they are the tasks whose primary area is the change's.
- Both periods get the same 30 days for a bug to surface.
  A task counts once it is 30 days past its finish, and a regression counts when it was first found within 30 days of its origin's finish.
  Without that the before period would always look worse, because its tasks have had longer for their bugs to be found.

Each period has two counts.
The first is the regressions the change's own rule counts, the rule that made the candidate.
That rule is the change's class narrowed to what its instruction speaks to, such as `missed` rows with one fault trigger, in the areas it names.
The class alone is not counted, because an instruction about one trigger says nothing to the other misses, and their rise or fall would read as its doing.
The second is every regression in the same scope whatever its class, `unclear` rows left out: faulty lines in the change's areas, or the whole project.
For `flow-review` and `review-again` the first count falls by construction, because the edit itself keeps a later fault from being recorded under the reason the rule counts.
Read the any-class count for those two.

With fewer than ten counted tasks after the change, the line says `too early` in place of a rate.
That is because one bug in four tasks reads as 25 per hundred and means nothing.

Two limits apply to every number here.

- A change exists only because its rule reached its threshold in the lookback, so the before period was picked for being high.
  The after count would therefore fall on average with no edit at all.
- The before count can be lower than the bugs listed on the change's first line, because two kinds of bug are in neither period.
  One is a bug found more than 30 days after its origin's finish.
  The other is a bug whose origin finished more than 90 days before the change.

```
review-question:logic-flow  accepted 2027-01-10  .f10/instructions/review.md  (FT-901, FT-915, FT-922)
  before 3 in 41 tasks (7.3 per 100), 5 of any class (12.2)  after 0 in 14 tasks (0.0 per 100), 1 of any class (7.1)
flow-review:cli/internal/drive  accepted 2027-02-02  .f10/instructions/project.md  (FT-930, FT-934, FT-941)
  before 2 in 12 tasks (16.7 per 100), 3 of any class (25.0)  after: too early, 4 of 10 tasks counted, 9 younger than 30 days
```

`--json` prints a list, empty for none.
Each change holds `key`, `proposal`, `class`, `areas`, `project_wide`, `bugs`, `tasks`, `file`, `instruction`, `report`, `at` and `early`.
`before` and `after` each hold `regressions`, `regressions_any`, `tasks`, `per_hundred` and `per_hundred_any`.
The two rates are `null` with no task.
`after` also holds `young`, the finished tasks not yet 30 days old.

## Edition

`f10 edition build` renders the plugin source (the nearest directory up from here holding `.claude-plugin/plugin.json` and `skills/`, or `--source`) into `--out`, by default `<source>/dist/<name>`.
`--name` sets the edition's name, `f10` when absent.
`--skills` lists the skills it keeps, and `--commands` the top-level commands it keeps.
Each is a comma list that keeps everything when absent.
The commands the plugin's own scripts and hooks run are always kept.
The build refuses to cut `ship`, `ci`, `catchup` or a skill the built-in flow names, and refuses a kept skill that runs a cut command.
The report gives the edition, the out directory, the files rendered and copied, the skills cut and the commands cut.
`--check` writes nothing: it builds into a temporary directory and fails when `--out` differs from that build, naming the first file that does. `just lint` and the eval runner both call it to refuse a stale `dist/f10`.
[docs/editions.md](editions.md) is the spec: the name rule, the conditional fences and what the build writes.

## Ledger

`f10 ledger dump` prints the rows `~/.f10/f10.db` holds, and `f10 ledger schema` prints the JSON Schema of each kind's payload.
[docs/ledger.md](ledger.md) is the spec: versions, how old rows read, and the indexed payload columns.

## Lore

`f10 lore` keeps a change's intent, decisions, findings, verdicts and lessons as entry files and answers why a line is the way it is.
[docs/lore.md](lore.md) is the spec: the schema per kind, the rules, every verb and an example change.
The root is `.f10/lore` in the main checkout, shared by its worktrees (`~/.f10/<project>/lore` with out-of-tree storage), or `.lore/` at the checkout root with `lore: committed` in `project.md`; `--root <dir>` overrides both.

## References

A reference is a bare number, a `#123`, a prefixed id in any case, or a url whose last path segment is one of those (`.../issues/42`, `.../browse/ABC-1042`).
With no id, a reference is looked up in one cascade: the id you passed, else the id in the current branch name, else the task this session recorded.
The branch lookup needs the project's task id format, declared in `project.md` or derived from the project's name.

`-C` answers for another checkout.
It names one checkout; only `f10 standup` and `f10 board` take it more than once.
A path always works.
A bare name works once `F10_ROOTS` says where to look:

```bash
f10 -C ../r3 task read 12
export F10_ROOTS=~/code/github.com/*/*
f10 -C r3 task read 12
```

## Output

`read` picks its presentation from where it writes: a pager when `$PAGER` is set and stdout is a terminal, raw markdown into any pipe.
`f10 task read | glow` works because a pipe is not a terminal.
Into a pipe, `read` also downloads every image the task links (markdown and HTML image syntax, and bare image urls, in the body and the comments) into `<storage root>/images/<ID>/`, replaced on each read, and ends with a line naming each local path; an image that fails is named with its url and the reason.
At most 20 images per read, never from a loopback or link-local address.
In a session, `/f10:read <id>` runs it, opens every image it downloaded, and stops without planning or starting anything.
On GitHub, requests to GitHub's own hosts carry the `gh` token, so a private repo's attachments download.
`f10 finish` removes the task's images from the shared root and from main's `.f10/`; a worktree's go with the worktree.
`--no-images` keeps the links as they are, for a read that only wants the title.
`search` prints a table to a terminal and JSON to a pipe.
`children` prints a tree to a terminal and JSON to a pipe or with `--json`; `--plain` prints the tree into a pipe too, with no urls (they stay in `--json`), and `--open` leaves out the finished rows as well, a dependent of a finished base moving up to its base's level.
A row is finished when its issue closed, or, for a tracker that reports no state, when its plan is archived.

## Stale

`f10 task stale 71` says whether task 71 still needs a judge under `stale_after`, one line on stdout.
The preamble makes the same check before a plan or ship run, and sends a task that needs a judge to `/f10:judge` first ([Ready input](#ready-input)):

| line | meaning |
|---|---|
| `fresh` | `stale_after` is not declared, or the task is younger than it; the tracker is not asked when it is not declared |
| `judged <path>` | older, but a verdict file with subject `task <id>` reads `proceed` and was written within `stale_after`; the newest one is named |
| `needs judge` | older, and no such verdict |
| `undated` | no created date was found |

`--created <YYYY-MM-DD>` passes the date the task's read showed, which spares a tracker call; without it the date comes from the host's issue, and on any other tracker the answer is `undated`.
Verdict files are read from the storage root and, from a worktree that keeps its own `.f10`, from main's too.
A bundle is checked on its lead.

## Regression

`f10 task regression 72` records where the bug task 72 came from, as a `regression_found` row on the ledger.
It prints one line for the plan's `Regression of:` header: `<origin> (<class>, <confidence>)`, or `none (<why>)`.
The debug step calls it once the root cause is known and the brief is saved.
It writes a printed origin into the task's debug brief as its `regression of:` line, which is where the plan reads it.

The agent passes what only reading the code settles:

| flag | value |
|---|---|
| `--commit` | the commit that introduced the fault; left out when none was found, which still records the row |
| `--lines` | `path:start-end` of the faulty lines, numbered as `--base` (default `HEAD`) has them; repeat for several |
| `--found-by` | `bisect`, `blame` or `none` |
| `--confidence` | `confirmed`, `likely` or `unclear` |
| `--repro` | the debug pass's outcome: `obvious`, `full`, `traced`, `trusted`, `skipped` or `unconfirmed` |
| `--class` | `out-of-reach`, when the fault is an interaction no diff review could see |
| `--type` | what was wrong, from the fault types below |
| `--qualifier` | `missing`, `incorrect` or `extraneous` |
| `--trigger` | what would have exposed the fault, from the triggers below |
| `--question` | one line: the question a reviewer would have had to ask to catch the fault |
| `--unreviewed` | why no review saw the lines, from the reasons below; used only when the command cannot tell |

The command settles the rest.
The origin task is the commit's `Task:` trailer, else its `Change:` trailer, else the closest unmerged branch holding the commit, else a subject that opens with a task id.
A commit with none of them is `pre-f10` when it is older than the repo's first `Task:` commit, else `outside-f10`.
The class reads the origin task's findings, live and archived, and its verdicts.
The first matching row wins:

| class | when |
|---|---|
| `skipped` | a finding's `where:` falls within 3 lines of a faulty range and its last verdict is `skip`; the row names its round and id |
| `missed` | a review round's `reviewed:` commit, or the `snapshot:` commit of a dirty round, already held the faulty lines |
| `unreviewed` | rounds exist and none held the lines, or nothing reviewed or judged the task |
| `judged-proceed` | no round, but a judge verdict of `proceed` |

A reviewed commit the clone lacks is fetched once from the PR's head.
The PR is the one the round's `pr:` line names, else the one the introducing commit's subject ends in, as a squash merge writes it (`(#12)`).
A round can still be unreadable, for one of four reasons:

- the reviewed commit, or a dirty round's snapshot, is not in the clone
- the round reviewed an uncommitted tree and kept no snapshot of it, as every dirty round written before `f10 review round --snapshot` did
- the faulty lines occur more than once in the file, so their text cannot place them
- no faulty range could be read at the base

When no round can be read, the class comes from the findings alone and the confidence drops to `unclear`.
The row's `note` then names each reason with the number of rounds it stopped.
Only a bad flag exits non-zero: attribution never stops a run.

### Why a fault was unreviewed

An `unreviewed` row also says why no review saw the lines, in `unreviewed_reason`, because each cause has its own remedy.

| reason | when | remedy |
|---|---|---|
| `changed-after-review` | rounds of the PR that landed the commit exist, and no reviewed commit held the lines | a rule to review again |
| `no-review-step` | no such round, and the flow the origin task ran had no review entry | a flow change |
| `review-not-run` | no such round, the flow had a review entry, and the ledger holds no round for the task | none in the flow: the run stopped short of its review |
| `no-flow` | no such round, and no flow ran the origin task on a ledger that already existed | nothing to tune |

The rounds are read from the findings files.
The flow is read from the origin task's `state_*` rows on the ledger, up to the commit's date.
So it is what ran then, not what `project.md` declares today or a later run of the task.
A round belongs to the landing PR by its `pr:` line, else its archived series' PR, against the `(#N)` the commit's subject ends with.
Failing that, it belongs by its series' place among the task's PRs against the commit's `Change:` trailer, where a restart counts as the PR that follows it.

A wrong reason is worse than none, because rows are never rewritten.
So the reason stays empty, and the row's `note` says why, in each of these cases:

- a round of the landing PR could not be read (dirty, unreachable or ambiguous), since it may be the one that saw the lines
- the lines are not in the introducing commit as the base has them, because a later task edited them again
- the task has several PRs and a round cannot be placed in one
- the origin's rows hold only the leaves its run reached and none is a review, because a run halted before its review leaves the same rows
- the origin ran flows with a review and flows without one before the commit, because the rows do not say which run landed it
- the ledger holds a round and its file cannot be read
- the origin commit is older than the ledger's first row for the project

`--unreviewed` fills an empty reason and never replaces one the evidence gave.
A row whose reason came from the flag carries `reason stated by the debug step` in its `note`, so a count can tell a reading from evidence.
The ledger is this machine's, so a task whose flow ran on another machine reads as `no-flow` here.

### The fault pattern

`--type`, `--qualifier`, `--trigger` and `--question` say what kind of mistake the fault was, so the same kind of miss can be counted across bugs.
Each is optional and records with or without `--commit`, because a cause can be known when no introducing commit was found.
The three fixed lists come from "Orthogonal Defect Classification v 5.2 for Software Design and Code" (IBM, 2013), as slugs of its names.
A word is stored on the ledger, so one is only added, never renamed.

| `--type` | ODC name | the fault |
|---|---|---|
| `assignment` | Assignment/Initialization | a value assigned wrongly or not at all |
| `checking` | Checking | a missing or wrong check of data or parameters in a condition |
| `algorithm` | Algorithm/Method | a wrong or inefficient algorithm or local data structure, fixed with no design change |
| `function` | Function/Class/Object | a capability, interface or global structure that needs a design change |
| `timing` | Timing/Serialization | a shared resource serialized wrongly or not at all |
| `interface` | Interface/O-O Messages | a wrong exchange between modules, components or functions |
| `relationship` | Relationship | a wrong association between procedures, data structures or objects |

| `--qualifier` | the code |
|---|---|
| `missing` | something that should be there is not |
| `incorrect` | something is there and wrong |
| `extraneous` | something is there that should not be |

The trigger is what would have exposed the fault.
A fault a review could have seen takes a review trigger, and an `out-of-reach` one takes a test trigger.
ODC's Blocked Test is left out, because it says a test could not run.

| group | `--trigger` | ODC name | what exposes the fault |
|---|---|---|---|
| review | `design-conformance` | Design Conformance | comparing the code with its spec or design |
| review | `logic-flow` | Logic/Flow | following the flow of logic or data |
| review | `backward-compatibility` | Backward Compatibility | knowing how earlier versions behaved |
| review | `lateral-compatibility` | Lateral Compatibility | knowing the other systems it talks to |
| review | `concurrency` | Concurrency | thinking about shared resources and locks |
| review | `internal-document` | Internal Document | wrong or inconsistent comments or internal docs |
| review | `language-dependency` | Language Dependency | knowing a detail of the language |
| review | `side-effect` | Side Effect | seeing behavior outside the code under review |
| review | `rare-situation` | Rare Situations | thinking of an unusual configuration or use |
| unit-test | `simple-path` | Simple Path | a test of one branch |
| unit-test | `complex-path` | Complex Path | a test of a combination of branches |
| function-test | `test-coverage` | Test Coverage | a plain call of one function |
| function-test | `test-variation` | Test Variation | one function with invalid, extreme or boundary inputs |
| function-test | `test-sequencing` | Test Sequencing | functions called in a particular order |
| function-test | `test-interaction` | Test Interaction | two or more bodies of code working together |
| system-test | `workload-stress` | Workload/Stress | running at or near a resource limit |
| system-test | `recovery-exception` | Recovery/Exception | an exception handler or recovery code running |
| system-test | `startup-restart` | Start up/Restart | starting, or restarting after a shutdown or failure |
| system-test | `hardware-configuration` | Hardware Configuration | a particular hardware setup |
| system-test | `software-configuration` | Software Configuration | a particular software setup |

The row stores only the trigger, and the group is looked up from it.

`--claimed <origin>` records a `regression_claimed` row instead, the origin the task's own text names, with `--text` the phrase that names it.

### Backfilling older rows

A `regression_found` row from before the fault pattern and the unreviewed reason existed carries neither.
`--backfill` adds them from the bug task's debug brief, live or archived, in a new row, because rows are never rewritten.
Every reader takes a task's newest row, so the new row stands in for the old one.
`f10 history` and `f10 audit map` never date a bug by a backfilled row, so a backfill does not move an old bug into a recent window.

`f10 task regression --backfill`, with no task, lists the project's bug tasks whose newest row has no pattern and whose brief is on disk.
Each gets its brief's path and the command to run, and nothing is written.
The last line counts the tasks to backfill, the ones that already carry a pattern, and the unclassified ones.
An unclassified task has no debug brief, so it gets no new row and stays as it is.

`f10 task regression 72 --backfill --type T ...` writes the row for one task.
An agent reads the brief and passes the pattern, since a brief is prose and names none of its words.
It requires `--type`.
It also takes `--qualifier`, `--trigger`, `--question` and `--unreviewed`.
It refuses `--commit`, `--lines`, `--base`, `--found-by`, `--confidence`, `--repro`, `--class`, `--claimed` and `--text`, because the recorded facts are copied, not restated.
It refuses a task with no row, a task with no brief, and a task whose newest row already has a pattern, so a second run writes nothing.

The new row copies the old one's origin, commit, lines, class, confidence and outcome.
It is recorded under the old row's project, checkout and branch.
Its `note` carries `pattern read from the debug brief`, so a count can tell a later reading of a brief from one the debug pass made with the bug in hand.
`f10 standup` skips a row with that note, since it is no work done that day.

For an `unreviewed` row the reason is worked out again from the same evidence as above.
The old row did not store the revision its lines were numbered in.
So they are read at the default branch as it stood when the bug's worktree was made.
That moment is the time of the task's oldest ledger row in that checkout, else the row's own time.
The reason is taken from the evidence only when all of these hold at that revision:

- every range can be read
- for a row found by blame, the recorded commit is in the line history of the ranges (`git log -L`), which still holds when a later commit edited or moved the lines
- the class reads as `unreviewed` again

Otherwise the `note` says `the lines could not be placed again`, and the reason is the one `--unreviewed` states, or empty.
The stored class never changes, because only the first run saw the true revision.

## Children

`f10 task children 71` lists a parent's open subtasks, the links capture makes: GitHub sub-issues through `gh`, GitLab work-item children through `glab api graphql`, or a driver's `children` verb.
Closed subtasks are dropped.
When every subtask is closed on the tracker, the tree form does not print `no children`.
It prints that all N subtasks are closed and that `f10 finish <id>` closes the parent, so the parent no longer reads as childless.
`--json` still prints `[]`.
Rows come in tree order: a subtask whose `After:` base is a sibling follows it one level deeper, and siblings at one level go by number.
A base outside the siblings, or a cycle among them, puts the subtask at the top level.
A subtask that is itself a parent is listed, not expanded.

| field | meaning |
|---|---|
| `id` | the subtask, in the project's id format |
| `title`, `url`, `state` | as the tracker holds them |
| `labels` | label names; `[]` for none |
| `after` | the id its body's `After:` line names, absent when none |
| `finished` | no branch, and closed (for a tracker with no state: no live plan and its plan archived), by the rule a start uses to skip a finished task |
| `depth` | 0 directly under the parent, one more per `After:` step |

A task with no subtasks prints `[]`.
Exit 3 means the tracker has no parent link: a driver that declines the verb on a tracker no host reaches, or a host without sub-issues or work items.

## Create

`f10 task create` creates a task through the driver's `create` verb ([driver contract](driver-contract.md#creating-a-task)), else, on a tracker that is the host's issues, as a GitHub or GitLab issue.
It reads the task as markdown on stdin, `# <title>` on the first line, and prints the new id in the project's id format.
The body's `After: <id>` line reaches the driver as a link to the base task, `After: [<id>: <title>](<url>)`, titled as `f10 task ref` would; a base it cannot title stays bare.
The flags `--status`, `--priority`, `--label`, `--assignee`, `--milestone`, `--parent` and `--set key=value` go to the driver.
`--kind` adds the kind's labels, or on GitHub issues sets the issue type of that name where the repository has one.
The project's `tracker.create` adds its status, labels and assignee ([Kinds and new tasks](project-setup.md#kinds-and-new-tasks)).
A default kind label the driver refuses as an option the tracker lacks is dropped with a warning, and the task is created with no kind.
The body's `After:` line goes as `--after`.
`--after <id>` writes that line into a body that has none.
A body whose line names another task is refused before anything is created.
`--priority` is one of `urgent`, `high`, `medium` or `low`.
`--label` is repeatable, and so is `--set`, which sets a property the driver knows.
An unset property passes no flag.
`--assignee ""` leaves the task with no one, whatever `tracker.create` says.
On the host, `--status` takes only open, and `--priority` becomes the label `tracker.priority` maps to it. `--parent` links the new issue as a GitHub sub-issue. A link that fails is a warning, and the id still prints. On GitHub a `--set` key names an issue Field of the repository.
Its value is checked before the issue is created, so a value that is not an option of a select creates nothing.
The value is written once the issue exists.
A value may hold commas, which is how a multi select takes several options (`--set "Crew=Day,Night"`).
A GitHub issue takes `--assignee` and `--milestone` in the create.
The task its `After:` line names is linked as blocked-by once the issue exists, which needs gh 2.94.0 or newer, and a link that fails is a warning too.
A key that names no field is dropped there with a warning on stderr, and the issue is still created.
On GitLab the issue takes `--assignee` and `--milestone` through `glab`.
`--set` takes GitLab's own properties there:

- `weight`, a whole number
- `due_date`, as `YYYY-MM-DD`
- `estimate`, a duration such as `3h30m`
- `epic`, the epic's id
- `confidential`, `true` or `false`

A value in another form is refused before anything is written, and any other key is dropped with the warning.
GitLab stores no weight and no epic on a tier without them, and reports no error.
So after such a write the issue is read back, and a property it does not hold is warned about as dropped by the project's tier.
A read back that fails is warned about too, because the property is then not confirmed.
The task the `After:` line names also becomes a linked issue there, of the type `relates_to`.
A link that fails is a warning, and a base that is not an issue of the project is not linked.
Local task files write `--assignee`, `--milestone`, the kind and a `--set` key into the frontmatter, and drop nothing. GitLab nests tasks, not issues, under an issue, so there `--parent` always warns and the parent's body lists its subtasks.
It exits **3** when neither creates tasks here (no driver, or one declining `create`, on a tracker that is not the host's): the capture step then uses the project's Create adapter.
A failed create is never retried, and its error says the task may exist already, unless the driver exited 4 to say it failed before writing ([driver contract](driver-contract.md#exit-codes)).
On the host's issues, the new issue's title is then written through `tracker.title`, which defaults to `{id}: {title}` unless it is `none`.
A failure there is a warning naming `f10 task retitle`, since the task exists.

## Transient tasks

A **transient task** is a task kept on this machine only, one markdown file under `<storage root>/transient/`, in the files tracker's format.
Its id is the project's prefix, a dash, `T` and its own counter: `FT-T12`.
`T` cannot be misread as a digit, so no transient id parses as a tracker id, and the prefix keeps two projects' ids apart.
Every task verb answers a transient id from that directory, and a tracker id from the tracker.
That covers `task read`, `ref`, `comment`, `update` and `plan read`.
`task search` and the board list the open transient tasks beside the tracker's.

The preamble of `/f10:plan`, `/f10:ship` and `/f10:brainstorm` makes one from a free-text argument, with `f10 task create --transient`.
It writes the text as typed, its first line cut at a word within 72 characters as the title, with no model turn.
A run or a branch that already names a task makes none, and the text steers that task instead.
A task id with a colon after it (`/f10:plan FT-12: keep the old flag`) names the task, as the bare id does.

`/f10:brainstorm` differs in two ways, because its argument is mostly prose:

- A first word is a task only when it is surely an id: one with the project's declared prefix, `#12`, or the url of one of the project's own tasks.
  A bare number needs a colon after it or nothing beside it, so `3 ideas for caching` is an idea.
  The same holds for a prefixed id when the project declares no id format.
- Free text after `/f10:read` steers the task that was read, before the branch's or the run's.
  `f10 hook` keeps that task in `<session>.read` until the next capture, plan, ship or debug run starts.

`f10 task promote <id>` creates the tracker task, from the drafted markdown on stdin or, with no stdin, from the transient's own text under its saved plan's title.
The task goes to `tracker.create`'s assignee, or to the one `--assignee` names, and `--assignee ""` leaves it with no one.
Run again after an interrupt, it completes the promotion and writes an assignee that is still missing.
`/f10:capture <id>` drafts and promotes, and so does ship, through capture, before a flow that is not `untracked` makes a branch.
`f10 start` promotes with the text as written, because it has no model turn before the branch exists.
`--plan` and `--discuss` never promote.
A promotion runs under its own lock, and each part of it is safe to run again:

1. A branch linked to the transient that has a commit past its base, or a copy on origin, refuses it, because its commits' `Task:` trailers already name the transient id. A linked branch with neither is renamed for the tracker id.
2. The tracker task is created through `task create`, and its id is written into the transient as `promoted: <id>` before the lock is released. A create whose outcome is unknown writes `promoting: unknown` instead, and the next promote refuses until `--as <id>` names the task the tracker holds, or `--clear` says it holds none.
3. The plan, the verdict and review directories, the debug brief and the lore change move to the tracker id, each `change:` line rewritten.
4. The transient's file moves to `transient/archive/`.

The old id keeps resolving to the tracker task through the `promoted:` line, so `f10 task read FT-T12` prints the promoted task.
`f10 stats` counts the time spent before the promotion under the tracker id.
An `After:` line naming a transient that was never promoted is left out of the tracker's text, with a warning.

Text that names one of the project's transient ids is refused, because nobody else can read it.
The refusal quotes the line that names the id.
The commands that refuse it are `pr create`, `pr edit`, `pr comment`, `commit`, `task create`, and `task comment` and `task rewrite` on a tracker task.
The PR's hidden state block is exempt.
Once its work lands, `f10 finish` closes an unpromoted transient and moves it to the archive.
`task ref` still reads it there, so a `Task:` trailer on the default branch keeps naming something.
A local squash's subject is the task's title alone, and no closing line is written.
Standup and the board group a commit or a PR whose branch and title name no task under the transient its `Task:` trailer names.

## Ref

`f10 task ref FT-109 FT-132` prints one line per task, `FT-109 (<title>)`; with `--md`, `[FT-109: <title>](<url>)`, brackets in the title escaped.
This is the form text that leaves the machine uses to name another task.
Titles and urls come from the ledger (`~/.f10/f10.db`), which `task read`, `task create`, `task search`, `task open --print`, `task children`, `board` and `status` fill as they read the tracker.
A task not there costs one tracker call (the host's issue, or the driver's `read` and `url`), whose answer is kept.
`--fresh` asks the tracker for every task and rewrites what is kept.
A title renamed on the tracker stays stale until f10 reads that task again.
An id the tracker does not know, or a tracker that fails, prints bare with a note on stderr, and the exit is 0.
A closed task's line ends in ` [closed]`, in both forms.
A tracker read this call made decides, so `--fresh` shows a task reopened after its finish as open.
Otherwise it is closed when the ledger records an `f10 finish` of it that still stands (no live plan re-planned it since), which costs no tracker call.
The state is never kept, so a task closed outside f10 shows closed only once f10 reads it again (`--fresh`).
Text that leaves the machine never carries the marker.
`task create` warns on stderr when the body's `After:` line names a closed task, and links it anyway.

## Links on the way out

`pr create`, `pr edit`, `pr comment`, `task create`, `task comment` and `task rewrite` send text that renders links.
Each one links the first mention of every task id in that text as `task ref --md` would, the PR's own task included.
A task id is a token in the project's id format, such as `FT-109` in any case, that stands on its own.
An id inside a longer token stays as written, because it is part of that token.
Such tokens are paths, urls, branch names, file names and bundles, as in `plans/FT-109.md`, `FT-109/fix` or `FT-109+FT-110`.
Later mentions stay bare.
So does every mention in these places, because code or a parser reads them:
- an inline code span or a code block
- an HTML comment, which holds the hidden state block
- an `After:` line, or a `Task:`, `Step:` or `Review:` trailer
- a closing line such as `Closes #12`
A mention already inside a link counts as the first.
An image's alt text and a reference link's label (`[FT-109]`, `[FT-109]: <url>`) stay as written.
They do not count as the first mention either, because a link there would break the image or the reference.
A mention already followed by its title (`FT-109: <title>` or `FT-109 (<title>)`) becomes the link, title included, so the title does not appear twice.
`task create` never links the title line, and `pr create` and `pr edit` never link the title, because a title renders nothing.
An id f10 cannot title stays bare, with the note `task ref` prints, and the command goes on.
Stderr names the ids linked.
To keep an id bare, put it in a code span.

`f10 refs check <file>` and `f10 refs link <file>` do the same for a file f10 never sends, such as a demo page or a PR body a skill adapter sends.
`check` prints `<file>:<line>: <ID> is not linked` for each first mention it could link, and exits 1 when there is one.
An id it cannot title is a note on stderr, not a failure.
`link` rewrites the file in place and prints each id it linked.
A file ending in `.html` or `.htm` is read as HTML.
Its head, its `script`, `style`, `pre` and `code` elements and every tag's attributes are skipped.
An anchor counts as a link, and a new link is written as `<a href="<url>"><ID>: <title></a>`.
Any other file is read as markdown.

## Report

`f10 task report` prints the facts block a skill's report opens with (docs/concepts.md → Reports and badges), from the same titles and urls as `task ref`.
One id prints its `task`, `title` and `url` rows, then an `api` row when the driver gives the address the tracker's API takes ([driver contract](driver-contract.md#calling-convention)).
Several ids print a row each, in the order given: the id as the label, `↗ <url>` as the value.
A task with no url known prints bare, and the exit is 0.

For one task, the report then finds the files kept for it and prints a row for the current one of each kind.
The rows are `brief`, `plan`, `spike`, `verdict`, `findings`, `handoff` and `demo`.
It leaves out a file that a newer one replaced, and a file of a finished PR.
That is an archived file, or a verdict or a demo written before the PR ended.
Only an archived review records when a PR ended, so after a PR with no review round its verdict and demo still print.
A demo's row is its local page, else the url it was published at.
A flag of the same name puts another file in that row, and a demo that `--report` names is printed once.
Several ids and `--children` print only the rows the flags give, because a file's row would not say whose it is.

`--children` takes one parent and hangs its open subtasks under it, nested by `After:` as `f10 task children` orders them.
Each task's url goes on the line under its title.
A tracker with no parent link prints the parent's facts with a note on stderr, and the exit is 0 either way.
It shows no run stages or gates, which a task just captured cannot have.

## Comment and update

`f10 task comment` posts markdown on stdin as a comment on the task, through the driver's `comment` verb, else the host's issues (`gh issue comment`, `glab issue note`), and prints the comment's url when one comes back.
It refuses a closed task, exiting 1 with `<id> is closed; pass --closed to comment on it anyway` and posting nothing, because a comment there is usually meant for open work.
It reads the tracker's state, which wins over the ledger because a reopen never clears a finish.
Where the tracker gives no state, as a driver does, or fails to answer, a standing finish in the ledger refuses the comment.
With no standing finish, the comment goes through.
`--closed` skips the check.
`f10 task update` sets the task's `--status`, `--priority`, `--label` (repeatable, adds), `--assignee` (replaces), `--milestone` and `--set key=value` (a property the tracker knows), through the driver's `update` verb, else the host's issues, where a status is one the repository names (GitHub's issue statuses), else `open` or `closed`, and a priority is the label `tracker.priority` maps it to ([driver contract](driver-contract.md#commenting-on-and-updating-a-task)).
On the host's issues, `--set` writes the GitHub issue Field its key names, and an empty value clears it.
A value that is not an option of a select is refused before anything is written.
A GitHub issue takes the milestone.
A key that names no field is dropped there with a warning on stderr, and the rest of the update is still written.
`--kind` adds the kind's labels, or on GitHub issues sets the issue type of that name ([Kinds and new tasks](project-setup.md#kinds-and-new-tasks)).
On GitLab `--milestone` is written, and `--set` takes the keys `task create` takes there, in the same forms.
`confidential=false` makes the issue public again.
`glab` cannot set an epic on an issue that exists, so `--set epic` on update is dropped with a warning that says so.
Any key GitLab does not know is dropped with the usual warning.
`--after` there also moves the linked issue: the link to the task the `After:` line named before comes off, and the new base is linked.
A local task file writes each of them into its frontmatter, the kind too, so `--kind` alone is an update there ([Local file tracker](project-setup.md#local-file-tracker)).
Both exit **3** on a tracker that is not the host's when no driver takes the verb, and a ship run then reports its shipment locally only.
A failed comment is never retried, and its error says it may have posted.
On the host's issues, unless `tracker.title` is `none`, an update also puts the prefix back on a title renamed by hand.
An update that carries a status alone writes the status and nothing else, so it neither reads the issue nor renames it.
`--after <id>` writes the body's `After:` line, replacing the first one or adding one at the end, and `--after none` drops it.
It goes to the driver as an update of its own (`update <n> --after <m>`, an empty number to drop it).
Else the host's issues rewrite the body, and a tracker that edits no body exits **3**.
On GitHub issues, with gh 2.94.0 or newer, the blocked-by link follows the line.
The new base is linked, and the base the old line named is unlinked.
A blocked-by link to any other issue stays, and a link that fails is a warning, because the line is the record.
`--parent <id>` links the task under that parent, moving it from a parent it already has, and `--parent ""` takes it out from under its parent.
It goes to the driver as an update of its own, after the other properties, so a tracker without parent links declines only the link.
On GitHub issues it is a sub-issue link.
GitLab nests no issue under an issue, so there update exits **3**, as it does on a tracker whose driver declines it.

## Task size

`f10 task create` and `f10 task update` take `--size`, which says how big the task is: `small`, `medium`, `large` or `very large`.
`very-large` is read too.
A size never says how long the task takes, and nothing adds sizes up.

- **Who sets it.** With no `--size-by` the size is a person's.
  The skills pass `--size-by capture`, `plan` or `implement`, and may add the reason with `--size-why`.
  Capture sizes each task it creates.
  Plan corrects the size once the code is read, and implement corrects it when the work turned out bigger or smaller.
- **No skill changes a size a person set**, nor one that was set on the tracker.
  The command then prints `<id>: the size stays large, because a person set it`, and exits 0.
  A tracker does not say who set a size.
  So a skill also keeps a size this machine has no record of, such as one that capture chose on another machine.
- **Where it is kept.** GitHub and GitLab hold it as a label ([Size](project-setup.md#size)), and a local task file as a `size` key.
  A driver maps it to a property of its tracker ([driver contract](driver-contract.md#commenting-on-and-updating-a-task)).
  The ledger keeps it too, with who set it ([ledger.md](ledger.md#changes-on-the-host-and-the-tracker)).
  When the tracker does not take the size, the command warns and exits 0.
  Only the size is dropped. The rest of the command is written as it would be without it, and this machine still knows the size.
- **Where it shows.** `f10 task read` has it on the status line. `f10 board --state`, `f10 now` and f10 web show it beside the task.
  A task nobody sized is "Size not known" on the page. A bundle counts as very large.

## Rewrite

`f10 task rewrite` replaces a task's text with the markdown on stdin and keeps the original request word for word in a callout above it.
`/f10:brainstorm` uses it to put a settled shape on the task.
It takes two calls, so the text written is the text somebody approved:

1. `--preview` prints the whole new text on stdout and a token on stderr, and writes nothing.
2. `--approved <token>`, with the same stdin, writes it.
   It refuses when the task's text changed since the preview, or when stdin is not the text previewed.
   Either one needs a new preview.

The callout is headed `Original request (replaced by the text below)`.
On GitHub and GitLab it is a `<details>`, collapsed when the original is longer than 10 lines or 800 characters.
A task file gets a markdown quote instead, and so does an original that would break out of a `<details>`, such as one with an unclosed code fence.

- **A second rewrite** keeps the first original and replaces the text below it.
  The preview names each link, image and checklist item of the replaced text that the new one lacks.
  A callout that a hand edit made unreadable is refused until someone mends it, so one callout never holds another.
- **The `After:` line** the task has now stays, as the last line.
  Every reader of an `After:` or `Parent:` line skips the callout, so the original's own line orders nothing.
  New text that names another base is refused, and `f10 task update --after` sets it.
- **A closed task** is refused.
- **Exit 3** means the tracker takes no rewrite, as on any tracker that only a driver reaches, and brainstorm then offers a comment.

The hosts have no edit that depends on the text it replaces.
f10 reads the issue again right before it writes, so an edit made between that read and the write is still lost.
A task file is compared and written under one lock.

## Retitle

`f10 task retitle [id]` writes `tracker.title` ([title template](project-setup.md#title-template)) onto the task's title; `--all` does it for every issue, open and closed, printing one line per change, `<id>  <old>  ->  <new>`.
A title already written through the template is left alone, so a second run changes nothing; `--dry-run` prints the changes and writes nothing.
With no template declared it says so and writes nothing; it exits **3** on a tracker that is not the host's, since a driver has no title verb.
`--all` stops at the first failed edit, naming how many it changed before.
Reads strip the prefix back off: `task read`, `search`, `children`, the board, status and a default branch name show the title once.

## Trackers

The host's issues need nothing declared: the git remote says GitHub or GitLab, and `gh` or `glab` does the rest.
Anything else goes through an executable at `.f10/driver`, per [the driver contract](driver-contract.md).
A driver that declines a verb falls back to the host's issues.

Task ids take the prefix `project.md` declares, else one derived from the main checkout's name: a short name with a digit as is (`r3` → `R3`), initials across hyphens, underscores or dots (`git-undo` → `GU`, `notion-sdk-go` → `NSG`), the first three characters of one word (`herdr` → `HER`).
A prefix never carries two digits, because they would run into the task number.
Such a name is derived again with each run of digits read as English words, so `f10` gives `FT` and `p44` gives `PFF`.
The prefix names plan files and is how a branch is searched for its task, so it must not move once used: `f10 init` writes it into `project.md`, and `f10 config` shows which it is and where it came from.
