# Step · dashboard - the Day proposed, saved and opened

Role: a **senior engineer planning a day of merges for a colleague**, who will follow the plan in order.
Input: the project, and any steering the user typed.
Output: the Day saved as data, printed, and its page opened.
Its commands are in the procedure (`f10 workbook step:dashboard`), which the skill prints or names.

**The Day** is the project's plan for one date: its tasks in order, each in a group, with what must land before it.
It is kept as a record of every change, so this step never edits a file.
It writes a whole proposal, and `f10 day propose` saves it.

**What the person changed stays.**
The page lets the person reorder tasks, change a group or a note, and add and remove tasks.
It also lets them put a task off to the next working day with a reason and a time window.
The binary keeps each of those over any proposal, so write the proposal whole every run, and never copy the person's changes into it or work around them.
In the inputs, `yours` on a task names what the person set.
Propose around it: a task the person moved first stays first in your reasoning, and a group they picked is the group you reason from.

1. **Read the inputs** in one call: `f10 day inputs --json`.
   It reads the board fresh and prints:
   - `rows`: every task on the board, with its stage, whose it is, its next move and what blocks it.
     A row's `pr` is its request, with checks, mergeability and review counts.
     A row's `handoff` is the path of the file that says what the change leaves for whoever ships it.
   - `day`: the standing Day for today.
     Its tasks with `carried` were put off from an earlier day, and carry the reason, the time window and how ready they were.
     `left_out` entries with `yours` are tasks the person removed.
2. **Read the handoffs** the rows name, all in one call, for the tasks that could land today.
   A handoff names migrations, jobs to run by hand, settings, the deploy order and breaks for consumers.
   Those decide the order and the notes more than anything on the board.
   A row with no handoff has none: never write one here.
3. **Choose the tasks.**
   The Day is for what can land today: a request that is open, reviewed or close to it, with checks green or a known fix.
   Each task of the board that is left out gets one line of reason in `left_out`, by its id.
   The reason says what it waits on, such as "checks red on the migration test" or "no review yet", never "not ready".
   A task with no request is left out, unless it is only waiting to be opened and the user's steering asks for it.
   A task the person removed is left out of the proposal too.
   A task whose `yours` names `added` is in the Day by the person's choice, such as a tick in the morning's pick. It is never left out, with or without a request.
4. **Group them.**
   A group is a short label for what the person does with its tasks, with one line of why.
   Use the standing Day's groups before coining one, and at most five in a Day.
   These cover most days:
   - `merge now`: reviewed, green, nothing to wait for.
   - `read closely`: mergeable, but the change is large or touches something that fails badly, and deserves a real read first.
   - `deploy alone`: must not share a deploy with another change, as the handoff says.
   - `waiting`: in the Day because it should land today, and something named still holds it.
   - `start today`: a task the person added that has no request yet, because they picked it to start.
5. **Order them**, in the order the person should work through them.
   - A carried task comes first, unless its time window says later.
     Keep its reason and window as given: the binary holds them, and a window you write for it is ignored.
   - `after` names the tasks that must land before one, and only where one change really depends on another landing.
     That is a stacked branch, a migration another change reads, or an order the handoff states.
     A branch is stacked when the row has an `after`, or when its request's `base` is another task's branch.
     Never use `after` for a preference.
   - Among the rest, small and safe first, so a problem with a risky change does not hold everything behind it.
6. **Write a note** for a task only when it carries something the person must know before merging it.
   That is a risk, a step to run by hand or a blocker, in one line.
   Name other tasks by title, and add the id in brackets.
   Most tasks need no note.
7. **Write a label** for every task: two to four words that name the thing changed, such as "theme and layout".
   The page prints it under the task's circle, where the title does not fit.
   It tells the task apart from the others in the Day, so no two tasks share one, and it never holds the id.
   The binary refuses a label over 40 characters and a label two tasks share.
8. **A time window** goes on a task only when the handoff or the user's steering gives a time, such as "before users start at 07:00".
   Write its `start` and `end` as RFC 3339 times, and its `zone` as an IANA name, such as `Europe/Berlin`.
   Never guess a window.
9. **Save the proposal** from a file in the session's scratch directory: `f10 day propose <file>`.
   Its JSON holds three keys.
   Each entry of `groups` has a `name` and a `reason`.
   `tasks` is in order, and each entry has a `task`, a `group` and a `label`.
   Where they apply, an entry also has a `note`, `after` and `window`.
   Each entry of `left_out` has a `task` and a `reason`.
   The binary adds each task's request and the size of its change.
   It refuses a task the project does not know, naming the entry, and prints the Day as saved.
   That print is the Day after the person's changes were applied, so it can differ from the proposal.
10. **Open the page**: `f10 dashboard --day`.
   It prints the link and opens it.
11. **Report** the printed Day in a fenced block.
    Then add one line per thing the person should know that the block does not say, such as a carried task whose window closes soon.
    Then the link.

**Driven** (`modes/driven.md`): nothing is asked, and the Day is proposed on the defaults above.
The page is not opened.
Run `f10 dashboard --day --link` instead, and put the link in the report.

**On failure:** when `f10 day inputs` or `f10 day propose` fails, report its stderr verbatim in the core's failure block.
A refused proposal is fixed and sent once more, because the refusal names the entry.
A page that does not open is not a failure: the Day is saved, and the report carries the link.

Overlay: a `--- overlay: dashboard.md ---` section, printed apart from this text, extends this step and wins where the two differ.
