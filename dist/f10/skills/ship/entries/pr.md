
Each `=== <path> ===` line below opens a section carried in this text. None of those paths is a file to read from disk.

=== steps/pr.md ===

# Step · pr - verified code to an open PR/MR, opened or refreshed

Input: verified changes (`implement` and any earlier review steps done), and the branch's PR if one is open.
Context: `project.md → Hosting & PR` for the PR adapter, and the `handoff` overlay, because this step runs the **handoff** step.
Its commands are in the procedure (`f10 workbook step:pr`), which the skill prints or names.

The **PR adapter** is how the project opens and edits PRs.
It is a skill when `project.md → Hosting & PR` names one.
Otherwise it is the **plain commands** the procedure names: `git`, `f10 pr create` and `f10 pr edit`.

1. **Authorization.**
   Pushing and opening or refreshing the PR are outward-facing actions.
   The run's authorization covers them for _this_ PR only.
   A run that does not grant that authorization asks first.
2. **The branch carries the task id**: `ABC-1042/dark-mode`, `feat/GH-22-lookaround`, or whatever shape the project uses.
   The project chooses the shape.
   The id must still be in it, because `f10 task read` with no argument reads the id back out of the branch name.
   A **transient task**, one kept on this machine under an id such as `ABC-T12`, is the exception.
   Its branch is its title's slug, because the id means nothing off this machine.
   f10 finds that branch through its link key.
   Its id stays out of the PR's title and body too, and `f10 pr create`, `pr edit` and `pr comment` refuse text that names it.
3. **Open or refresh.**
   Only an open PR counts, so a merged or closed one means opening a new one (point 6).
   When the host does not answer, the step fails rather than risk opening a second PR.
   This step never integrates the base branch.
   In a ship flow, the catchup guard has already integrated it before this step, unless the project sets `catchup: off`.
4. **The base the PR targets** is the branch `f10 start --after` recorded, else the default branch.
   A recorded base stacks the PR on the base task's branch, and the base task's `f10 finish` later retargets the PR to the default branch.
   A base not on origin yet stops the step, naming the branch, with `next: push the base task's branch`.
   There is one exception.
   A `found: f10-after-branch gone` line under the branch means the base task finished and its branch was deleted, so its code is already in the default branch.
   In that case, run `git config --unset` on both `f10-after` and `f10-after-branch`, and open against the default branch the command printed.
   **Driven**, the base's own flow pushes it or its finish retargets this PR, so the step waits instead of failing.
   `<base-id>` is the branch's `f10-after` config, the base task's id.
5. **Draft the title and body.**
   Opening and refreshing draft them the same way.
   - **The intent comes first on the flow's last `pr` entry**, which the unit's header names.
     The intent (`docs/lore.md`) was written when the plan was saved, so it can describe less than what ships.
     Read the change's intent and its `addition` entries.
     Supersede the intent when the change has additions, or when a judge's revision or an answered gap changed what the change does.
     The new intent is two to four sentences in the domain's words, as the plan step writes it.
     It describes the task's work and the additions as one change, and names no origin and no step.
     When the intent still describes what ships, write nothing.
     Work in the diff that neither the plan nor an addition explains goes into the intent only.
     Write no addition for it, because nobody knows any more who asked for it, and a guessed origin is worse than none.
     A failing `lore add` is one line in the report, never a failed step.
   - The change read here and below is the one `f10 lore change` prints, never the bare task id, because a task's second PR would read the first PR's entries.
   - The description of the change follows the change's intent, beside the task, the plan and the diff, less what the additions section lists.
     It names a part of the task that the change leaves out, with the reason, when the task or the plan says the part is left out.
     A reader then does not take the task for done.
   - **The additions section**, `## Also in this change`, shows what the task did not ask for, so a reader can tell it from the task's work.
     It holds one line per effective `addition` entry of the change (`docs/lore.md`): what the addition does, then where it came from.
     The origin is said for a reader of the PR.
     `user` is "requested during the work", and `review` is "from review".
     `judge` is "from a design check", and `implement` is "found while building".
     Write each line from the entry's body in your own words, never pasted, because the body may name a finding's lore id.
     No lore id and no step's name goes into the section.
     It sits right after the description of the change, unless the project's `pr` overlay places or names it otherwise.
     With the section present, the description covers the task's work and leaves each addition to its line.
     Every `pr` entry renders it, because an addition can exist before the PR opens.
     An addition recorded after the flow's last `pr` entry has no line until a `pr` entry runs again.
     With no addition the section is left out, and nothing in the body says so.
     Work in the diff that no addition records gets no line, because its origin is unknown, so the description mentions it.
   - The first mention of every task id in the PR text is a link carrying its title, the PR's own task included.
     A skill adapter sends the body itself, so run `f10 refs link <file>` on the draft before passing it to the skill.
     Any other task or PR is written name first and number second, as in `Three quick repairs (FT-12, PR #34)`.
     It is never written as a list of numbers, because a reader cannot tell what a bare number is.
   - **The title names what the whole change does**, read from the diff and not from the task's wording.
     A reader who hits another problem this change fixes should recognise the title.
     A task may say "The last row is missing from the report export" while the fix changes how every export flushes its rows, and the title then names the exports, not the one row.
     When the change does what the task asked and no more, the task's title is the draft, and it is kept.
     The title stays one line that names one result, about as long as a task's title, and never a list of what changed, because the host cuts a long subject from the end.
   - **The title carries the task id**, in the `tracker.title` form, else as `<id>: <title>`.
     With the plain commands, draft the title with no id, because `f10 pr create` and `f10 pr edit` write the id onto any title that does not carry it.
     A skill adapter opens and refreshes the PR itself, so the title it is handed is written the same way and carries the id in that form.
   - A **bundle** is several tasks shipped in one PR, and the `task:` line of `f10 pr view` names it as `<lead>+<riders>`.
     `f10 pr view` and `f10 pr create` first add the tasks of the PRs merged into this branch to the bundle, and say so in a line.
     So the line names every task the PR delivers, a task that came in as a PR of its own included.
     A bundle's title names what the bundle delivers, with the lead's title as the draft when the lead covers it or when the members share no one result, and its body links every member with its title.
     The riders go after the lead id, up to two and then a count (`ABC-1 (+ABC-2, ABC-3, 2 more): <title>`).
     With the plain commands, leave them out of the draft, because `f10 pr create` and `f10 pr edit` add them.
     A skill adapter's draft carries them in that shape.
   - On a host that closes issues on merge, the body carries one line per member, each on a line of its own.
     The lead and each rider the PR delivers get `Closes #12`.
     A task whose own PR merged into this branch gets its line too, because that PR's keyword never fired: it merged into a branch that is not the default one.
     A rider the PR delivers only in part gets `Part of #12`, judged against that rider's criteria in the plan's `## Riders` section, or in the rider's own plan when it has one.
     A batch's or the watcher's finish follows these lines unasked: a rider under `Closes` closes on merge, and one under `Part of` stays open.
     An interactive `f10 finish` offers the same choice as its default and asks for it with `--close` (exit 7 without it).
   - **A lead delivered in part.** When the user says this PR is part one, or the plan leaves a part of the lead for a later PR, declare it once the PR is open: `f10 pr part --left "<what the task still owes, in one line>"`.
     The merge then leaves the task open on any tracker, and the task's bar shows that line as what is left.
     `f10 pr part --undo` takes it back.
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
     It sits after the description of the change and the additions section, and before `## Catchup` and the closing keyword lines.
     With a `handoff off` dial on this entry, the handoff does not run and the section is left out.
   - The `## Catchup` section lists the choices a catchup made on this branch, one line per file: `<path>: kept <side>, <why>`.
     Render it from the change's lore decision entries whose body opens with `catchup:` (`docs/lore.md`).
     With no such entry, leave the section out.
     On a refresh, the old body's section is copied instead (point 7).
6. **Open it** through the PR adapter.
   The handoff runs after the commit, so its file records the commit that ships.
   It runs before the push, so a failed handoff leaves nothing on origin.
   A skill adapter opens the PR itself, so run the handoff before calling the skill, and pass the section with the draft.
   The additions section goes to the skill the same way.
   The skill commits after that, so the file records the commit before it and is written again on every later `pr` entry.
   The body is still correct, because the handoff reads the uncommitted work too.
   A skill that takes no body text leaves both sections out, and the report says so in one line.
   `--label` and `--assignee` follow `project.md`.
7. **Refresh it.**
   A later `pr` entry in the flow refreshes the PR, so its description covers what review, resolve or judge changed since it opened.
   - **Push first**, so the description never covers code the PR lacks.
     Commit what the tree holds through the adapter and run the **handoff** step, as point 6 does.
   - **Someone else's PR** is one whose `mine:` line in `f10 pr view` says anything but `yes`, `unknown` included.
     It skips the handoff, stops after the push, and keeps its title and body as they are.
   - **Text a person edited** is a title or body someone changed since it was last written, which the `text:` line of `f10 pr view` says as `edited by hand`.
     Never rewrite it without a yes: ask once, with keeping the person's text as the default.
     On **keep**, the push stands and the title and body stay as they are.
     Then run `f10 trace state --step pr` with no `--text`, so the description counts as covering the new head and still reads as edited.
     On **rewrite**, go on as below and pass `--over-edits` to `f10 pr edit`, which refuses such text without it.
     A skill adapter writes the body itself and passes no such check, so with one this bullet is the only guard.
   - **Rewrite from scratch.**
     Draft the title and body as point 5 says, and never patch the old body ("also adds…").
     `f10 pr diff` shows the change against the PR's own base as just pushed.
     `## Handoff` comes from the handoff just run, never from the old body.
     The additions section comes from lore as point 5 says, never from the old body, because review, resolve and judge write additions between two `pr` entries.
     The title is written again from the diff as just pushed, because review and later requests widen a change after it opened, and a title that still fits is kept.
     It carries its task id, as point 5 says.
     Fresh links let the PR merge with the other tasks' current titles and urls.
   - **Owned sections** are sections the overlay names as maintained elsewhere, such as a screenshots section a script regenerates.
     Copy each one verbatim from the old body into its place in the new one.
     An owned section the old body lacks stays out.
     An overlay that places the additions section does not make it owned.
     `## Catchup` is owned by the **catchup** step in the same way, with one difference: when the old body has no `## Catchup`, render it from lore as point 5 says.
     Read the old body for owned sections only.
   - **Write it** through the PR adapter.
     A skill adapter refreshes the PR through that skill, and gets the new `## Handoff` and additions sections the way point 6 passes them.
     A skill with no way to refresh fails the step, rather than another tool standing in for it (`conventions/core.md`).
     The base, labels and assignee stay as they are.
8. **The hidden state block** is a block in the PR body that `f10 trace state --step pr` writes (`docs/traces.md`).
   The procedure says when it runs after opening and on a refresh with the plain commands, where the block and its counts come over from the old body.
   On a refresh with a skill adapter, there is no draft to run it on.
   The block is then an owned section, copied verbatim, and `f10 trace state --step pr` runs after the skill writes the body.
   The block also records what the title and body were written for.
   `head` is the commit they describe, and `text` is their checksum.
   The watcher, the status views and finish read the two to say when the head holds commits newer than the description, and when a person edited it.
   Only this step writes `head`, because only it claims that the text covers the head.
   With the plain commands, `f10 pr edit` takes the checksum from the text it sends.
   After opening, `f10 trace state --step pr --text` takes it from what the host holds.
   `--text` refuses a title or body that reads as edited by hand, so a person's text is never recorded as the text last written.
   After a skill adapter wrote the body, the block it copied still holds the old checksum, so that call also passes `--over-edits`.
   With `traces: off`, no block is written, and on a refresh a block the old body already holds comes over as it is.
   A non-zero exit from `f10 trace state` marks the run `partial`, and is never a failed step.
9. **Never merge** unless project.md explicitly says otherwise.
10. **Report** with `f10 task report <id> --branch --pr <url>` (`--mr` on GitLab), adding `--handoff <path>` when the handoff ran.
    Then one line says whether the PR was opened, refreshed, or only pushed to.
    On the flow's last `pr` entry, the report then names each addition that is **large and unrelated to the task**, one line each.
    An addition is unrelated when it would make sense merged with none of the task's work and touches an area the task's work does not.
    It is large when a reviewer would want to review it by itself.
    Such an addition has a command, a package or a migration of its own, or it is the larger part of the diff.
    The line proposes a task of its own for it, with the command that makes one: `/f10:capture <one line describing it>`.
    The step never splits the change: it moves no commit, opens no second PR and reverts nothing, and the addition's line in the body reads as any other.
    An earlier `pr` entry proposes nothing, because review, resolve and judge may still change the additions.
    A driven run asks nothing here.

**On failure:** the PR adapter errors, or the handoff fails.
A failed handoff fails the step before the push, so no PR opens or refreshes without its section, and the commit the step made stays local (`partial`).
Report whether the branch was pushed.
A refresh that fails after its push leaves the new commits on the PR under a stale description, and the report says so.

Overlay: a `--- overlay: pr.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/handoff.md ===

# Step · handoff - what a change leaves for whoever ships it

Input: a change, with its saved findings and verdicts.
The change is a PR number or url, a task id, or nothing for the current branch.
Output: the **handoff file**, `<storage root>/handoffs/<key>.md`: what the code cannot do for itself once merged.
Context: the `handoff` overlay (`.f10/instructions/handoff.md`). It says where the project keeps its data changes, jobs and settings.
Its commands are in the procedure (`f10 workbook step:handoff`), which the skill prints or names.

The handoff gives no verdict and holds no merge, because review and CI decide whether a change is safe.
It lists the work around the merge, so the person shipping it knows what to run, set or warn about.

1. **Gather the subject.**
   `<key>` is the name `f10 review round` gives the findings directory.
   `head` is `git rev-parse HEAD` for the branch checked out here, else the open PR's head sha.
2. **Reuse a current file.**
   Reuse `<storage root>/handoffs/<key>.md` when all of these hold, then print it as point 6 says and end the step:
   - Its `head` equals this head.
   - The working tree is clean, because the diff includes uncommitted work that no sha records.
   - No findings or verdict file that point 3 reads changed after its `written` time.
     A resolve that only skips, or a judge run, changes Debt in prod without a commit, so the head alone does not show it.

   Otherwise write the file again.
3. **Read the change.**
   Read the full diff, never a summary of it.
   Read only the verdict files that changed after the committer date of the merge base.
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
5. **Write the file**, creating `handoffs/` if it is missing.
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
   The body is text that leaves the machine.
   So it follows stealth (`conventions/core.md`) and names each task by its title.
   `f10 finish` reads the file before it merges, prints the body under its report and archives it, so keep the frontmatter in this shape.
6. **Report** with the rows `task`, `title`, `url` and `handoff`, which holds the file's path.
   Print the body beneath the block.
   In a ship flow the entry adds its `handoff` row to the final report and never replaces the shipment's rows.

**On failure:** no base can be found, `f10 pr diff` or `f10 pr view` errors, or the file cannot be written (`conventions/core.md`).
A failed write puts the drafted body in the report, with the path it was meant for.

Overlay: a `--- overlay: handoff.md ---` section, printed apart from this text, extends this step and wins where the two differ.
