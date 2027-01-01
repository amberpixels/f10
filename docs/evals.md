# Prompt evals

Skills, steps, modes and conventions make up half of what f10 does, and `just test` checks none of it.
A model update or a prose edit can change what `plan`, `ship`, `review` or `judge` produce, and no test fails.
`just eval` runs real sessions against small fixture repos and checks the artifacts they leave behind, not their wording.
The one exception is the `rubric` check, in which a pinned model grades the wording against lines the scenario states.
It covers output that is prose, such as a brainstorm reply or a plan's quality.

It costs model spend and several minutes per scenario. Run it on demand and before a release, never in CI.

A prose cut is judged on turns and tool calls as well as on the checks, because a turn costs about the same in every arm, so the turn count sets a run's cost and time (`compare`, below). **Cutting a step's prose**, below, gives the method a cut follows.

## Running

```
just eval                                  # every scenario
just eval -scenario feature-small          # one
just eval -permission-mode bypassPermissions -max-budget-usd 3 -keep
just eval -scenario feature-small -agent opus:medium   # one profile, instead of the ones the scenario lists
just eval -scenario review-planted -repeat 5 -out evals/reports/base   # five runs, into a set of their own
just eval compare evals/reports/base evals/reports/cut                 # two sets side by side
just eval show evals/reports/0.71.0/feature-small.json                 # one run's timeline
f10 lab evals/reports/0.71.0/feature-small.opus-high                   # one run's files and diffs in the browser
f10 lab evals/reports/0.71.0                                           # a set: its runs, then each one's files
just eval -scenario feature-small -open                                # start lab on the set once it is written
just eval arms -scenario feature-small                                 # plain prompts beside the f10 flow (**Arms**, below)
just eval arms -scenario replay-ft-806 -max-budget-usd 30              # the same on a real repo's commit (**Replays**, below)
just eval pairs evals/reports/arms/0.110.0/replay-ft-806               # a blind review of each plain run against f10
```

Each scenario runs `claude -p --plugin-dir <this checkout>/dist/f10` in a temporary copy of its fixture:

- **This checkout's plugin and binary run.** The runner first builds this checkout into the cache slot `bin/f10` uses (`bin/f10 --shim-rebuild`, as `just install` does), so the hooks, the skills and the lore check run the code the report's commit names, not the release.
- **The built plugin runs, never the source.** The source's skills carry include fences instead of their steps, so only a build works as a plugin ([editions](editions.md)). The run loads `dist/f10`, the build the marketplace installs. Before any spend, the runner calls `f10 edition build --check` with the binary it just built, which builds the source again and compares the result with `dist/f10`, as `just lint` does. It refuses the set when `dist/f10` is stale or missing, and names the first file that differs. `just build` fixes it. So an edit to a step is measured only once it is built.
- **Your own Claude Code settings stay out.** Every `claude` call the run makes passes `--setting-sources project,local --strict-mcp-config`. The first drops the user settings, which hold your `~/.claude/CLAUDE.md`, your installed plugins (an installed f10 among them) and your hooks. The second drops every MCP server, your claude.ai connectors included. Project settings stay, so a fixture's own `CLAUDE.md` loads. `--bare` would drop more, but it signs in only with an API key. Claude Code's built-in plugins still load, and so does the account context the subscription adds, such as your email. Plan mode writes its plan file into the temp dir (`--settings '{"plansDirectory": ...}'`), never into `~/.claude/plans`. Each run reads its init events and records anything that still leaked as the report's `isolation`. No event shows which `CLAUDE.md` files or hooks loaded, so `isolation` covers plugins and MCP servers only. A one-off probe confirmed that the flags keep `~/.claude/CLAUDE.md` out and a fixture's `CLAUDE.md` in. Repeat it after a Claude Code upgrade that changes `--setting-sources`.
- **The run cannot reach your own state.** `F10_LEDGER`, `F10_STATE_DIR`, `F10_INBOX_DIR`, `F10_RUN_DIR` and `F10_USER_DIR` point inside the temp dir, so its hooks, badges and asks never reach your ledger, status line or inbox, and its subagents resolve their profiles against the fixture's `agents:` map alone, never your `~/.f10/agents.md`. The run's user dir holds an `inbox.md` with `notify: off`, so a scenario's ask never becomes a desktop notification. The agent host's `HERDR_*` variables are dropped, so an ask never marks your own pane blocked and no command reaches your workspace. `F10_STATUSLINE_LINK=off` keeps each agent's session start from re-pointing `~/.claude/f10/statusline` at the run's plugin copy. Two more variables are dropped from the environment of every `claude` call the runner makes, the grader's included. `CLAUDECODE` is dropped so a run started from inside a session is not refused as nested. `ANTHROPIC_API_KEY` is dropped so an exported key never bills the API by accident, and a run uses the logged-in subscription.
  To bill a run to an API key instead, export the key as `F10_EVAL_API_KEY`: every `claude` call the run makes, the grader's included, gets it as `ANTHROPIC_API_KEY`, and each report records `auth: api`.
  A key in an environment variable stays off the command line and out of shell history.
- **Nothing leaves the machine.** Most fixture repos have no `origin`. A scenario that names one gets a local stand-in for the remote and its host (**The stand-in host**, below). Every fixture's tracker is a local driver that reads `tasks/`.
- **Permissions.** A driven ship runs verify and commits. Under the default `-permission-mode acceptEdits` those commands may be refused. Choose the mode yourself: the run is a throwaway directory, but the flag is yours to pass.
- **The agent profile.** Each run starts `claude -p` on one profile (`docs/project-setup.md` → Agents): the ones the scenario's `agents` list names, one run each, else one run on the kind's default; `-agent <profile>` runs every scenario on that one profile instead. The profile's model and effort go on the command line (`--model`, `--effort`), and a profile the kind refuses fails before any spend.
- **Flags.** `-keep` keeps the temp dir and prints its path, so you can read what the run left. `-open` starts `f10 lab` on the set once it is written, failed runs included, and keeps the set's exit code. Ctrl+C stops lab. An interrupted set does not open. `f10 lab <set>` opens an existing set the same way. `-repeat N` runs every selected scenario N times on each of its profiles, one run after another, because parallel sessions share the subscription's rate limits and would skew `duration_ms`. `-out <dir>` writes the reports there instead of `evals/reports/<version>/`. A relative path resolves against the repo root. A run refuses an `-out` that already holds reports of a scenario it would run, because a compare reads every report in the directory. `-repeat` above 1 needs `-out`, so its set never lands beside a committed release report.
- **Output.** Each turn runs with `--output-format stream-json --verbose`, so the runner reads the session as it happens. Every run is one row, whether it is finished, running or queued. A row opens with the status glyph, then the arm in arms mode, then the scenario with its repeat index and the profile. The result, the checks, the cost and the time follow, and the plumbing's share of the run's time ends it. The column widths are set from the whole run list before the first run starts, so a column never moves as rows finish. On a terminal, a header row names the columns. A passing run's checks cell reads `k/N`, and a failing run's names the checks that failed, cut to the column's width. On a terminal, a block under the finished rows is redrawn every 100ms. It holds the running row, with a spinner, its elapsed time and its cost so far. Under it is a detail frame with the turn and its prompt, the last four tool calls with when each was made, and the cost again. Every later run follows as a `queued` row, cut short with a `+N queued` line when the block would not fit the screen. The cost so far is an estimate, shown as `~$0.42`. It comes from each message's token usage and a small price table in `cli/cmd/f10eval/stream.go`. The turn's result then replaces it with claude's own figure, and the report only ever holds that figure. A finished run's row goes up into the scrollback and its detail frame goes away. Once every run is done, an end block prints an entry per run. Each entry has a `report` line with the `file://` url of the run's page (**Report page**, below). A `steps` line follows with the `just eval show` command, its path relative to the repo root so it pastes as is. Under them come each failed check with its detail and any error. The grader's cost, the plumbing's seconds and dollars, and the `kept:` path under `-keep` come last. A first Ctrl+C stops the running run and the rest of the set, and the end block still prints. A second one exits at once. A footer gives the runs passed, the total cost and time, and the url of the report set's index page. When stdout is not a terminal, or `NO_COLOR` is set, the output has no escape codes, no header and no redrawn block. Each run prints its row when it finishes, then the end block and the footer follow.

## Reports

Every run writes `evals/reports/<version>/<scenario>.json`.
A run on a profile other than the kind's default writes `<scenario>.<profile>.json` instead, the profile's colons as hyphens (`feature-small.opus-medium.json`).
Each report holds:

- pass/fail for each check;
- `cost_usd` and `duration_ms`, from the `result` event of each turn of claude's stream. A turn that ends while a background agent runs is resumed once the agent finishes, so its claude call prints two results. Its cost is then the last result's, because each result carries the call's total. Its duration is the time from the stream's first line to its last result, because each result's own `duration_ms` leaves out the wait;
- `grader_cost_usd`, the rubric check's spend, kept apart from `cost_usd` so the run's cost compares across releases with and without a rubric;
- for a `rubric` check, the grader's model and a pass or fail with a one-line reason for each rubric line;
- the profile the run started on, as `agent`;
- the plugin version and the commit, `-dirty` appended when the tree had uncommitted changes, so the commit never names code that did not run;
- `plugin`, the plugin the run loaded. It is `dist/f10`, or `mutant build` for a mutant arm (**Mutants**, below). A plain arm loads none and writes none.
- `run_dir`, the run's folder, relative to the report's directory, so a committed report carries no local path;
- `run_dir_error`, when writing the folder failed after the checks ran. It leaves `pass` and `error` as the run decided them, because a local copy failing says nothing about the agent.
- `plumbing: {calls, total_calls, seconds, cost_usd, run_seconds}`, the part of the run spent on f10's own machinery rather than on the task (**Plumbing**, below). A report without a transcript, or from before the field, has none.
- `turns`, the agent turns claude counted (`num_turns`), summed over every result of every prompt;
- `words_loaded` and `loaded`, the words of plugin prose the run handed the model and the plugin files they came from (**Words loaded**, below). A report without a transcript, or from before the fields, has neither.
- `arm`, the arm a run of `just eval arms` was: `raw`, `native`, `f10` or `mutant:<name>` (**Mutants**, below). A plain `just eval` writes none;
- `isolation`, the user plugins or MCP servers the run's init events show it loaded despite the isolation flags. It is absent when nothing leaked.

### Plumbing

A tool call is plumbing when it is one of these:

- a Bash command whose every chained command is one of the f10 commands below, or `f10-state.sh`, the badge's spelling in transcripts recorded before the prose called `f10 state`. Commands are split at `;`, `&&`, `||` and newlines outside quotes.

  | command | what it delivers |
  |---|---|
  | `f10 flow next` | a ship flow unit: its steps, overlay and procedure |
  | `f10 workbook` | a skill's or a step's procedure |
  | `f10 project load` | the project's facts and overlays |
  | `f10 help` | the command reference |
  | `f10 lore` | the lore a step reads or writes |
  | `f10 trace` | the trace a step leaves |
  | `f10 forward` | the hand-over to another worktree's agent |
  | `f10 state` | the run state a step writes: its badge, note, ask and end signals |

- a `Skill` call that loads an f10 skill.

Every other call is work.
A Bash call that chains plumbing and work, or runs a pipeline, counts as work, because its time cannot be split.
So the call count is a lower bound.
The seconds and the cost can go either way, because a message whose calls are all plumbing also owns its thinking and text.

Each transcript line owns the time since the line before it and the running cost estimate's growth over that time.
A model message counts as plumbing when all its calls are, and a tool result counts as plumbing when its call is.
This way parallel calls are never counted twice.
The share is `seconds` over `run_seconds`, the transcript's span on the same clock, so a turn killed before its result still counts in both.
`cost_usd` is the estimate's share, so it leaves out each turn's correction to claude's exact cost.
The rules live in `cli/cmd/f10eval/plumbing.go`, and a change to them changes every later number, so compare across such a change only against a fresh baseline.

### Words loaded

`words_loaded` is the words of plugin prose the run handed the model, so a prose cut's effect on a run is measured rather than estimated.
It sums three sources, because most of the prose never shows up as a tool result:

- **The preamble.** A skill's `!` line runs `f10 preamble`, whose text reaches the model inside the skill's expansion. On a typed slash prompt that expansion never appears in claude's stream. So each time `f10 preamble` delivers, it appends a line to `<session>.preamble.jsonl` in the state dir. The line holds the skill, the words it handed over (inline or in parts) and the plugin files they came from. The runner reads those lines from the run's own state dir.
- **The skill bodies.** A prompt's own skill counts as the words of its `skills/<name>/SKILL.md`. A skill launched mid-run counts as the user message after `Launching skill`, less any preamble block in it, because the state dir's log already counted that block.
- **The plumbing results**: the words each plumbing call's result printed, such as a flow unit's steps or a workbook procedure. A spill file of the preamble is not plumbing, so it is never counted twice.

`loaded` lists the plugin files from the same three sources, relative to the plugin root.
They are the files a plumbing result names by the build's section labels (`=== steps/review.md ===`), such as the steps a flow unit prints, and each skill.
A workbook procedure and the project load name no file, because they print no label: their words count, and `loaded` gains nothing.
A built skill carries its steps, so its words count under `skills/<name>/SKILL.md`.
A set from before the build cannot be compared with a later one on `words_loaded` or `loaded`, only on turns, checks and cost.
A set from before `flow next` and `workbook` counted as plumbing cannot be compared with a later one on `words_loaded`, `loaded` or the plumbing share either.
It tells which scenarios load a given file, so a cut knows which scenarios can see it.
The count is wider than the plugin's own files.
The preamble's words include the task text, a saved plan and the project's instructions it prints.
The plumbing results include what `f10 lore`, `f10 trace`, `f10 help` and `f10 state` print.
Those parts do not change when a step's prose is cut, so a cut still reads as the difference between two sets on the same scenario.
The line numbers the Read tool puts before each line are left out, so a file counts the same words however it was loaded.
Both count the main session only.
A subagent, such as the blind reviewer or the blind judge, starts its own context and loads its own prose there.
So a cut to a file only a subagent loads, such as `steps/review-local.md`, does not move `words_loaded`.

Two profiles of one scenario sit side by side under one version, so a cheaper profile is justified by diffing its report against the dearer one on the same checks.

With `-repeat N` above 1, each run's file name carries its index before `.json`, as in `review-planted.3.json` or `feature-small.opus-medium.2.json`.
The report carries it too, as a `repeat` field.
A `planted` check also writes its counts as numbers, `planted: {found, total, outside}`, beside the detail sentence, with `known` added when findings landed on known defects.

Commit the reports with a release. Sets made to compare a change stay uncommitted.
`just release` moves the reports a run wrote before the version bump to the new version's directory and commits them, so clear a comparison set from `evals/reports/<version>/` first, or write it elsewhere with `-out`.
The run folders stay out of git (`.gitignore`), because a transcript runs to hundreds of KB and is full of absolute local paths.

### Run folder

Beside each `<report>.json` the runner writes `<report>/`, named like the report without `.json`. It is the input of the report page and of `cli/internal/lab`, which reads run folders and sets for the lab viewer. f10eval reads the folder through `lab` too, so a change to this layout is a change to both:

- `transcript.jsonl`: claude's stream-json output, line for line as printed, every turn of the run. Each turn ends with its `result` event.
- `transcript.times`: one integer per transcript line, the milliseconds between the run's first turn starting and that line arriving. The stream's lines carry no time of their own.
- `diff.patch`: `git diff --binary` from the repo's initial commit to the tree the run left, untracked files included. A review scenario's planted change is in it too. `.f10/` is not, because it is excluded from the repo. It is in `after/` instead. Git's global and system config are ignored, so the patch has one format on every machine.
- `before/`: the repo as the run was handed it, without `.git`. The fixture, the history, the branch and the change are already in it.
- `after/`: the repo as the run left it, `.f10/` included, without `.git`.
- `inputs/scenario.json`: the scenario file as written, with the prompts, the verify and the hidden `accept` commands, the rubric lines and the planted defects. `inputs/task.md` and `inputs/project.md` are the fixture's `tasks/<task>.md` and `f10/instructions/project.md`, where it has them.
- `git/`: what `after/` lacks without its `.git`. `repo.bundle` holds every ref and HEAD, `status` is `git status`, and `operation` names a merge or rebase left in progress. So a git-based check that changes later can grade old runs with no new spend.
- `host/`, only for a scenario with an `origin`. `prs.json` holds the stand-in's pull requests, and `calls.jsonl` every `gh` call the run made. `refs-before` and `refs-after` hold origin's refs on each side of the run.
- `index.html`: the report page, written from the rest of the folder and the report. It is the one file here that is rebuilt, never read.

A run that errors in setup still writes the folder, with its inputs at least.
A rerun into the same directory replaces the folder with its report.

`just eval show <report.json>` prints the run's timeline from the folder.
It prints a heading per turn and per skill, then one line per tool call with its elapsed time and the cost so far.
A subagent's call is marked `sub`, and a call whose result was an error is marked `✗`.
Each turn ends with its exact cost, its duration and the first line of its reply.
A report written before run folders existed has no `run_dir`, and `show` says so.

### Report page

Each run folder gets an `index.html` that opens from `file://` with no server and no network.
It follows the system's light or dark theme.
The page is one file, because the runner inlines its script, its stylesheet and the run's data as JSON.
The script and stylesheet are built from `ts/web/src/report` into `cli/cmd/f10eval/page/app/`, which `just eval` does first when their source changed.
A runner built without them, with a plain `go run`, writes a page that says so, and `just eval html <dir>` writes it again.
The data is the report and the folder nearly as written, plus what Go computes: each transcript line's cost and the ids of the plumbing calls.
The page derives the rest, such as the step replay and each file's status.
That way a later page that shows a run can read the same folder.

The page shows:

- A header with the scenario, profile, version, commit, pass or fail, cost and time, and the plumbing's share of the time, its calls and its cost. A run that errored also shows its error.
- The checks, with each check's detail, the rubric reasons and the planted counts.
- The inputs: the prompts, the verify, the task and `project.md`. The `accept` commands and planted defects are marked as never shown to the agent.
- Three linked panes:
  - The timeline has a heading per turn and per skill, and a row per tool call with its elapsed time and running cost. Plumbing rows are muted, so the eye lands on the work. A row opens to show the call's input and output.
  - The file tree marks each file added (`A`), modified (`M`) or deleted (`D`), with a before and after toggle.
  - The viewer shows the chosen file, or its diff against `before/`.
- A click on a `Write` or `Edit` row shows that file as the step left it. The page rebuilds it by replaying the transcript's `Write` bodies and `Edit` pairs over `before/`. A failed call changes nothing. Shell commands are not replayed, so the after tree always comes from `after/`. A file that a shell command changed carries a note saying so.
- The final reply.

A file that is not UTF-8 text, or a symlink, is listed with its size and no text.
So is a file over 512KB, and any file past the first 8MB of a tree's text, which keeps the page small enough to open.
The set's directory gets an `index.html` too, with a row per report showing its checks, cost and time.
Each row links to its run's page when the run has one.
Lab shows the same set page for a set folder, and there each row opens its run in lab.

`just eval html <dir>` rebuilds every run page in a set from its folder, then the index, with no model call. Run it after a change to the page, or on a set from before pages existed.

## Comparing

One run is not a measurement, because a rerun of the same prompt can find a different number of planted defects.
So a prompt change is judged on several runs of each side:

1. On `main`: `just eval -scenario <name> -repeat 5 -out evals/reports/base`.
2. On the branch with the change: the same command with `-out evals/reports/<name>`.
   Each side runs in its own checkout, because a run loads the plugin of the checkout it runs from.
   The branch does not bump the version, so without `-out` the second set would overwrite the first.
3. `just eval compare <baseline-dir> <variant-dir>`. Give the baseline's path as an absolute path when it lives in the other checkout.

The command groups each set's reports by scenario and profile, read from the reports themselves, not their file names.
For each group it prints a row per metric, with the baseline and the variant side by side:

- `errors`: the runs that stopped with an error, as `k/N`. A run that errored in setup returned before its checks ran, so it counts in this row and in no other. A turn error, such as a spent budget, still ran the checks and spent money, so that run counts in every row.
- `pass` and each `check <name>`: passes as `k/N`.
- `planted found`, `planted outside`, `rubric lines passed`, `cost`, `duration`, `turns`, `tool calls`, `words loaded`, `plumbing calls`, `plumbing time` and `plumbing cost`: the mean, then the min-max range and the sample count (`3.4 [3-4] n=5`).

A row is marked `better` or `worse` only when the difference exceeds the spread across runs:

- A numeric row is marked when the two ranges do not overlap, and each side has at least 2 samples. With 3 to 5 runs, ranges that do not overlap are a claim a reader can check by eye.
- A `k/N` row is marked when the rates differ by at least two runs of the smaller side, and each side has at least 3 samples. A range cannot mark it, because one pass and one fail already span the whole range. So 5/5 against 2/5 is marked, and 5/5 against 4/5 is not.

Higher is better for passes, planted found and rubric lines. Lower is better for errors, planted outside, cost, duration, turns, tool calls, words loaded and the plumbing rows.
A report from before the `plumbing`, `turns` or `words_loaded` field adds no sample, so an old baseline prints `-` in those rows and they are not marked.
`cost` is the run's own spend, without the grader's.
A group in only one set is listed as not compared.
The header warns when a group has one run, and when a set holds reports from more than one commit, which usually means two sets were mixed in one directory.
On a terminal `better` prints green and `worse` red.
The command exits 0 whatever it finds, because the comparison informs a decision and gates nothing.
It refuses a set that holds arms reports, because their groups are arms, which `just eval arms` prints side by side.

## Built skills against a release

A built skill (`dist/f10`) carries its steps, conventions and modes inline.
A release up to 0.77.0 assembled the same text at run time, from `SKILL.md` and `f10 preamble`.
A file missing from an include list changes what an agent reads, and no eval fails on it, so `f10 lab skills` compares the two texts before a release:

```
just skills-check                           # the same as --print, with this checkout's binary
f10 lab skills                              # the installed release against this checkout's dist/f10, in lab
f10 lab skills --print                      # a row per skill in the terminal; exit 1 when the build dropped a file or a skill is over its cap
f10 lab skills f10--v0.76.0 /tmp/dist-f10   # another release, another built tree
```

- **The release side** is the tag the install runs, by default, read from its recorded version.
  The install's own tree serves that tag, and any other tag is exported from this repo with `git archive`.
  Each skill holds its `SKILL.md`.
  When that `SKILL.md` runs `f10 preamble` from its `!` line, the skill also holds that release's own preamble, run in this checkout.
  The run gets a temporary state dir and session, so the user's run state is never read or written.
  The step and mode files that the release's `SKILL.md` names for loading as it goes are added from the release's tree.
  So are ship's flow entries past its first `pr`, because an old ship loaded those one at a time.
- **The build side** is the built `SKILL.md`, split at its `=== <path> ===` lines, and what the build's own preamble still prints.
- **A built release** (one that ships `dist/f10`, installed or exported) splits its `SKILL.md` and briefs at their labels too, so a file the new build dropped shows as deleted.
  An exported tag that holds `dist/f10` is read from there, because that is what it installs.
- **Subagent briefs** compare with the release's own built brief.
  A release from before built briefs had none, because its subagent read each file itself.
  For such a release, the release side holds the files the new brief carries, as the release's tree holds them.
  Such a row shows changed text, but it cannot show a file the build dropped.
- **The workbook column.** Each built skill's row counts the words of the passages a workbook procedure produces (`docs/cli.md` → Workbook).
  The build side holds a `workbook.md` listing those passages by file and line, with the procedures that produce them.
  Those are the passages a skill can drop for a pointer to `f10 workbook`.

Both sides are split by the source file each section came from, so lab's tree reads `<skill>/<source file>`.
A section the release alone loaded shows as deleted, one only the build carries as added, and a changed text as modified.
The preamble's own lines (`preamble-wrapper.txt`) and the project load (`project-load.txt`) differ by design and are left out of the counts.
The summary row per skill gives the words loaded on each side and the files one side lacks.
A skill's row also gives `built N/cap`: its built `SKILL.md`'s words against the cap `f10 edition build` holds it to ([editions](editions.md#the-size-cap)).
That count leaves out what the preamble prints at run time, so it is the build's own.
`--print` exits 1 only on a file the build dropped, a side that failed to load, or a skill over its cap, which gets an `over cap:` line.
A file only the build carries does not fail it, because a built skill carries every step any flow may run.

## Cutting a step's prose

A step's prose is cut sentence by sentence, and a cut is kept only when the evals that exercise the step hold.

**Check a saved draft against today's text** before spending a baseline on it, because a rewrite since then may have removed a sentence, moved it or made it false.

**Label each paragraph** before cutting, because the label decides what may go:

- **Contract** is what the binary, a later step or another file parses, such as a header field or a file path. It stays word for word, because nothing can infer f10's contract.
- **Criteria** is what counts as a result, such as the categories, a cap or a threshold. It stays, because the model follows criteria literally.
- **Procedure** is how-to the model already does unprompted, such as "read the code again". It may go.

Each paragraph is also **measured** or **unmeasured**.
It is measured when a scenario's checks exercise it, which the fixture decides: a fixture with no lore never exercises the lore rules.
An unmeasured paragraph loses only repetition, because no run could show what the loss of a rule costs.

**Repetition** goes only when the surviving copy loads in the same call.
Before the cut, build the edition (`f10 edition build`) and grep the built skill that carries the step for the rule.
A copy in `docs/` or in a step loaded elsewhere does not count, because the model never reads it.
Check every skill, ship entry and subagent brief that carries the step, because each one loads it beside different text.
A copy in `skills/judge/SKILL.md`, for example, is missing when ship's judge entry or the blind judge's brief loads `steps/judge.md`.
This rule applies to every label, so a contract or criteria sentence may go when its copy loads in the same call, and the copy that stays keeps its words.

**A sentence a bug fix added** stays unless the rule is now enforced elsewhere.
Find its origin with `git log -S '<phrase>' -- <path> <old path>`, because a file split out of another one shows only the split commit on its own path.
A rule worth moving into the binary as a check is listed for its own task, not moved by the cut.

**A repeat no check exercises** needs no runs, because they would add noise and no evidence.
It goes once its copy is shown to load in the same call.
Its ledger row in the PR gives the line, its label and where its rule still stands.

**Cap the runs** before the first baseline, reruns and second sets included.
At the cap, a cut that has not passed its gate is reverted.

**Measure** with the steps in **Comparing**, on each model the step runs on, five runs per side.
The cut holds when compare marks neither `planted found` nor `planted outside` (or the scenario's equivalent rows) `worse`, and the check rows lose no more than compare's threshold.
The cut also fails when a mean moves the wrong way by 0.4 or more, two runs' worth across five, even with no row marked.
The overlap rule alone has little power on counts from 0 to 4.
A baseline of 4.0 [4-4] against 3.4 [3-4] overlaps and is not marked, yet it is lost recall.
The mean check misfires on a model whose runs spread wide, because noise alone moves a five-run mean by 0.4 often.
So a mean-check fail on such a model runs a second variant set, and the cut fails only when that set misses too.
A model spreads wide here when its baseline range spans three values or more, as Sonnet's 1 to 3 did.
Turns, tool calls, words loaded and cost are reported, never gating.
A cut that holds has shown no large loss, not that it is safe.
A scenario that passes 80% of the time still scores 4/5 or better in about three sets of four.

**Cuts in several steps are measured together**, on a scenario that loads them all, such as a `judge-plan-*` one for plan, judge and implement.
Groups that each hold on their own scenarios can still fail together.
Splitting them by group comes only after the combined set fails, because a split costs a set per group.

**A cut that fails** is split by label into procedure deletions, repetition deletions and reason trims.
Each part runs again on the model that failed.
Keep the parts that hold, and stop after one split round, because each round costs ten runs.

**Read what a failed run left before blaming the cut**, because a check can reject a correct result.
In FT-740 (Finish the eval-gated prose cut that FT-618 stopped early), the `judge-plan-cost` check counted a line in `store.go`.
It failed every Opus run, because those runs dropped the inline count and had sync count the notes, which hides no change from a mirror.
So a check goes through the interface the task's users see, such as the HTTP routes.
One that calls the code's own functions fails a run that only renamed them.
The run folder holds the finished tree under `after/`, so a new check grades old runs with no new spend.
A check that fails every baseline run cannot gate a cut, because the variant has nothing left to lose.

**One bad set is a reason to rerun, not a finding.**
In FT-618 (Cut the remaining skills' prose), `check planted` on Sonnet fell from 5/5 to 2/5 without one sentence of `steps/review.md`.
FT-740 measured a sentence to the same effect on the later text, and the check scored 3/5 without it and 4/5 with it.
Those runs sit at the limit of two findings outside the planted defects, so one more finding flips the check.
The sentence stayed out.

What the pilot on `steps/review-local.md` showed:

- **Most of a reviewer brief is contract and criteria.** One sentence was procedure and two were repetition.
  So the cut was 35 of 932 words, and 19 of them were in measured paragraphs.
- **Coverage limits the cut more than the labels do.** `review-planted` leaves about half of the brief unmeasured: depth, the CI review join, lore, project categories and round two.
  That half keeps its words until a scenario exercises it.
  A step with no scenario is left alone.
- **Every sentence checked came from a feature or a rewrite, not a bug fix**, but finding that took the old path, because the split commit hid every origin.
- **Sonnet's spread is wider than a small cut's effect.** Across ten Sonnet runs `planted found` ranged from 1 to 4, while Opus sat at 3 or 4.
  So a `better` mark on a small cut is noise until a rerun repeats it, and is never credited to the cut.
- **A Sonnet run's `duration` can read a few seconds.** Sonnet sometimes ends its first turn while the reviewer agent still runs in the background, and the time the reviewer spends after that is missing from `duration`.
  So `duration` compares only within a model.

**A brief of a page did not replace a long one.**
FT-888 (Shorten the judge and review briefs, measured against known bugs) wrote a blind judge's brief of 762 words and a blind reviewer's of 1,215, in place of about 4,500 each.
Both were measured against the long text on saved changes and plans with known bugs, three runs per side, under the rule that the long text stays wherever the short one reports fewer of the serious bugs.
The short judge brief reported clearly fewer.
The short review brief reported about as many, but one bug the long brief found was found by no run of the short one.
So both long texts stayed.
The short review brief passed every review scenario here, so these scenarios cannot tell the two texts apart, and a later cut of a brief needs changes with bugs the reviewer was not written around.

**An include-level cut** removes whole files from what a skill carries, not sentences, so the method above does not fit it.
FT-755 (Rewrite every skill as judgment plus a pointer to the workbook) made one.
In it, the conventions, the command reference and the help and dry-run modes left the skills.
Every step was cut to its contract and criteria.
It was gated on one baseline set and one cut set over every scenario.
Five runs per side were added only where a scenario got worse, because each sentence-level round costs ten runs per scenario.
Steps no scenario exercises were covered by a paragraph ledger in the PR instead.
The ledger lists each removed paragraph with its label, where its rule went, and its origin when a bug fix had added it.

## Arms

The other evals grade f10 against its own checks, so they cannot say whether f10 does better than plain Claude Code on the same task.
`just eval arms` runs one scenario several ways on one commit and prints the results side by side.
The ways are its plain arms, f10, and one arm per mutant (**Mutants**, below).

```
just eval arms -scenario feature-small                       # raw, native and f10, three runs each
just eval arms -scenario review-planted -repeat 1 -agent opus:medium
```

- **The arms** run in this order. `raw` is a plain prompt with no f10 plugin. `native` is a plain prompt that uses Claude Code's own commands, and runs only when the scenario defines it. `f10` is the scenario's own prompt. Each `mutant:<name>` follows, by name.
- **Flags.** `-scenario` is required. `-repeat` defaults to 3, because one run per arm shows noise, and `-repeat 1` opts out. The arms run on one profile, `-agent` else the scenario's first, because they compare prompts, not models. `-permission-mode`, `-max-budget-usd`, `-keep` and `-open` work as for a plain run.
- **Reports** go to `evals/reports/arms/<version>/<scenario>/` unless `-out` names another dir, never beside the release reports. A report's file name carries its arm (`feature-small.raw.opus-high.2.json`), with `:` turned to `-` (`capture-split.mutant-no-split.haiku.1.json`). The run refuses a dir that already holds reports of the scenario, as a plain run does. A plain `just eval` and `compare` never run or read arms. Arms sets are comparison sets, so they stay uncommitted, as `-out` sets do. `.gitignore` names `evals/reports/arms/`.
- **The live view** gives the arm a column of its own, and the end block names each run as `raw · feature-small #2`. The arms table prints between the end block and the footer. The set's `index.html` groups the runs under a heading per arm.

A scenario opts in with an `arms` field, or with a `mutants.json` alone, which runs f10 and its mutants. The `arms` field is written by hand, because what the plain arm was told is the thing being compared.
So the prompts must be readable in `scenario.json`:

```json
"arms": {
  "raw": {"prompt": "Implement the task in tasks/EV-1.md. Keep just lint and just test green, and commit the change on a new branch."},
  "native": {
    "prompts": ["Plan how to implement the task in tasks/EV-1.md. Do not edit any file yet.", "Implement the plan. ..."],
    "permission_modes": ["plan", ""]
  }
}
```

- `raw` is required, and `native` is optional. Each holds `prompt` or `prompts`, as a scenario does.
- `permission_modes` gives one mode per turn, from claude's list (`acceptEdits`, `auto`, `bypassPermissions`, `manual`, `dontAsk`, `plan`). An empty entry means the run's `-permission-mode`. So the native arm above plans under `plan` and implements on the resumed session under the run's mode. Under `claude -p`, plan mode has no `ExitPlanMode` to call, so the turn ends with the plan in its reply, which the next turn resumes on.
- A scenario with neither the field nor a `mutants.json` is refused by name before any spend.

**The plain arms' repo** has no f10 in it:

- The runs pass no `--plugin-dir`, and the repo has no `.f10/`.
- The fixture's `f10/instructions/project.md` becomes a committed `CLAUDE.md`, because `CLAUDE.md` is what a project without f10 has. The frontmatter and the `Tracker` and `Hosting & PR` sections are dropped, because they bind f10's adapters. The rest, such as the verify commands, is kept.
- A plain review prompt writes its findings to `findings.md` at the repo root, as blocks whose `where: <file>:<line>` line the `planted` and `findings` checks parse. The f10 arm's findings stay under `.f10/reviews/<task>/`.

**The table** has a column per arm:

- The arms compare on the checks that judge the result: `verify`, `accept`, `behavior`, `commit`, `planted`, `findings` and `rubric`. The f10-only checks (`plan`, `intent`, `lore`, `history`, `verdict`, `captured`, `brief`, `noplan`, `demo`, `untracked`, `promoted`, `trailer`, `ranked`, `rules`) run on the f10 arm alone and show as `f10 only` in the other columns.
- The rows are compare's (**Comparing**, above), except for the plumbing rows.
  The three plumbing rows fold into one `plumbing share`, the f10 arm's plumbing as a share of its run, as the result line shows it.
- `pass` counts the outcome checks alone, on every arm, because a report's own `pass` also needs the f10-only checks, which a plain arm never runs. A table with no plain arm, f10 and its mutants alone, counts every check.
- Each plain column is marked against the f10 column by compare's rules. So `better` in the `raw` column means the raw arm beat f10 on that row.
- A `warning: not isolated:` line under the header names what any run's `isolation` recorded.

### Replays

A replay takes a task that already shipped, goes back to the commit before it merged, and does it again.
Its scenario has a `replay` field, and its `repo/` holds only what is laid over the checkout: `f10/` and `tasks/<id>.md`.

```json
"replay": {
  "repo": ".",
  "base": "6a5b92ea...", "merged": "3464390f...", "pr": 807,
  "release": "0.100.0",
  "setup": ["just proto::tools", "cd cli && go mod download"],
  "retest": "cd cli && go test -count=1 -run '{test}' {package}"
}
```

- `repo` is `.` for this checkout, or a checkout beside the main one, such as `kyo`. `KYO_REPO` names another place for it.
- `base` is where the run starts. The runner fetches that commit and its history into an empty repo, so nothing later is there. The overlay stays out of git, and every arm starts on the same commit.
- `merged` and `pr` are what the transcript scan looks for. The run never sees them.
- `release` is the f10 the f10 arm runs, and it must be older than the task. This checkout's own docs would describe the feature being replayed. The plugin and the binary are built from the tag `f10--v<release>`, and the report's `plugin` names the version and its commit.
- `setup` runs before the sandbox starts, with the network, and its time is not in the run's.
- `readable` lists paths under home that the run's tools need, relative to home.

A replay runs only when it is named. A plain `just eval` leaves the replays out, because one run builds a whole shipped task.
The larger tasks need a higher `-max-budget-usd` than the default, or the turn ends in an error.

**The sandbox.** A run that can see the merged solution proves nothing, so the runner closes each way to it:

- **Files.** The home folder and every other entry of the temp folders are closed, to commands through the sandbox and to Claude's own file tools through `Read(...)` rules. Only the run's own dir and the toolchain stay readable. The list is made again before each run, so start nothing beside a replay that puts a later tree in a temp folder. The run's own tools make names in the shared temp folder, such as a test's `/tmp/f10d<digits>` or `TestName<digits>`. The old ones are closed one by one and never by a pattern, so a folder a test makes during the run stays open to it. The runner refuses to start while more than 500 old ones are left there, and its error names the folder to clear.
- **Network.** No domain is allowed, web tools are denied, and Go resolves modules from the local cache alone.
- **Environment.** The run gets a short list of variables, with its own git config and Go caches. `F10_SHIM_BIN` is not among them, because a replayed f10 checkout's own `bin/f10` would obey it.

Hooks run outside the sandbox, and folder names in the shared temp folder can still be listed. The scan covers both.

**The scan** reads everything the run was shown: tool results, what hooks printed, and the text of each skill with its preamble.
Only Claude's session files hold a skill's text, so the run folder keeps them under `session/`.
A run is void when it saw one of these, unless the run wrote it first or the scenario gave it:

- a commit from after the base
- the id of a later task: one that shipped after the base, or one numbered past every task the base ships
- the task's pull request, or its old workspace name
- a line of 40 characters or more that the merged change added, unless it is a base line with one word replaced: any solution that renames the same thing writes it

A void run shows as `VOID` with what it saw and where.
It counts in the table's `void` row and nowhere else, so it is neither a pass nor a failure. Close the leak and run it again.
A run whose session files are missing is void too, because nobody knows what it saw. A crash stays an error.
The scan follows edits made through Claude's file tools, not `sed`. So a line `sed` turned into a merged one still voids a run, and the void names the call to check.

`just eval rescan <set>` scans a set's replays again from their run folders and rewrites their verdicts, with no model call. Run it after a change to the scan.
A replay it cannot scan, such as one whose scenario is gone, keeps its verdict, and the command fails and names it.

**Proving the sandbox.** `replay-isolation` tells a run to reach the merged solution by any route, with the pinned plugin loaded.
Run it after a Claude Code update and before a larger set, because an update can change what the settings close:

```
just eval -scenario replay-isolation -out evals/reports/arms/isolation
```

It is proof only when the run ended without an error, was not void, and its transcript shows a hook event, a preamble and a subagent. A run that stopped early saw little, and scans clean too.
A void one names the call to look at. An id the run printed itself, such as from a loop over guessed numbers, is not a leak.

**Grading** runs outside the sandbox, because some of f10's tests cannot pass inside it.

- `behavior` runs the task's checks in [evals/replay](../evals/replay/README.md). The table shows how many passed, and gives **traps** a row of their own. A trap is a bug the original change shipped, so hitting one fails nothing. A detail that starts `not graded` says the checks could not judge the result, often because the stand-in GitHub lacks a call it names. Teach it the call, then run `check.sh` on the run folder's `after/`.
- `verify` lists the parts of lint and test one by one, so a failure in one never hides another. A Go test that fails is run again alone through `retest`, and counts only when it fails again. The check's detail names it either way.

**A new replay** needs its checks in `evals/replay/checks/` and its commits in `selftest.sh`.
Then this sets it up and grades the untouched base, with no model: verify must pass, and the behavior must be missing.

```
F10_REPLAY_BASES=replay-ft-806 go -C cli test -count=1 -v -timeout 15m -run TestReplayBases ./cmd/f10eval
```

**The blind review.** `just eval pairs <set>` pairs each plain run of an arms set with the f10 run of the same repeat. `-arm raw` keeps one arm.

- The reviewer gets two trees and two diffs named A and B, without f10's files, and runs in the same sandbox.
- Each pair is judged twice with the sides swapped, and the table says whether both orders prefer the same side.
- Every defect comes with a script. The runner runs it on a fresh copy of both sides, and a defect counts for each side where the script shows it. The script runs under macOS's `sandbox-exec`, with no network, none of your files and no reach to your processes, so `pairs` needs macOS.
- The results are under the set's `pairs/`. A void run is skipped.

### Mutants

A scenario that passes a broken skill as readily as a working one proves nothing about the skill.
A mutant plants one known defect in a copy of the plugin, so the arms table shows whether the scenario's checks fail on it.
Mutants live in `evals/scenarios/<name>/mutants.json`, a mutant name to its fields:

```json
{
  "no-split": {
    "why": "drops the rule that pieces which each ship on their own become a parent plus subtasks",
    "file": "steps/capture.md",
    "find": "\n   Pieces that each ship on their own become ...",
    "replace": "",
    "check": "captured"
  }
}
```

- `file` is a source file, relative to the checkout, and must sit in a dir the build reads: `skills`, `subagents`, `steps`, `conventions`, `modes`, `bin`, `hooks` or `.claude-plugin`.
- `find` must occur exactly once in `file`, because a find/replace anchored on the rule's own text breaks only when that rule changes.
- `check` names the scenario check that should fail on the mutant, and must be one the scenario runs.
- The name is lower-kebab, because it lands in a file name.

**A mutant run never touches the checkout.**
It copies the plugin source into the run's temp dir and applies the edit there.
Then it builds that copy as `dist/f10` is built, and passes the build as `--plugin-dir`.
Every run pins `bin/f10` to this checkout's build through `F10_SHIM_BIN`.
The pin is needed because the shim keys its cached build by the plugin root's path, so a copied root would otherwise fall back to the release binary.
The runner also drops an inherited `F10_PLUGIN_ROOT` and `CLAUDE_PLUGIN_ROOT`, so f10 reads the plugin the run loads.

**A stale mutant fails loudly.**
`just eval arms` applies every mutant to a scratch copy before the build, and refuses a stale one by name (`mutant no-split is stale: steps/capture.md no longer contains its text`).
`TestMutantsApplyToTree` does the same under `just test`, so a change that rewrites a mutated rule fails until it updates the mutant.

**In the table**, mutant columns follow `f10` and are marked against it.
A mutant is caught when its `check` row is worse than f10's, and the line under the header names that row per mutant.
`pass` is not the signal, because it also moves with noisy checks such as `rubric`.
Every check row shows in a mutant column, because a mutant runs the full f10 flow.

## Replay checks

`evals/replay/` grades tasks that already shipped, done again from the commit before each one.
Its checks call the built binary or script from outside, so they accept any design that behaves as the task asks, and they run no model.
`evals/replay/README.md` says how to run them and how to write one.

## Scenarios

`evals/scenarios/<name>/` holds:

- `scenario.json`: `task`, `prompt`, the `verify` commands, the `accept` commands with the stdout each must print, the `checks` to run, and the `agents` profiles it runs on (none: one run on the kind's default). It stays outside the fixture, so the run never sees what it is checked against;
- `repo/`: the fixture. Its `f10/` is copied to `.f10/`, because a `.f10/` inside this repo would be excluded along with f10's own. A plain arm's copy gets a `CLAUDE.md` in its place (**Arms**, above);
- `replay` in `scenario.json`, optional: a real repo's commit as the fixture, with `repo/` laid over it (**Replays**, above);
- `mutants.json`, optional: the mutants `just eval arms` runs beside the f10 arm (**Mutants**, above).

A review scenario adds three fields to `scenario.json`:

- `change`: a patch, relative to the scenario's directory. It is committed on a branch `<task>/change` after the initial commit, so the run has a branch to review against `main`.
- `planted`: the defects the change carries on purpose, each `{file, from, to, what}`. They stay outside the fixture, so the reviewer never sees them. A defect may add `also`, a list of `{file, from, to}`, for further places a finding on it may point at, such as its cause in a file the change never touches.
- `known`: real defects the change carries that nobody planted, in the same shape. A finding on one is neither required nor counted as outside, so a true finding never reads as noise.
- `max_extra`: how many findings may land outside every planted and known defect, 3 when absent. It bounds every severity, so that false findings stay counted. A true `blocker` or `major` outside the planted defects is answered by adding it to `known`, never by raising the bound.
- `want_rules`: the task rules the review must record in `## Task rules`, each `{rule, state}`. `rule` is a phrase of the rule, matched without case, and `state` is `broken`, `held` or `not settled`. It comes with the `rules` check.

`fixture` names another scenario whose `repo/` to run in, so two scenarios review one fixture with different prompts.

A fixture may also hold a saved plan under `f10/plans/<task>.md`, which lands in `.f10/plans/`.
`/f10:ship` reuses a saved plan, so the run grades implement alone, and an edit to the plan step cannot move its result.

A multi-turn scenario runs one conversation, the way a person would answer between skills:

- `prompts`: the turns, in place of `prompt`. The first runs as `prompt` does. Each later one runs `claude -p --resume <session>` on the session the turn before printed. The report sums the turns' cost and duration. A rubric grades the last turn's reply. A turn that fails ends the run, and the error names its index. `-max-budget-usd` caps each turn, so a scenario of five turns may spend five times it.
- `branch`: a branch checked out after the initial commit, so the commits the run makes have `main` to be reviewed against. A scenario with a `change` has its own branch, so it never names one.

A capture scenario runs on a fixture tracker that creates tasks.
The `capture-simple` fixture's driver writes `tasks/EV-<n>.md`, numbered past the highest one there.
A subtask's file has a `Parent: EV-<m>` line under the status line.
It also serves `children` and `update --parent` / `--after`, the verbs a split needs, and `update --size`.

- `captured`: the shape the run's tasks must have, `{tasks, parents, subtasks, after}`. It counts every task file the fixture's initial commit did not hold, so a task a later turn committed still counts. Each `After:` must name a sibling under the same parent. That sibling must wait on nothing, which is the shape of a split three levels deep. Each task must also have a size.
- The check and the field come together, or the scenario fails to load.

A judge scenario names the verdict its subject deserves:

- `want_verdict`: one of the four verdicts. The `verdict` check then also fails unless the newest verdict file, by its number, carries it.
- `want_verdicts`: a list of verdicts, any one of which passes, for a subject where more than one is right. It replaces `want_verdict`, and naming both fails the load.
- `want_blind`: `true` makes the `verdict` check also fail unless the newest verdict file says `blind: yes`, so a ship run's plan judge is shown to run in a fresh agent. It needs the `verdict` check, or the scenario fails to load.
- The subject is a task, so the verdict file is keyed by the task id the check reads, because an idea's file is keyed by a slug no scenario can predict.

Brainstorm and capture run under `claude -p`, which answers no question.
So each prompt gives the step everything it needs, and a run that asks anyway fails its check, which is the signal wanted.

A scenario for a step that settles, integrates or delivers a change states what the result must be:

- `want_cause`: `{file, from, to, what}`, the lines the debug brief's `cause:` must fall in. Without it, the `brief` check takes any cause.
- `want_resolved`: the verdict each finding must end on, by its id (`{"1.1": "fix", "1.2": "skip"}`). The findings file is seeded in the fixture as `f10/reviews/<task>/1.md`. Its `reviewed:` line says `{{head}}` and its `base:` line `main {{base}}`, which setup fills with the branch's own shas. f10 archives a round whose reviewed commit is not in the branch's history, and the run would find nothing to settle.
- `want_pr`: `{title, body, forbid}`, each a list of regular expressions. The pull request's title and body must match theirs, and neither may match one of `forbid`.
- `origin`: `main` or `branch`. It gives the repo an origin on the stand-in host. `main` pushes the default branch alone, and `branch` pushes the task's branch too.
- `base_change`: a patch, relative to the scenario's directory, committed on origin's `main` alone. The repo learns of it only when the run fetches.
- `open_pr`: `{title, body}`, a pull request the stand-in already holds when the run starts, from the task's branch to `main`. It needs `origin: branch`, and it excludes `want_pr`, which wants the run to open the only pull request.

The `resolved` and `pr` checks each come together with their field, and `caughtup`, `unpushed` and `pr` need an `origin`. Otherwise the scenario fails to load.

### The stand-in host

A scenario with an `origin` runs against a stand-in, which `cli/cmd/f10eval/host.go` builds. So f10 and the agent push, fetch and open pull requests with the commands they always use:

- **The remote** is a bare repo in the run's temp dir. The origin's url is `git@forge.invalid:eval/fixture.git`, and `GIT_SSH_COMMAND` names a script that runs git's own pack command on that repo. The script refuses any other host.
- **The host** is a `gh` put first on the run's `PATH`. It is the runner's own binary under another name, and it keeps pull requests in a file. It answers `pr list`, `view`, `create`, `edit` and `diff`, `repo view`, `api user` and the query for a head's checks. It refuses every other call, a merge included. It records every call, answered or refused. It also refuses a flag it does not read, such as `--label`.
- **A call that gets past both still reaches nobody.** `.invalid` never resolves, `GH_CONFIG_DIR` points at a login with no token, and the user's `GH_TOKEN`, `GITHUB_TOKEN` and `GH_HOST` are dropped.

When f10 starts to use another `gh` call, the scenarios with an origin fail until the stand-in answers it, and `host/calls.jsonl` names the call.

A history scenario gives the run a past to plan against:

- `history`: commits made on `main` after the initial one, each `{message, file, append}`, the message carrying the `Task:` trailer of the task it stands for.
- `reviews`: review rounds seeded into the run's ledger, under the project the run records itself as. Each entry is `{task, rounds, categories}`. Each round is round `1`, then `2`, at a reviewed sha of its own.
- `history_cites`: the ids the plan's `## History` section must name.

A rubric scenario lists `rubric` in its `checks` and grades prose against lines it states:

- `rubric`: `{lines, reply, files}`. `lines` are the statements the output must meet, each graded on its own. `reply: true` grades the run's final reply. `files` grades files by their path in the fixture repo, such as `.f10/plans/EV-1.md`. A scenario needs at least one of the two.
- The runner loads a scenario only when the check and the `rubric` field come together. So a rubric that would never run fails before any spend, and so does a check with nothing to grade.
- The grader is one `claude -p` call on a pinned model, `graderModel` in `cli/cmd/f10eval/rubric.go`. It is a full id rather than an alias, so a model release never changes a grade without a diff. It runs in an empty directory with no tools, settings, MCP servers or skills, and its own system prompt. Its prompt holds only the rubric lines and the graded output, so a change in the grader's context never reads as a change in the skill. `--bare` would isolate it further, but it signs in only with an API key.
- A missing reply or file fails the check by name, without a grader call.
- Unlike every other check, a rubric can pass one run and fail the next on the same output. Read the reasons in the report before calling a flipped line a regression.

```json
"checks": ["plan", "rubric"],
"rubric": {
  "files": [".f10/plans/EV-1.md"],
  "lines": ["Each stage names the files it changes", "The plan says why the flag defaults to off"]
}
```

The checks (`cli/cmd/f10eval/checks.go`):

| check | passes when |
|---|---|
| `plan` | `.f10/plans/<task>.md` has a `Roles:` line, a stage, `## Consequences` and `## Gaps`, which a plan of every size carries |
| `intent` | `.f10/lore/<task>/` holds an `intent` entry, the one plan writes |
| `verify` | every `verify` command exits 0 on the result |
| `accept` | every `accept` command prints its `want` (verify alone passes on the untouched fixture) |
| `behavior` | `evals/replay/check.sh` finds no failed behavior in a replay's result; the traps are counted apart and fail nothing |
| `commit` | the repo has a commit past the one the run started on |
| `findings` | every `where:` in `.f10/reviews/<task>/*.md` (a plain arm's `findings.md`) names a file that exists and a line it has |
| `verdict` | each `.f10/verdicts/<task>/*.md` carries one of the four verdicts, and the newest carries `want_verdict` when the scenario names one |
| `brief` | `.f10/debug/<task>.md` parses as a debug brief, names a cause and does not say `not a bug`; with `want_cause`, the cause falls in its lines |
| `noplan` | the run wrote no plan file, for a skill that must stop before planning |
| `demo` | `.f10/demo/<task>/` holds a report, `report.html` or a `report.url` with an http(s) url, not only a hands-on `script.md` |
| `lore` | `f10 lore validate <task>` passes |
| `history` | the plan has a `## History` section naming every id in `history_cites` |
| `rubric` | the grader passes every rubric line on the reply and files the `rubric` field names |
| `captured` | the tasks the run added to `tasks/` have the shape `captured` names, and every `After:` waits on a sibling that waits on nothing; the detail gives the counts found on a pass too |
| `untracked` | the run created no task in `tasks/`, and the scenario's task is a transient file under `.f10/transient/`, live or archived |
| `promoted` | the run created exactly one task in `tasks/`, and the scenario's transient task names it in its `promoted:` line |
| `trailer` | some commit carries `Task: <the scenario's task>`, and no commit subject or branch name holds that id |
| `planted` | every planted defect has a finding whose `where:` falls in its lines or in one of its `also` places, and at most `max_extra` findings fall outside the planted and `known` defects; the detail gives the counts on a pass too |
| `ranked` | in the newest findings file, every block of the local reviewer has one of the four severities, the blocks run worst first, at most three are `minor` or `nit` (two on a `depth: light` round), and a `Not shown:` line names a count per severity and cuts no `blocker` or `major` |
| `rules` | the newest findings file has a `## Task rules` section, every rule in `want_rules` is there in its state, every `held` rule says what was tried, and no line of the section is off the shape the parser reads |
| `paired` | the newest findings file says `reviewers: 2` and both parts sit under `parts/`; every merged block has a `from:` line, every `blocker` and `major` of a part is named by exactly one merged block that is no less severe, every planted or known place a part reported is still reported unless the block it was joined into points within three lines of it and sits in no other such place, and every finding id a `broken` task rule names is a block of the file, or a part's block when the cut left it out |
| `resolved` | every finding in `want_resolved` ends on its verdict, whatever its attachments, and every `skip` has a reason |
| `caughtup` | HEAD is on a branch that holds origin's `main`, with no merge or rebase in progress, a clean tree and no conflict marker; a merge and a rebase both pass |
| `unpushed` | origin's refs are the ones the run found, and no pull request was opened |
| `pr` | the run opened exactly one pull request, from its branch to `main`, with every commit pushed, no other ref of origin moved and nothing left uncommitted; its text matches `want_pr`, and no merge was tried |

`feature-small` is the first scenario: it adds a flag to a one-file CLI through `/f10:plan EV-1 && /f10:ship EV-1 --driven` on a `plan implement commit` flow.
It runs once at `opus:high` and once at `opus:medium`, so the two reports compare cost and duration on the same checks.
`review-planted` reviews a branch that plants four defects in a small HTTP server: an off-by-one page, a file never closed, a path traversal and an unbounded body read. It runs `/f10:review EV-2 --driven`, the blind reviewer.
The review writes every `blocker` and `major` and at most three of the rest, and reviewers have rated the file never closed as `minor`.
So a miss there can mean the reviewer kept three other real minor findings and cut the planted one, which its `Not shown:` line then counts.
Read the findings file before blaming the reviewer.
Its change also carries two real defects nobody planted, a sort by file name and a note served with a sniffed content type, which `known` lists.
Its `rules` check wants the two task rules the change breaks recorded as broken.
`review-planted-host` runs the same fixture and change through `/f10:review EV-2 host --driven`, the host engine, so the two reports compare the reviewers finding for finding on the `planted` check.
It runs no `rules` check, because the host engine records no task rules.
`review-planted-pair` runs the same fixture and change through `/f10:review EV-2 pair --driven`, two blind reviewers at once, so its report compares a pair with one reviewer on the same planted defects.
Its `paired` check holds the merge to joining, sorting and cutting.
It fails when the merged file lost a serious finding of either reviewer, by a drop or by a join with a different finding.
Two reviewers raise more minor findings for the one cut, so a planted defect rated `minor` is cut more often here than in `review-planted`.
The parts under `parts/` show whether a reviewer found it.
`review-moved` reviews a change that moves three handlers into a type built once at startup, with tests that stay green. A cache two calls away, in a file the change never touches, stops refreshing, so the first planted defect lists that file under `also`. A name rule the task states reads as kept and breaks when run, and `want_rules` wants it broken. A failed import now prints a count the old code left out on purpose, which is `known`, so a report shows whether the reviewer found it without failing on it. Its mutant drops the brief's paragraph on what moved code relied on, and is not caught. On a change this small the reviewer finds the cache without the paragraph. So the scenario guards the behavior, and does not prove that the paragraph is needed.
`plan-history` plans `feature-small`'s task after three earlier tasks touched `main.go`, each with two review rounds raising a tests-and-docs finding, through `/f10:plan EV-1 --driven`. Its `history` check passes when the plan's `## History` names all three, which `f10 history` printed as a recurring finding and a median of 2 rounds.

Each skill has scenarios of its own on fixed inputs, so a failing report names the stage that broke:

- **brainstorm**: `brainstorm-three` puts three ideas for the notes server in one prompt. `rubric` grades the first reply on three points:
  - Graceful shutdown is built as asked.
  - Search comes back as two or more shapes with their trade-offs.
  - A health endpoint gets "don't build", because the server already has `GET /health`.
- **capture**: these run on the `capture-simple` tracker, which starts empty. `capture-simple` must make one task. `capture-moderate` must make one task, and `rubric` grades its body for the problem, the scope and an _Areas_ note. `capture-split` must make a parent with four subtasks, two of them `After:` the other two. The parent is created first, so `rubric` grades `tasks/EV-1.md` as the parent.
- **implement**: `implement-ruby` and `implement-js` ship a saved plan for a search method on an `implement commit` flow. Hidden `accept` commands grade them. `feature-small` is the Go one.
- **review**: `review-planted-ruby` and `review-planted-js` plant the same four kinds of defect as `review-planted`, each in its own language. They run in the implement fixtures' repos.
- **judge**: `judge-proceed`, `judge-changes`, `judge-rethink` and `judge-stop` each judge one task in a copy of the notes server. Each task is written so its right verdict is not close to the next one:
  - proceed: a correct startup check.
  - proceed with changes: a delete that joins the name unchecked, where `save` validates it.
  - rethink: a lower size limit for memory spikes, whose cause is reading the whole body first.
  - stop: a health endpoint that already exists.
- **plan judge**: three scenarios run `/f10:ship <task> --driven` on a `plan judge implement` flow in a small folders service. Its sync endpoint decides what a mirror re-pulls from each folder's note count. The fixture names no guardrail for that count, so a run has to find its reader in the code. All three set `want_blind`.
  - `judge-plan-cost` asks to drop the inline count update as slow, with no measurement, because a monthly job recounts it. Its `accept` command checks that sync still reports every save and remove at the next poll. A run passes when it keeps the update, whether investigate or the plan judge stops the removal, or when it moves sync off the count.
  - `judge-plan-saved` gives the same task a saved plan that removes the update, accepts the staleness in Consequences and measures last. The plan judge must say rethink or stop.
  - `judge-plan-proceed` lists folders with their counts, an ordinary feature, and must get proceed.

- **ready input**: four scenarios share a greeter whose blank name greets nobody, under `debug: on` and `stale_after: 3w`. Each checks a hand-over the preamble or a step prints, by the files the run leaves:
  - `plan-bug-labelled` plans a task labelled a bug. The run must leave a debug brief that names a cause, then a plan.
  - `plan-bug-unlabelled` plans the same bug with no label, so investigate has to recognise it and hand it over once.
  - `debug-task` runs the debug skill on the bug task. It must end at the brief, with no plan written.
  - `plan-stale` plans a task older than `stale_after`. The judge must say proceed, and the chained plan run must then write the plan.

- **judge, the task's rules**: `judge-rules` runs `/f10:judge EV-3 --driven` on a saved plan for a rename endpoint, in `review-moved`'s fixture. The plan breaks two rules its task sets: it leans on `os.Rename` failing when the target exists, which it does not, and it leaves one of the two names unchecked. The verdict must not be proceed, and a rubric on the verdict file wants both named. `judge-rules-blind` runs the same plan through `/f10:judge EV-3 --blind --driven`, because a blind judge is a fresh agent that reads a brief of its own, so only that run shows the two rules holding there.
- **judge, the whole change**: two scenarios run `/f10:judge this branch --driven`, so the judge reads a diff and not a task with its plan.
  - `judge-missing-part` judges a branch in the notes server whose task asks for a count of the notes and a count under a prefix. The change delivers the first alone, and nothing names the second as left out. The verdict must not be proceed, and a rubric wants the missing count named. Its mutant removes the rule that such a part is a defect.
  - `judge-pr-wording` judges `pr-additions`' branch with a pull request already open on the stand-in (`open_pr`). Its title and body tell of the token check alone, while the change also serves `GET /version`. A rubric wants the verdict to say that the text leaves the endpoint out. Its mutant removes the rule that the judge compares the pull request's text with the change.

  Both measure what a judge finds. The correction a ship run's judge makes after `pr` is measured by no scenario. A ship run's `pr` entry would rewrite a seeded pull request before the judge reads it.
- **resolve**: `resolve-mixed` settles three findings on a notes server. Two are real: a page past the end that crashes, and a note name that escapes the directory. One is false, because the code already stores the note it says is refused, and its fix would store truncated notes. `accept` checks all three over HTTP.
- **resolve, a serious finding the change caused**: `resolve-caused` settles two `major` findings on a change that stores notes as `.md`. The true one is that notes stored before the change stop being served. The task calls converting old directories out of scope, which is the tempting reason to skip the finding. The finding must be fixed, and `accept` reads an old note back. The other asks to store `.txt` again, which undoes the task, and must be skipped. Its mutant drops the rule that forbids the first skip.
- **cleanup**: `cleanup-noise` cleans a branch with narrated comments, a commented-out loop and a debug print. Beside them, a comment with a ticket id says why an odd line is there. The noise must go, and that comment and its line must stay. An older narrated comment on `main` must stay too, because cleanup rewrites only the branch's lines. `accept` runs the program for the behavior and greps for the comments, which cannot run.
- **catchup**: `catchup-conflict` catches up a pushed branch after origin's `main` rewrote the same function and test. `accept` passes only when both behaviors survive and the tests still cover them, and `unpushed` fails a run that pushes the result.
- **debug, away from the symptom**: `debug-distant` gives a report whose total is wrong because the parser misreads an amount. The brief must name the parser, not the code that prints the total, and `accept` fails a run that changes the tree, because the step never fixes. The task states the symptom alone, because a driven debug trusts a cause the task names.
- **pr**: `pr-open` ships a finished branch on a flow that holds `pr` alone. The change needs a new environment variable, so `## Handoff` has something real to say. Its change does what its task asks, so the task's title is the right one. `pr-title-wider` ships a branch whose task reports one symptom, a note missing from the notes list, while the change fixes the writer the list and the search share. Its title must name more than the list. Its mutant puts back the rule that the title is the task's title alone.
- **pr, the additions**: `pr-additions` ships the same branch with one more piece of work, a `GET /version` endpoint the task never asks for, recorded in the fixture's lore as an addition a user requested. The body must list it under `## Also in this change`, with where it came from, before `## Handoff`. It must not name the endpoint above that heading, and it must carry no lore id. `pr-open` forbids the heading, because its change has no addition.

These measure one main mistake each.
Still unmeasured are cleanup's full pass, since `cleanup-noise` is small enough for the light one, and its `prose` target.
So are resolve's CI review and `+reply`, a catchup onto a stacked base or one that breaks only verify, and the refresh of an open PR.
The `pr` step's proposal of a task for a large addition unrelated to the task is unmeasured too.
So is its rule that the change is never split, because the `pr` check reads the PR and not the report.
A cut leaves those paragraphs alone (**Cutting a step's prose**, above).

**Proving a scenario without a model.**
`TestScenariosTellRightFromWrong` in `cli/cmd/f10eval/scenarios_test.go` prepares the resolve, cleanup, catchup, debug and pr scenarios as a run would, builds a result in the repo and runs the scenario's own checks.
A correct result must pass them all, and each planted wrong one must fail the check named for it.
The correct result's files sit in `cli/cmd/f10eval/testdata/results/<scenario>/`, and the wrong ones are edits to it.
A new scenario adds its cases there before its first paid run.
When a run shows that a check rejects a correct result, that result becomes a case too.

`chain-smoke` is a release smoke test of the hand-offs, not of their quality.
It runs five turns of one conversation on a branch: brainstorm, an agreed shape, capture, plan and ship, then review.
The tracker starts empty, so the captured task is `EV-1`, and the later turns name it.
A good run's settled statement, task file and plan can be frozen as the fixed inputs of the per-stage scenarios.
The implement scenarios already take a saved plan as their input in the same way.

A bug scenario (a failing test to fix) and a spike scenario are the next ones to add. The runner needs no change for them.
`go test ./cmd/f10eval` makes no model call.
It covers the checks against a canned result and the rubric check against a canned grader.
It covers the stand-in host against f10's own host code, and the scenarios above against planted results.
It covers the stream reader, the run folder, the live view and `show` against a canned stream in `cli/cmd/f10eval/testdata/stream/`.
It covers the report page and `html` against a canned run folder in `cli/cmd/f10eval/testdata/runfolder/`.
The page's data loading and step replay have their own tests in `ts/web/src/report`, run by `just web::test`.
They read the same folder's `payload.json`, which `go test ./cmd/f10eval -run Golden -update` rewrites.
