
Each `=== <path> ===` line below opens a section carried in this text; none of those paths is a file to read from disk.

=== steps/push.md ===

# Step · push - verified code, committed and pushed directly (no PR)

Input: verified changes (the `implement` step is done).
Its commands are in the procedure (`f10 workbook step:push`), which the skill prints or names.

This step commits the change and pushes it straight to the current branch, usually the default branch, with no PR.
It is the direct-flow alternative to the PR step, meant for tiny, low-risk changes such as chores, annotations and typos.

1. **Authorization is stricter than for a PR**, because the change reaches a shared branch with nobody reviewing it.
   Run this step only in a flow the **user explicitly selected**: with `--flow`, with `--local`, by the flow's name, or in their own words.
   For a tiny task you may *suggest* such a flow, but proceed only if the user picks it.
2. **Commit** in one or a few clean commits, once the implement step's verify has passed.
   A commit message names a task other than the work's own as `<ID> (<title>)`, which `f10 task ref <id>` prints.
3. **Push** to the branch the user intended: the default branch, unless the user named another.
4. **Report** with `f10 task report <id> --branch --commit <sha>`, one `--commit` per commit, and one line under it that says what changed.

**On failure:** the push is rejected, for example by a protected branch or a stale ref.
Stop, and leave the commits local.
Never force-push to clear the rejection, because a force-push to a shared branch can overwrite other people's commits.

Overlay: a `--- overlay: push.md ---` section, printed apart from this text, extends this step and wins where the two differ.
