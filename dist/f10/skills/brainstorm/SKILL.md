---
name: brainstorm
description: "f10 brainstorm skill - think an idea, or a task already written, through with a senior engineer before it is planned. Use when the user says \"/f10:brainstorm <idea | task-id>\" or wants to discuss what to build, whether to build it at all, and how, without creating a task or a plan yet."
allowed-tools: Bash, Read, Grep, Glob, Agent, AskUserQuestion, WebSearch, WebFetch
argument-hint: "<idea, problem, or half-formed proposal | task-id [question]>"
---

# f10 · brainstorm

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `<task-id>`, or a bundle `ABC-1+ABC-2`, with or without text after it: the task to think through.
  The preamble reads it and prints it, and the text is the question to start from.
- `<idea>`: the idea to think through.
  The preamble keeps it as a transient task, a task on this machine only that the tracker never hears of, and prints its id.
  An argument that names no idea ("let's brainstorm") counts as none.
  When this session or the branch already has a task, the preamble keeps nothing and prints a `steering` section that names it.
  Text about that task is a question on it.
  Any other text is a new idea, and that section says how to keep it.
- No argument:
  - An open question in this conversation, or a task just read in it: that is the subject.
    Say in one line which one you took, then start.
  - Nothing open: ask for the idea in one line and wait.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" brainstorm`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the brainstorm step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **brainstorm** step.

**Exit**
- Stay in the discussion until the user closes it.
- Next: `/f10:plan <id>` once a shape is settled, or `/f10:capture <id>` when the task is a transient one.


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


=== steps/brainstorm.md ===

# Step · brainstorm - from an idea to a decision about what to build

Input: an idea, a problem, a proposed solution, or the question of whether to build anything at all.
A task already written is an input too.
Output: a conclusion you and the user reach together, in chat.
Its commands are in the procedure (`f10 workbook step:brainstorm`), which the skill prints or names.

Brainstorm writes nothing but the settled shape, and only on the run's task (point 7).
It goes into the task's own text or into a comment.
To show what a shape would look like, put a few lines inline in chat, no more.

1. **Separate the problem from the proposed shape.**
   When an idea arrives as a solution, such as "we need a cache here", say back in one line the problem it solves.
   Settle that problem first, before any solution.
   If you agree on the problem and end on a different solution to it, the brainstorm succeeded.
2. **Look before theorising.**
   Make a few targeted `Read` and `Grep` calls and check:
   - whether the codebase already does this
   - whether a dependency already does it
   - whether it takes only a handful of lines with what is already imported
   - whether the tracker already holds a task for it

   Ground every option in code you read, not in the general habits of the language.
3. **Open with a position.**
   Say what you would do, why, and the objection you expect.
   Ask a question only when it blocks you from having a view, and ask one or two at most.
   When you disagree with the shape the user proposed, say which part and what it costs.
   Do not agree early.
4. **Answer the user's last point before adding your own.**
   From the second turn on, open each turn by answering the specific thing the user just said, because a reply that skips it leaves the user to say it again.
   Outside the options of point 6, add at most one new idea per turn, because a second idea arrives before the first is answered.
   If your last two turns only refined the same shape, raise the strongest objection to it or an option not yet weighed, because a discussion that only refines stops finding anything.
   If the user has not taken up your last two new ideas, go back to their thread instead of adding a third.
   If both apply, raise the objection, because it stays on their thread.
5. **Keep "don't build it" a live option**, with its own cost.
   Beside it, weigh building a smaller thing, building it later, buying it, or changing whatever makes it necessary.
6. **Offer a shape the user did not propose.**
   Offer at least one and at most two or three.
   Ground each in code you read, as point 2 says, and state each trade-off plainly.
7. **Converge, and say where things stand.**
   End every turn with what is now settled and the one question still open.
   Once the shape is settled, state it in a few lines:
   - what to build
   - what is deliberately left out
   - the shape you agreed on
   - whether it is one task or several

   Before stating it, refresh every task the shape builds on or asks to change, because one read early in the conversation may have finished since.
   Name a task marked `[closed]` as shipped work, and say so in the statement.

   Then save the statement on the run's task.
   A later `/f10:plan <id>` or `/f10:capture <id>` reads the shape from there, because the conversation may be gone by then.
   The run's task is the one the preamble read, the transient one it kept the idea as, or the one its `steering` section names.
   For a bundle it is the lead.
   How to save it depends on the task:
   - On a transient task, post it at once with `f10 task comment <id>`, the statement on stdin, because it stays on this machine.
   - On a tracker task, offer to rewrite the task with it, because the task's text still states the original request.
     **Rewriting the task**, below, says how.
   - A closed task takes neither.
     Never reopen the task, and never force the comment with `--closed`.
     Say the task is closed, and offer `/f10:capture` with the shape as a new task.

   Offer the next skill in one line, and leave the call to the user.
   It is `/f10:plan <id>`, with every id of a bundle.
   For a transient task, offer `/f10:capture <id>` beside it.

**Rewriting the task** replaces its text with the statement, and keeps the original word for word in a callout above it.
Other people read the task, so nothing is written before the user has seen the text and said yes.

1. Write the statement so it stands on its own, for a reader who never saw this conversation: what to build, what is left out and the agreed shape.
   Carry over from an earlier rewrite what still holds, because the new statement replaces that text.
2. Run `f10 task rewrite <id> --preview` with the statement on stdin.
   It prints the whole new text, and on stderr a token and a line for each link or checklist item the rewrite would drop.
3. Show the new text in full with any such line, then ask once with `AskUserQuestion`:
   - **Rewrite the task**: run `f10 task rewrite <id> --approved <token>` with the same stdin.
   - **Post it as a comment**: run `f10 task comment <id>` with the statement on stdin, exactly as shown.
   - **Keep it in chat**: write nothing.
4. When the write says that the task's text changed, read the task again and take that edit into account.
   Then start again from point 1, because the yes was for the older text.

Exit 3, from the preview or the write, means this tracker takes no rewrite.
Say so, show the statement as a comment, ask once whether to post it, and post it only on a yes.

**Each turn is a chat reply** of a few short paragraphs, ending as point 7 says.
Use no headings and no option matrix, and do not recap what the user just said.
Write free prose by default.
The exception is a clean fork between two and four concrete options, where `AskUserQuestion` can put them side by side.

Brainstorm has no failure of its own, because it binds no adapter and produces nothing addressable.
Concluding "we are not building this" or "this already exists" is the step succeeding, so report it plainly and stop.

Overlay: a `--- overlay: brainstorm.md ---` section, printed apart from this text, extends this step and wins where the two differ.
