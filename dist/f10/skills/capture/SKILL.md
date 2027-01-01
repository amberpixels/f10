---
name: capture
description: "f10 capture skill - turn a freely written idea into a tracker task. Use when the user says \"/f10:capture <description>\" or wants to create a task from a description without planning or building it yet."
allowed-tools: Bash, Read, Write, Edit, Grep, Glob, Agent, AskUserQuestion, Skill
argument-hint: "<free-text task description>"
---

# f10 · capture

Runs the **capture** step only: no plan, no code.

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `<transient id>`, such as `ABC-T12`: a task kept on this machine only.
  Plan, ship, brainstorm or a judge made it from an idea.
  Capture drafts the tracker task from it, and from its plan when one is saved.
  Then it promotes the transient: the tracker task is created, and the transient's plan, verdicts and lore move to the new id.
  The old id keeps reading the new task.
- `<description>`: the task to create, at once, on the tracker.
  The path of a debug brief is a description too, such as `<storage root>/debug/<slug>.md` from `/f10:debug`.
  Read the file, and draft the task from it.
  An argument that describes no task ("let's capture something") counts as none.
- No argument:
  - A shape this conversation settled (a brainstorm's closing statement): that is the description.
  - Nothing settled: ask for the description in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" capture`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then come the capture and capture-adapter steps.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **capture** step.

**Exit**
- Stop once the task is created, unless the argument chains a skill: then run it.
  A chained `/f10:plan` with no id plans the task just created, so pass it the new id.
- Next: `/f10:plan <id>`.


Each `=== <path> ===` line below opens a section carried in this text. None of those paths is a file to read from disk.

=== conventions/core.md ===

# Convention · core - what every run keeps

A skill's preamble block holds the repo's facts, its overlays and the **procedure** for this run.
The procedure is the commands to run in order, filled in for this repo.
Follow the procedure for the mechanics, and the skill's and steps' text for the judgment.
`f10 workbook step:<name>` prints a step's procedure the block did not print, and `f10 <command> --help` gives a command's flags.
A command's `next:` line names the next move, and a refusal's `fix:` line names its fix.

- `--help`: print the skill's Arguments list in a plain fenced block, one row per item saying what it does for the user, and stop without loading or running anything.
- `--dry-run`: print `f10 config` and the procedure `f10 workbook <skill>` prints, then stop without running any of it.
  The workbook call takes `--task <id>` for a task id and `--driven` when given, and ship adds `--flow <name>` and `--pace <name>`.

## How a run talks

- Print what is true now and what the user does next, never a recap or a closing summary.
- Text f10 writes, such as a task, a plan or a PR, puts one rule in a sentence and gives the reason where one exists.
- Unless `project.md` says `visibility: public`, nothing that leaves the machine names f10, plans or `.f10/`.
- A transient task is a task kept on this machine only, with an id such as `ABC-T12`.
  Its id never goes into a branch name, a commit message, PR text or a tracker task, because nobody else can read it.
  Only f10's own metadata carries it, such as the `Task:` trailer and the PR's hidden state block.
- Independent calls go in one message, because a run's cost is its turns.
- A success report opens with the facts block `f10 task report <id>` prints, task files included.
  Flags add other rows (`--help` lists them).
  A row no flag covers follows its shape: the label padded to the block's widest, `↗` before a url, and an absolute path for a file.

## When a step fails

1. Stop at the failing step, and push, open or deploy nothing after it.
2. Retry once, and only when a retry could work.
3. Never stand in another tool for a declared adapter that is missing or erroring.
4. Mark the badge `failed`, or `partial` when the run left commits, a PR or a deploy, as the procedure says.
5. Print this block, with what the step produced, and stop:

```
f10 · <step> FAILED

what failed     <the action and the command, verbatim>
error           <the actual error text>
completed       <the steps that succeeded, and their artifacts>
state           <what exists now>
preserved       <what the step produced, if anything>
next            <the smallest thing that unblocks it>
```

A step that declines correctly, such as a judge's stop or a gap left on its default, reports an outcome, not a failure.


=== steps/capture.md ===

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

Overlay: a `--- overlay: capture.md ---` section, printed apart from this text, extends this step and wins where the two differ.

=== steps/capture-adapter.md ===

# Step · capture-adapter - create a task when `f10 task create` cannot

Its commands are in the procedure (`f10 workbook step:capture-adapter`), which the skill prints or names.

- **Render the draft for the tracker**: GFM on GitHub or GitLab, blocks for a Notion adapter, no markdown on Jira Cloud, plain paragraphs elsewhere.
- **The adapter** sets the properties, labels and status itself.
- **The size** is set with `f10 task update` once the task exists.
  Where nothing writes to the tracker, it stays on this machine, and the command says so.
- **Record the task**, which f10 cannot see: `f10 state task <id> <url>` (the parent's for a split), then `f10 state set capture done`.
- **A split** links subtasks through the tracker's parent link or **parent** adapter, else a checklist in the parent's body.

Overlay: a `--- overlay: capture-adapter.md ---` section, printed apart from this text, extends this step and wins where the two differ.
