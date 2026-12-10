# Step · fetch - read a task

Input: a task id in the project's format, or a bundle.
Its commands are in the procedure (`f10 workbook step:fetch`), which the skill prints or names.

1. f10 records a task it read itself on the run, so only a fetch adapter's read is recorded by hand: `f10-state.sh task <id> <url>`.
2. **A bundle** is several tasks shipped in one PR, their ids joined by `+` (`ABC-1+ABC-2`).
   The first id is the **lead**, which names the plan, the branch and the verdicts.
   The others are its **riders**.
3. **Pass on what the task states**:
   - the **base task**, which the steering names (`f10 start --after`) or the body's last line `After: <id>` gives
   - the **kind**: the steering's word (`as a bug`) wins over the `kind:` item `f10 task read` prints, and no item means no kind
     - an adapter's read maps labels by hand: `bug`, `defect` or `regression` is a bug, `refactor` or `tech-debt` a refactor, `spike`, `research` or `investigation` a spike
