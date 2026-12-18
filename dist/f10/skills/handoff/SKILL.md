---
name: handoff
description: "f10 handoff skill - what a change leaves for whoever ships it: schema changes and backfills, jobs to run by hand, settings and when to set them, deploy order, breaks for consumers and accepted debt, written to a file and rewritten only when the branch head moves. Use when the user says \"/f10:handoff [<task-id | PR | this branch>]\", or asks what to run, set or warn about after a merge or deploy."
allowed-tools: Bash, Read, Write, Grep, Glob
argument-hint: "[<task-id | PR | this branch>]"
---

# f10 · handoff

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`).
  Nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `<subject>`: a task id, a PR / MR, or "this branch".
  The step reads it.
- No argument: the current branch against its base.
  Say in one line which branch and base you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" handoff`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the handoff step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **handoff** step.

**Exit**
- Stop at the written or reused handoff file.
- Next: `/f10:finish <id>`.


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
- A success report opens with the facts block `f10 task report <id>` prints, with a flag per artifact (`--help` lists them).
  A row no flag covers follows the same shape: the label padded to the block's widest, `↗` before a url, and an absolute path for a file.

## Long commands

A dev server, or a command that may outlast a minute, runs in a pane beside the agent, where the user sees it: `f10 pane run --label <name> -- <cmd>`, then `f10 pane wait <name>`, which exits with the command's code.
Exit 3 from `run` means no pane here, so run the command in place as before.
Exit 124 from `wait` means it is still running, so wait again.
`--until <regex>` waits for a server's ready line instead of its exit, and `f10 pane read <name>` prints its output.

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
