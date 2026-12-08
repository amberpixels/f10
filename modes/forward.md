# Mode · forward - a task another worktree holds

A task started with `f10 start` has a worktree, a workspace and an agent of its own.
A task-id command run for it here would work on the wrong branch.
So `/f10:plan`, `/f10:ship` and `/f10:ci` hand the command over to that task's agent before doing anything else.

## Activation

Forward mode applies when the argument is a task id, or a bundle of task ids joined by `+`.
`f10 forward` takes a bundle whole and finds the checkout of its lead task.

The skill's facts line (`f10 preamble`) makes the check before it prints anything else, as this call:

```
f10 forward <task-id> "/f10:<skill> <the argument verbatim>"
```

It acts on the exit code as below, so the model only reads the outcome.

## The exit code

- **exit 0** - another checkout holds the task's branch, and the command went to its agent.
  The preamble clears this session's badge, because this session has no run, and prints the command's output and nothing else.
  Print that output in a fenced `yaml` block.
  Its fields are task, workspace and sent.
  Print the note under it when there is one, then stop.
  The note says where the text landed: the open ask it answers, or the stopped run it resumes.
- **exit 3** - the task is here, as stderr says.
  Either its branch is this checkout's, or it has no worktree.
  The preamble goes on with the project load, and the skill runs here.
- **Any other exit** is a failure, handled as `conventions/failure.md` says.
  Examples are a session outside the agent host, no workspace showing the worktree, or an agent whose run stopped with a dialog open in its pane.
  The preamble prints the failure block, and the skill reports it and stops.
