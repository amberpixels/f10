# How screens behave

Screens: https://claude.ai/artifact/BQv4RY4iLApn4jeaXrjF8c

## Project

- Every page shows one project. A browser tab keeps its own, so two tabs can hold two.
- Switching keeps the page. From a task, a file or what was finished it goes to Home, and from Apps too when the new project has none.
- The old project's rows go at once. An unsent answer asks before it is lost.
- Of other projects, only the number of waiting agents shows.

## Home

- From the top: a line on whose move the tasks are, the two panels, Now, and ShortLists.
- The line counts tasks: "4 need you, 3 are with agents, 1 waits." A question about a task that is not in Now counts too.
- The panels are the oldest question and NextTask. One alone takes the row, and with none there is no row. "2 more questions wait" leads to Notifications.
- A task in a panel is not in the list too.
- A question that is answered anywhere leaves the panel, the row, the line and the bell at once.
- Now has no date: a task stays until it is finished, put off or sent back.
- "Add to Now" opens a SearchField in a Popover. `/` opens it too.
- With nothing on the table, EmptyState says to start a task of Next up or to make a new one.
- Just finished has the newest three since the last proposal.
- Put off asks for a reason and no date. The task then leads the candidates.
- A task nothing happened to for a week says since when. A list that is no longer a few says so once.
- NextTask is the first task on your move. Its tab says "Next: your move" when it is also next in the order, else "Your move".
- View offers the timeline Off, as a Line or in Blocks, and the list By whose move or in Merge order. Off and By whose move come first. The choice is remembered. A project whose layout names the timeline starts with Line. It stands between the panels and the list.
- Size is how big a task is, not how long it takes: no hours, no sums. Bundles are very large.
- "Can go together" means that no task in the step waits for another.

## Now with working days

A project can have working days. Only then does the page name a day.

- The date stands under the title: "Wednesday, 30 December". A day off says so after it: "Not a working day".
- The day is the one the work began in. At 02:00 on Tuesday the page is still Monday's.
- An unfinished task of an earlier day says "Left over since 29 Dec".
- The key reads Next working day in place of Put off. The next working day is never given a date, because a holiday can move it. A date the person named is: "To 4 Jan".
- A task that is back says when it was put off and why. From the day after somebody worked with it there, it is also left over.
- The edit form has the tick Must be done today, and Put off has a day and two times.
- A window warns in its last hour. One of an earlier day says "Missed its time", with its date.
- Just finished is of this day.
- What was put off today is a short list under the tasks.

## What was finished

- A page by date, two weeks at a time, the newest first. It is under Tasks.
- A date opens what landed on it, then the Day saved for it, which takes no change.
- With no working days, only here is a day named.

## Candidates

- Put off comes first, each with its reason and how long ago. Then already started, then not started.
- The rest of the board is in a Fold at the foot of the page, as a TaskList.

## Artifacts

- From the top: a SearchField beside a Segmented with the kinds, DemoCards, what runs or failed, then ArtifactList.
- DemoCards stand only over the whole list, with no search and no kind picked.
- What runs or failed stays through a search. An explain that runs or failed has a row, and a started audit one with its state in a word, what it does now, then Close once it is over.
- Rows come first and their notes a moment later, in a column that is already there.
- "Run an audit" is the page's one action, at the end of its head.
- Each kind has its own words for an empty list, and a search says what nothing matches.

## Settings

- Sections are by what you want to change, never by file. This project first, then you in every project. Other projects are not listed.
- A single control saves at once and offers Undo. A flow, the models and a server have several parts, so each has Save, and nothing uses it before that. What is wrong shows at its step, row or field while it is changed.
- Taking out a flow or a server asks first. It has no Undo, because its comments and its place would not come back.
- A setting at its default says nothing. A changed one has Reset, and one taken from you says "Your default".
- A setting that depends on another stays in sight, disabled, and says on what.
- It asks first before anything that acts with nobody watching, lets a device in, or names f10 in public. The control moves only after the yes.
- Find looks through every section by name and description, and shows matches under their section.
- A change made by hand in the file shows up here. A field you are typing in keeps your words and says that it changed.
- What another device may not change is disabled there: "Only on the computer f10 runs on".
- A setting with no control is never hidden: Advanced counts those set by hand and names them.
- These have no control yet: speeds of your own, flows by area, statuses, limits on speeds, the reviewer on the pull request, priority, kind and new-task labels, title pattern, task folder, flows with no task, checks by path, upkeep paths, extra variables, edition, layering, the project's own look, board and standup groups, who is who.

## Shortcuts

N new task, S start tasks, P project, V view, / search the page, ? all keys.
Cmd+K or Ctrl+K finds a task. Cmd+K works while a field has the focus too. On a Mac, Ctrl+K in a field stays the field's own.
In an explain read by beats, Enter or the right arrow is next and the left arrow is back.
While a panel is open, only Cmd+K and the keys of what it shows work.

## Over the page

- The address of the page stays and says what is open over it. A reload brings both back.
- Back is one step: to what the panel showed before, then to the page alone. Escape, the cross and a press outside close it at once.
- A link to the page that is up closes the panel.
- A typed question to an explain is asked about before it is lost: "Your text is not sent. Closing loses it." Following a link in the panel keeps it.
- A mentioned task shows its steps, its move, its facts, its text and its files. The one key is Copy.

## Finding a task

- The finder searches the tab's project alone, by an id or by words in any order.
- What this machine has read shows as the person types. The tracker is asked by itself only when none of it matches.
- When some matches, the last row offers the tracker by its name: "Search GitHub too".
- A full id never read here is read by itself. When longer ids match too, the first row offers it: "Read ABC-9 from GitHub". So Enter never opens ABC-90 in its place.
- A tracker that fails says so under the rows, and what matched stays.
- A task that is picked opens its page. Typed text on the page under it is asked about first.

## Mentioning a task

- `@` at the start of a word, then a letter or a digit, opens the finder's list at that place in the text. Four words at most are searched for.
- An address such as me@example.com and a path such as @docs/web.md open nothing.
- Enter pressed before this machine has answered waits for the answer. It never sends a half-written mention.
- Only typing opens the list. Leaving the field or moving the cursor closes it.

## States

- **Loading:** the page's frame and title, a Skeleton in the place of what is read.
- **Empty:** EmptyState.
- **A source failed:** Notice on top, the rows as last read.
- **An action was refused:** Notice under its button.
- **Read-only:** no buttons and no edit, and nothing in their place.
- **A past date:** no edit, and a link back to Home.
- **No known move:** a last group, "No move known".

## The bars

- TopBar has what is global and Sidebar the project's pages. Both stay in place on scroll, and so does what sticks in the page, under TopBar.
- Notifications is behind the bell and has no row. Changes has no row either, and its address works.
- Shortcuts have no bar of their own. `?` lists them, each as a button, and so does the person's menu.
- From 1232px Sidebar has names, below that icons alone, and from 600px down TabBar stands in for it. The width a page needs for its wide layout is its own, without Sidebar.

## Addresses and the lit row

- The path says what is shown, the project first: `/widgets/tasks/ABC-12`. The query has only how it is shown.
- The lit row is the section the address is in. A record lights Artifacts, and what was finished lights Tasks. On Notifications the bell is lit.
- A task's page, its files, its demo and a pick light no row, on a phone too. One address looks the same whichever way the person came.
- A task's page has the way back in its place: a link to the page the person came from, named after it. With none known, it leads to Home.
- **A name several projects have:** EmptyState "Which widgets?", with a link per project to the same page there.
- **A name no project has:** EmptyState "No project is called widgets". The switcher at the top has the others, or a Field takes one.
- **A project that could not be asked for:** a Notice with "Try again".

## Phone

- TabBar in place of Sidebar, neither timeline.
- The project, Find a task, New task and the bell are at the top. Start tasks and the person's menu are under More.
- The bars keep clear of the edges an installed app may not draw on.
- Panels take the whole screen, one that is read too. Back closes them.
- Settings opens on its list of sections, and a section has a link back. Controls go under their labels.

## Screens with no mockup

- **Sign-in on the same machine:** the sign-in panel with a command to run, and no field.
- **A file or a demo:** a TaskLink back, then the document, 68 characters a line. A file, an explain and an audit look the same in the panel, where the title is the panel's and there is no link back to a list.
- **New task:** a panel. Where the project gives new tasks to someone, Facts above the keys has one row, Assignee. It holds the name, or "nobody" and why. It has no control, and the form never waits for it.
- **Run an audit:** a panel. An OptionGroup for the window, then what the window holds, then the key. The key stays off while the window is empty or cannot be read, and while no agent can be opened.
- **An explain:** a link back, its Facts, then a Segmented with "Whole" and "By beats". The choice is remembered. By beats, Next adds a beat under the last, and stays at the foot of a phone. A question and its answer stand under their beat. Earlier versions are in a Fold under the Facts, and an earlier one has a Notice that links the newest.
- **Explaining a task:** on its page, a Field "What you want to know" over the key "Explain this". Empty is the whole task.
- **An explain that runs:** a link back, its Facts, then a Notice with Stop. The Notice says "Running since 14:02". One that failed has a Notice with the reason and "Try again".
- **A question to an explain:** a quiet key under the beat, "Ask about this", opens a MessageBox there. While it is answered, the question stands under the beat with "Answering since 14:05" and Stop. One that failed stands there with a Notice and "Ask again".
- **An explain that is still current:** a Notice under the key that was pressed, with "Open it", then "Explain it again".
- **An audit:** a link back, its Facts, the verdict, then the findings as rows that open in place. Every other part is in a Fold. What the page cannot read is shown as text, where it stands.
- **Standup:** StandupPick, then the text beside its preview.
- **Task page, further down:** its servers, what it depends on, and a box to message its agent.
