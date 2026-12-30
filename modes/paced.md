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
