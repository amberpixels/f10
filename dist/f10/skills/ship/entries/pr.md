
=== steps/pr.md ===

# Step · pr - verified code to an open PR/MR, opened or refreshed

Input: verified changes (`implement` and any earlier review steps done), and the branch's PR if one is open.
Context: `project.md → Hosting & PR` for the PR adapter, and the `handoff` overlay.
This step reads the `handoff` overlay because it runs the **handoff** step.

The **PR adapter** is how the project opens and edits PRs.
It is a skill when `project.md → Hosting & PR` names one.
Otherwise it is the **plain commands** this step names: `git`, `f10 pr create` and `f10 pr edit`.
Any commit this step makes follows `conventions/context.md` → Commits, with `--step implement`, because it carries implemented code.

1. **Authorization.**
   Pushing and opening or refreshing the PR are outward-facing actions.
   The run's authorization covers them for _this_ PR only.
   A run that does not grant that authorization asks first.
2. **The branch carries the task id**, when the run has one: `ABC-1042/dark-mode`, `feat/GH-22-lookaround`, or whatever shape the project uses.
   The project chooses the shape.
   The id must still be in it, because `f10 task read` with no argument reads the id back out of the branch name.
   A run with no task id (free-text planless work) names its branch the way the project does.
   When this step creates a branch for a task id, it links the branch to the task with `git config branch.<name>.f10-task <id>`.
   That link lets `f10 start`, `f10 finish` and `--after` find the branch whatever its shape.
3. **Open or refresh.**
   Run `f10 pr view` on the current branch.
   Only an open PR counts.
   `no open PR` means there is none, or the last one was merged or closed, so open a new one (point 6).
   An open PR means refresh it (point 7).
   `no PR read` means the host did not answer, so the step fails (`conventions/failure.md`) and never opens a second PR.
   This step never integrates the base branch.
   In a ship flow, the catchup guard (`steps/catchup.md` → **As a guard**) has already integrated it before this step, unless the project sets `catchup: off`.
4. **The base the PR targets.**
   `f10 pr base --origin` prints it: the branch `f10 start --after` recorded, else the default branch.
   `f10 pr create` opens the PR against that same base.
   So a recorded base stacks the PR on the base task's branch, and the base task's `f10 finish` later retargets the PR to the default branch.
   A non-zero exit means the base is not on origin yet.
   Stop and report it (`conventions/failure.md`), naming the branch, with `next: push the base task's branch`.
   There is one exception.
   A `found: f10-after-branch gone` line under the branch means the base task finished and its branch was deleted, so its code is already in the default branch.
   In that case, run `git config --unset` on both `f10-after` and `f10-after-branch`, and open against the default branch the command printed.
   **Driven**, a base not on origin is a wait, not a failure, because the base's own flow pushes it or its finish retargets this PR.
   Run `f10-state.sh set ship blocked pr; f10-state.sh wait <base-id>; f10-state.sh note "waiting on <base-id>: its branch is not on origin yet" "rerun ship once <base-id> is pushed or finished; the daemon does it by itself"`, then report.
   `<base-id>` is the branch's `f10-after` config, the base task's id.
5. **Draft the title and body.**
   Opening and refreshing draft them the same way.
   - Write the draft to a temp file outside the repo.
   - In stealth mode, the branch name, the commits and the PR text carry no f10 traces.
   - The first mention of every task id in the PR text is a link carrying its title, the PR's own task included (`conventions/context.md` → Task references).
     `f10 task ref <id>... --md` gives a link to write into a sentence, and `f10 pr create` and `f10 pr edit` link any first mention still bare.
     A skill adapter sends the body itself, so run `f10 refs link <file>` on the draft before passing it to the skill.
   - **The title carries the task id**, in the `tracker.title` form, else as `<id>: <title>`.
     With the plain commands, draft the task's title alone, because `f10 pr create` and `f10 pr edit` write the id onto any title that does not carry it.
     A skill adapter opens and refreshes the PR itself, so its draft carries the id in that form.
   - A **bundle** is several tasks shipped in one PR, and the `task:` line of `f10 pr view` names it as `<lead>+<riders>`.
     Draft a bundle's title from the lead's, and its body links every member with its title.
     The riders go after the lead id, up to two and then a count (`ABC-1 (+ABC-2, ABC-3, 2 more): <lead title>`).
     With the plain commands, leave them out of the draft, because `f10 pr create` and `f10 pr edit` add them.
     A skill adapter opens and refreshes the PR itself, so its draft carries them in that shape.
   - On a host that closes issues on merge, the body carries one line per member, each on a line of its own.
     The lead and each rider the PR delivers get `Closes #12`.
     A rider the PR delivers only in part gets `Part of #12`, judged against that rider's criteria in the plan's `## Riders` section, or in the rider's own plan when it has one.
     A batch's or the watcher's finish follows these lines unasked: a rider under `Closes` closes on merge, and one under `Part of` stays open.
     An interactive `f10 finish` offers the same choice as its default and asks for it with `--close` (exit 7 without it).
   - **A regression.** When the plan has a `Regression of:` line, the body carries one line saying the same for a reader.
     The line gives the origin task as a link carrying its title, how its review let the fault through, and how sure the attribution is.
     An example is "Regression of [FT-414: Retry failed uploads](url): missed in review, confirmed".
   - A **marker** is a word the run's pace hands this entry as a `marker <word>` dial (`f10 flow <name>`), such as `fast`.
     The project's `pr` overlay says what it means, for example a title tag that makes CI run a short pipeline, and the draft applies it.
     When no overlay gives the marker a meaning, the PR opens without it, and the report says so in one line.
   - The `## Handoff` section holds what the change leaves for whoever ships it, from the **handoff** step run after the commit (points 6 and 7).
     It is the handoff file's body without its frontmatter, the nothing line included, and each group heading moves down one level (`### Data`) so it nests under the section.
     That heading shift is the only change to the body.
     The section is always present, so a PR without it shows that the step did not run.
     It names no handoff file and no `.f10/` path, because the body is written for text that leaves the machine.
     It sits after the description of the change and before `## Catchup` and the closing keyword lines.
     With a `handoff off` dial on this entry, the handoff does not run and the section is left out.
   - The `## Catchup` section lists the choices a catchup made on this branch, one line per file: `<path>: kept <side>, <why>`.
     Render it from the change's lore decision entries whose body opens with `catchup:` (`f10 lore show <id> --json`, `docs/lore.md`).
     With no such entry, leave the section out.
     On a refresh, the old body's section is copied instead (point 7).
6. **Open it** through the PR adapter.
   A skill adapter opens the PR itself.
   With the plain commands, commit first.
   Then run the **handoff** step and put its body into the draft.
   Then run `git push -u origin <branch>`, and last run `f10 pr create --title … --body-file <file>`.
   The handoff runs after the commit, so its file records the commit that ships.
   It runs before the push, so a failed handoff leaves nothing on origin.
   With a skill adapter, run the handoff before calling the skill, and pass the section with the draft.
   The skill commits after that, so the file records the commit before it and is written again on every later `pr` entry.
   The body is still correct, because the handoff reads the uncommitted work too.
   A skill that takes no body text leaves the section out, and the report says so in one line.
   `--label` and `--assignee` follow `project.md`.
   `f10 pr create` prints the new PR's url.
   It refuses to open a PR when origin does not hold the branch at `HEAD`.
   If a PR is already open, it prints that PR's url instead of opening a second one.
7. **Refresh it.**
   A later `pr` entry in the flow refreshes the PR, so its description covers what review, resolve or judge changed since it opened.
   - **Push first.**
     Commit what the tree holds through the adapter, run the **handoff** step as point 6 does, then push, never forcing.
     Someone else's PR (below) skips the handoff, because its body stays as it is.
     The push comes first so the description never covers code the PR lacks.
   - **Someone else's PR** is one whose `mine:` line in `f10 pr view` says anything but `yes`, `unknown` included.
     Stop after the push, and leave its title and body as they are.
   - **Rewrite from scratch.**
     Draft the title and body as point 5 says, and never patch the old body ("also adds…").
     Draft from the task, the plan and `f10 pr diff`, which shows the change against the PR's own base as just pushed.
     `## Handoff` comes from the handoff just run, never from the old body.
     The title carries its task id, as point 5 says.
     Links to other tasks come from `f10 task ref <id>... --fresh --md`, so the PR merges with their current titles and urls.
   - **Owned sections** are sections the overlay names as maintained elsewhere, such as a screenshots section a script regenerates.
     Copy each one verbatim from the old body into its place in the new one.
     An owned section the old body lacks stays out.
     `## Catchup` is owned by the **catchup** step in the same way, with one difference: when the old body has no `## Catchup`, render it from lore as point 5 says.
     Read the old body for owned sections only.
   - **Write it** through the PR adapter.
     A skill adapter refreshes the PR through that skill, and gets the new `## Handoff` section the way point 6 passes it.
     A skill with no way to refresh fails the step (`conventions/failure.md` rule 4).
     With the plain commands, run `f10 pr edit --title … --body-file <file>`, with the draft in a temp file outside the repo.
     The base, labels and assignee stay as they are.
8. **The hidden state block** is a block in the PR body that `f10 trace state --step pr` writes (`docs/traces.md`).
   When it runs depends on how the body was written:
   - After opening a PR, run `f10 trace state --step pr` once the PR is open.
   - On a refresh with the plain commands, run `f10 trace state --step pr --body-file <file>` on the draft, before point 7 writes it.
     The block and its counts come over from the old body.
   - On a refresh with a skill adapter, there is no draft to run it on.
     The block is then an owned section, copied verbatim, and `f10 trace state --step pr` runs after the skill writes the body.

   With `traces: off`, no block is written.
   On a refresh, a block the old body already holds comes over as it is.
   A non-zero exit from `f10 trace state` marks the run `partial` (`conventions/failure.md` rule 7), and is never a failed step.
9. **Never merge** unless project.md explicitly says otherwise.
10. **Report** per `conventions/report.md` with `f10 task report <id> --branch --pr <url>` (`--mr` on GitLab), adding `--handoff <path>` when the handoff ran.
    Then one line says whether the PR was opened, refreshed, or only pushed to.

**On failure:** the PR adapter errors, or the handoff fails.
A failed handoff fails the step before the push, so no PR opens or refreshes without its section, and the commit the step made stays local (`partial`).
Report whether the branch was pushed (`conventions/failure.md`).
A refresh that fails after its push leaves the new commits on the PR under a stale description, and the report says so.

Overlay: a `--- overlay: pr.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/handoff.md ===

# Step · handoff - what a change leaves for whoever ships it

Input: a change, usually the current branch or an open PR, with its saved findings and verdicts.
Output: the **handoff file**, `<storage root>/handoffs/<key>.md`: what the code cannot do for itself once merged.
Context: the `handoff` overlay (`.f10/instructions/handoff.md`). It says where the project keeps its data changes, jobs and settings.

The handoff gives no verdict and holds no merge, because review and CI decide whether a change is safe.
It lists the work around the merge, so the person shipping it knows what to run, set or warn about.

1. **Gather the subject.**
   Run `f10 pr view [<subject>]`, which gives the branch, the base and the task.
   The subject is a PR number or url, a task id, or nothing for the current branch.
   - `<key>` is the task id.
     For a branch with no task id, it is the branch name with each `/` as `-`.
     That is the name `f10 review round` gives its findings directory.
   - `head` is `git rev-parse HEAD` for the branch checked out here, else the open PR's head sha.
2. **Reuse a current file.**
   Reuse `<storage root>/handoffs/<key>.md` when all of these hold, then print it as point 6 says and end the step:
   - Its `head` equals this head.
   - The working tree is clean, because the diff includes uncommitted work that no sha records.
   - No findings or verdict file that point 3 reads changed after its `written` time.
     A resolve that only skips, or a judge run, changes Debt in prod without a commit, so the head alone does not show it.

   Otherwise write the file again.
   A dry run's `would produce` row says `write or reuse <path>`.
3. **Read the change.**
   Read the full diff from `f10 pr diff [<subject>]`, never a summary of it.
   Read the findings under `<storage root>/reviews/<key>/`, when they exist.
   Read the verdict files under `<storage root>/verdicts/<key>/` that changed after the committer date of `git merge-base <head> <base>`, with `head` from point 1.
   An older verdict judged an earlier PR on the same task, because the judge never archives its files per PR.
4. **Classify.**
   An item is anything that touches prod state or a consumer, even when it runs by itself, such as a migration.
   A pure code change is never an item.
   The groups, in this order:
   - **Data** - schema changes, backfills, data fixes.
   - **Run by hand** - jobs, rake tasks or scripts someone must run, and when.
   - **Config** - settings, env vars, secrets and flags.
     Each says when to set it, before the deploy or after.
   - **Deploy order** - what must ship or run before what, across services or steps.
   - **Breaks for consumers** - a removed or renamed API field, CLI flag, exported symbol, event or file format that someone else reads.
   - **Debt in prod** - a finding whose verdict is `skip` because the cost was accepted.
     A yellow verdict's change that its `decision:` did not build or fold is debt too.
     Either counts only when it has a consequence in prod.
     A finding skipped because its code is gone is not debt.

   Without an overlay, look where the stack usually keeps these.
   That means migration directories, env and config files, deploy manifests and the public surface the diff removes or renames.
   The overlay's locations come first, and a category it adds goes where it says, else after the built-in groups.
   Leave out a group with no item.
5. **Write the file** to `<storage root>/handoffs/<key>.md`, creating `handoffs/` if it is missing.
   The file opens with frontmatter of plain `key: value` lines, so a tool can read them without a YAML parser:

   ```
   ---
   task: FT-12
   head: <full sha>
   written: 2026-11-04T10:15:00Z
   ---
   ```

   The body has a `## <Group>` heading for each group that has items, and a `- ` line per item.
   An item is one line that names the thing and why it exists ("adds `users.locale` for per-user date formatting").
   A backfill or a job gets 2-3 lines: what it does, to which records, and when to run it.
   The body runs 2-3 lines for a typical change and 5-10 for a big one, always under a screen.
   With nothing to report, the body is the single line `Nothing to do after merge: no data, config or consumer changes.`
   The body is written for text that leaves the machine, so it follows Stealth mode and Task references (`conventions/context.md`).
   `f10 finish` reads the file before it merges, prints the body under its report and archives it, so keep the frontmatter in this shape.
6. **Report** with the rows `task`, `title`, `url` and `handoff`, which holds the file's path.
   Print the body beneath the block.
   In a ship flow the entry adds its `handoff` row to the final report and never replaces the shipment's rows.

**On failure:** no base can be found, `f10 pr diff` or `f10 pr view` errors, or the file cannot be written (`conventions/failure.md`).
A failed write puts the drafted body in the report, with the path it was meant for.

Overlay: a `--- overlay: handoff.md ---` section, printed apart from this text, extends this step and wins where the two differ.
