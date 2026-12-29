# Step · investigate - what a fetched task needs, before it is planned

Input: the task the preamble read, and the `task facts` it printed beside it.
The facts are the lead and its riders, the base task, the kind and any debug brief.
Output: the **investigation brief** the plan step designs from.
On a planless flow, it is the inline plan `/f10:ship` prints.
Its commands are in the procedure (`f10 workbook step:investigate`), which the skill prints or names.

It runs only when a plan will be written, so a run that reuses a saved plan skips it.

1. **Settle the kind**: `feature`, `bug`, `refactor` or `spike`.
   A kind the task facts state wins, because the steering, a debug brief, an issue type or a label gave it.
   Otherwise the description decides: an error, a trace or "used to work" is a bug, and "no behavior change" is a refactor.
   The brief then names the description as the source, so the user can overrule it.
   The description never makes a spike, because a spike skips the PR.
   A task that only asks a question stays a feature, and the brief says it reads like a spike.
   Otherwise it is a feature.
   A bundle has one kind, a bug when any member is one, and the areas of all its members.
2. **Investigate only the real unknowns.**
   What this conversation settled is ground truth, because the user agreed it here.
   A rewritten task opens with a callout headed `Original request (replaced by the text below)`.
   The text below the callout is the task, and it wins where the two differ, because the callout is only background.
   The task text is read in three parts:
   - The **problem** it states is trusted.
     A bug's reported behavior is the exception, and its debug brief checked it.
   - Its **factual claims** about the code or the system, such as "X is slow", "a job already reconciles Y" or "nothing reads Z", are checked in the code.
     A problem stated as such a claim ("saving is slow") is checked like any other claim.
     What stays trusted is the goal behind it, such as a faster save.
     Each one held, failed, or cannot be checked from the code.
     A performance or cost claim with no measurement in the task or the code is unmeasured.
   - Its **proposed solution** is one candidate design, weighed in point 4 like any other.
     The brief names the design it chose and why, so no default rests on "as the task scopes" alone.

   Read only what the design needs: the code you will touch or mirror, its callers and consumers, and its tests.
   The consumers include every reader of a value the change stops writing or writes differently.
   - **bug**: read the debug brief the task facts name, and check that its `file:line` still reads as it says.
     Then carry it into the plan: its reproduction and root cause, and its `regression of` line as the plan's `Regression of:` header.
     A bug with no brief was settled from the description, because the preamble sends a labelled one to debug before this step runs.
     Hand it to debug: run `/f10:debug <id> && <this skill as it was typed>` with the Skill tool, and follow nothing else here.
     The brief debug saves makes the kind a fact on the next run, so the task is handed over once.
     Under `debug: off` there is no hand-over: trace the root cause from the code, and say in the brief that the pass was off.
   - **refactor**: find the behavior that must not change, the tests that pin it, and where coverage is missing.
   - **spike**: state the question so an answer can be checked, the decision each answer feeds, and the cheapest experiment that answers it.
     A question that cannot be stated that way is a gap.
3. **Surface obstacles**: a task out of date against the code, conflicting or missing requirements, hidden coupling, data or migrations.
4. **Decide like a senior engineer.**
   Settle about 90% of the open questions from the code and its house style.
   A fork that changes scope or is hard to reverse becomes a **gap**, with the default you would proceed on.
5. **Write the brief**, short:
   - the kind, with a bug's reproduction and root cause, a refactor's invariant, or a spike's question
   - the base task, when there is one
   - what changes, and where
   - the **areas** the task touches, correcting or deriving its _Areas_ note, and the roles in `project.md → Roles` they trigger
   - the base role each step runs under where Roles or an overlay replaces it, and what set it
   - the task's factual claims, each marked held, failed, unchecked or unmeasured
   - the obstacles, the decisions taken, and the gaps with their defaults

**The base role** is the first of these that applies.
They rank a Conditional `=` role first, then the overlay's `Role:` line, then an Always `=` role, then the step's own.
At the same rank, a step-scoped `=` beats an unscoped one, and the worktree's beats main's.
A tie left is said, not picked.
A role named in prose adds, because only `=` replaces.
