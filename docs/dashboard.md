# A project's own dashboard

A project can change how its dashboard looks and what its pages show.
It declares three things, each on its own:

- A **theme** is colours, fonts and a logo.
- A **layout** is which blocks a page shows, and in what order.
- A **template** is the project's own HTML and scripts for the Day page, while every other page stays built in.

All of it lives with the project's instructions: a `dashboard` key in `project.md`, and files in a `dashboard/` directory beside it.
A theme and a layout are data and run no project code.
A template is code, so it runs apart from the dashboard, as [What a template cannot do](#what-a-template-cannot-do) says.

A working example is in [`docs/examples/dashboard/`](examples/dashboard/): a logo, two colours, a home layout and a Day drawn as lanes.

## The `dashboard` key

```yaml
---
dashboard:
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
    day:
      blocks: [timeline, cards]
      template: day.html
---
```

| key | what it takes |
|---|---|
| `theme.colors` | a colour token to a colour, for the light scheme |
| `theme.dark` | the same, for the dark scheme |
| `theme.fonts` | `body`, `heading` or `mono` to a font file (`.woff2`, `.woff`, `.ttf`, `.otf`) |
| `theme.logo` | an image file (`.svg`, `.png`, `.jpg`, `.webp`, `.gif`), drawn in place of the F10 key at the start of the band, so it has to read on `frame` |
| `pages.<page>.blocks` | the blocks the page shows, in order |
| `pages.<page>.template` | the HTML file that replaces the page; the Day only |

A file is named by its path inside `dashboard/`, with forward slashes.

### What is checked, and when

The key's **structure** is checked when `project.md` is loaded.
An unknown key, colour token, font role, page or block is an error there, like any unknown key.
It stops f10's commands in the project until it is fixed.

A **value or a file** that is wrong never stops anything.
The key falls back to the built-in default, and the problem is listed in one line on the Candidates page, for whoever opened the dashboard with `f10 dashboard` on this machine.
That covers:

- a colour that is not a hex value, `rgb()` or `hsl()`. The value is written into a style, so nothing else is taken.
- a file that is missing, larger than 8 MiB, or of the wrong kind for its key.
- a path that is absolute, leaves `dashboard/`, or follows a link out of it.

A text colour that is hard to read on its background is used as declared and listed the same way.
Only hex colours are measured.

### Layers

The key follows the layers of `project.md`.
Colours and fonts merge one by one, so a later layer that sets `accent` keeps an earlier layer's other colours.
A page's `blocks` list is replaced whole, and its `template` on its own.

Files follow the same layers: each instructions directory may hold a `dashboard/`, and a file is taken from the last layer that has it.

The daemon reads the layers of the project's **main checkout**, because every page of the dashboard names that checkout.
A worktree's own `dashboard/` is not read, so a change shows once it is in the main checkout.
Reload the page to see it.

## Theme

The colour tokens are the ones the client draws everything from:

| token | where it is used |
|---|---|
| `frame`, `frame-text` | the band of page tabs and the key bar, and the text on them |
| `bg` | the page |
| `surface` | panels, keys, menus and inputs |
| `stripe` | every second row of a list |
| `raised` | a list's head, the row or choice that is picked, and a key's lower edge |
| `text` | text and links |
| `muted` | secondary text |
| `line` | hairlines |
| `line-strong` | the edges of keys, inputs and panels |
| `accent` | what is yours to do: the main button, the inbox count, your move. Always a fill, never the colour of words |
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

Every page of the dashboard is about the project its browser tab holds, so the theme applies to all of them, Agents and Inbox included.
It changes when the project switcher picks another project.

## Layout

| page | blocks | shown when nothing is declared |
|---|---|---|
| `home` | `mine`, `others` | `mine`, `others` |
| `day` | `timeline`, `cards`, `moved`, `candidates` | `timeline`, `cards`, `moved`, `candidates` |

- The home's place in the app is taken by the Candidates page, which lists the tasks that could be done today ([cli.md](cli.md#day)).
  The home's blocks are drawn under "Everything on the board" at that page's end.
  `mine` and `others` are the board's open rows, yours and everyone else's, each grouped by whose move it is.
  Tasks that share a request are one row, which names the others under "Ships with".
  Finished rows follow the blocks in one fold, yours first, whatever the layout declares.
- `timeline` is the Day's planned tasks in merge order, as a line of keys or as blocks in steps. The reader chooses under View ([cli.md](cli.md#day)). The merged ones are one mark with their count.
  A task shows its title, or its short name where a title does not fit. The short name is the label the proposal gave the task, else its title cut short.
  A phone draws no timeline.
  `cards` is the first task on your move in a panel of its own, then the other open tasks by whose move they are, with the field at the top that adds a task.
  The other tasks can also be listed in merge order, under View. Each task's editing opens under it, one at a time. The merged tasks are folded under their count.
- `moved` is the tasks put off, and `candidates` one line that counts the tasks that could join the Day and links to them.
  `left_out` is the candidates' older name: a layout that names it still loads and draws the candidates.
- `runs` is gone with the Runs page: each row now draws the task's bar, which says what an agent is doing on it.
  A layout that still names `runs` loads, draws its other blocks, and is told so in one line on the Candidates page.
  A page whose list named only `runs` shows its default blocks.

A block that is not listed is not drawn.

## A template for the Day

A template is one HTML file.
It names its scripts, stylesheets and images by paths relative to itself, and says which version of the data it was written for:

```html
<!doctype html>
<html lang="en">
  <head>
    <meta name="f10-data" content="1" />
    <link rel="stylesheet" href="day.css" />
  </head>
  <body>
    <main id="day"></main>
    <script src="lib/el.js"></script>
    <script src="day.js"></script>
  </body>
</html>
```

The dashboard reads the file and everything it names, including what a stylesheet names with `url()`, and draws them inside a frame on the Day page.
The band around the page and its date links stay built in.

Scripts run in the order the file lists them, after the body is in place.
Every colour token is set on the template's root element, as the page around it draws them, so a stylesheet can use `var(--accent)`.
They are set again when the system switches between light and dark.
Use `accent` as a fill under `accent-text`: the built-in one is yellow, which does not read as words on a light page.
The frame is as tall as the template's content and has no scrolling of its own.
A height in `vh` inside it measures the frame, not the screen, so size the content by itself.

### The interface

A template's scripts get one global, `f10`:

| member | what it is |
|---|---|
| `f10.version` | the version of the data, the one the template declared |
| `f10.data` | the Day, as [below](#the-days-data-version-1) |
| `f10.onData(fn)` | calls `fn(data)` with each new copy of the Day |
| `f10.act(name, args)` | asks for one change; a promise that resolves when it is saved and rejects with the reason when it is refused |
| `f10.open(task)` | opens the page of a task in the Day, by its id |
| `f10.theme.colors` | the colour tokens as the page draws them now |
| `f10.theme.scheme` | `light` or `dark`, the scheme the page is in |

The Day's state lives in the dashboard, not in the template.
After a change, and whenever the Day changes on another device or on the host, `onData` brings the new Day.
So a template draws from `f10.data` and draws again in `onData`, and keeps no copy of its own.

```js
function draw(day) { /* build the page from day */ }
f10.onData(draw);
draw(f10.data);

button.onclick = function () {
  f10.act("move", { task: "ABC-12", reason: "users are on" }).catch(function (e) {
    status.textContent = e.message;
  });
};
```

### Actions

`f10.data.actions` lists the actions this person may take.
It is empty for a device that may only read, and for a past Day.

| action | arguments | what it does |
|---|---|---|
| `reorder` | `tasks`: every task id, in the new order | sets the Day's order |
| `group` | `task`, `group` | puts a task in a group, new or not |
| `note` | `task`, `note` | sets a task's note; `""` clears it |
| `after` | `task`, `after`: task ids | sets what must land before a task |
| `window` | `task`, `start`, `end`: ISO times, `zone`: an IANA name | sets when a task should land; neither time clears it |
| `add` | `task` | puts a task in the Day, or back in it |
| `remove` | `task`, `reason` | takes a task out |
| `move` | `task`, `reason`, `notBefore`, `landBy`: `HH:MM` | puts a task off to the next working day |

`reason`, `notBefore`, `landBy`, `start`, `end` and `zone` are optional.

These are the changes the built-in Day makes, saved by the same calls.
None asks for a confirmation, because each is one recorded change to the day's plan that a person can change back.
The project and the date are the page's own: a template cannot name another.

A template cannot finish, start, steer or answer.
For those it opens the task's page with `f10.open`, where built-in code draws them.

### The Day's data, version 1

```
version    1
project    the project's id
date       YYYY-MM-DD, in zone
zone       an IANA name
saved      false for a date nobody proposed or changed a Day for
editable   false for a date before today
next       the id of the first unfinished task nothing holds back, or ""
groups     [{ name, reason }]
tasks      [task], in the Day's order
leftOut    [{ id, title, reason, yours }], only what the person removed
candidates [{ id, title, removed, reason, progress, why, priority, status }], the first tasks of the pool that could join the Day
candidatesMore  how many more candidates are not listed
handOrder  true while the person's own order stands, so no fact moves a task
moved      [{ id, title, to, reason, window, stage, next }]
checkedAt  when the host was last asked, an ISO time or null
checkError why the last ask failed, or ""
earlier    the nearest saved Day before this one, or ""
later      the nearest saved Day after it, or ""
actions    the actions this person may take
```

A task:

```
id, title, url
pr         { number, title, url, state, checks } or null
group, note
after      [{ id, title }], the tasks that must land before it
window     { start, end, zone } or null; start and end are ISO times or null
additions, deletions
state      "planned", "finished" or "closed"
landedAt   an ISO time or null
carried    { from, reason, stage, next } or null, for a task put off from an earlier Day
yours      what a person set, which no proposal overwrites: group, note, after, window, added, must
must       true for a task that must be done on this date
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

`progress` is what the built-in Day draws as the bar:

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
`tasks` is in the order the daemon gives it, from the board's facts, and `group` can be one the facts chose ([cli.md](cli.md#day)).
A carried or moved task's `stage` is the step it stood in then, or the board's stage word in a record made before the steps.

The shape is versioned apart from the API.
A field is added only in a new version, and a template keeps getting the version it declared for as long as the dashboard can produce it.
So version 1 has no `label`: a template names a task by its `title`, and the proposal's short names are the built-in timeline's alone.

### What a template cannot do

A template runs in a frame the daemon gives no origin and no network.
That holds whether the frame is inside the dashboard or its address is opened in a tab of its own.

- **No token and no API.** It cannot read the device's token or the dashboard's storage, and it cannot call the daemon. Everything it reads and changes goes through `f10`.
- **No network.** It loads nothing by address and sends nothing. That rules out a fetch, a form, and a remote image, font or stylesheet. A library that fetches at run time does not work. Bring it, and what it needs, as files in `dashboard/`.
- **No inline script.** A `<script>` with code between its tags does not run. Put the code in a file.
- **No module script.** `<script type="module">` and `import` do not work, because a script reaches the frame as text. Build a library as a classic script.
- **No popup and no leaving.** It cannot open a window or send the frame to another site.

The files a template may name are those in `dashboard/`: `.html`, `.js`, `.css`, `.json`, images and fonts.
Each may be up to 8 MiB, and a template's files up to 24 MiB in all.

### When a template does not work

- **It declares no version, or one this dashboard cannot give**: a notice says which version it reads and which the dashboard gives, and the built-in Day is drawn under it.
- **A file is missing, a script throws, or the frame draws nothing within a few seconds**: the error's own text is shown, with a link to the built-in page. An inline script or a module script is named the same way.
- **Always**: while a template is on, the page's header has a "Built-in page" link. It is an address of its own (`/day?...&builtin=1`), so it can be bookmarked and survives a reload.

## The Servers page

A project that declares services gets a **Servers** tab ([project-setup.md](project-setup.md#services)).
The page lists each task's servers, then the ones every task shares, then the ones started outside f10.
Each row has its state, who started it and when, and its address while it is up. "By you" is a start typed in a terminal on this machine.
Each has Start or Restart, and Stop. A press shows its result on the row at once.
**Log** opens a server's log beside the list, or over the whole screen on a phone. It follows the newest line until you scroll up.
The open log is in the page's address, so Back closes it on a phone and a link to it can be kept.
A server started outside has its address, its pid and its folder, and no log and no action.
A coding agent listens on a port too, and is left out. It is told by the program it runs, and a server that an agent started is listed.
A server and its workers on one port are one line.
A task's own page shows its servers with the same actions, and each Log there opens this page. A task's row on Today links to each server that is ready, names one that is still starting, and marks one started outside f10.

The page reads the list when a service changes state, and every five seconds while it is visible, which is how a server started outside appears.
An address uses the host the page was loaded from, so on another device it names this machine. A server that listens on loopback alone does not answer there.
The page is not shaped by a layout or a template.

Listing is `ServiceService.ListServices` under the `read` scope. The actions and the log are under `servers`, and the page hides the ones a token cannot call ([the CLI reference](cli.md#remote)).

## The stylebook

The dashboard's design is at `/design` on the same address as the dashboard, such as `http://127.0.0.1:7411/design`.
The list of all keys (`?`) links to it.
It has a page for each colour, type and spacing foundation, each component and each screen, drawn by the dashboard's own code from sample data.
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

## Reading it over the API

`GetDashboard` returns a project's theme, its pages with their blocks and template, and the problems.
`GetDashboardFile` returns one file of `dashboard/` by name.
Both are on `ProjectService` under the `read` scope ([the CLI reference](cli.md#remote)).
