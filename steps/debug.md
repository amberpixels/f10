# Step · debug - from a report to a confirmed cause

Input: a raw report, or a task id.
A raw report is an error, logs, a screenshot or a complaint.
A task is the same report in a tracker, and runs the same investigation.
The plan and ship skills send a bug task here before they plan it, and the preamble printed the task and its facts.
Output: a debug brief file per bug, and the command that goes on from it.
Its commands are in the procedure (`f10 workbook step:debug`), which the skill prints or names.

**This step investigates and never fixes.**
It finds the real cause and proves it exists, and the fix goes through plan and ship.
It makes no task and writes no plan, because other skills do that from the brief.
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
   - Not a bug (working as built, data, config, a third party) gets an answer with evidence.
     On a raw report it gets no brief and no task.
     On a task it gets a brief that says `not a bug`, because the brief is how the next run knows the task was looked at.
   - Unsettled: one `AskUserQuestion` for all of them (driven: one ask), naming the exact evidence that would settle each.
     Retry once with the answer.
     On a raw report, a likely cause gets an option to keep it as `unconfirmed`, and a problem still unsettled gets no brief.
     On a task, the brief is written anyway as `unconfirmed`, because the reviewer and the judge see the gap in the plan.

   One problem's outcome never holds back the others.
   On a raw report, a run with no brief and no answer ends `blocked`, with a note on what to collect, and a run with answers only ends `skipped`.
5. **The brief** is a file, `<storage root>/debug/<key>.md`, which the main agent writes with `Write`.
   `<key>` is the task id, or for a raw report a short kebab slug of the problem.
   On a task it is written for every outcome of point 4, because the file is the only proof that this step ran.
   The file opens with a header of `key: value` lines, one per line, because f10 parses it:

   ```
   task: FT-76
   reproduction: traced
   cause: internal/upload/retry.go:41
   confidence: confirmed
   ```

   - `task:` the task id, empty for a raw report.
   - `reproduction:` the outcome (**The outcome**, below), or `not a bug`.
   - `cause:` the root cause at `file:line`, left out when there is none.
   - `confidence:` `confirmed` or `likely`, left out for `not a bug`.

   The body follows under `## ` headings:
   - `## Report` - the report, in one line
   - `## Evidence` - what shows the bug, and what was tried
   - `## Root cause` - the cause, since when, and whom it affects
   - `## Test` - the test that fails before the fix, its code included, else a manual check
   - `## Attribution` - a raw report only: the commit that introduced the bug, the faulty lines and how they were found.
     It also holds the fault's pattern, and why its review did not see the lines when that is known (**Attribute**).
     The capture step records them once the task exists.

   A `not a bug` brief holds only `## Report` and `## Answer`, with the evidence for the answer.
6. **The next command.**
   This step ends by naming the command that goes on, because a skill has no return value.
   - **On a task with a skill chained after this one** (`/f10:debug <id> && /f10:plan <id>`): run the chained skill, as for any chain.
     After a `not a bug` brief, stop at the answer and run no chained skill, because the user decides whether the task is still worth planning.
   - **On a task with no chain**: end with `Next: /f10:plan <id>`.
   - **On a raw report**: each brief gets the line `/f10:capture <the brief's path> && /f10:plan`.
     Capture makes the task from the brief, and plan then plans it.
     Run the lines one after the other with the Skill tool, and in a run that may not use it, print them.
   - **A quicker flow.** For a bug that hurts users now with a one-place fix, offer a quicker flow the project declares.
     Run it only when the user picks it, and never in a driven run.
     A planless flow skips the task and the plan, and a flow ending in `push` skips the PR.
     The option is `/f10:ship <name>: <the brief's path>`, saying what it skips (`f10 flow <name>`).

## The outcome

- `full` - a run reproduced it
- `obvious` - a failing test is the reproduction
- `traced` - other evidence confirmed it
- `trusted` - the task's own investigation, taken as written
- `skipped (costly)` or `skipped (no repro)` - point 2
- `unconfirmed` - the brief says what was tried

## Attribute

On a task, every outcome but `not a bug` records the commit that introduced the bug, as the procedure says, once the brief is on disk.
The commit is the `git bisect` result when one ran, else `git blame` on the root-cause lines at the base, which is only a lead until its diff is read.
A fault no diff review could see adds `--class out-of-reach`.
With no cause or no commit, drop `--commit` and `--lines`.

A known cause also records the fault's pattern, with or without a commit, so the same kind of miss can be counted later.
The words are those of Orthogonal Defect Classification.

`--type` says what was wrong:
- `assignment` - a value set wrongly or never
- `checking` - a missing or wrong condition
- `algorithm` - wrong logic, fixed with no design change
- `function` - the fix needs a design change
- `timing` - a shared resource not serialized
- `interface` - a wrong exchange between modules or functions
- `relationship` - a wrong association between data structures or procedures

`--qualifier` says how:
- `missing` - code that should be there is not
- `incorrect` - it is there and wrong
- `extraneous` - it should not be there

`--trigger` says what would have exposed the fault.
A fault a review could have seen takes a review trigger, and an `out-of-reach` one takes a test trigger.

Review triggers:
- `design-conformance` - comparing the code with its spec
- `logic-flow` - following the logic or the data
- `backward-compatibility` - knowing how earlier versions behaved
- `lateral-compatibility` - knowing the systems it talks to
- `concurrency` - thinking about shared resources and locks
- `internal-document` - wrong comments or internal docs
- `language-dependency` - knowing a detail of the language
- `side-effect` - behavior outside the code under review
- `rare-situation` - an unusual configuration or use

Unit test triggers:
- `simple-path` - a test of one branch
- `complex-path` - a test of a combination of branches

Function test triggers:
- `test-coverage` - a plain call of one function
- `test-variation` - invalid, extreme or boundary inputs
- `test-sequencing` - calls in a particular order
- `test-interaction` - two bodies of code working together

System test triggers:
- `workload-stress` - running at or near a resource limit
- `recovery-exception` - a handler or recovery path running
- `startup-restart` - starting, or restarting after a failure
- `hardware-configuration` - a particular hardware setup
- `software-configuration` - a particular software setup

`--question` is one line, the question a reviewer would have had to ask to catch the fault.

When the origin's review may never have seen the lines, also pass `--unreviewed` with your reading of why.
f10 works the reason out from the origin's review rounds, its flow and git, and uses yours only where they cannot tell.

`--unreviewed` says why:
- `no-review-step` - the task's flow had no review entry
- `changed-after-review` - the lines changed after the reviewed commit, in a review fix, a catch-up with the base or a later commit
- `review-not-run` - the flow had a review entry, and the review never ran
- `no-flow` - the task was done by hand, outside a flow

A failure here is one line in the report, never a stop.
f10 writes a printed task into the brief's header as `regression of: <the line>`, and the plan's `Regression of:` header comes from there.
A raw report has no task id yet, so its brief's `## Attribution` section holds the same facts, and capture records them.
