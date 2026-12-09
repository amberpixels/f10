---
name: resume
description: "f10 resume skill - hand the task in this worktree back to the f10 daemon, which runs it from where its branch stands through the project's default flow (or a named one) to the end, finish included, prompting this same agent. Use when the user says \"/f10:resume [<flow>]\" in a task's own pane, or asks to hand this task back, let the daemon take it from here, or have the daemon go on with it after a discussion, a --local run, a halt or skills run by hand."
allowed-tools: Bash
argument-hint: "[<flow>]"
---

# f10 · resume

Hand this worktree's task back to the daemon: `f10 resume`, bare in a task's own worktree, gives the task to the daemon, which prompts this agent once this turn ends.
This skill runs the command and relays its output (`modes/binary.md`); it runs no step.

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `<flow>`, a word naming a flow `project.md` declares, such as `prose`: run that flow instead of the default.
- No argument: the project's default flow.

The task is the branch's, never typed, and the daemon reads where the branch stands, so the user never names an entry.

1. Run `f10 resume`, or `f10 resume --flow <flow>` with a word, in one Bash call.
2. **Relay its output verbatim** in a code fence, and end the turn at once.
   The daemon sends this agent its next prompt only once this turn ends, so run nothing after the command and ask nothing.
   A line that says a batch runs the task already, or waits on its ask, is a normal end: nothing changed.
3. A refusal is final (`modes/binary.md`): print the message verbatim and stop.
   That includes an undeclared flow, whose message lists the declared ones.
4. Outside a task's own worktree, such as the main checkout, there is no task to hand back, so the bare command goes on with the project's one stopped batch instead, and `--flow` is refused.

<!-- edition: include modes/help.md modes/binary.md -->
