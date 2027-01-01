
Each `=== <path> ===` line below opens a section carried in this text. None of those paths is a file to read from disk.

=== steps/plan.md ===

# Step · plan - from investigation to an architect-grade plan

Role: a **senior software architect** in the project's stack, unless the investigation brief settled another base role, plus the conditional roles its areas trigger.
Input: the investigate step's brief.
Its commands are in the procedure (`f10 workbook step:plan`), which the skill prints or names.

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
   - **Regression of** follows for a bug whose debug brief names the task that introduced it, in its `regression of:` line.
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
   - **Design** comes last.
     It says how much design is left for the implementer, as small, normal or large, with the reason in a clause, such as `Design: small - one cause at <file:line>, one area`.
     How to choose it comes after the full plan shape, below.
     How big the task is, is another question, which **The task's size** in point 3 answers.

   A bug, a refactor and a spike each open with a section of their own, after the header lines and before the stages:
   - **bug** - `## Reproduction` opens with the debug pass's outcome.
     That line is one of `Reproduction: full`, `obvious`, `unconfirmed`, `traced`, `trusted`, `skipped (costly)` or `skipped (no repro)`, taken from the debug brief's `reproduction:` line.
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
   Write the plan in two passes: draft the stages, which names the files, then revise the draft against their history.
   - **Each bullet says what the plan did with one fact**, `kept as is, because ...` included, and cites the ids the line printed.
     A plan that ignores a recurring finding, or contradicts a decision, says why in that bullet.
   - **The history is evidence for the design, not a rule over it.**
     The history may change only one header line, `Design:`.
     A `small` plan is raised to `normal` when its files' tasks needed a median of 2 review rounds or more, which means most of them needed a second round.
     If it stays `small`, its bullet says why this one differs.
   - **A plan that departs from a lesson or a decision records it as a decision of its own.**
     This lets whoever reads the file's lore later see the override and its reason.
     Its anchor is one of the `anchors` that `f10 history --json` lists for the entry, and its message names the entry's id.
   - **With nothing found**, the section is the one line `No history for these files.`, which the command prints.
     The section is never left out, so a reader can tell "checked, nothing" from "not checked".

   ```
   ## History
   - drive/drivetick.go: median 2 review rounds over FT-388, FT-402, FT-410. Design raised to normal; stage 3 adds a resume-path test.
   - recurring finding: tests and docs in 4 of 5 (FT-371, FT-390, FT-395, FT-401). Stage 2 covers it.
   - decision 01M705ARP6 (FT-301) rejected an in-memory title cache, because hooks are separate processes. This plan reads task_refs instead.
   ```

   Then comes **`## Consequences`**, a few lines of prose in the sense of an architecture decision record (ADR).
   It says what the chosen design makes easier, what it makes harder, the constraint the design now depends on, and what to revisit under which condition.
   For a bug, it also names the related failures this fix leaves uncovered, if there are any.
   When no trade-off is worth naming, write `## Consequences - none`.

   The last section is **`## Gaps`**, in the shape **Gaps** below gives, or `## Gaps - none`.

   Each of these sections holds something different.
   History records what the files' past changed in the plan.
   Consequences records what the chosen alternative costs.
   Gaps holds what is still undecided.

   **Size the plan** by how much design the implementer still has to do, not by how big the task is.
   Most plans are normal, which means the full shape above.

   A plan is small when the work is already decided, which means all of these are true:
   - You know where the change goes.
     For a feature, the task says so.
     For a bug or a refactor, the task's _Root cause_, its debug brief, or a single `file:line` from the investigation brief names it.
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

   Once the plan is saved, its `Design:` line changes only when a judge's change is folded into it.
   That change rewrites the line and adds the sections a normal plan has.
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
   The plan file is this step's deliverable, at the path the procedure prints, because `/f10:ship` reads that exact path.
   Its name is the exact tracker id, uppercased, as in `ABC-2049.md`.
   A bundle uses its lead's id, and a transient task's plan uses its transient id, as in `ABC-T12.md`.
   With in-repo storage under stealth, keep `.f10/` listed in the exclude file that `git rev-parse --git-path info/exclude` names.
   With **out-of-tree storage** (`~/.f10/<project>/`), write **nothing** inside the project directory.
   - **A `Write` error is a real failure**, never a sign that the file is "already written".
   - **In plan mode or read-only mode, never stop silently.**
     Call `ExitPlanMode` to present the plan and get the go-ahead, or ask the user to leave plan mode with shift+tab.
     Then write the file.
   - **The intent** every plan records in lore is two to four sentences on what the change does and why.
     It is written for someone reading it beside the code later.
     It gives the domain reason, with no plan, stage or f10 vocabulary.
     A spike's intent states the question and what its answer decides.
     A replan is a run that archived a plan, and it supersedes the standing intent.
     A follow-up PR's plan is not a replan, because `f10 finish` archived the first PR's plan, so it writes a fresh intent into its own change.
     A judge revising the plan file in place is not a replan.
   - **The task's size** is small, medium, large or very large, as the capture step defines the words.
     It says how big the task is, so a large task can have a small plan.
     Set it on a task that has none, which its status line shows by naming no size.
     Otherwise set it only when the code showed a different one, with the reason in a clause.
     The command keeps a size a person set, and says so.
     A bundle's members each have their own.
4. **Hand off.**
   Confirm the file exists and present the plan.
   In the report, name how much design is left and the reason in one line, and a task size you changed in another.
   Then offer to fill the open gaps (**Gaps**, below).

**On failure:** when the file cannot be written for any reason other than read-only mode, put the full plan in the message, with the path it was meant for.

## Gaps

A **gap** is a fork the user decides, because it changes scope or is hard to reverse.
Settle everything else yourself, which is about 90% of the questions.
A gap never blocks the work, because the plan ships on its defaults.
Filling gaps is optional at any stage.

The Gaps section is the plan file's last section, in prose with no code:

```
## Gaps - need your call
_The plan proceeds on the **default** for each open gap unless you answer otherwise._

1. **<short title>** - <the question, one line>.
   Why it matters: <one line>.
   Default: <what the plan does if you don't answer>. - **Open**
```

With no real forks, the section is `## Gaps - none`.

**Filling** is one `AskUserQuestion`, with a question per open gap, each with the default first and recommended.
Never ask one gap at a time across turns.
Offer it, and let the user decline, at these points:

- After `/f10:plan` saves the file, listing the open gaps by title.
- Before `/f10:ship` implements: fill now, or proceed on the defaults, which you name.
- Whenever the user asks.

A driven run never fills it: each gap stays on its default, and the report lists it.

**On answers**, mark each gap resolved in place and keep it in the file:

```
1. **<short title>** - ... Default: <...>. - **Resolved: <the answer>**
```

Fold each decision into the stages, and into Consequences where it changes a cost.
Then re-save the plan file.
If an answer changes a default the code already built on, say so, because that is a redesign pass, not a silent edit.

Overlay: a `--- overlay: plan.md ---` section, printed apart from this text, extends this step and wins where the two differ.
