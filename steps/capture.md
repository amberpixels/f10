# Step · capture - from a description to a task

Input: a free-text description, a debug brief given as the path of its file under the storage root's `debug/`, or a transient task's id.
A **transient task** is one kept on this machine only, under an id such as `ABC-T12`, that the tracker never heard of.
Capturing one **promotes** it: the draft goes to `f10 task promote` in place of `f10 task create`, which creates the tracker task and moves the transient's plan, verdicts and lore to the new id.
Its commands are in the procedure (`f10 workbook step:capture`), which the skill prints or names.

1. **Scope it yourself**, and ask only when the description is too thin to scope.
   Pieces that each ship on their own become a **parent** plus one **subtask** per piece, unless the user asks for one task.
2. **Draft each task** for the engineer who picks it up.
   A transient task is drafted from its saved plan when there is one, because the plan holds what the investigation found, and from its own text otherwise.
   - **Title:** short and imperative.
     From a debug brief, it names the defect, not the fix.
   - **Body**, as long as the reader needs to act:
     - **short** - one place, nothing to decide: a couple of paragraphs, no headings
     - **normal** - several places or one decision: the problem, the scope and an _Areas_ note
     - **full** - cross-cutting: normal, plus _Acceptance criteria_ and _Out of scope_
   - A parent holds the problem, the settled shape and what is out of scope.
   - **_Areas_** names the parts touched, such as UI, schema or auth, because later steps pick roles from it.
   - **A debug brief** makes it at least normal, its evidence and root cause copied as written, with a `Reproduction: <outcome>` line from its header.
     Once the task exists, the procedure moves the brief to the task's id and records its `## Attribution`, so the plan skill finds the task already debugged.
   - No estimates, and a snippet only when its shape is the ask.
   - Another task or a PR is written name first and number second, as in `Three quick repairs (FT-12, PR #34)`.
     It is never written as a list of numbers, because a reader cannot tell what a bare number is.
   - A closed task the description asks to change gets a new follow-up task.
   - **`After: <id>`** is the body's last line, only when the order is known and that task is open.
   - On GitHub and GitLab, each paragraph is one line, because a newline renders as `<br>`.
3. **Properties** are set on create from the draft.
   The named ones are the kind, the priority, labels, the assignee and the milestone.
   The project's custom fields are set too: they are the **Properties** entries under `project.md → Tracker`, each passed as `--set <key>=<value>`.
   The draft settles a property when the description states its value, or when a Properties entry or the capture overlay gives the rule that chooses it.
   One the draft does not settle stays unset, because a wrong value misfiles the task.
   - The assignee is the tracker's own name for the person, such as a login on GitHub or GitLab, because that is what the flag takes.
     A project may give every new task to someone by default, so a description that asks for no one is `--assignee ""`.
   - A subtask takes its own properties, never the parent's by default, because the pieces of a split often differ in kind or owner.
   - **The size** is always set, for a parent and for each subtask by itself.
     It says how big the task is, never how long it takes.
     A size the user stated is theirs, so it goes without `--size-by`, and no skill changes it later.
     Judge any other size from what the task asks for:
     - **small** - one change in one place
     - **medium** - several places in one area
     - **large** - several areas, or a new part with its own rules
     - **very large** - most of the system, or several tasks' worth of work that cannot be split
   - A tracker with no place for a property drops it with a warning and still creates the task.
     The procedure sets a dropped property on the created task where the tracker's update takes it.
     GitHub and GitLab issues take the milestone and the assignee in the create, and a local task file keeps the milestone, so none of them drops it.
     One that stays dropped is named in the report in one line, so the user knows the task was filed without it.
4. A create failure that says the task may exist is never re-run.
   The user checks the tracker.
   A subtask the host refused to link (GitLab) goes on the parent's checklist, and any other unlinked one is named in the report.

Keep PII out of anything logged: ids, not names or emails.
