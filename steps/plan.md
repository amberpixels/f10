# Step · plan - from investigation to an architect-grade plan

Role: a **senior software architect** in the project's stack, unless the investigation brief settled another base role, plus the conditional roles its areas trigger.
Input: the investigate step's brief.
Context: `project.md` guardrails and house style.
Badge: `f10-state.sh set plan running` on entry, unless `fetch` already opened the phase. `f10-state.sh set plan done` once the plan file is on disk.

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
   Report per `conventions/report.md`, with the rows `task`, `title`, `url` when the tracker gave one, and `plan`.
   Under the facts block, name the size and its reason in one line.
   Then offer to fill the open gaps (`conventions/gaps.md`).

**On failure:** when the file cannot be written for any reason other than read-only mode, put the full plan in the message, with the path it was meant for.
