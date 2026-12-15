
Each `=== <path> ===` line below opens a section carried in this text; none of those paths is a file to read from disk.

=== steps/commit.md ===

# Step · commit - verified code, committed locally (nothing pushed)

Input: verified changes (the `implement` step is done).
Its commands are in the procedure (`f10 workbook step:commit`), which the skill prints or names.

This step leaves the change as one or a few clean commits on the current branch, and pushes nothing.
It is the local alternative to the push and PR steps, so a push or a PR needs a request of its own.
`f10 start --local` selects it.

Commit only once the implement step's verify has passed.
A commit message names a task other than the work's own as `<ID> (<title>)`, which `f10 task ref <id>` prints.
A transient task's id (`ABC-T12`) never goes into a commit message, because it means nothing off this machine.
Only the `Task:` trailer f10 appends names it.
Under the report, one line says what changed.

**On failure:** a commit hook rejects the change, or the tree will not commit.
Stop as `conventions/core.md` says.
Leave the working tree as it is, so the user finds the change where the failed commit left it.

Overlay: a `--- overlay: commit.md ---` section, printed apart from this text, extends this step and wins where the two differ.
