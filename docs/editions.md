# Editions

An **edition** is f10's plugin under a name and a skill set of its own, such as `acme` with `/acme:plan` and no `review`.
`f10 edition build` renders the plugin source into a plugin directory for one edition.
The default edition is `f10` with every skill.

## The source

The source is the plugin's own tree: `skills/`, `subagents/`, `steps/`, `conventions/`, `modes/`, `hooks/hooks.json`, `.claude-plugin/plugin.json` and `bin/`.
It is written as the default edition, so names carry no markers.
A skill's source names the files it carries with include fences.
So the source skills are not a working plugin on their own, and only a build is.

### The name

The name is not marked, because the source writes the default name `f10` where an edition writes its own.
The build rewrites it by context:

- `/f10:` is the skill prefix, so it becomes `/<name>:` everywhere.
- The standalone word `f10` becomes `<name>`.
  That covers the CLI in code (`f10 task read`) and the hooks matcher (`"f10:.*"`).
  It also covers `plugin.json`'s `name` and the product name in prose (`# f10 · plan`).
- The word stays `f10` inside an identifier, because the repo format is shared by every edition:
  - after a letter, a digit, `.`, `/`, `-` or `_`: `.f10/`, `~/.claude/f10`, `amberpixels/f10`
    A per-user path such as `~/.claude/f10` is the default edition's path.
    At run time each edition uses its own name there ([the CLI reference](cli.md#edition)).
  - before a letter, a digit, `-`, `_`, `/` or `@`: `f10--v0.100.0`, `f10@amberpixels`
  - before a `.` that is followed by a letter or a digit: `f10.FT-716`, whereas a sentence's full stop (`run f10.`) does not count
  - in uppercase: `F10_ROOTS`
- A file of the plugin's own `bin/` is the exception, because the build names those files after the edition ([The build](#the-build)).
  The shim `bin/f10` becomes `bin/<name>` where it stands bare or after `${CLAUDE_PLUGIN_ROOT}`, and a script such as `f10-state.sh`, the status-line renderer, becomes `<name>-state.sh`.
  Any other directory's `bin/f10`, such as `~/.local/bin/f10`, is the release binary and keeps its name.
- A team's own text is renamed by the same rule: its steps, its overlays and its `project.md`.
  So a team step may type `f10 pr create` or `acme pr create`, and both run the edition's CLI.
  A team names the upstream project as `amberpixels/f10`, which the rule leaves alone.

So write a path, a script name or a repo name with its separators, and write the bare word only where an edition should show its own name.
The probe-edition test (`cli/internal/edition/build_test.go`) builds an `acme` edition over the real source and fails on any `f10` left outside an identifier, with its file and line.

### Conditionals

A line that holds only when the edition keeps a skill goes between fences, each on a line of its own:

```markdown
<!-- edition: if review -->
Then run the **review** step.
<!-- edition: else -->
The change opens as a PR with no review.
<!-- edition: end -->
```

- `if <skill> [<skill>...]` keeps its lines when the edition keeps every skill named.
- `if not <skill>` keeps its lines when the edition cuts that skill.
- `else` flips the branch once, and `end` closes it.
- Fences nest.
- The fence lines never reach the output, the default edition's included.
- A fence is alone on its line, so `<!-- edition:` after other text on a line fails the build.
- Markdown shows an HTML comment as nothing, so the source still reads as plain prose.
- Only a comment that opens with `<!-- edition:` is a fence, and every other comment passes through.

A fence works on whole lines, because the prose writes one sentence per line, so a conditional clause gets a line of its own.
The build fails on a fence it cannot read, and names the file and the line.
A fence cannot be read when it has:

- an unknown skill
- an `if` that never ends
- an `else` or `end` with no `if`
- a second `else`
- any other `<!-- edition:` comment

### Includes

A skill or a subagent brief names the files it carries with an include fence, alone on its line:

```markdown
<!-- edition: include conventions/core.md -->
<!-- edition: include modes/driven.md -->
<!-- edition: include steps/investigate.md steps/plan.md -->
```

- Each name is a `.md` file under `conventions/`, `modes/` or `steps/`, or `commands`, the text `f10 help --agent` prints.
  No skill names `commands` today: a run reads `f10 <command> --help` instead, and a layout test keeps it out.
- The build puts each file there, rendered for the edition, under a label line such as `=== steps/plan.md ===`.
  Before the first label, the build writes one sentence saying that a label opens a section carried in the text and that nothing is read from disk.
  The installed plugin has no `steps/`, `conventions/` or `modes/` directory, so prose may name such a path only when every file that carries the prose also carries that section.
  Elsewhere it names the step in words ("the resolve step") or states the rule in place.
  The facts line reads the steps a skill carries from these labels.
- Each included step ends with a line naming its overlay's section in the project load, so an overlay is read as extending that step.
- An include fence inside an `if` fence follows it, so an edition that cuts a skill can drop the steps only that skill needs.
- The build fails on each of these, naming the file and the line:
  - a name it cannot include
  - a file included twice into one output
  - an include fence in a file that is itself included, or that is neither a skill nor a brief

## The build

`f10 edition build [--name NAME] [--skills LIST] [--commands LIST] [--source DIR] [--out DIR]` writes the following.
A team's own edition is built from a manifest instead ([Building from a manifest](#building-from-a-manifest)).

- `skills/<skill>/` for each kept skill, rendered with its includes expanded.
  A cut skill's directory is left out.
- `subagents/`, each brief rendered with its includes expanded.
  A step a subagent runs is carried here, and the spawning step names the brief by `${CLAUDE_PLUGIN_ROOT}/subagents/<name>.md`.
- `hooks/hooks.json` and `.claude-plugin/plugin.json`, rendered as text and then parsed, so a render that breaks either fails the build.
  They are never re-encoded, so their key order and indentation stay as written.
- `bin/`, each file copied byte for byte with its mode bits.
  A custom edition's build names the files after the edition: the shim `f10` is written as `<name>`, and each `f10-<x>` script as `<name>-<x>`.
  Every enabled plugin's `bin/` is on the session's PATH, so a name two editions shared would be answered by whichever plugin came first.
  One edition's skills would then write the other's run state.
  The scripts find the shim and each other through the plugin's name in `plugin.json`, which is why the copies need no edit.
  The build fails when a hook in `hooks/hooks.json` runs a plugin file it did not write.
  The default edition's files keep their names.

`steps/`, `conventions/` and `modes/` are not written, because the skills and briefs carry their text.
`marketplace.json` is not written by a build: `f10 edition publish` writes it ([Publishing](#publishing)).

Before it swaps the build in, the build checks it (`edition.Check`):

- A step a built file follows must be carried by that file, or be a brief.
  A file follows a step by a bold step name in a skill's own text, or by `the **X** step` in a step a skill carries.
- Every `steps/`, `conventions/` or `modes/` path a built file names must be a section a label in it opens.
  A ship entry also gets the sections of ship's `SKILL.md`, which it is always read beside, but not another entry's.
  Every section counts, conventions and modes included, while a fenced block is skipped, because its examples cite repo paths.
- Every `${CLAUDE_PLUGIN_ROOT}/<path>` a built file names must be in the build.
- No built skill or brief may run a command the edition cuts (`edition.CheckCommands`).
  Only an invocation counts: `<name> <command>` in a code span, or on a line of a fenced or indented block.
  Prose that names the product, such as a skill's description ("acme board skill"), never counts.

A failure lists every file and line that does not hold, and leaves the previous build in place.

### The size cap

A built skill's `SKILL.md` loads whole into the context on every run, so the build caps its size (`edition.CheckSizes`).
The count is the file's whitespace-separated words, with everything inlined.
That covers the skill's own text, its steps, the core convention and its modes.
The cap is 8,600 words (`edition.MaxSkillWords`).
That is just above the largest built skill, resolve at about 8,000, with room for an overlay an edition inlines.
It is meant to come down towards about 5,000 tokens as the skills thin out, so lower it to just above the largest skill each time one shrinks.

A skill over its cap fails the build, which names the skill, its count and its five largest sections.
No skill has an allowance past the cap: ship fits because its flow steps live in entry files (below), not in its `SKILL.md`.

A skill's **entry files** are `skills/<skill>/entries/*.md`.
They are built like its `SKILL.md`, include fences and all, but never load with it.
Only ship has them: one per unit of its flow, which `f10 flow next` prints one at a time ([skills and steps](skills-and-steps.md#ship-runs-one-unit-at-a-time)).
The build checks them as it checks `SKILL.md` (closure, cut commands), and counts a step an entry file carries as carried by the skill.
Each entry file is capped at 26,000 characters (`edition.MaxEntryChars`).
That keeps a unit with its overlay and procedure under the host's 30,000-character inline output.
A step that grows past the cap is split into two units.
`f10 lab skills --print` prints the same count against the same cap on each skill's row ([evals](evals.md#built-skills-against-a-release)).

### What an edition keeps

`--skills` lists the skills the edition keeps, and `--commands` lists the top-level CLI commands it keeps.
Either one absent or empty keeps everything.

Some skills can never be cut, because the runtime prompts them whatever a project's flows say:

- `ship`, because every flow runs through it
- `ci`, because the daemon and the watcher send a red PR to it
- `catchup`, because the daemon and the watcher send a branch behind its base to it
- every skill the built-in flow (`plan implement pr finish`) names, because a project that declares no flow runs it

Some commands can never be cut either, so a `--commands` list need not name them.
These are the **core**, which holds every hidden plumbing command.
It also holds the commands the plugin's own scripts and hooks run: `agents`, `config`, `daemon`, `flow`, `help`, `inbox` and `workbook`.
A test reads `bin/` and `hooks/hooks.json` for the commands they run and fails on one outside the core.
The build checks every other dependency itself: a kept skill that runs a cut command fails the build, as above.

The build records the result in its `.edition` marker, a small YAML file:

```yaml
name: acme
runtime: 0.100.0
skills: [plan, ship, ...]
cut_skills: [review]
cut_commands: [edition, lab]
```

A marker that holds only a name, as every build before cuts wrote, reads as nothing cut.
`runtime:` is the f10 release the built plugin runs on: the shim downloads it and `doctor` compares the binary with it, in place of `plugin.json`'s version.
A marker without it falls back to `plugin.json`'s version, which is the release for every build of f10's own source.

### What the runtime does with the cuts

The shim exports `F10_PLUGIN_ROOT` to every binary it runs, and the binary reads the root's `.edition` at startup.
A root whose marker names another edition is ignored, so a root inherited from another edition's process never lends it its cuts.

- **A cut command** is hidden from `--help`, `help --all`, `help --agent` and shell completion.
  Running it, any command under it, `help <cmd>` or `<cmd> --help` fails with `<cmd> is not part of the acme edition`.
- **A flow that runs a cut skill** is an error when `project.md` loads: an entry naming the skill, or `ship`, which every flow runs through.
  Every command but `config`, `init` and `doctor` stops on it, so `f10 start` refuses the task before any agent opens.
  An entry naming no skill, such as `implement`, `pr` or a project-defined `e2e`, is never affected.
- **The daemon** learns a caller's cut skills from the `F10-Edition-Cut-Skills` header, beside `F10-Edition`, and a batch records them in its record (`cut_skills:`).
  Before the daemon sends any skill, it checks that skill against the batch's cuts, and halts the task instead of prompting a skill the plugin lacks.
  The daemon itself runs with no edition's root or cuts, because it serves every edition.
  A command the daemon serves checks the flows against the caller's edition, the one its call carries.
- **A prompt** never names a skill the edition cut.
  A discussion leaves out the `start --propose` proposal when `start` is cut.
  A closed task suggests a follow-up task in the tracker when `capture` is cut.

A process no shim starts, such as `f10 --edition acme mcp`, has no plugin root, so it knows the name and no cuts.

The out directory is replaced whole.
The build writes into a temporary directory beside it and swaps it in, so a failed build leaves the previous one as it was.
Every build writes an `.edition` file, holding the edition's name and its cuts, which marks the directory as a build.
The build refuses an out that holds the source or sits inside a directory the build reads.
It compares directories by identity, so a symlink or a case-insensitive filesystem cannot hide the source.
It also refuses a non-empty out with no `.edition` file, because that is not a previous build, even when it holds a `plugin.json` of its own.
The default out is `<source>/dist/<name>`.
The default edition's build, `dist/f10`, is committed, because the marketplace installs it, and `.gitignore` keeps every other edition's out of git.

**Size.** Claude Code 2.1.340 loads a 254 KB skill whole, and ship, which carries every step a flow can reach, is about that size.
A test fails a skill past 260 KB, and plan and ship together past 400 KB, because a driven batch runs both in one session.
After a compaction Claude Code keeps at most the start of an invoked skill, so the plugin's `f10-inject.sh` names the running skill's built file for the model to read again.

## Building from a manifest

A team keeps its edition in a repo of its own, which holds no f10 source.
The repo holds a manifest, and `f10 edition build --manifest edition.yaml` builds the edition it describes:

```yaml
name: acme              # the plugin name and the skill prefix
f10: 0.100.0            # the f10 release the edition builds against and runs on
version: 1.2.0          # the built plugin.json's version; the pin when absent
skills: [plan, ship, ci, catchup, finish]   # every skill when absent
# every command when absent; the core is always kept, and the list holds each command the kept skills run
commands: [task, pr, start, finish, plan, status, resume, doctor, lore, audit, demo, pane, bundle, service]
steps: [prose/e2e.md]   # the team's own steps
facts:                  # project.md frontmatter every repo of the edition shares
  tracker: {kind: github, id: AC-###}
  flows: {default: plan implement e2e pr finish}
project: prose/project.md           # the project.md headings the repos share
overlays: {plan: prose/plan.md}     # a step's overlay, shared by every repo
out: dist/acme          # <manifest dir>/dist/<name> when absent
marketplace:            # what a publish names the marketplace; both default to the edition's name
  name: acme-tools      # typed after @ in /plugin install
  owner: Acme Platform  # marketplace.json's owner.name
```

- An unknown key fails, as one in `project.md` does, so a typo never builds an edition that silently lacks what it names.
- Paths are relative to the manifest's directory, wherever the build runs.
- `--name`, `--skills` and `--commands` are refused beside `--manifest`, because the manifest declares the edition whole.
- `facts:`, `project:` and `overlays:` hold what the edition's repos share, which the build bakes in ([What an edition bakes in](#what-an-edition-bakes-in)).

**The pin.**
The build runs on the binary of the pinned release.
That is because the binary supplies both the command reference the skills carry and the check that no skill runs a cut command.
A binary of another release downloads the pinned one from its `cli/v<pin>` release and checks it against `checksums.txt`, as the shim does.
The running binary caches the pinned one in the shim's slot (`~/.claude/f10/bin/f10-<pin>`), then hands it the same command.
A release binary hands the build over even with `--source`, because its own command reference would not match the pin.
A development build cannot be ordered against a release, so it builds from `--source` as it is.
A pin below 0.100.0, the first release that builds from a manifest, is refused.
Moving the edition to a newer f10 is an edit of `f10:`, and the next build follows it.
Because the built marker records the pin as `runtime:`, the shim downloads that release whatever the edition's own `version` says.
The version lock compares the daemon with the same release.

**The source.**
A release binary carries its own plugin source.
The release workflow copies the directories `f10 edition source-dirs` prints into `cli/internal/edition/source/`, then builds with the `editionsource` tag.
`just lint` builds the same way, so a break shows before a release.
A binary built without the tag carries no source, whether it comes from a checkout or the shim.
Such a binary needs `--source DIR`, a checkout whose `plugin.json` is at the pinned version.

**Team steps.**
Each file under `steps:` is a step named for its file, `e2e` for `e2e.md`.
The build adds it to the source as `steps/e2e.md`, with a ship entry file `skills/ship/entries/e2e.md` that includes it, so a flow names it like any step (`flows: default: plan implement e2e pr finish`).
`flow next` prints the entry with the repo's `.f10/instructions/e2e.md` overlay, as for f10's own steps.
A name f10 already uses for a step or a ship entry fails the build.

## What an edition bakes in

A team's edition knows its repos in advance, so what they share is declared once, in the manifest, and built into the plugin.
A repo then declares only what is its own, such as its verify commands or a role.

- **`facts:`** is `project.md` frontmatter: the tracker and its id format, visibility, the flows and any other key.
  The build checks it as it checks a repo's frontmatter, so an unknown key or a value outside its vocabulary fails.
  Two keys cannot be baked.
  `edition` cannot, because it is each repo's own mark.
  `layering` cannot, because only a worktree's `project.md` declares it.
  A baked flow that runs a skill the edition cuts fails the build, because every repo of the edition would fail on that flow later.
  A baked `flows.default` takes the built-in flow's place in every repo, so the edition may then cut a skill only the built-in flow names, such as `plan`.
- **`project:`** names a markdown file that holds the `project.md` headings the repos share, such as `Hosting & PR`, `Review` and `Guardrails`.
  It has no frontmatter, because `facts:` holds that half.
  A heading `project.md` does not know fails the build, so a typo never bakes a section nothing reads.
- **`overlays:`** maps a step to its overlay file.
  The key names one of f10's steps or one of the team's own.
  An overlay for a step that no kept skill, brief or ship entry carries fails the build, because nothing would ever show it.

**The facts are a layer.**
The build writes `facts:` and the `project:` file into the plugin as `instructions/project.md`, and its marker says `baked: true`.
The runtime reads that file as the lowest project layer, labelled `edition`: under main's `project.md` and a worktree's, and above the user's own files.
A worktree whose `layering:` is `replaces` drops main's layer and keeps the edition's.
`f10 config` shows a baked value's origin as `declared (edition, frontmatter)`, and the project load prints the layer first.
`f10 init` leaves every baked key and heading out of the `project.md` it writes.

**The overlays are text.**
The build writes each overlay after the step it extends, in every skill, brief and ship entry that carries the step, under a label such as `=== overlay: steps/plan.md (acme edition) ===`.
Nothing reads them at run time.
A repo's own overlay for the same step still prints apart and adds to both.
Where it differs from the step it wins, as any overlay does.
Where it differs from the edition's overlay, the edition's stands.
The built text tells the model to say so in its report, because the binary cannot compare two pieces of prose.
The size caps count a baked overlay as part of the file it lands in.

**A contradiction is an error.**
Layers normally let the later one win.
What an edition bakes in is different.
A repo layer that gives a baked key or a baked heading another value is reported, and never merged.
`f10 config set` refuses such a value, and writes nothing for the value the edition bakes already.
The message names the key, both values and the repo's file, and every command but `config`, `init` and `doctor` stops until it is settled.
To settle it, drop the key from the repo, or stop baking it in the manifest.
The same value restated is not a contradiction.
Keys merge at the grain layers merge at: a scalar key, the whole `tracker`, `flows`, `review`, `standup` or `verify` value, and one key of `agents`, `paces` and `ceiling`.
A heading is compared whole, so a repo cannot add to a baked `Guardrails`: a team bakes only the headings that never vary between its repos.
The user's own files (`~/.f10/agents.md`, `~/.f10/paces.md`) are not a repo.
So a baked key wins over them in silence, as a project's key does.

**Which edition's layer.**
The layer read in a repo is the one of the edition the repo names in its `edition:` key.
So the daemon's watcher, raw f10 and another edition all read a claimed repo's facts as its own edition does.
So no edition lays its baked facts over a repo another edition claims, either.
A repo that names no edition takes the layer of the edition running in it, which is how a fresh repo reads when `init` runs.
That state cannot last.
Under an edition that bakes facts in, a repo without the key is an error that names `init` and the key to add.
It is an error because the watcher runs as no edition, so it would read the repo without the baked layer.

**Finding the plugin.**
A process the shim starts reads the layer from its own plugin root, when that root's marker names the edition wanted.
Every other case has no such root: the daemon, its watcher pass, the batch it starts, `f10 mcp`, the remote service, and any edition reading a repo that another one claims.
So each run the shim starts records its root in the edition's state directory, as `<edition>.plugin-root`, and those cases read that file for the edition wanted.
The state directory is `~/.claude/<edition>/state`, or `F10_STATE_DIR`, so an eval run or a test that moves the run state moves the record with it.
The record also says whether that build bakes anything in.
A record of a build that bakes nothing is never followed, so its root may be gone, as after a session started from a task worktree that was since removed.
For a build that bakes, the reader checks that the root's marker names the edition before it trusts the path.
A plugin update moves the plugin's directory, and the record follows on the next command any session runs.
Until then, a recorded root that is gone is an error that names the path.
An empty record is the same error.
Both are errors because reading a repo without its baked tracker and flows would run the wrong flow in silence.
With two builds of one edition on a machine, such as an installed one and one under test, the record names whichever ran a command last.

## Publishing

`f10 edition publish --manifest edition.yaml` builds the edition and makes its repo a marketplace that Claude Code installs from.
The edition's repo is the marketplace, as f10's own repo is: Claude Code reads `.claude-plugin/marketplace.json` at a repo's root, and a relative plugin source cannot leave that directory.

```
acme-edition/
  edition.yaml                      # the manifest
  prose/e2e.md                      # the team's own steps
  dist/acme/                        # the built plugin, committed
  .claude-plugin/marketplace.json   # lists acme at ./dist/acme
```

The marketplace root is the git toplevel of the manifest's directory, else that directory when it is in no repo.
A publish refuses a build that lies outside the root.

**The marketplace file.**
A publish creates `marketplace.json` with the marketplace's name, its owner and one entry for the edition.
The entry carries no `version`, because Claude Code reads the version from `plugin.json` and warns against setting both.
A publish never rewrites an existing file, because a team may list other plugins in it by hand.
It checks that the file lists the edition at the built directory, and refuses with the entry to add when it does not.
The marketplace's name is `marketplace.name`, else the edition's name.
A name Claude Code reserves, such as `inline` or `claude-plugins-official`, is refused with `set marketplace.name` as the fix.
Only the names its marketplace reference lists are checked, because its rule against names that imitate an official one is not a fixed list.

**A local publish** is the default, and it commits nothing.
Add the marketplace with `/plugin marketplace add <root>`, then `/plugin install acme@acme`.
Claude Code loads a plugin from a local marketplace in place, at every session start, so a later publish needs no version bump.

**`--push`** publishes to the team: it commits the edition's files and pushes the current branch to `origin`.

- The commit holds the manifest, the files it names, the built directory and `marketplace.json`, and nothing else.
  Other changes in the working tree stay uncommitted, and the report names them.
- A user gets a new copy of a plugin only when its version changes, so a changed edition is committed under a version above the published one.
  The published version is the one HEAD's committed `plugin.json` holds.
  A manifest `version:` already above it stands, which covers a first publish and a hand edit.
  Otherwise the patch is raised, or the part `--bump minor|major` names, or the version is set to `--version X.Y.Z`.
- The new version is written to the manifest's `version:` line as text, so its comments and key order stay, and the build runs again to carry it.
- When the edition's files are as committed, no commit is made, and the branch is still pushed.
- A build with any file that git ignores is refused, because a rule such as `bin/` would leave the shim out of the commit with no error.
  A rule from elsewhere, such as a global ignore file, is kept by adding `!/dist/acme/**` to the repo's `.gitignore`, which the refusal names.
  The publish that first finds that line in `.gitignore` commits the file with the edition, because a teammate's clone would ignore the same files without it.
  After that the file is the repo's own again, so a later edit to it stays uncommitted like any other change.
  A detached HEAD and a directory in no repo are refused too, each with its fix.
- `--bump` and `--version` are refused when no version can be made from them: on an edition that is as committed, and `--bump` on a first publish.

**`--stable`**, with `--push`, moves origin's `stable` branch to the published commit, by a fast-forward push.
Teammates who add `acme/acme-edition#stable` get that branch, so a publish without `--stable` never reaches them.
Running `--push --stable` when nothing changed promotes the last publish.
The first publish to `stable` prints the install line for `#stable`, whether or not the branch itself was published before.
`stable` is a branch and not a tag, because a client's fetch does not replace a tag it already has.

**What the pin decides.**
Publish itself runs on the running binary, and it hands only the build to the pinned release.
So the manifest's keys and the build's content come from the pinned release, and the git and marketplace steps do not.
A publish refuses a custom edition's build that holds no executable `bin/<name>`, because a release that wrote none builds a plugin whose skills cannot run their own CLI.

### Teammate setup

A teammate types two commands, once:

```
/plugin marketplace add acme/acme-edition#stable
/plugin install acme@acme
```

The first takes `owner/repo` for GitHub, or a git url for another host, and `#stable` pins the branch.
The second names the plugin and the marketplace, as `<edition>@<marketplace name>`.

An update takes two steps as well.
`/plugin marketplace update acme` fetches the catalog.
`claude plugin update acme@acme`, typed in a shell, replaces the installed copy, as does "Update now" on the plugin in the Installed tab of `/plugin`.
The new copy loads after `/reload-plugins` or in the next session.
Auto-update, turned on for the marketplace in the Marketplaces tab of `/plugin`, does both.

A private repo needs git access that works without a prompt, because Claude Code runs git with prompts turned off and has no token of its own:

- **SSH**: a key loaded in `ssh-agent`, and the host already in `known_hosts`.
- **HTTPS**: a credential the git credential helper already stores. On GitHub, `gh auth login` then `gh auth setup-git` stores one.

For `owner/repo`, Claude Code tries SSH first and falls back to HTTPS.
`CLAUDE_CODE_PLUGIN_PREFER_HTTPS=1` skips the SSH try on a machine with no GitHub key.

The edition's shim then downloads the f10 release the edition pins from f10's public releases, so the team hosts no binary.

claude.ai's organization settings cannot distribute an edition, because their sync rejects a plugin with a top-level `bin/`.

## A repo's edition

A repo worked with a custom edition names it in project.md's frontmatter, as `edition: acme`, and nothing more.
`f10 init` under a custom edition writes the key, and raw f10's `init` never does.
A repo with no `edition:` key is claimed by no edition, so it runs as before.

When a different edition runs in a claimed repo, raw f10 included, it stops before it acts and asks first:

- **A skill's preamble** prints that the repo uses the acme edition and names the skill to use instead, such as `/acme:plan FT-1`.
  It runs nothing else, so there is no forward, no task read and no project load.
  The prompt hook has already marked the skill as started on the status line, as it does for every skill, because the hook does not read the project.
  The model asks the user once.
  On the go-ahead it runs the preamble again with `--any-edition`, which loads as usual.
  The go-ahead lasts for the Claude Code session, so a plan and a ship after it ask once.
  A `--driven` run never asks, because the `f10 start` that launched it was the gate.
- **`f10 start`** exits 3 with `this repo uses the acme edition` and names `/acme:start`.
  The start skill asks once, and reruns with `--any-edition` on the go-ahead.
  `--propose` starts nothing, so it is never refused.
  The daemon's own `--foreground` child is never refused either, because nobody could answer it.

Every edition shares the repo's `.f10/` format and the runtime, so raw f10 can continue a task an edition started.
Three limits apply:

- Another edition reads the claimed edition's baked facts only when that edition has run on this machine, because its plugin is found through the root it recorded.
  It never reads the claimed edition's baked overlays, which live in that edition's own skill text.
  So go on with raw f10 only where the edition is installed and bakes no overlay the task needs.
- A binary older than the release that added the key refuses `edition:` as an unknown key, and stops in a claimed repo instead of warning.
  The fallback needs a release that knows the key.
- Under `visibility: stealth` the `.f10/` directory stays out of git, so the marker stays on one machine.
  A team repo that shares the marker runs `visibility: public`.

Starts that reach the daemon through `f10 mcp` or the tailnet API do not pass through `f10 start`, so they are not checked.

## Where prose is reviewed

A rule is written and edited in the source, with its markers, because a marker is part of the rule.
A sentence inside `<!-- edition: if review -->` holds only for an edition that keeps review, and a review of the rule must see that.
Whether the rule still reaches the model is checked in the build, because the model reads only the build.
A rule can pass every source check and still be lost to a skill.
That happens when it moves into a file the skill does not include, under a fence that drops it, or out of a step the skill stops carrying.

So the checks split by what they compare:

- **The source** is what cleanup's density and literals checks read, and where its inventory of rules is quoted from.
- **The build** is what every check that compares behavior reads.
  The evals load `dist/f10` ([evals](evals.md)), and cleanup's rules check reads the diff of each built file that carried a changed source file.
  A rule kept in one skill but lost from another is lost.
- **Each report names what it read**: an eval report's `plugin` field, and a line per check in cleanup's report.

## What a build is today

`marketplace.json` points the plugin at `./dist/f10`, the default edition's build, which is committed.
The root's skills carry include fences instead of their steps, so only a build runs as the plugin.
`just build` renders it, and the build reads the version from `.claude-plugin/plugin.json`, which the command reference it includes names.
`just lint` builds into a temporary directory and fails when `dist/f10` differs, so a change to the source, to `bin/`, to the version or to the CLI's `help --agent` text ships only with its rebuilt `dist/f10`.
`.gitattributes` marks `dist/f10` as generated, so a conflict there is settled by running `just build`, never by hand.
The release workflow refuses a tag whose `dist/f10` carries another version.
An installed plugin can only download its binary, so the tags go first, the release workflow attaches the binaries, and only then does main move, which is what a marketplace update installs.
`just release X.Y.Z "<summary>" [--yes]` runs that order on a clean `main` that is in sync with origin:
- `just release-build X.Y.Z` bumps the version, rebuilds `dist/f10` and lints.
- Eval reports written before the bump, under the previous version, move to `evals/reports/X.Y.Z`.
- It commits `f10 vX.Y.Z: <summary>` and tags it `f10--vX.Y.Z` and `cli/vX.Y.Z`.
- It asks once, pushes the tags, waits for the workflow, and pushes main only when the workflow passed.
- `--yes` answers that one question up front, for a release you have already approved where no terminal can ask it, such as an agent's shell or a `!` command.
  The run still prints what it is about to push.
  Without `--yes` and without a terminal, it stops before any push.
- It prints the commands that move the local install's pin and leaves them to you, because the pin decides what every session on the machine runs.

A rerun after a failure resumes: a release commit or tag for the same version is reused, and a tag for it on another commit, here or on origin, stops the run.

A built default edition holds the plugin's own parts, and nothing else of the repo.
The `docs/` files the prose links to are left out, and so is `cli/`, so its `bin/f10` shim can download a release binary but cannot build one from source.

A build under another name runs under that name.
Its prose calls `acme task read`, which runs its shim `bin/acme`, and its hooks run `bin/acme hook` by path.
Its `bin/` holds no file named for f10, so the build can be enabled beside raw f10 in one session.
The binary takes every visible name from the edition it runs as ([the CLI reference](cli.md#edition)).
Such a build is installed through a marketplace, which `f10 edition publish` writes ([Publishing](#publishing)).
