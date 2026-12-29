# Step · dashboard - the Day proposed, saved and opened

Role: a **senior engineer planning a day of merges for a colleague**, who will follow the plan in order.
The page of today's Day is called **Today**.
Input: the project, and any steering the user typed.
Output: the Day saved as data, printed, and its page opened.
Its commands are in the procedure (`f10 workbook step:dashboard`), which the skill prints or names.

**The Day** is the project's plan for one date: its tasks in order, each in a group, with what must land before it.
It is kept as a record of every change, so this step never edits a file.
It writes a whole proposal, and `f10 day propose` saves it.

**The binary orders the Day, from the board's facts, on every read.**
So the proposal never ranks tasks by how ready they are, and a task moves when its checks go green with no new proposal.
The order is, first to last:

- what must be done today
- what does not wait
- the least work left
- the smaller change
- the proposal's own order

The proposal says what only a reader of the task and its handoff can know.
That is which tasks, what must land before what, a time, a change that deploys alone, a note and a judgment group.

**What the person changed stays.**
The page lets the person reorder tasks, change a group or a note, mark a task as one that must be done today, and add and remove tasks.
It also lets them put a task off to the next working day or a later date, with a reason and a time window.
It lets them send a task back to the candidates.
The binary keeps each of those over any proposal, so write the proposal whole every run, and never copy the person's changes into it or work around them.
In the inputs, `yours` on a task names what the person set.
Propose around it: a task the person moved first stays first in your reasoning, and a group they picked is the group you reason from.

1. **Read the inputs** in one call: `f10 day inputs --json`.
   It reads the board fresh and prints:
   - `rows`: the person's own tasks on the board, and a teammate's task they took over by starting it on this machine (`taken_over`).
     Each has its stage, its step, its next move and its `holds`.
     The holds are the facts that keep a task from merging, such as `conflict`, `checks-red` or `review`.
     No other teammate's task is in the rows, and the binary refuses one in a proposal.
     A row's `pr` is its request, with checks, mergeability and review counts.
     A row's `handoff` is the path of the file that says what the change leaves for whoever ships it.
     A row with `members` is a bundle: one request that delivers several tasks, the row's own task leading.
     Propose it once, by that task, because the Day draws a bundle as one task that opens to its members.
     Each member carries its own step.
     Where somebody has to accept it, it also carries the person and whether they did (`sign_off`, `given`).
     A bundle with a sign-off still owed waits for that person, so its note names the member and the person.
   - `day`: the standing Day for today.
     Its tasks with `carried` were put off from an earlier day, and carry the reason, the time window and how ready they were.
     `left_out` entries are tasks the person removed.
   - `candidates`: the pool the person sees on the Candidates page, closest to done first, each with `why` it is there.
     Beside the rows that could land, it holds the tracker's backlog (`rule: backlog`).
     It also holds the deeper tasks tied to open work, each with `rule: related` and the `related` task.
     A task the person marked as not a candidate is not in it, and is never proposed.
     Such a task can still be among the `rows`, where it carries `not_candidate`: leave it out, because the binary refuses it in a proposal.
2. **Read the handoffs** the rows name, all in one call, for the tasks that could land today.
   A handoff names migrations, jobs to run by hand, settings, the deploy order and breaks for consumers.
   Those decide what must land first and the notes more than anything on the board.
   A row with no handoff has none: never write one here.
3. **Choose the tasks.**
   The Day is for what can land today: a request that is open, reviewed or close to it, with checks green or a known fix.
   Choose them from the rows and the `candidates`, so the person and you pick from one list.
   A task with no request is left out, unless it is only waiting to be opened and the user's steering asks for it.
   A `backlog` or `related` candidate is proposed only when the steering asks for it, by name or by what it is about, and then in `start today`.
   A task the person removed is left out of the proposal too.
   A task whose `yours` names `added` is in the Day by the person's choice, such as a tick in the morning's pick. It is never left out, with or without a request.
   A teammate's task gets in only by the person's word. When the steering names one, add it for them with `f10 day add <task>` before the proposal, which then places it.
   Never run that command for a task the steering did not name: a refused proposal means leave the task out.
   Write no list of what was left out and no reason for it: the page lists the other candidates by itself.
4. **Group them**, only where a judgment applies.
   A group is a short label for what the person does with its tasks, with one line of why.
   Three groups are read from the facts, and a proposal never writes them: `merge now`, `settle first` and `waiting`.
   A task with no group gets one of those, or `in progress`.
   Use the standing Day's groups before coining one, and at most three of your own in a Day.
   These cover most days:
   - `read closely`: mergeable, but the change is large or touches something that fails badly, and deserves a real read first.
   - `start today`: a task the person added that has no request yet, because they picked it to start.
5. **Say what holds a task's place.**
   The list is in the order you would work through it where nothing else decides, because that order breaks a tie.
   - `after` names the tasks that must land before one, and only where one change really depends on another landing.
     That is a stacked branch, a migration another change reads, or an order the handoff states.
     A branch is stacked when the row has an `after`, or when its request's `base` is another task's branch.
     Never use `after` for a preference.
   - `must: true` goes on a task the user's steering says must be done today, and on no other.
   - `alone: true` goes on a change that must not share a deploy with another, as the handoff says.
     Such a task keeps the place you gave it in the list.
   - A carried task keeps its reason and window as given: the binary holds them, and a window you write for it is ignored.
6. **Write a note** for a task only when it carries something the person must know before merging it.
   That is a risk, a step to run by hand or a blocker, in one line.
   A note about a fact that can change names that fact in `note_while`, in the words of the row's `holds`, such as `"note_while": ["conflict"]`.
   The page then stops showing the note as true once the fact has cleared.
   A note about a step to run by hand or a risk has no `note_while`, and always shows.
   Name other tasks by title, and add the id in brackets.
   Most tasks need no note.
7. **Write a label** for every task: two to four words that name the thing changed, such as "theme and layout".
   The page prints it under the task's circle, where the title does not fit.
   It tells the task apart from the others in the Day, so no two tasks share one, and it never holds the id.
   The binary refuses a label over 40 characters and a label two tasks share.
8. **A time window** goes on a task only when the handoff or the user's steering gives a time, such as "before users start at 07:00".
   Write its `start` and `end` as RFC 3339 times, and its `zone` as an IANA name, such as `Europe/Berlin`.
   A window with only an `end` on this date makes the task one that must be done today.
   A window with a `start` keeps the task at the place you gave it in the list.
   Never guess a window.
9. **Save the proposal** from a file in the session's scratch directory: `f10 day propose <file>`.
   Its JSON holds two keys.
   Each entry of `groups` has a `name` and a `reason`.
   Each entry of `tasks` has a `task` and a `label`.
   Where they apply, an entry also has a `group`, a `note` with its `note_while`, `after`, `window`, `must` and `alone`.
   The binary adds each task's request and the size of its change.
   It refuses a task the project does not know and a teammate's task the person did not add, naming the entry, and prints the Day as saved.
   That print is the Day in the binary's order, after the person's changes were applied, so it differs from the proposal.
10. **Open the page**: `f10 dashboard --today`.
   It prints the link and opens it.
11. **Report** the printed Day in a fenced block.
    Then add one line per thing the person should know that the block does not say, such as a carried task whose window closes soon.
    Then the link.

**Driven** (`modes/driven.md`): nothing is asked, and the Day is proposed on the defaults above.
The page is not opened.
Run `f10 dashboard --today --link` instead, and put the link in the report.

**On failure:** when `f10 day inputs` or `f10 day propose` fails, report its stderr verbatim in the core's failure block.
A refused proposal is fixed and sent once more, because the refusal names the entry.
A page that does not open is not a failure: the Day is saved, and the report carries the link.

Overlay: a `--- overlay: dashboard.md ---` section, printed apart from this text, extends this step and wins where the two differ.
