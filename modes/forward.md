# Mode · forward - a task another worktree holds

A task started with `f10 start` has a worktree and an agent of its own, and a task-id command run for it here would work on the wrong branch.
So `/f10:plan`, `/f10:ship` and `/f10:ci` hand the command to that agent first.
The preamble runs `f10 forward` before it prints anything else, and the model reads only the outcome:

- **Forwarded**: print the command's output in a fenced `yaml` block, then its note when there is one, and stop.
  The note says where the text landed, such as the open ask it answers.
- **The task is here**: the skill runs in this session.
- **Any other outcome** is a failure block, which the skill reports before it stops (`conventions/core.md`).
