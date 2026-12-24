# Step · brainstorm - from an idea to a decision about what to build

Input: an idea, a problem, a proposed solution, or the question of whether to build anything at all.
A task already written is an input too.
Output: a conclusion you and the user reach together, in chat.
Its commands are in the procedure (`f10 workbook step:brainstorm`), which the skill prints or names.

Brainstorm writes nothing but the settled shape, as a comment on the run's task (point 7).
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
   Save it with `f10 task comment <id>`, the statement on stdin:
   - On a transient task, post it at once, because it stays on this machine.
   - On a tracker task, other people read the comment.
     Show its exact text, ask once with `AskUserQuestion` whether to post it, and post it only on a yes.
     After a no, the shape stays in chat.
   - A closed task refuses the comment.
     Never reopen the task, and never force the comment with `--closed`.
     Say the task is closed, and offer `/f10:capture` with the shape as a new task.

   Offer the next skill in one line, and leave the call to the user.
   It is `/f10:plan <id>`, with every id of a bundle.
   For a transient task, offer `/f10:capture <id>` beside it.

**Each turn is a chat reply** of a few short paragraphs, ending as point 7 says.
Use no headings and no option matrix, and do not recap what the user just said.
Write free prose by default.
The exception is a clean fork between two and four concrete options, where `AskUserQuestion` can put them side by side.

Brainstorm has no failure of its own, because it binds no adapter and produces nothing addressable.
Concluding "we are not building this" or "this already exists" is the step succeeding, so report it plainly and stop.
