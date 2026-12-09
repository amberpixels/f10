---
name: explain
description: "f10 explain skill - explain a change (what it was, what it is now) or a concept, file, package or function, to a peer who knows the project. Use when the user says \"/f10:explain <this branch | PR | task-id | concept | path | symbol>\", asks what a branch or a PR is about, asks what some term, module or function in this codebase is, or wants catching up without running anything."
allowed-tools: Bash, Read, Grep, Glob, Write, Edit
argument-hint: "<PR | task-id | this branch | concept | symbol> [--paced]"
---

# f10 · explain

**Arguments**
- `--help`: follow `modes/help.md` and stop; nothing below applies.
- `--dry-run`: follow `modes/dry-run.md` instead of running anything, and stop.
  It reports which steps the rest of the argument would run.
- `--paced`: follow `modes/paced.md`, which shows the explanation one beat at a time.
  It reads in a side pane beside the chat when the agent host (Herdr today) can open one, else one beat per turn, and everything below still runs.
- `<subject>`: a change or a concept, path or symbol; the step's **Route** paragraph reads it.
- No argument: the current branch against its base.
  Say in one line which branch and base you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" explain`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   This skill's own text ends at **Exit**.
   Below it come the conventions, the command reference and its modes.
   Then comes the explain step.
   Each included file opens with a `=== <path> ===` line.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **explain** step.

**Exit**
- Stay in the conversation, talking normally: a follow-up question is a question, not a request to explain again.
  Under `--paced` in chat, a `.`, an empty prompt, `q` or a question goes to the paced run until it reports its record.
  A paced run in the reader pane hands the chat back at once, and a reply typed in chat meanwhile is a normal follow-up.
  When the pane closes, its background command wakes the session, which prints the settled note.
- Next: `/f10:judge` for a doubt about the shape, `/f10:review` for a bug worth confirming, `/f10:demo` for a thing worth seeing run.

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include modes/help.md modes/dry-run.md modes/paced.md -->
<!-- edition: include steps/explain.md -->
