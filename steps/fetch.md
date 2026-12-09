# Step · fetch - read a task

Input: a task id in the project's format, or a bundle.
Context: `project.md → Tracker` (the **fetch adapter**).

1. **Read the task** with `f10 task read <id>`, unless the skill's preamble already printed it.
   When it cannot read this tracker, it says so, and the project's fetch adapter reads the task instead.
   f10 records a task it read itself on the run, so only an adapter's read is recorded by hand: `f10-state.sh task <id> <url>`.
2. **A bundle** is several tasks shipped in one PR, their ids joined by `+` (`ABC-1+ABC-2`).
   The first id is the **lead**, which names the plan, the branch and the verdicts.
   The others are its **riders**.
   The bundle is the argument, else what `f10 task current` prints, and `f10 task read` reads every member.
3. **Pass on what the task states**:
   - the **base task**, which the steering names (`f10 start --after`) or the body's last line `After: <id>` gives
   - the **kind**: the steering's word (`as a bug`) wins over the `kind:` item on the header line `f10 task read` prints, which f10 reads from the labels and the project's `tracker.kinds`
     - no `kind:` item names no kind
     - a task the fetch adapter read maps its labels by hand: `bug`, `defect` or `regression` is a bug, `refactor` or `tech-debt` a refactor, and `spike`, `research` or `investigation` a spike

**On failure:** the tracker does not know the id, or does not answer (`conventions/failure.md`).
