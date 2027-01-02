# f10 web

f10 web is f10's page in the browser: the tasks on the project's table, its agents and the questions they ask.
The daemon serves it, so it shows and does what the `f10` commands do.

There are two ways in:

- On this machine, `f10 web` opens it signed in ([Opening it](#opening-it)).
- On your other devices, `f10 remote on` serves it to your tailnet ([On another device](#on-another-device)).

## Opening it

`f10 web` opens the browser at the project's Tasks page, signed in as this machine's user.
It needs no Tailscale and no device token.

- **The listener.** The daemon serves the page on `127.0.0.1`, port 7411 by default, or `local_port` in `remote/config.json`.
  It binds on the first `f10 web` and stays up until the daemon stops, whether `f10 remote` is on or off. So a machine that never runs the command has no such listener.
  When the port is taken, the daemon binds a free one, and the command prints the address it got.
  When no port can be bound, the daemon keeps running and the command prints the reason and exits 1.
  The listener answers only a request named for `127.0.0.1` or `localhost` on its own port, so a page on another site that points a name at this machine reads nothing.
- **The link.** The command prints `http://127.0.0.1:<port>/<project>/tasks#code=<code>` and opens it. `--link` prints it and opens nothing.
  In a worktree the link names the project all the same, and outside a project it opens the page's own landing.
  The code works once and for a minute. The page removes it from the address, exchanges it for the listener's token and keeps that token as it keeps a device token.
  So what a process list, a terminal's scrollback or the browser's history holds is a spent code, never the token.
- **The session.** The token carries every scope, because its holder is the machine's user, and it lives only in the daemon's memory.
  A daemon restart ends it, which every f10 update causes. The page then says to run `f10 web`, which signs the same tab's address in again.
  A device token from `f10 remote token add` works on this listener too, with its own scopes.

## On another device

The tailnet listener serves f10 web at `https://<machine>.<tailnet>.ts.net:7410/`, which `f10 remote on` and `f10 daemon status` print ([the CLI reference](cli.md#remote)).
Its files load without a token, because they hold no data. Every API call still carries one.
You sign in once with a device token, and the browser keeps it. A refused token signs the page out, and the sign-in page says so. When the daemon does not answer, the page says that instead and offers "Try again".
Once the certificate is in place, the `http://` address redirects to the `https://` one. The browser keeps the token per address, so you sign in once more there.

A screen or button that the token's scopes do not allow is hidden.
Live updates come from `WatchEvents`.
Once you allow notifications (**Notify me**), a new ask shows a notification while the page or the installed app runs. Nothing is pushed to a closed app.
Over HTTPS, add the page to the home screen to install it.
The app's source is `ts/web`. `just web::build` builds it into `cli/internal/webui/dist/app`, which the binary embeds.
The build is not committed. Every recipe that tests or installs the binary makes it first when its source changed.
The build reads `ts/web`, `ts/gen`, the packages and `docs/design-system`.
A binary built without it, as a plain `go build` in a fresh clone is, serves one page that says so and names `just install`.
Its design has pages of its own at `/design` ([The stylebook](#the-stylebook)).

## Moving around

The link opens at Tasks, and `/` opens Home.

**The sidebar** has the project's pages: Home and Tasks, then Artifacts, Agents and Apps, with Settings at the foot. Tasks, Agents and Apps show a number. Apps is there only for a project that declares services. In a window under 1232px the sidebar has icons alone, each with its name as a hint.

**The top bar** has what is global:

- the project's name, which opens the switcher
- **Find a task** and **New task**
- the bell, with the number of open questions, which leads to Notifications
- the person's menu, which says whether the page is live and when the host and the tracker were last read. It also has notifications, all shortcuts and Sign out

The bar says "Not live" while the page does not change by itself. The bar and the sidebar stay in place as the page scrolls.
On a phone the sidebar is a bar at the foot with Home, Tasks, Artifacts and More. More has the other pages, Start tasks and what the person's menu has.

**The shortcuts** work while you are not typing, and `Cmd+K` while you type too:

| Key | What it does |
|---|---|
| `N` | New task |
| `S` | Start tasks |
| `P` | switch the project |
| `Cmd+K` (`Ctrl+K`) | Find a task |
| `/` | search the page |
| `?` | list every key, the page's own included, each a button too |

A page or a key the token cannot use is not shown.

`Cmd+K` and Find a task open **the finder** over any page.
It finds a task of the tab's project by its id or by words of its title, in any order. The arrows choose, Enter opens the task's page, and Escape closes the finder.

- With nothing typed it lists the tasks opened last, which this browser keeps until you sign out. The task that is up is left out, so `Cmd+K` and Enter go to the one before it.
- The tasks this machine has read show as you type. The one with that id is first. Ids that start with the text are next, then the rest. In each group the ones read last come first.
- The tracker is asked by itself only when none of those match and you pause. When some do, the last row offers it, such as "Search GitHub too". Its search finds open tasks only.
- A full id this machine has never read is read from the tracker by itself. `FT-12`, `#12`, `12` and the task's address all count, and an id with another prefix is only words. When longer ids match too, the first row offers the read, so Enter on `FT-99` never opens FT-990.
- A tracker that fails says so in the list, and what matched stays.

On a Mac, `Ctrl+K` in a text field still deletes to the end of the line.
After a click inside a demo report the keys may stay with the report, because its frame runs no script. Find a task at the top opens the finder there.

**Mentioning a task.** Type `@` and some letters, such as `@side pan`, and the finder's list opens at that place in the text.
It works in the text of New task, a message to an agent, an answer to a question, a question about an explain, and a task's note on Now.

- The arrows choose, Enter or Tab puts the task in, and Escape closes the list and keeps the text. One undo takes the task out again.
- When no task matches, Enter sends or breaks the line as always. The arrows reach the row that asks the tracker. When the letters after `@` are a full id this machine has never read, the list offers to read it. Enter then reads it instead of sending.
- The text gets the task's id. In New task it gets a link with the id and the title, because people read that text in the tracker. A task kept on this machine only is not offered there.
- An `@` starts a mention only at the start of a word, and the search takes four words at most. So `me@example.com` opens nothing. A path such as `@docs/web.md` opens nothing either, and in New task neither does code between fences.
- An `@name` you leave in the text stays as typed. In New task GitHub then notifies the person of that name.

A task's id in a note is a link, and opens over the page ([The pages](#the-pages)). A project's own page of Now gets the note as plain text.

The board, at the foot of Tasks, lists the project's tasks from the saved board and refreshes it, your own first. Its search covers titles, ids, stages and people.
The search also lists tasks this machine has read that the board no longer holds, such as one finished months ago.
Each task opens its page ([The pages](#the-pages)).
Home has Now, the tasks on the project's table ([the CLI reference](cli.md#now)), and `f10 web --now` opens the page there.

- **One project.** Every page is about one project, which the browser tab holds, so two tabs can hold two. [The address](#addresses) names it, and a new tab starts on the project last opened.
  The switcher lists the projects the daemon knows, each a link with the number of its agents waiting for an answer. It keeps the page. From a record it goes to that record's list. From a task, a file or what was finished it goes to Home, and from Apps too when the new project has none.
  A move that would lose text not yet sent asks first. That holds for the switcher, links, shortcuts, notifications and the browser's Back.
  A session that cannot list projects types the project's name, its id or its checkout's path there.
  An ask or an agent belongs to the project whose main checkout its own is, or is a worktree of. One of no listed project shows in every tab, so nobody waits unseen.
  A tab `f10 web` opened notifies of its own project's asks, and any other session of every project's.
  The page of every project's Day, with `--all` and `--group`, is gone. Its API call, `ListDays`, stays in the API and answers `unimplemented`.

## Addresses

An address names the project first, then the page:

| Page | Address |
|---|---|
| Home | `/widgets/home` |
| Tasks | `/widgets/tasks` |
| What was finished, by date | `/widgets/tasks/finished`, `/widgets/tasks/finished/2026-12-29` |
| Agents, Apps, Settings, Notifications, Changes | `/widgets/agents` and so on |
| A task, its demo | `/widgets/tasks/ABC-12`, `/widgets/tasks/ABC-12/demo` |
| A task's file | `/widgets/tasks/ABC-12/files/<kind>/<name>` |
| Every file, or one kind | `/widgets/artifacts`, and `/demos`, `/plans`, `/reviews`, `/explains`, `/audits` or `/other` after it |
| One explain, one audit | `/widgets/artifacts/explains/<name>`, `/widgets/artifacts/audits/<name>` |
| An explain that still runs | `/widgets/artifacts/explains/run/<id>` |
| A standup's pick | `/pick/<id>`, with no project, because a pick covers several |

The path says what is shown. The query has only how it is shown, such as a search, a filter or the chosen agent.
No address holds a folder of this machine.

**The lit row is the address's section.** A record lights Artifacts, and what was finished lights Tasks. A task's page, its files, its demo and a pick light none, because they are reached from many pages. Notifications and Changes have no row. On Notifications the bell is lit.

**A project's name** comes from the daemon (`ListProjects`, `ResolveProject`). It is in lower case. Every character but letters, digits, `_` and `-` becomes a `-`. The name is the first of these that no other project on this machine goes by:

1. The repository's name, or the main checkout's folder with no remote.
2. That with the owner in front: `acme-widgets`. With no remote, the parent folder is the owner, unless it is the home folder.
3. That with six characters made from the checkout's path, which tells two clones of one repository apart.

A name f10 web uses itself, such as `design` or `home`, is never a project's, which then goes by the next one. A repository that is the home folder itself gets `home` with the six characters.
A project that was called `home`, `apps`, `artifacts` or `notifications` before those were pages is still found at a longer address, such as `/apps/now`. The word alone, `/apps`, is the page.
The top bar and the switcher show a repository's own name, and this one where two projects would look the same.
A name can change: once a second `widgets` is known, both get their owner in front. An open tab follows. The longer forms always work, and a saved link with the bare name opens a page that asks which project is meant.
The daemon keeps the main checkouts it named in `projects.json` beside its socket, so an address also works for a project it does not watch. One whose folder is gone is dropped.

**What is open over a page** is in its address as `over`: `/widgets/tasks?over=tasks/ABC-12` is Tasks with ABC-12 over it. The value is the address of the thing itself without the project's name, or whole, with its slash in front, where it is of another project. A reload brings both back.

**Old addresses** lead to the new ones in place, so Back does not return to them. What their query says is kept. There are two kinds:

- The ones with no project's name in the path, such as `/task?p=<path>&t=ABC-12`, `/board` and `/day`. Their `p` says which project, by its id or by a path, a worktree's too.
- The names the pages had before the sidebar. They are `/widgets/now`, `/widgets/candidates`, `/widgets/inbox`, `/widgets/servers` and `/widgets/records`.

A token without the `read` scope gets no names. Its addresses name no project, as `/notifications`, and the tab remembers which one was typed.

## The pages

The addresses below leave out the project's name.


- **Home** (`/home`): what the work needs now, from the top:
  - **A line** on whose move the tasks are, such as "4 need you, 3 are with agents, 1 waits." A question about a task that is not in Now counts as one that needs you.
  - **Two panels:** the oldest open question, answered in place, and the next task on your move with its one action. One alone takes the row, and with none there is no row. Below the question, "2 more questions wait" leads to Notifications. The task of a panel is not in the list too. One that asks is edited from its panel.
    A question that is answered here, in Notifications or in a terminal leaves every place at once. Text typed for one that was answered elsewhere is kept in a notice.
  - **Now**, the tasks on the table ([cli.md](cli.md#now)). The merge-order timeline is off until you turn it on under **View**, or the project's [layout](#layout) names it.
  - **Next up**: up to three tasks you can start now. Left out are those already started, put off or sent back, and those that wait for an unfinished task. **Start** starts the task, which joins Now once its agent opens.
  - **Running apps**: every app that is up, with its address. An app is a service of `project.md`, or a server somebody started in the project by hand.
  - **Just finished**: the newest three since the last proposal, or of today in a project with working days.

  The last three each link to their page, and one with nothing in it is not drawn. All of it is read from what f10 web holds already, so the page asks the host no more than the list alone did.
- **Tasks** (`/tasks`): the candidates, which are the tasks that could join Now, read from saved data (`GetCandidates`). The ones you put off come first, each with its reason and when. Those already started are next, and their rows say how far each is and whose move it is. A row says why it is there only where that adds something, such as "Follow-up of" another task.
  **Add** puts a task into Now, and its row stays in place as "In Now". The row's menu marks it as not a candidate. With several rows ticked, a bar at the foot adds or marks all of them, one call after another. It counts only the ticked rows on the screen, and names each task that was refused.
  A search filters the pool as you type, by words in any order. **Search the tracker too** asks the tracker for a task this machine has never seen (`FindTasks` with `tracker`), and reads a full id by itself. The filters are All, Has a PR, High priority and Follow-ups. Has a PR means an open one, and High priority includes urgent. Follow-ups leaves out a follow-up that its backlog status already brings in, because the pool gives each task one reason. A filter also shows the tasks past the pool's limit. The tasks marked as not candidates sit in a fold, each with "Bring back".
  "Everything on the board" at its end is your own tasks, then everyone else's folded past the first dozen, then the finished ones. The first two lists are grouped by whose move it is. It reads the board only once opened.
- **A task** (`/tasks/<id>`): whose move it is first, then everything else that hangs on the task.
  The link at the top leads back to the page the person came from, such as "Back to Tasks", with its search kept. A reload keeps it too. A task opened directly leads back to Home, or to the first page the token can use.
  The top has its id, its title, and links to its tracker, its request and its servers that are up. Below them is how far it is, with a date only under a step the tracker dates.
  The panel under it says what the move is and why. When the move is yours it has a yellow tab and one yellow key. A move of an agent or a teammate has neither, and what you may still do stays as plain keys. An open question of the task's agent is answered there, as in Notifications (`AnswerAsk`). While one is open, the page sends the agent nothing else, because it would take that as the answer. The page asks for an answer only while the inbox holds the question. From the answer until the agent goes on, the move is the agent's, "takes your answer".
  The keys come from the card's actions (`TaskCard.actions`) and the board's next command, and the page hides the ones the token's scopes do not reach.
  - **Merge and finish**, on a task that is ready. It is **Clean up** once the PR merged, and **Finish** with no PR. The page first asks the daemon what the finish would do now (`Finish` with `preview`), which changes nothing. It shows that outcome, the PR's head and its checks as just read, the tasks that must land first and a link to the handoff. **Confirm and merge** then sends the finish with the head that was shown (`confirm_head`). A head pushed since is refused, with nothing changed. Failed and running checks are named, and there is no confirmation until **Look again** finds them passed. A finish that would ask something, such as which riders to close, is shown with its question and is finished from a terminal.
  - **Open PR to merge it**, in place of the finish, in a project whose ceiling turns finish off and that does not declare `web_finish: on` ([project-setup.md](project-setup.md#paces)).
  - **Start**, on a task not started (`Start`).
  - **Resume**, on a task a stopped batch holds (`Resume`).
  - **Review**, or **Review again** after new commits, where the move is a review. It sends the review command to the task's agent (`Forward`), and `R` presses it. With no branch of the task on this machine there is no agent, so the first key opens the PR.
  - **Let agent fix it**, **Go on with the build** and **Plan it again** send the board's next command the same way.

  What a key did is shown above the panel and stays there after the page is read again. A command just sent leaves a plain **Send it again** until the move changes. A refusal shows under the keys, with the fix the daemon names.
  Below are the last review round with how each finding was settled, the last verdict, a parent's subtasks and what the task depends on. Earlier rounds and verdicts are folded, and a fold with a finding nobody settled starts open.
  **Questions** has every answered question of the task, the newest first, and stays after the task is finished. Each opens as in Notifications.
  A finding opens in place to what is wrong, how it fails, how sure the reviewer is and the fix it proposed. Below that is how it was settled: what was changed and the commit, why it was skipped, or the question and its answer. The page asks for the commit only once the finding is opened (`GetFindingFix`). It links the commit that holds the fix now, says how that one relates to the recorded one, or says that there is none. **Show the change** opens the diff, cut to the finding's files. The task's rules, with whether each held, and the round's other sections are folds under its findings. A part an older file does not have is left out.
  Beside all this are the task's details, its sign-off and its files. What the tracker holds is a part under the tracker's name, such as "In Notion". It lists the status, the labels and the project's own fields, and leaves out what the page's top has already. The files are listed as the daemon orders them, the current one of each kind first and the earlier ones in a fold. Each has a short note, such as "Cause confirmed" for a debug brief, or its age. They are read through `GetArtifact`, by kind and name, never by path. A part that does not exist is left out, and a finished task's archived files are found.
  The task's own text, its status, its fields and the date it was created come from the tracker (`GetTask`). The page asks once when it opens and again after an action or a new step, never on a live event.
  While a run holds the task, the page also shows that run's own read of the PR's checks, its flow, and a box that sends its agent a command or a note, as `f10 forward` does (`Forward`).
- **A link in a text** looks like the ones at a task's top. It has the site's icon, a short name such as "PR #12" or "Issue #7", and an arrow. One with words of its own keeps them. The rule holds for a task's text, plans, explains, audits, findings and the questions agents ask. The full address is in its hint.
  A request says its state only where the page has read it already. A link to a task of the project opens it here, with no arrow. An address in code stays as written, and so does one with no `https://`.
- **A file** (`/tasks/<id>/files/<kind>/<name>`): one of a task's files under a link back to the task, 68 characters a line. A picture from another site is a link, because the page loads none.
- **A demo report** (`/tasks/<id>/demo`): the report inside the page, in a frame that runs no script and shares nothing with the page around it. Above it are a link back to the task and one on to the next task in the home's order, to its demo when it has one. A report that was only published opens on its own site.
- **Agents** (`/agents`): the project's agents, in the groups Needs you, Working, Done, Idle and No answer. An agent needs you while an open ask waits on it. The No answer group holds an agent whose state the agent host does not tell, such as one at a permission prompt. Agents of no listed project follow under their directory's name. Each shows its task and the step it is at, or why it stopped. The agent in a project's main checkout is the main session.
  Choosing one shows its panel, and the address keeps the choice as `a`. The panel has the agent's task and the steps of its flow, with the current one marked. With the `steer` scope it also has a box that sends the agent a prompt (`SendText`). An agent that asks shows its question in place of the box. An agent that an audit was started in is listed as the audit, with no task. On a phone the panel takes the whole screen.
- **Notifications** (`/notifications`), behind the bell: a card per open ask, its defaults picked. A started audit's card is headed "Audit". An option written as `merge now - what happens then` shows its second half as a hint, and is sent whole. A live update never clears an answer being written.
  An answer is sent only while the question it was written for is still the open one. If it was answered elsewhere meanwhile, the page says where, and that yours was not sent. Below the cards is every answer since midnight, the newest first. A row has the question, the answer under it, and where it was given.
  A row opens its question over the page, with nothing to press. It shows each question in full, with the choice that was taken and the default, and your own words where you typed some. It also says when it was asked and answered, and whether the agent got the answer. A question that closed because its batch was stopped says that nobody answered it.
  Every answered question is kept, under `history/` in the inbox's folder on this machine (`~/.claude/f10/inbox`). Nothing prunes it, and it never goes into the project's storage folder, which can be committed.
  An open question closes by itself once no answer can reach its agent. This happens in three cases: the agent went on without one, its task was finished, or its pane or run is gone and no batch holds it.
- **Changes** (`/changes`), which has no row in the sidebar: what changed in the project today, the newest first. While today has nothing, it shows the last working day. Each row names its task and says what happened, the kind of change, the request and when. It opens the task's page. A request that names no task goes by its own title.
  It shows your own tasks and the requests you took over, by the rule Now uses, and says how many more "Everyone" shows. "Everyone" names each one's person, and the browser keeps the choice. With no host login and no git email to know you by, it shows everyone's and says so.
  A request's title is shown only where it says something the task's name does not. `f10 board` in a terminal always shows everyone's.
- **A request that merged** says "merged" once it reached the default branch, and its hint names the branch. One merged into another task's branch says "in ABC-12" until that one lands, on every page. For the moment between the merge and the next read of the board, the word is grey. [board.md](board.md#bundles) has the rule.
- **What was finished** (`/tasks/finished`): what landed, by date (`GetFinished`). It lists two weeks at a time, the newest first. A task finished with no request says "Finished" and not "Merged". Home links to it.
  A date opens a page of its own (`/tasks/finished/2026-12-28`). It has what landed on it, then the Day that was saved for it before Now, as it stood. The list links the newest saved Day, and that page the ones before it. A saved link to a past Day leads there too. Dates are in the browser's time zone.
- **Artifacts** (`/artifacts`): every file kept for the project, the newest first, by date. It has the plans, reviews, verdicts, debug briefs, spikes, handoffs and demos of every task, finished ones included, and the explains and audits. Opening one calls no model.
  A row has the kind, the title, the task, a short note such as "3 found, 2 fixed", and the time the file was last written. The title is the task's. An explain has its subject, and an audit its window. A note comes a moment after its row.
  **The filter** is All, Demos, Plans, Reviews, Explains, Audits or Other, which has every other kind. The search looks for each word in the title, the task and the kind. The address keeps both.
  A file opens over the page, and a demo on its own page. Some files belong to no task, such as a debug brief saved under a name or the review of a branch. Such a file is listed by its own name and links no task.
  A device sees only the kinds its token may open.
  - **The latest demos** stand on top of the whole list as pictures. Each is the first image of its report, read the way the report's page reads it. A report with no image, or one that was only published, has a card with no picture. An image on another site is not loaded.
  - **Explains**: an explain written again keeps its row, with the newest version. Two explains are versions of one when they are about the same thing and ask the same question, which stands under the title. The note "Its code changed since" stands only where the explain names its files and a later commit touched them. A task's page links the ones about it.
  - **An explain** (`/artifacts/explains/<name>`) reads **Whole** or **By beats**, and the browser keeps the choice. By beats, **Next**, `Enter` or the right arrow adds the next beat under the last, and **Back** or the left arrow takes it away. A question asked while it was first read stands under its beat, with its answer. An explain saved before beats were reads whole.
    Its earlier versions are folded under its facts, each with its date, its time and how much of it was read. The page of an earlier one links the newest.
    How far the code moved since is among its facts.
  - **Explaining something** needs the `start` scope. "Explain this" stands on a task's page and on a task's file. On the task's page a field takes what you want to know, and left empty it explains the whole task. "Explain" stands on a request that has no task, on Changes, and beside a task's earlier requests. Artifacts only lists them. A concept, a path or a symbol is explained with `/f10:explain` in an agent.
    A saved explain that still answers is offered first, with "Explain it again" beside it.
    While it runs, its page says since when and has **Stop**. It then turns into the explain. Leaving the page stops nothing, and every device shows the run on Artifacts, over the files. One that failed says why, stays there for a day, and saves nothing.
  - **Asking about an explain** needs the same scope. "Ask about this" stands under each beat, and a box at the end asks about the whole. The answer is saved with the explain. A question that fails stays under its beat for a day, with the reason and "Ask again". What a run may read is in [the CLI reference](cli.md#remote).
  - **Audits**: the note is how many findings an audit has. Where part of a report could not be read, it gives only the count of bugs, or says that the findings are not counted.
    **Run an audit** opens a panel, for a token with the `start` scope. You pick the window: since the last audit, a ref, a date or everything. The panel shows what it holds before anything starts: its commits, its tasks, where most changed and what was costly to change (`GetAuditWindow`). With no agent host running, it says so and what to do.
    The audit runs in an agent of its own ([Started skills](cli.md#started-skills)). Until it is closed, it has a row over the list, which says what it does now, or where it stopped and why. **Close** ends one that is over. The row is read every five seconds until its report is saved, and the list again then.
  - **An audit** (`/artifacts/audits/<name>`) opens with its verdict, then its bugs and its clusters' findings. A finding is one row that opens in place to all the report says of it, and links the task it became ([`f10 audit link`](cli.md#audit)). A cluster's finding that is one of the bugs is named there and shown once. The other parts are folded. What is in no known shape is shown as text where it stands, so nothing of a report is left out.
- **Settings** (`/settings`, a section at `/settings/<section>`): what this project and you are set to. Every setting that one control can hold has one, and flows, models and servers have a form each. The page reads `GetSettings` and saves through `ChangeSetting`, which writes the same files as [`f10 config set`](cli.md#change-a-setting).
  Sections go by what you want to change. This project's come first, then "You, in every project". On a phone the page opens on the list of sections.
  - **The control follows the setting's kind**: a switch, a choice, several of a few, a number, a time or a text. A new setting shows up by itself.
  - **A control saves at once**, and moves once it is saved. It then says "Saved" and offers **Undo**. **Reset** takes a setting out of its file, and names what comes back: the edition's value, yours or the default. "Your default" marks a value the project takes from you.
  - **It asks first**, under the setting, before anything that acts with nobody watching, lets a device in or names f10 in public. The words are the daemon's. A yes counts only for the file as it was then, so after an edit it asks again.
  - **Flows** are under Flow, each with its steps in order and when a task takes it. Picking a step opens its options, with Earlier, Later and Remove. The keyboard alone can do all of it. A step that cannot stand where it is says so there. "Add a flow" starts from a copy of the usual one.
    A task that is being built keeps the steps it began with. [What happens to a flow in use](cli.md#a-flow-in-use) when it is renamed or removed is the same as for the command.
  - **Models** are a table of the model and the effort of each step that has its own, under Agents for the project and under Your defaults for you. The first row is for every step, and "Same" follows it. "Your default" marks a row the project takes from you. The project's row replaces yours whole, so changing one half copies the other.
  - **Servers** has each service with its command, port, folder, who has it and when it is ready. Its extra variables are named and kept as they are. A server keeps its name, because its runs are kept under it.
  - **A form waits for Save**, because half a flow must not run. Each change is tried meanwhile, so what is wrong shows at its step, row or field, in the daemon's words. Several forms can be open at once. Leaving the page asks about them.
  - **A setting that waits for another** is disabled and says for which, such as "Fix failed checks" while nothing looks after tasks.
  - **A wrong value** stays in its field with the reason under it, in the words of `f10 config set`. Typed text is kept from section to section, and leaving the page asks about it.
  - **An edit by hand** shows up within seconds. A field you are typing in keeps your words, says what the file has now and lets you pick.
  - **Find** (`/`) looks through every section by name and description, and the address keeps it.
  - **Advanced** has the files with a key to copy each path. It counts the settings with no control yet, and names those that are set. What each speed changes and the limits are shown there, and changed in their file.
  - **Another device** can look and change nothing. Every control is disabled, and [some values stay here](cli.md#settings-on-another-device).

  A wrong or unknown key is at the top, in the words `f10 config` uses. The page opens even when that key stops the project's commands, and no setting in that file can be changed until it is fixed.
  It reads and writes the project's main checkout, so a worktree with instructions of its own can differ.
- **Over the page.** A document is read over the page, and a task is worked on on its own page. Every file of a task but its demo opens in a panel at the right, and so do an explain and an audit. A task that is only mentioned, such as in "waits for ABC-12", opens there too. The page under it stays as it was, with its scroll position, its search and its open rows.
  A task that heads a row of a list opens its own page, and so does a demo. So does any link clicked with Cmd or Ctrl held, or with the middle button, and **Open full page** in the panel.
  A mentioned task is shown in short. You see how far it is and whose move it is, then its facts, its text and its files. Nothing there changes anything.
  A link followed in the panel takes the place of what it showed, and **Back to** leads back to it as it was left. The browser's Back does the same, then closes the panel. `Escape`, the cross and a press outside close it at once. Closing one with a question typed about an explain asks first.
  An explain that is started opens there too, unless you went on to something else. In one read by beats, `Enter` and the arrows work as on its page. While the panel is open, the only other shortcut is `Cmd+K`.
- **New task** and **Start tasks** are panels over whichever page is open, and that page stays as it is. The old addresses `/capture` and `/start` open them over Home.
  New task creates a task (`CreateTask`). Where the project gives new tasks to someone, it shows who (`GetNewTaskDefaults`), or why it will be nobody. On demand it also adds the task to Now (`EditNow`) and starts it (`Start`). If one of these two is refused, it can be tried again alone, so the task is created only once.
  Start tasks takes one task or several, a stack, a range or a request's address, in the forms `f10 start` takes. It opens with the tasks ticked on Tasks filled in.
  Each panel shows what the daemon answered, its warnings included. Closing one with text not sent, or while a call runs, asks first. The browser's Back closes the panel and keeps the page.

Every page draws a task as its id, then its title, and a request as its number with its checks. A page that holds an id alone, such as a run, takes the title from a board or a task already read. It shows the id alone only while no title is known.

## The Apps page

A project that declares services gets an **Apps** row ([project-setup.md](project-setup.md#services)).
The page lists each task's servers, then the ones every task shares, then the ones started outside f10.
Each row has its state, who started it and when, and its address while it is up. "By you" is a start typed in a terminal on this machine.
Each has Start or Restart, and Stop. A press shows its result on the row at once.
**Log** opens a server's log beside the list, or over the whole screen on a phone. It follows the newest line until you scroll up.
The open log is in the page's address, so Back closes it on a phone and a link to it can be kept.
A server started outside has its address, its pid and its folder, and no log and no action.
A coding agent listens on a port too, and is left out. It is told by the program it runs, and a server that an agent started is listed.
A server and its workers on one port are one line.
A task's own page shows its servers with the same actions, and each Log there opens this page. A task's row on Home links to each server that is ready, names one that is still starting, and marks one started outside f10.

The page reads the list when a service changes state, and every five seconds while it is visible, which is how a server started outside appears.
An address uses the host the page was loaded from, so on another device it names this machine. A server that listens on loopback alone does not answer there.
The page is not shaped by a layout or a template.

Listing is `ServiceService.ListServices` under the `read` scope. The actions and the log are under `servers`, and the page hides the ones a token cannot call ([the CLI reference](cli.md#remote)).

## How it stays current

A visible page, whichever it is, tells the daemon so about every twenty seconds. The daemon reads the host and the tracker for the tab's project only while a page keeps telling it.
It reads every open request on the board, and Now's, in one batch every twenty seconds, and asks the tracker what changed every minute.
A tracker that cannot say is read whole every five minutes.
On GitLab, whose query names ten requests, a board with more open requests than that is read every three minutes outside Now.
What moved is recorded as `request_changed` and `task_status_changed` rows ([ledger.md](ledger.md)).
The page follows those rows, so a task in a list shows a merge, red checks, a review or a new status with no reload.
A request that merged, closed or turned red also starts the project's watch pass at once, where the project is watched.
With no page open the daemon makes none of these reads, and a hidden tab stops counting as open within 75 seconds.

- **When a source fails.** A failed read is tried again after twice the wait each time, up to five minutes, and goes back to normal at the first answer.
  A rate limit holds every read of the host until the time the host says it resets.
  Where the host names no such time, the wait doubles up to fifteen minutes.
  Home, Tasks and a task's page say so once at the top, with when the source last answered. For a rate limit they also say when reading resumes. The rows stay as last read.
  The person's menu in the top bar says when each source was last read, or that it was not.

## The stylebook

The design of f10 web is at `/design` on the same address, such as `http://127.0.0.1:7411/design`.
The list of all keys (`?`) links to it.
It has a page for each colour, type and spacing foundation, each component and each screen, drawn by f10 web's own code from sample data.
It needs no sign-in and no project, and its policy lets it call nothing, so it never shows or changes yours.

- A page has the design's words on the part, every state, the keys it answers, a piece of code and the tokens it uses.
- **Light**, **Dark** and **Both**, and **Phone**, change how the stylebook is shown and nothing else. They are in the address, so a link keeps them.
- `/` goes to the field that finds a page.
- A link inside a sample goes nowhere. A line at the foot says where it would lead.

A project's own theme is not applied there.

### Adding a page

The source is `ts/web/src/design`, and `just web::design` builds it and serves it alone.

1. Write what the part is for in `docs/design-system/components/<Name>/README.md`.
2. Add an entry to its section's list in `ts/web/src/design/pages/`: a title, the text's name, the part's file and its sheets.
3. Export a function named `<Name>Use` beside it and name it in `use`. It is drawn first, and its own source is the code the page shows.
4. Add a sample per state. Shared sample data is in `samples.ts`. A part that fills the screen takes `frames`, and a view that calls the daemon gets its answer from `daemon.ts`.

A test fails when a component the kit exports has no page.
It also fails when a text has no page, when a page names a text that is not there, and when a page leaves out a sheet its part imports.
A token needs no step: its value and its role are read from the design's files.

## A project's own look

A project can change how f10 web looks and what its pages show.
It declares three things, each on its own:

- A **theme** is colours, fonts and a logo.
- A **layout** is which blocks a page shows, and in what order.
- A **template** is the project's own HTML and scripts for the page `now`, which is Home, while every other page stays built in.

All of it lives with the project's instructions: a `web` key in `project.md`, and files in a `web/` directory beside it.
A theme and a layout are data and run no project code.
A template is code, so it runs apart from f10 web, as [What a template cannot do](#what-a-template-cannot-do) says.

A working example is in [`docs/examples/web/`](examples/web/): a logo, two colours, a home layout and Now drawn as lanes.

### The `web` key

```yaml
---
web:
  theme:
    colors:
      accent: "#0b5cad"
      accent-text: "#ffffff"
    dark:
      accent: "#7ab8ff"
      accent-text: "#10151c"
    fonts:
      body: fonts/inter.woff2
    logo: logo.svg
  pages:
    home:
      blocks: [others, mine]
    now:
      blocks: [timeline, cards]
      template: now.html
---
```

| key | what it takes |
|---|---|
| `theme.colors` | a colour token to a colour, for the light scheme |
| `theme.dark` | the same, for the dark scheme |
| `theme.fonts` | `body`, `heading` or `mono` to a font file (`.woff2`, `.woff`, `.ttf`, `.otf`) |
| `theme.logo` | an image file (`.svg`, `.png`, `.jpg`, `.webp`, `.gif`), drawn in place of the F10 key at the start of the top bar, so it has to read on `frame` |
| `pages.<page>.blocks` | the blocks the page shows, in order |
| `pages.<page>.template` | the HTML file that replaces the page; `now` only |

A file is named by its path inside `web/`, with forward slashes.

#### What is checked, and when

The key's **structure** is checked when `project.md` is loaded.
An unknown key, colour token, font role, page or block is an error there, like any unknown key.
It stops f10's commands in the project until it is fixed.

A **value or a file** that is wrong never stops anything.
The key falls back to the built-in default, and the problem is listed in one line on the Tasks page, for whoever opened f10 web with `f10 web` on this machine.
That covers:

- a colour that is not a hex value, `rgb()` or `hsl()`. The value is written into a style, so nothing else is taken.
- a file that is missing, larger than 8 MiB, or of the wrong kind for its key.
- a path that is absolute, leaves `web/`, or follows a link out of it.

A text colour that is hard to read on its background is used as declared and listed the same way.
Only hex colours are measured.

#### Layers

The key follows the layers of `project.md`.
Colours and fonts merge one by one, so a later layer that sets `accent` keeps an earlier layer's other colours.
A page's `blocks` list is replaced whole, and its `template` on its own.

Files follow the same layers: each instructions directory may hold a `web/`, and a file is taken from the last layer that has it.

The daemon reads the layers of the project's **main checkout**, because every page of f10 web names that checkout.
A worktree's own `web/` is not read, so a change shows once it is in the main checkout.
Reload the page to see it.

### Theme

The colour tokens are the ones the client draws everything from:

| token | where it is used |
|---|---|
| `frame`, `frame-text` | the top bar and the sidebar, and the text on them |
| `bg` | the page |
| `surface` | panels, keys, menus and inputs |
| `stripe` | every second row of a list |
| `raised` | a list's head, the row or choice that is picked, and a key's lower edge |
| `text` | text and links |
| `muted` | secondary text |
| `line` | hairlines |
| `line-strong` | the edges of keys, inputs and panels |
| `accent` | what is yours to do: the main button, the number on the bell, your move. Always a fill, never the colour of words |
| `accent-text` | text on `accent` |
| `agent` | what an agent is doing |
| `ok`, `warn`, `bad` | green checks, warnings, errors |
| `merged` | a merged request |
| `focus` | the ring around the control that has the keyboard |

`colors` applies under the light scheme and `dark` under the dark one.
A token a scheme does not set keeps the built-in colour, unless that would not read beside the ones it sets:

- An `accent` with no `accent-text` gets white or the built-in dark text, whichever reads better.
- A `frame` with no `frame-text` gets the built-in light or dark text, whichever reads better.
- A scheme that sets `bg`, `surface` or `text` gets a `stripe`, a `raised`, a `line` and a `line-strong` mixed from its own `text` and `surface`.
- In such a scheme, `muted`, `agent`, `ok`, `warn`, `bad`, `merged` and `focus` keep the built-in colour where it reads on that ground.
  Where it does not, they are mixed with the scheme's `text`.

A font is one file per role.
A variable font covers every weight, and a single-weight file gets a bold the browser draws.

Every page of f10 web is about the project its browser tab holds, so the theme applies to all of them, Agents and Notifications included.
It changes when the project switcher picks another project.

### Layout

| page | blocks | shown when nothing is declared |
|---|---|---|
| `home` | `mine`, `others` | `mine`, `others` |
| `now` | `timeline`, `cards`, `moved`, `candidates`, `apps`, `finished` | all but `timeline`, which View turns on |

- The home's place in the app was taken by the page that is now Tasks, which lists the tasks that could join Now ([cli.md](cli.md#now)).
  The home's blocks are drawn under "Everything on the board" at that page's end.
  `mine` and `others` are the board's open rows, yours and everyone else's, each grouped by whose move it is.
  Tasks that share a request are one row, which names the others under "Ships with".
  Finished rows follow the blocks in one fold, yours first, whatever the layout declares.
- `timeline` is the open tasks in merge order, as a line of keys or as blocks in steps. A project that names it gets it as a line. In one with no layout of its own it is off. The reader chooses under View ([cli.md](cli.md#now)), and that choice wins. A layout that leaves it out offers no such choice. The merged ones are one mark with their count.
  A task shows its title, or its short name where a title does not fit. The short name is the label the proposal gave the task, else its title cut short.
  A phone draws no timeline.
  `cards` is the two panels, the oldest question and the next task on your move, and the other open tasks by whose move they are. "Add to Now" at the top belongs to it. The panels stand first, wherever the layout has `cards`.
  The other tasks can also be listed in merge order, under View. Each task's editing opens under it, one at a time.
- `candidates` is Next up, `apps` is Running apps and `finished` is Just finished. Those that follow each other in the list stand side by side.
  A layout written before `apps` and `finished` existed has to name them to get them. Without `finished`, a link at the top leads to what was finished.
- `day` is the older name of `now`. A project that uses it keeps working, and one layer cannot declare both.
- `moved` is what a saved Day put off to a later one. On Home it is what you put off today, in a project with working days, and nothing in any other.
  `left_out` is the older name of `candidates`, and still works.
- `runs` is gone with the Runs page: each row now draws the task's bar, which says what an agent is doing on it.
  A layout that still names `runs` loads, draws its other blocks, and is told so in one line on the Tasks page.
  A page whose list named only `runs` shows its default blocks.

A block that is not listed is not drawn.

### A template for the Now page

A template is one HTML file.
It names its scripts, stylesheets and images by paths relative to itself, and says which version of the data it was written for:

```html
<!doctype html>
<html lang="en">
  <head>
    <meta name="f10-data" content="2" />
    <link rel="stylesheet" href="now.css" />
  </head>
  <body>
    <main id="now"></main>
    <script src="lib/el.js"></script>
    <script src="now.js"></script>
  </body>
</html>
```

f10 web reads the file and everything it names, including what a stylesheet names with `url()`, and draws them inside a frame on Home.
The bars around the page and its title stay built in. The page is called `now` here, and shows on Home.

Scripts run in the order the file lists them, after the body is in place.
Every colour token is set on the template's root element, as the page around it draws them, so a stylesheet can use `var(--accent)`.
They are set again when the system switches between light and dark.
Use `accent` as a fill under `accent-text`: the built-in one is yellow, which does not read as words on a light page.
The frame is as tall as the template's content and has no scrolling of its own.
A height in `vh` inside it measures the frame, not the screen, so size the content by itself.

#### The interface

A template's scripts get one global, `f10`:

| member | what it is |
|---|---|
| `f10.version` | the version of the data, the one the template declared |
| `f10.data` | the page's tasks, as [below](#the-data-version-2) |
| `f10.onData(fn)` | calls `fn(data)` with each new copy of the data |
| `f10.act(name, args)` | asks for one change; a promise that resolves when it is saved and rejects with the reason when it is refused |
| `f10.open(task)` | opens the page of a task on the page, by its id |
| `f10.theme.colors` | the colour tokens as the page draws them now |
| `f10.theme.scheme` | `light` or `dark`, the scheme the page is in |

The state lives in f10 web, not in the template.
After a change, and whenever the tasks change on another device or on the host, `onData` brings the new data.
So a template draws from `f10.data` and draws again in `onData`, and keeps no copy of its own.

```js
function draw(now) { /* build the page from now */ }
f10.onData(draw);
draw(f10.data);

button.onclick = function () {
  f10.act("putOff", { task: "ABC-12", reason: "users are on" }).catch(function (e) {
    status.textContent = e.message;
  });
};
```

#### Actions

`f10.data.actions` lists the actions this person may take.
It is empty for a device that may only read, and for a saved Day.

| action | arguments | what it does |
|---|---|---|
| `reorder` | `tasks`: every task id, in the new order | sets the person's order |
| `group` | `task`, `group` | puts a task in a group, new or not |
| `note` | `task`, `note` | sets a task's note; `""` clears it |
| `after` | `task`, `after`: task ids | sets what must land before a task |
| `add` | `task` | puts a task on the list, or back on it |
| `remove` | `task`, `reason` | takes a task out |
| `putOff` | `task`, `reason`, and with working days `to`, `notBefore`, `landBy` | puts a task off, to the top of the candidates. Version 1 calls it `move`, and it takes no `to` |
| `window` | `task`, `start`, `end`, `zone` | sets when a task should land, as ISO times; with neither, it clears it. Only with working days |
| `must` | `task`, `must`: true or false | says a task has to be done today, or not. Only with working days, and only in version 2 |

`reason` is optional, and so are `to`, `notBefore` and `landBy`.
`to` is a date, and without it the task goes to the next working day.
`notBefore` and `landBy` are times such as `07:00`.
A project with no [working days](project-setup.md#working-days) has no date, so `window` and `must` are not among its actions, and a date or a time is refused.

These are the changes the built-in page makes, saved by the same calls.
None asks for a confirmation, because each is one recorded change that a person can change back.
The project is the page's own: a template cannot name another.

A template cannot finish, start, steer or answer.
For those it opens the task's page with `f10.open`, where built-in code draws them.

#### The data, version 2

Now has no date, so in version 2 a field that needs one is null or false, unless the project has [working days](project-setup.md#working-days).

```
version    2
project    the project's id
calendar   { date, zone, working }, the working day, or null for a project that has none; working is false on a day off
groups     [{ name, reason }]
tasks      [task], the ones finished since finishedSince first, then the open ones in order
next       the id of the first open task nothing holds back, or ""
handOrder  true while the person's own order stands, so no fact moves a task
finishedCount  how many finished; it can be more than the finished tasks listed
finishedSince  when the newest proposal was saved, or when the working day started, an ISO time or null
many       true when so many tasks are open that the list is no longer a few
held       [{ id, title, reason, putOff, at, backOn, dayNamed, window }], what the person put off (putOff true) or sent back; backOn is the date it is back, or null, and dayNamed is false for the next working day
candidates [{ id, title, putOff, putOffAt, backOn, dayNamed, removed, reason, progress, why, priority, status }], the first tasks of the pool that could join, the ones put off first
candidatesMore  how many more candidates are not listed
checkedAt  when the host was last asked, an ISO time or null
checkError why the last ask failed, or ""
actions    the actions this person may take
```

A task is as in version 1, except that it has no `carried`.
It also has:

```
label      the short name the proposal gave it, or ""
joinedAt   when it joined Now, an ISO time or null
movedAt    when something last happened to it, an ISO time or null
untouched  true when that was a week ago or more
leftOverSince  the date it joined on, when that was an earlier working day, or null
mustSince  the date it had to be done on, when that was an earlier one, or null
windowMissed   true when its window closed on an earlier day
back       { putOffOn, reason, stage, next } or null, for a task that was put off and is back
```

A template of version 2 does not draw a saved Day, because that has a date. The built-in page draws it.

#### The Day's data, version 1

A template written for version 1 keeps getting it. For Now its `date` is the date it is, or the working day in a project that has them, and it is sent again when that changes.
It draws a saved Day too, in What was finished.

```
version    1
project    the project's id
date       YYYY-MM-DD, in zone: today, or the date of a saved Day
zone       an IANA name
saved      false when nothing was ever put on the list
editable   false for a saved Day
next       the id of the first unfinished task nothing holds back, or ""
groups     [{ name, reason }]
tasks      [task], in order, the ones finished since the newest proposal first
leftOut    [{ id, title, reason, yours }], only what the person removed
candidates [{ id, title, removed, reason, progress, why, priority, status }], the first tasks of the pool that could join
candidatesMore  how many more candidates are not listed
handOrder  true while the person's own order stands, so no fact moves a task
moved      [{ id, title, to, reason, window, stage, next }], in a saved Day, and what was put off today with working days
checkedAt  when the host was last asked, an ISO time or null
checkError why the last ask failed, or ""
earlier    the nearest saved Day before this one, or the last one of all, or ""
later      the nearest saved Day after it, or ""
actions    the actions this person may take
```

A task:

```
id, title, url
pr         { number, title, url, state, checks } or null
group, note
after      [{ id, title }], the tasks that must land before it
window     { start, end, zone } or null, in a saved Day and with working days; start and end are ISO times or null
additions, deletions
state      "planned", "finished" or "closed"
landedAt   an ISO time or null
carried    { from, reason, stage, next } or null, for a task put off from an earlier day; in a saved Day and with working days
yours      what a person set, which no proposal overwrites: group, note, after, window, added, must
must       true for a task that must be done on this date, in a saved Day and with working days
alone      true for a change that deploys by itself
noteOutdated  true once every fact the note was about has cleared
takenOver  true for a teammate's task the reader started on this machine
stage      the board's word for where the task stands, or ""
next       the board's next move for it, or ""
progress   the task's bar, or null for a task the board does not hold
members    [{ id, title, url, pr, progress, signOff }], the tasks a bundle's request delivers, the lead first; [] for a task shipped alone
```

A member's `pr` is `{ number, url }` for one that came in as a request of its own, merged into the bundle's branch, and null otherwise.
Its `progress` is its own bar, in the shape below.
Its `signOff` is `{ who, given, you }`, or null for a task nobody has to accept. `you` is true where the reader is the person asked.

`progress` is what the built-in page draws as the bar:

```
step       "idea", "planned", "built", "reviewed", "ready" or "done"
round      the review round, 0 before the second
mover      "person", "agent" or "blocked", or "" where nothing is owed
who        the person a person's move waits on, or ""
you        true where that person is the reader
move       a short line on what the move is
part       the current part's number, 0 for a task with one request
parts      [{ number, url }], the task's merged requests before it
left       what a declared part leaves of the task, or ""
holds      the facts that keep the task from merging, such as "conflict" or "review"
```

`progress` was added to version 1, since a template that does not read it draws as before.
So were `candidates`, `candidatesMore`, `handOrder`, a task's `must`, `alone`, `noteOutdated`, `takenOver` and `members`, and `progress.holds`.
A candidate's `why`, `priority` and `status` were added the same way.
`why` is the reason it is in the pool, such as "open PR", "backlog" or "follow-up of Three quick repairs".
`tasks` is in the order the daemon gives it, from the board's facts, and `group` can be one the facts chose ([cli.md](cli.md#now)).
A carried or moved task's `stage` is the step it stood in then, or the board's stage word in a record made before the steps.

The shape is versioned apart from the API.
A field may be added to a version, because a template that does not read it draws as before. A field that goes needs a new version.
A template keeps getting the version it declared for as long as f10 web can produce it.

#### What a template cannot do

A template runs in a frame the daemon gives no origin and no network.
That holds whether the frame is inside f10 web or its address is opened in a tab of its own.

- **No token and no API.** It cannot read the device's token or f10 web's storage, and it cannot call the daemon. Everything it reads and changes goes through `f10`.
- **No network.** It loads nothing by address and sends nothing. That rules out a fetch, a form, and a remote image, font or stylesheet. A library that fetches at run time does not work. Bring it, and what it needs, as files in `web/`.
- **No inline script.** A `<script>` with code between its tags does not run. Put the code in a file.
- **No module script.** `<script type="module">` and `import` do not work, because a script reaches the frame as text. Build a library as a classic script.
- **No popup and no leaving.** It cannot open a window or send the frame to another site.

The files a template may name are those in `web/`: `.html`, `.js`, `.css`, `.json`, images and fonts.
Each may be up to 8 MiB, and a template's files up to 24 MiB in all.

#### When a template does not work

- **It declares no version, or one this f10 web cannot give**: a notice says which version it reads and which f10 web gives, and the built-in page is drawn under it.
- **A file is missing, a script throws, or the frame draws nothing within a few seconds**: the error's own text is shown, with a link to the built-in page. An inline script or a module script is named the same way.
- **Always**: while a template is on, the page's header has a "Built-in page" link. It is an address of its own (`/<project>/home?builtin=1`), so it can be bookmarked and survives a reload.

### Reading the look over the API

`GetDashboard` returns a project's theme, its pages with their blocks and template, and the problems.
`GetDashboardFile` returns one file of `web/` by name.
Both are on `ProjectService` under the `read` scope ([the CLI reference](cli.md#remote)).
