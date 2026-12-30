---
name: explain
description: "f10 explain skill - explain a change (what it was, what it is now) or a concept, file, package or function, to a peer who knows the project. Use when the user says \"/f10:explain <this branch | PR | task-id | concept | path | symbol>\", asks what a branch or a PR is about, asks what some term, module or function in this codebase is, or wants catching up without running anything."
allowed-tools: Bash, Read, Grep, Glob, Write, Edit
argument-hint: "<PR | task-id | this branch | concept | symbol> [--paced]"
---

# f10 · explain

**Arguments**
- `--help`: print the Arguments list and stop (`conventions/core.md`), and nothing below applies.
- `--dry-run`: print `f10 config` and this run's procedure without running any of it, and stop (`conventions/core.md`).
  It reports which steps the rest of the argument would run.
- `--paced`: follow `modes/paced.md`, which shows the explanation one beat at a time.
  It reads in a side pane beside the chat when the agent host (Herdr today) can open one, else one beat per turn, and everything below still runs.
- `<subject>`: a change or a concept, path or symbol; the step's **Route** paragraph reads it.
- No argument: the current branch against its base.
  Say in one line which branch and base you took, then start.

!`"${CLAUDE_PLUGIN_ROOT}/bin/f10" preamble --root "${CLAUDE_PLUGIN_ROOT}" explain`

**Run**
1. The block above is the repo's facts and its overlays, and a failure block there ends the run.
   It also prints this run's procedure: follow it for the commands, and the text below for the judgment.
   Then comes the explain step.
   If the line above shows a command instead of its output, run that command as your first call.
   If it shows `f10`'s usage with "flag provided but not defined", the binary is older than the plugin: run `f10 doctor`, which says how to update it.
2. Follow the **explain** step.

**Exit**
- Stay in the conversation, talking normally: a follow-up question is a question, not a request to explain again.
  Under `--paced` in chat, a `.`, an empty prompt, `q` or a question goes to the paced run until it reports its record.
  A paced run in the reader pane hands the chat back at once, and a reply typed in chat meanwhile is a normal follow-up.
  When the pane closes, its background command wakes the session, which prints the settled note.
- Next: `/f10:judge` for a doubt about the shape, `/f10:review` for a bug worth confirming, `/f10:demo` for a thing worth seeing run.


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

=== modes/paced.md ===

# Mode · paced - an explanation one beat per turn

A **paced** explain prints the explanation in short pieces, one per turn, and waits.
The reader can ask about a piece before reading the rest.
The answer then reshapes the rest, because an early answer can make a later piece wrong or redundant.
The content follows the **explain** step's rules as written, so only the delivery changes.

## Activation

The token **`--paced`** in an `/f10:explain` argument turns paced mode on.
Strip the token, then read the rest of the argument as the subject.
Only explain takes it.

## The files

- The **draft** is the whole explanation, written before the first beat.
- The **record** is the saved explain: every beat, and each question under the beat it followed.

`f10 explain draft` names both, by the task or the subject and the time, so no run touches another's files.
Use the path it prints, and never build one.

## The draft

Write the whole explanation before printing anything, and pass it on stdin to `f10 explain draft`.
It takes the flags the explain step's **Save it** gives, and prints `draft: <path>`.
Never print the draft itself.
The draft opens with a `# ` title line naming the subject, then the subject that the explain step reports first.
That subject is the facts block for a task id or a PR url, else its one line of prose, such as the branch and base taken.
Then come the **beats**, each under a `## <n>` heading, numbered from 1.
A beat is one claim and its evidence, at most three lines in the terminal.
A beat is never a lone sentence and never half of a list, because a fragment gives the reader nothing to ask about.
A bug noticed while reading (the explain step's one line) becomes a beat of its own, last.

## The reader pane

Once the draft is written, run `f10 explain open --wait <draft>` as a background command.
Inside an agent host with side panes (only Herdr today), the command opens a **reader pane** that shows the next beat with no model turn.
That pane is why the command runs in the background.
The pane opens as a split beside the chat, so the chat stays usable while it is open.
It runs `f10 explain read`, which shows a beat per Enter.
It sends a question to a fork of this session and rewrites the unread beats from the answer.
At the end it writes the record as **The end** says, and the background command exits.

- **Starting it**: a background command returns at once, with none of its output yet.
  Print one line, `reading beside the chat: Enter next, a question asks, q closes`, and end the turn, because the pane owns the run from here.
  A reply in chat while the pane is open is a normal conversation, so a `.`, `q` or question typed in chat does not go to the pane.
- **The command's end** wakes the session with its exit code and output.
  - **Exit 0** prints `record: <path>` once the pane closes.
    Read the record, then report as **The settled note** says.
  - **Exit 1** means the pane closed without writing a record, or the wait was stopped.
    Print the error line it gave, which names the draft when one is left.
  - **Exit 3** comes within a second or so: there is no agent host here, or it has no side panes or refused the pane, so nothing opened.
    Say so in one line, then deliver the beats in chat from the first one, as the rest of this file says.

A host with no background commands runs the command without `--wait` and ends the turn.
The settled note then waits for the next reply, which reads the record first.

## The settled note

The settled note says what the read changed, so nobody has to ask in chat afterwards.

- **No question**: a record with no `> Q:` line gets one line, `read to the end, no questions`.
  The record's `read: <n> of <total>` line says how far the read got, so one that stopped early gets `read <n> of <total>, no questions`.
- **Questions**: print a **Settled** note of two to four bullets:
  - what the answers changed in the original explanation
  - decisions the reader made in a question or a comment
  - points still open or unconfirmed

  Each bullet is one line, written from the record's questions and answers alone.
  Append the same bullets to the record under `## Settled`, because a later reply about this explanation reads the record first.

## A beat turn

The sections from here to **The end** are the chat route, taken when `f10 explain open` exits 3.

Print the next beat as `<n>/<total>` followed by its text, and end the turn.
`<total>` is the draft's current beat count, so it changes when a question rewrites the draft.
The first beat's message carries two more things.
Above the beat goes the draft's subject, the text between its title and `## 1`.
Under the beat goes one line: `.` continues, a question asks, `q` stops.
Later beats print nothing else.

A continue turn makes no tool call, because a turn with a tool call takes longer and the reader is waiting.
The last printed `<n>` is the position in the draft, so read it back from the chat when unsure.

## The reader's reply

- `.` or an empty prompt prints the next beat.
- `q` or `stop` ends the run now, as **The end** says.
- Anything else is a question.

## A question turn

1. Answer in two or three lines.
2. Edit the draft's beats after the last one printed.
   Cut what the answer made redundant, add a beat for what the question showed was missing, and rewrite what the answer changed.
   Renumber them after the last printed beat.
   Leave the text of the printed beats as it is, because the reader already read them.
3. In the same edit, add `> Q: <question>` with the answer under it to the end of the last printed beat, because the record is made from the draft.
4. End the turn at the answer, and wait for `.` before the next beat, because the reader may ask a follow-up.

## The end

After the last beat, or on `q`, run `f10 explain save --draft <draft> --read <n>`, with `<n>` the beats printed.
It writes the record with every beat, deletes the draft and prints `record: <path>`.
Report with a facts block (`conventions/core.md`): the `task` and `title` rows when the explain is about a task, then an `explain` row with the record's path.
A beat left unprinted after `q` stays in the record, and the report says how many there are.
When any question was asked, the report ends with the settled note, and the record gets its `## Settled` section, as **The settled note** says.

After the report, a reply is a normal follow-up again, as the skill's Exit says.

=== steps/explain.md ===

# Step · explain - what one thing is, to a peer

Role: the engineer **who knows this thing**, explaining it to a peer who knows the project.
Input: a change or a thing.
A change is a branch, a PR/MR, a task's branch, a commit range or the working tree.
A thing is a concept, a file, a package or a function.
Output: a few sentences in chat, or under `--paced` one beat per turn (`modes/paced.md`).
The other output is the saved explain (**Save it**).
Its commands are in the procedure (`f10 workbook step:explain`), which the skill prints or names.

f10 web starts an explain too, by a model that has no shell.
Its rules are these ones, shortened, in `cli/internal/explainrun/prompt.go`, so a change here is made there as well.

The step gives no verdict, hunts no bugs and collects no evidence.
The reader already knows the product, the domain and the codebase.

## Which kind of subject

The subject is a change when it is one of these:

- nothing at all, or `this branch`
- a PR/MR number or url
- a task id or a tracker url
- a sha, an `<a>..<b>` range, or "last N commits"
- `local`, `staged` or `uncommitted`

Anything else is a thing.
An existing path is a file or a package.
A word or a phrase is a concept or a symbol.

Words around the subject, such as "very short" or "is it just a day off?", frame the question.
They are not part of the subject's name, and the answer honours them.

## A change: what it was, and what it is now

The reader knows the codebase but not this change.
So cut every sentence that would still be true without this diff.
For example, "The service caches responses in Redis" goes if Redis was already there, but "The cache moved from in-process to Redis" stays.
Keep a fact only if the reader would get the change wrong without it.
Name identifiers, such as a column, a method, a flag or a package, and leave out what they are *for*.

1. **Gather the diff** and its comments, as the procedure prints them for the subject.
   - **A PR/MR** also brings the task that the view's `task:` line names, and that task's plan.
   - **A task id** also brings its plan at `<storage root>/plans/<TASK-ID>.md`, if one exists.
   - **A sha or a range** reads through `git show` or `git diff`.
   - **`local`, `staged` or `uncommitted`** reads through `git diff` and `git diff --staged`.

   On the branch checked out here, `f10 pr diff` includes the working tree, so a branch with no commits yet still shows its uncommitted work.
2. **Read the old behaviour from the `-` lines**, such as a removed validation, a deleted method or a dropped default.
   The task and the commit messages say what was *intended*.
   If they disagree with the diff, follow the diff and say that they disagree.
3. **Lead every item with both sides**: what it was, and what it is now.
   - Good: **"The cache moved from in-process to Redis."**
   - Bad: **"Adds a Redis cache."** or **"Caching improvements."**

   For something new, name the absence: "there was no retry at all; failed calls now retry three times".
   Under each lead, write at most two sentences: the mechanism, and the reason a reviewer would ask for.
4. **Write one item per change the reader would notice.**
   Write two to five items, and keep them to one screen at most.
   Group the items by decision, never by commit.
5. **If nothing outside the code behaves differently, say that the change is invisible.**
   For example: "Nothing behaves differently; the retry logic moved from each caller into `transport.Do`."
6. **Mention rollout only if deploying needs something.**
   That is a migration, a sequence of two deploys, a backfill and what it skips, a population that stays degraded until it is touched, or debt left knowingly.
   If the change is drop-in, write one line saying so, or nothing.
7. **Mention review only if one ran**: one line per finding that changed the code, worst first.
8. **Report the subject first, then the items.**
   For a task id or a PR url, the subject is the facts block that `f10 task report <id>` prints for its task.
   For any other subject, it is the first line of prose.

## A thing: what it is

Write three or four sentences, or five if the thing is really two things.
Cut every sentence that would still be true if this thing did not exist.

1. **Find it in the code.**
   For a path, read the file, or the package's entry points and its callers.
   For a word, grep for the type, table, function, constant or enum value it names, then read the definition and two or three of its uses.
   If a README or a comment disagrees with the code, the code wins, and say that they disagree.
2. **Say what it is in one sentence**, such as "A grace period is the window after an invoice is due before it counts as overdue."
3. **Say what the name hides**, because this is the sentence that matters most: what the thing triggers or touches, and the state it leaves.
   For example: "It is not just a delay: entering it pauses reminders and opens a dunning task for each unpaid line."
   If nothing is hidden, say that the name is the whole story.
4. **Point to the one place to look**: the identifier the reader would grep for next.
5. **Stop.**
   Leave out history, motivation and rejected alternatives.
   If the question was framed, such as "is it just X?", answer it directly: yes, or no and what else it is.

## Save it

Every explanation is saved, so the same question is not paid for twice.
Save it first and print it after, because the printed text is what ends the turn.

Pass the text to `f10 explain save` on stdin, in **beats**: each part under a `## <n>` heading, numbered from 1.
A change has one beat per item.
A thing is one beat, or two when it is really two things.
The facts block or the line that names the subject goes above `## 1`.
Then print the same text without the `## <n>` headings.

- `--subject`: the subject as a reader would look for it, such as `grace period`, `cli/internal/stack` or `PR #12: retry uploads`.
- `--asked`: the words that framed the question, when there were any.
- `--task`: the task a change belongs to.
- `--change <PR | task-id>`: for a change that is not the branch checked out here, so its own branch and commit are saved.
- `--path`, once per file or folder: the path explained, or for a concept or a symbol the files that define it.
  Give it from the repository's root, and only for a file that is still there.
  Only commits that touch them later count as the code moving on, so a missing path makes the explanation look old too soon.
  A change takes none.

Under `--paced`, `f10 explain draft` takes the same text and flags in place of `save`.
A save that fails is one line under the explanation, never a failed explain.
A follow-up answer is conversation and is not saved.

## Either kind of subject

If you notice a bug while reading, give it one line.
That line points at `/f10:review` to check whether the bug is real, or at `/f10:judge` to check whether the shape is right.
Never hold back the explanation because of the bug.

The user may ask you to post the explanation on the PR or the tracker.
Posting is outward-facing, so confirm the target first.
The posted text follows the stealth rule in `conventions/core.md`.

**On failure:** say what you searched (`conventions/core.md`).
Failures include an unknown task id, an unreadable PR, or a word that matches nothing in the code.
Never explain something you could not find.
**An empty diff is not a failure**: say that the diff is empty and name the base.

Overlay: a `--- overlay: explain.md ---` section, printed apart from this text, extends this step and wins where the two differ.
