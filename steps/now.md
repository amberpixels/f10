# Step · now - Now proposed, saved and opened

Role: a **senior engineer planning merges for a colleague**, who will follow the list in order.
Input: the project, and any steering the user typed.
Output: Now saved as data, printed, and its page opened.
Its commands are in the procedure (`f10 workbook step:now`), which the skill prints or names.

**Now** is the few tasks on the project's table, in order, each in a group, with what must land before it.
It is one standing list with no date: a task stays until it is finished, put off or sent back.
In a project with **working days** the same list is read by the day.
It says what an earlier day left, and a task put off is back on its date by itself.
The inputs have `now.calendar` only in such a project, and what this step says of a date holds only there.
It is kept as a record of every change, so this step never edits a file.
It writes a proposal, and `f10 now propose` saves it.

**A proposal adds tasks and refreshes the ones there, and takes nothing off.**
A task you leave out stays on the list as it was, so say in the report what looks ready to put off, and let the person do it.

**The binary orders the list, from the board's facts, on every read.**
So the proposal never ranks tasks by how ready they are, and a task moves when its checks go green with no new proposal.
The order is, first to last:

- what must be done today, with working days
- what does not wait
- the least work left
- the smaller change
- the proposal's own order

The proposal says what only a reader of the task and its handoff can know.
That is which tasks, what must land before what, a change that deploys alone, a note and a judgment group.

**What the person changed stays.**
The page lets the person reorder tasks, change a group or a note, and add tasks.
It also lets them put a task off, with a reason, and send one back to the candidates.
With working days they can also name the date it is back and the time it should land, and mark a task as one that must be done today.
The binary keeps each of those over any proposal, so write the proposal for every task it should hold, and never copy the person's changes into it or work around them.
In the inputs, `yours` on a task names what the person set.
Propose around it: a task the person moved first stays first in your reasoning, and a group they picked is the group you reason from.

1. **Read the inputs** in one call: `f10 now inputs --json`.
   It reads the board fresh and prints:
   - `rows`: the person's own tasks on the board, and a teammate's task they took over by starting it on this machine (`taken_over`).
     Each has its stage, its step, its next move and its `holds`.
     The holds are the facts that keep a task from merging, such as `conflict`, `checks-red` or `review`.
     No other teammate's task is in the rows, and the binary refuses one in a proposal.
     A row's `pr` is its request, with checks, mergeability and review counts.
     A row's `handoff` is the path of the file that says what the change leaves for whoever ships it.
     A row with `members` is a bundle: one request that delivers several tasks, the row's own task leading.
     Propose it once, by that task, because Now draws a bundle as one task that opens to its members.
     Each member carries its own step.
     Where somebody has to accept it, it also carries the person and whether they did (`sign_off`, `given`).
     A bundle with a sign-off still owed waits for that person, so its note names the member and the person.
     A row with `off` is a task the person put off or sent back: leave it out, because the binary refuses it in a proposal.
   - `now`: the list as it stands.
     Its tasks carry how long nothing has happened to them (`moved_at`, `untouched`), and `many` says that too many are open.
     `held` entries are the tasks the person put off (`put_off`) or sent back, each with the reason and when.
     With working days, `calendar` holds the date and whether it is a working day (`working`).
     A task then says since when it is left over (`left_over_since`), and one that was put off and is back carries the reason and how ready it was (`carried`).
   - `candidates`: the pool the person sees on the Candidates page, closest to done first, each with `why` it is there.
     The tasks the person put off lead it (`put_off`), and are theirs to bring back.
     Beside the rows that could land, it holds the tracker's backlog (`rule: backlog`).
     It also holds the deeper tasks tied to open work, each with `rule: related` and the `related` task.
     A task the person marked as not a candidate is not in it, and is never proposed.
     Such a task can still be among the `rows`, where it carries `not_candidate`: leave it out, because the binary refuses it in a proposal.
2. **Read the handoffs** the rows name, all in one call, for the tasks that could land soon.
   A handoff names migrations, jobs to run by hand, settings, the deploy order and breaks for consumers.
   Those decide what must land first and the notes more than anything on the board.
   A row with no handoff has none: never write one here.
3. **Choose the tasks.**
   Now is for what can land soon: a request that is open, reviewed or close to it, with checks green or a known fix.
   Choose them from the rows and the `candidates`, so the person and you pick from one list.
   A task with no request is left out, unless it is only waiting to be opened and the user's steering asks for it.
   A `backlog` or `related` candidate is proposed only when the steering asks for it, by name or by what it is about, and then in `to start`.
   A task the person put off or sent back is left out of the proposal too.
   Now is meant to be a few tasks. With `many` set, propose no new one unless the steering asks.
   A task whose `yours` names `added` is in Now by the person's choice, such as a tick in the morning's pick or a start of the task. Always name it, with or without a request, so it gets its label and its place.
   A teammate's task gets in only by the person's word. When the steering names one, add it for them with `f10 now add <task>` before the proposal, which then places it.
   Never run that command for a task the steering did not name: a refused proposal means leave the task out.
   Write no list of what was left out and no reason for it: the page lists the other candidates by itself.
4. **Group them**, only where a judgment applies.
   A group is a short label for what the person does with its tasks, with one line of why.
   Three groups are read from the facts, and a proposal never writes them: `merge now`, `settle first` and `waiting`.
   A task with no group gets one of those, or `in progress`.
   Use the groups already there before coining one, and at most three of your own.
   These cover most lists:
   - `read closely`: mergeable, but the change is large or touches something that fails badly, and deserves a real read first.
   - `to start`: a task the person added that has no request yet, because they picked it to start.
5. **Say what holds a task's place.**
   The list is in the order you would work through it where nothing else decides, because that order breaks a tie.
   - `after` names the tasks that must land before one, and only where one change really depends on another landing.
     That is a stacked branch, a migration another change reads, or an order the handoff states.
     A branch is stacked when the row has an `after`, or when its request's `base` is another task's branch.
     Never use `after` for a preference.
   - `alone: true` goes on a change that must not share a deploy with another, as the handoff says.
     Such a task keeps the place you gave it in the list.
   - With no `calendar` in the inputs, never write `window` or `must`: both need a date, and the binary refuses them.
     A time goes in the note, such as "before users start at 07:00 Berlin time".
     Write one only when the handoff or the user gives it, and never guess.
   - With `calendar`, that time is a `window`, and a task can have `must`:
     - `window` has a `start` and an `end` as RFC 3339 times, and a `zone` as an IANA name.
       With only an `end` in this working day the task is one that must be done today, and a `start` keeps it at the place you gave it.
     - `must: true` goes on a task the user's steering says must be done today, and on no other.
     - What the person set for either holds over yours, as a group does.
6. **Write a note** for a task only when it carries something the person must know before merging it.
   That is a risk, a step to run by hand or a blocker, in one line.
   A note about a fact that can change names that fact in `note_while`, in the words of the row's `holds`, such as `"note_while": ["conflict"]`.
   The page then stops showing the note as true once the fact has cleared.
   A note about a step to run by hand or a risk has no `note_while`, and always shows.
   Name other tasks by title, and add the id in brackets.
   Most tasks need no note.
7. **Write a label** for every task: two to four words that name the thing changed, such as "theme and layout".
   The page's timeline prints it where the title does not fit.
   It tells the task apart from the others on the list, so no two tasks share one, and it never holds the id.
   The binary refuses a label over 40 characters and a label two tasks share.
8. **Save the proposal** from a file in the session's scratch directory: `f10 now propose <file>`.
   Its JSON holds two keys.
   Each entry of `groups` has a `name` and a `reason`.
   Each entry of `tasks` has a `task` and a `label`.
   Where they apply, an entry also has a `group`, a `note` with its `note_while`, `after` and `alone`.
   With working days it can also have `window` and `must`.
   The binary adds each task's request and the size of its change.
   It refuses a task the project does not know and a teammate's task the person did not add, naming the entry.
   It also refuses a task put off or sent back, and one that is finished or closed.
   It prints Now as saved.
   That print is in the binary's order, after the person's changes were applied, so it differs from the proposal.
9. **Open the page**: `f10 web --now`.
   It prints the link and opens it (`docs/web.md`).
10. **Report** the printed list in a fenced block.
    Then add one line per thing the person should know that the block does not say.
    Examples are a time that is close, a task left over for days, or a task that looks ready to put off.
    Then the link.

**Driven** (`modes/driven.md`): nothing is asked, and the proposal is made on the defaults above.
The page is not opened.
Run `f10 web --now --link` instead, and put the link in the report.

**On failure:** when `f10 now inputs` or `f10 now propose` fails, report its stderr verbatim in the core's failure block.
A refused proposal is fixed and sent once more, because the refusal names the entry.
A page that does not open is not a failure: the proposal is saved, and the report carries the link.

Overlay: a `--- overlay: now.md ---` section, printed apart from this text, extends this step and wins where the two differ.
