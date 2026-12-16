# Skills and steps

A **skill** (`skills/<name>/SKILL.md`) is what Claude Code registers and the user invokes as `/f10:<name>`.
A **step** (`steps/<name>.md`) is a unit of work, which a skill or a subagent brief carries through an include fence (docs/editions.md).
A skill runs zero or more steps; a step can be run by several skills and by the ship pipeline, and a project can extend it with an overlay (`.f10/instructions/<step>.md`).
A skill cannot be extended.
The prose is the source of every edition, so write it by [docs/editions.md](editions.md).
There, a bare `f10` is the edition's name, and a line that needs a skill goes between `<!-- edition: -->` fences.

## The rule

**A skill owns the invocation; a step owns the work.**

| Skill | Step |
|---|---|
| The argument: flags to strip, the no-argument default, which steps to run and in what order | Role, input, output, the procedure |
| Context: its include fences (`conventions/core.md`, its modes and its steps) and its facts line, `f10 preamble <skill>`, which also prints the skill's procedure | What the step produces, and nothing else |
| Modes: `--help`, `--dry-run`, `--driven`, `--paced`, forward | How the step behaves in a pipeline or a mode, where it differs |
| Authorization: what running this skill permits (a push, a PR, a merge commit) or must ask for | That an action is outward-facing and needs the run's authorization |
| The session: stay in the discussion, offer the next `/f10:*` skill, never roll on into another | What counts as failure, and which ends are normal |
| The `description` frontmatter, which routes the invocation before any step is loaded | |

A skill says which step to follow and, at most, one line of scope or authorization.
It never re-describes what the step does, what it creates, or its normal ends.
A step never names the skill that runs it, except where its behavior differs by caller.

## Layout of a skill file

1. **Frontmatter.**
   `description` says what the skill does and when to call it.
   `argument-hint` is the common call only, under about 50 characters, without `--help`, `--dry-run` or `--driven`; `--help` shows the rest.
2. **`# f10 · <name>`.**
3. **At most one line of scope or authorization** the description cannot carry ("Runs the capture step only", what running the skill authorizes).
   Never the description restated.
   A skill that only runs the binary says what the command does here.
4. **`**Arguments**`**, a list, before anything loads: `--help`, `--dry-run`, the skill's other flags as `` `token`: effect ``, then one item per case of what remains: a `<placeholder>` item per positional argument, then a **No argument** item: a default such as the current branch, or, where none exists, sub-items split by context (the conversation's open question; nothing open, so ask in one line and wait).
   Read the argument by what it says, not by whether there is one: "let's judge something" names no subject and counts as none.
   A mode item says where the run ends, read top to bottom like early returns: `... and stop` (`--help`, `--dry-run`, forward when it forwards), or `everything below still runs` (`--driven`).
   Every token in `argument-hint` has an item here; `--help` prints this list.
5. **The facts line**, `` !`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" <skill>` ``.
   Then **`**Run**`**, a list: what the facts line printed and what the skill carries below **Exit**, then which step to follow.
   Run point 1 keeps the sentence telling the model to run the line when the host shows it unrun, and a layout test pins it.
6. **The skill's own content.**
7. **`**Exit**`**, a list: where the run ends (stop at an artifact, or stay in the conversation) and, where one follows, a `Next:` skill with its condition.
   It is offered in one line under the report, and a chained `&& /f10:<skill>` runs instead.
   Skills that only run the binary (`modes/binary.md`) have no Run or Exit: the command block, then a numbered procedure whose items name the exit codes they handle, each ending where the command's output does.
8. **The include fences**, last: `<!-- edition: include ... -->` lines.
   They name `conventions/core.md` (and `conventions/voice.md` where cleanup runs), then the modes the Arguments name, then the steps in the order the skill runs them.
   A fence names files only, never the command reference: a run reads `f10 <command> --help` when it needs a flag.
   The build puts each file's text there under a `=== <path> ===` line, and ends each step with a line naming its overlay's section in the project load.
   The installed plugin has no such files, so a path the prose names must be a section the built file carries, which the build checks; otherwise name the step in words.
   A binary-only skill includes only its modes.
   A step a subagent runs goes in a brief under `subagents/`, which includes its own conventions and steps, and the spawning step names the brief by `${CLAUDE_PLUGIN_ROOT}/subagents/<name>.md`.

## Edge cases

- **Routing the subject goes in the step** when a pipeline also runs that step, because in a pipeline there is no skill to route it.
  Those steps are judge, review, resolve, demo and handoff.
  The skill keeps only the flags and the no-argument default.
- **Authorization is granted once, in the skill.**
  The step says the action is outward-facing; `ship/SKILL.md` grants the push and the PR, `resolve/SKILL.md` asks before a `+reply`, and before landing fixes on an open PR unless driven.
- **Logic two skills share goes in a mode** (`modes/forward.md`, `modes/binary.md`), not copied into both.
- **A skill that needs part of another step's work** runs those points of that step and names where it differs (ship runs `steps/catchup.md` as a guard before implement, `pr` and a change judge, failing on a conflict).
- **A skill or step that defers to another step** ("as `steps/X.md` point 2 says") is included with that step in every skill that carries it, or inlines the few lines it needs.
  A rule several steps share goes in `conventions/core.md` when the model judges it, or in a command or the workbook when a program can do it.
  The build (`edition.Check`) fails on a step the built file follows or defers to but does not carry.
  A skill follows a step by a bold step name in its own text, or by `the **X** step` in a step it carries.
  It defers to one by a `steps/X.md` mention followed by `point` or `points`, or after `as `.
  Other forms, such as `steps/X.md` → Section, go unchecked, and so do mentions inside the conventions and modes.

## Ship runs one unit at a time

Ship's `SKILL.md` carries the loop, the conventions and the modes.
It also carries the steps that run before any flow entry: capture and investigate.
Reading the task, judging an old one and debugging a bug are not among them.
The preamble reads the task, and sends one that is not ready to the judge or the debug skill first (`docs/cli.md` → Ready input).
Every step a flow entry runs is an entry file under `skills/ship/entries/`.
`f10 flow next` prints one **unit** at a time: a header, the step's overlays, the entry file's text and the step's workbook procedure.
A unit is one step, not one entry, because one entry's steps together can pass the host's inline output cap.
`review:local` takes two units: review, then resolve.
`pr` takes the catchup guard when it has something to bring in, then pr with its handoff.
A red check on the open PR puts the ci step before the entry.

The binary keeps the place in the run state, as `flow`, `pace` and `unit` keys beside the badge's pipeline and leaf.
It moves the badge itself, and it reads the checks and runs `f10 pr catchup --guard` where an entry needs them.
It never moves on from a ship stopped `failed`, `partial` or `blocked`, and a same-entry `set ship running` (a driven answer) keeps the place inside the entry.
The text is still rendered at build time, from the same release as the skill, so a run never reads a stale or out-of-order copy.

## Mechanics live in the workbook

A step's mechanics are also a procedure in `cli/internal/workbook`: the commands, with their flags and their order.
`f10 workbook <step>` prints it, filled in for the repo (`docs/cli.md` → Workbook).
Each procedure action marks the step sentence it produces by a quote, and a test fails when that sentence changes.
So a step edit that touches a command updates its procedure in the same change.
A new step a skill includes needs a procedure, or the workbook's coverage test fails.

## Where a line belongs

Ask: if a second skill ran this step, would the line still hold?
Yes: the step.
No: the skill. brainstorm's `Next: /f10:capture, once a shape is settled` fails that test (a skill that runs brainstorm, then capture, would drop it), so it goes in the skill.
"It writes only its verdict file" holds for any caller, so it goes in the step.
