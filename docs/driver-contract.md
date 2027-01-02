# The f10 driver contract

`f10 task` and `f10 start` need to reach your tracker, the capture step needs to create tasks in it, and a ship run reports its result back to the task.
Where that tracker is the host's own issues, it already can: the git remote says GitHub or GitLab and `gh` / `glab` do the rest, with nothing to declare.
Where it is Notion, Jira, a wiki or a spreadsheet, there is no CLI to route to, and that is what a driver is for.

**f10 specifies this contract and implements none of it.**
What a driver talks to is your project's business, and so is the language it is written in - a shell script dispatching to what you already have is the usual shape. f10 fixes only the shape of the conversation.

[f10-drivers](https://github.com/amberpixels/f10-drivers) implements it for Notion, configured per project by a `driver.toml`, with a conformance suite any driver can run.

## Where it lives

An executable at `<storage root>/driver` - normally `.f10/driver`, or `~/.f10/<project>/driver` under out-of-tree storage. f10 runs it with the checkout root as the working directory.
A file that is missing, is a directory, or has no execute bit is simply "no driver", and `f10 task` falls back to the host's issues.

## Calling convention

```
<driver> <verb> [argument]
```

Fifteen verbs, each writing its answer to stdout.
Twelve are **read verbs**:

| verb | argument | stdout |
|---|---|---|
| `read` | task number | the task as markdown, comments included |
| `url` | task number | one url, alone on a line |
| `api-url` | task number | the address the tracker's API takes for the task, alone on a line |
| `search` | a query string | a JSON array of task rows |
| `branch` | task number | one branch name, alone on a line |
| `children` | task number | a JSON array of the task's subtasks |
| `parent` | task number | the id of the task's parent alone on a line, or nothing for none |
| `index` | none | one url, the task list, alone on a line |
| `list` | none | a JSON array of task rows, the first page of open tasks |
| `changes` | a time, as RFC 3339 | a JSON array of task rows, the tasks changed at or after that time |
| `in-status` | one or more status words | a JSON array of task rows, every open task in one of those statuses |
| `me` | none | the tracker's name for the person behind the driver's own token, alone on a line |

Three are **write verbs**:

| verb | input | stdout |
|---|---|---|
| `create` | the task as markdown on stdin, its properties as flags | the new task's id, alone on a line |
| `comment` | task number; the comment as markdown on stdin | the comment's url alone on a line, or nothing |
| `update` | task number; the properties to set as flags | ignored |

A `read` doc states two facts to f10 on one status line. That line is the first one under its `# <ID>: <title>` heading, or under the url line f10 adds. Its items are joined by ` · `. f10 web shows the first item with no name as the task's state, and lists the others beside it. Three items say more to f10. `created YYYY-MM-DD` gives the task's age, so `stale_after` sends an old task to the judge before it is planned. `kind: bug`, `kind: refactor` or `kind: spike` gives its kind, so a bug goes to debug first. `size: large` gives its size. All three are optional. `priority: high`, there or as a property named Priority, is shown as the task's priority. A doc with no such date is never judged for its age, and one with no kind item has its kind settled from the description. A date written any other way, such as `Created: 2026-10-01`, is not read.
A `read` doc may also state the task's properties, one `Name: value` per line. They stand under the status line or in its place, with a blank line before the task's text. f10 web shows them as a list apart from the text. `Status` and `Labels` are read as those. The list ends at the first line that is not a name and a value, so print a value on one line. It needs two lines or a `Status`, since a single one may be a sentence of the text. A name has at most 40 characters.
For the host's own issues, `f10 task read` prints the date and marks it `(stale: older than <stale_after>)` itself, and `f10 task stale` reads it from the host.

The argument for `read`, `url`, `api-url`, `branch`, `children`, `parent`, `comment` and `update` is the **number**, not the prefixed id: f10 has already parsed `ABC-1042` down to `1042`, so a driver never has to know the id format.
`index` and `list` take no argument: `index` is the page `f10 task open` with no id opens, `list` the rows `f10 task open --print` writes, in `search`'s row shape.
f10 ranks them by `priority` itself, so a driver returns them in its own order.
A driver without them gets the host's open issues.

`api-url` is optional, for a tracker whose API takes an address other than the url a person opens.
Notion is one: its API takes a page id or the page's own url, never the short link a driver's `url` builds.
Print the form the tracker's own API and tools accept for an update, such as the page's url carrying its id.
f10 calls it beside `url`, after a `create` and when it reads a task, and records the answer.
`f10 task report` prints it as the `api:` row.
An agent can then set a property f10 does not set without searching for the task first.
A driver without it declines with exit 3, and f10 then prints the url alone.
It is a verb of its own, not a second line of `url`, because an f10 that predates it keeps `url`'s whole output as the url.

`branch` is where a project encodes its branch shape - `feat/1042-short-slug`, or whatever `project.md` declares under Hosting & PR.
`f10 start` creates that branch; a driver without the verb gets the default, `<ID>/<slug>`, the slug cut from the title the host CLI returns.

A `search` row carries at least these four fields.
Extra fields are allowed and ignored:

```json
[{ "id": "ABC-1042", "title": "Fix order search timeout", "status": "In Progress", "url": "https://…" }]
```

A row may also carry `"api_url"`, the same address the `api-url` verb prints, which spares f10 a call per task.
A row without it keeps any address f10 recorded before.
A fifth, `"priority": "high"`, is optional: one of `urgent`, `high`, `medium`, `low`, in that order.
A driver maps its tracker's own values onto these (Jira's `Highest` becomes `urgent`); a row without the field has no priority and ranks after every row with one.
A value outside the vocabulary is dropped with a warning on stderr, never an error, so a driver that gets one word wrong still lists its tasks.
A sixth, `"size": "large"`, is optional.
It says how big the task is, as `small`, `medium`, `large` or `very large`.
A driver that takes `--size` returns it here, in every verb that lists rows, so that a size changed in the tracker reaches f10.
A value outside the vocabulary is dropped with a warning too.
A `list` row may also carry `after` (the id of the task it waits for) or a `body` with an `After:` line, as a `children` row does: `f10 board` reads the dependency from it, and a row with neither has no base.
It may carry `assignee`, the tracker's name for who holds the task, which `f10 board` groups by.
It may carry `created`, when the tracker created the task as an RFC 3339 time, which puts the task under `new tasks` in `f10 board`'s feed for the window it falls in; a row without it never shows there.

`changes` takes one argument, a time such as `2026-12-28T10:00:00Z`, and lists the tasks changed at or after it in `search`'s row shape.
It includes closed tasks, because a task that closed is a change, and each row's `status` is what the task's status is now.
The daemon calls it about once a minute for a project whose f10 web page is open, and never otherwise.
A status changed in the tracker then shows on the page with no reload.
Each call asks from two minutes before the last answer, so a change the tracker lists late is not lost, and a driver may return a task it returned before.
It is optional. A driver that declines it gets its `list` read every five minutes in its place, which sees a status change among the first page of open tasks.
A task that left that page is recorded as closed only where the tracker itself states so. A driver's `read` states no such thing, so with a driver alone a closed task shows as closed at the board's next full read.

`in-status` takes the statuses as arguments, each the tracker's own word such as `Todo`, and lists every open task in one of them in `search`'s row shape.
It is how f10 reads a backlog past the first page that `list` gives, for the tasks that could be done today ([project-setup.md](project-setup.md#candidates)).
f10 calls it on each full read of the board, with the statuses `candidates` names, or with its default words when the project names none.
Match the words without regard to case, and return every page, because f10 asks once.
It is optional. A driver that declines it gets its `list` rows filtered by status in its place, which is the first page of open tasks only.

An `in-status` row, and a `list` row, may carry two more fields that say why a task counts as tied to open work.
`"parent"` is the id of the task it is a subtask of.
`"mentions"` is a list of the ids of the tasks its text names. A row without it has them read from its `body`, where an id in the project's format counts, outside the `After:` line.
A row with neither field is never a subtask or a follow-up.

`me` is how f10 learns who `tracker.create.assignee: me` stands for ([project-setup.md](project-setup.md#kinds-and-new-tasks)).
Print the name your rows carry in `assignee`, in a form your `update --assignee` takes, because the board tells your own tasks by it.
Print one name on one line. f10 never passes the word `me` to a driver.
It is optional. A driver that declines it gets the host's login where the tracker is the host's issues. Elsewhere the task is created with no assignee and a warning.

A `children` row is one subtask linked to the task as its parent.
f10 drops rows whose `state` is `closed`, resolves `id` and `after` to the project's id format, and decides `finished` itself, so a driver returns every subtask it knows:

```json
[{ "id": "ABC-1043", "title": "Add the index", "url": "https://…", "state": "open", "labels": ["draft"], "after": "ABC-1042" }]
```

A `children` row may carry `api_url` too, as a `search` row does.

`after` is optional: a row with a `body` instead has its `After:` line read from it.
`[]` means the task has no subtasks.
Exit `3` declines the verb as for any other: f10 falls back to the host's issues, and where the tracker is not the host's, reads it as no parent link, so `f10 start` runs the id as given.

`parent` is optional, and it is the reverse of `children`: the task one subtask is linked under.
`f10 finish` reads it to learn whether the subtask it finishes is its parent's last open one, so it can offer to close the parent too.
Print the parent's id in any form `f10 task read` accepts, or nothing when the task has no parent.
On a tracker that is not the host's, a driver without the verb reads as no parent link.
Finish then asks nothing about a parent, except for a subtask that a batch started from its parent.

## Creating a task

`f10 task create` runs `create` with the task on stdin: `# <title>` on the first line, the body after it, in markdown.
A tracker whose API takes a markdown string (Notion's `POST /v1/pages` with `markdown`) gets it whole.
The task's properties arrive as flags, and only the ones the caller set:

```
<driver> create [--status <s>] [--priority <p>] [--label <l>]... [--assignee <a>] [--milestone <m>] [--parent <n>] [--after <n>] [--set <key>=<value>]...
```

- `--status` is the tracker's own word for a status, passed as given.
- `--priority` is one of the contract's `urgent`, `high`, `medium`, `low`; f10 has already rejected any other value, so a driver maps it onto its tracker's own.
- `--label` repeats, once per label.
- `--assignee` is the tracker's own name for who holds the task, as for `update`.
  Only a person the caller named arrives here.
  The project's default assignee arrives in an `update <n> --assignee <a>` of its own, after your `create`.
  Text on that update's stderr means the assignee was dropped, so f10 warns that it is not confirmed.
- `--milestone` is the tracker's own name for the milestone the task belongs to.
- `--parent` is the task to link the new one under as a subtask, and `--after` the task it waits for, read from the body's `After:` line, which stays in the body.
  Both are numbers, as every other verb's argument is.
  f10 rewrites that line into a link to the base task before the body reaches you (`After: [FT-12: <title>](<url>)`), using your `read` and `url` for a base it has not read yet; a driver that reads the line itself takes the id from the link text.
- `--set` repeats, once per property, as for `update`.
  Each one names a property the project's driver config knows, and the value to give it.

A property the tracker has no field for is dropped with a warning on stderr; f10 shows a successful `create`'s stderr to the user.
A flag the driver does not know is dropped the same way, on `create` and on `update` alike.
The reason is that f10 adds a property's flag before every driver knows it, and the task must still be created or updated.
Print the new task's id alone on stdout, the number or the prefixed id: f10 prints it back in the project's id format.
Exit `4` when `create` fails before any write, because then no task exists and running it again is safe ([Exit codes](#exit-codes)).
That covers a call you reject yourself, such as an option the property does not have, a missing title or a config error.
A refused option names its value on stderr, as in `--label "refactor" is not an option of "Tags"`.
When that value is a default kind label, not one the project declared, f10 creates the task again without it and warns.
A board with its own fixed labels still takes the task that way.
It also covers one the tracker rejected before acting, such as a validation error or a 429.
A driver tracker takes no `tracker.title` default, unlike the host's issues.
With `tracker.title` declared, f10 takes a leading id off the titles in your `list`, `search` and `children` rows, and collapses a doubled id in your `read` document's `# ` heading to one; on the host's issues, it writes the template onto the title after your `create` and `update`, since a driver has no title verb.

## Commenting on and updating a task

`f10 task comment <id>` runs `comment <n>` with markdown on stdin; a ship run posts what it shipped this way (a report link, a deploy url, a PR, commits).
The contract gives no task state, so only a finish the ledger records stops a comment on a closed task here.
For the same reason, a base that `f10 start` builds on is finished on a driver tracker by its archived plan.
A merged request of the base that is newer than its live plan finishes it too.
Print the comment's url if the tracker gives one; f10 prints it back.

`f10 task update <id>` runs `update <n>` with only the flags the caller set:

```
<driver> update <n> [--status <s>] [--priority <p>] [--label <l>]... [--assignee <a>] [--set <key>=<value>]...
<driver> update <n> --milestone <m>
<driver> update <n> --size <size>
<driver> update <n> --parent <m>
<driver> update <n> --after <m>
```

- `--status` is the tracker's own word, as for `create`.
  `project.md` maps each moment f10 reports to one of those words in `tracker.status`.
  The moments are `started`, `shipped`, `finished`, `dropped`, `duplicate`, `superseded` and `reopened`.
- `--priority` is one of the contract's four levels; `--label` repeats and adds a label.
- `--assignee` is the tracker's own name for who holds the task.
- `--set` names a property the project's driver config knows (a Notion property, a Jira field) and the value to give it.
- `--size` is how big the task is, one of `small`, `medium`, `large` and `very large`, which is one argument.
  It arrives in an update of its own, after a `create` as well, and never in the `create`.
  Text on that update's stderr, a declined `update` or any failure means the size was dropped. f10 then warns, keeps the size on this machine and goes on.
- `--milestone` is the tracker's own name for the milestone.
  It arrives in an update of its own, after the other flags' update, so a driver that fails on a flag it does not know fails the milestone alone.
- `--parent` arrives in an update of its own, after the other flags' update, as a number like `create`'s.
  It links the task under that parent, moving it from a parent it already has, and `--parent ""` takes the task out from under its parent.
  A driver whose tracker has no parent link exits `3` on it, rather than dropping it with a warning.
  The reason is that a dropped link leaves the caller no way to tell it did nothing.
- `--after` also arrives in an update of its own: rewrite the body's `After:` line to name task `<m>`, or drop it for `--after ""`.
  A driver that cannot edit the body exits `3`, for the same reason.

No verb replaces a task's text yet, so `f10 task rewrite` exits 3 on a tracker that only a driver reaches.

Every value is absolute: running the same update twice leaves the task as once.
A property the tracker has no field for is dropped with a warning on stderr, as for `create`.

Where the tracker is the host's issues, a driver that declines either verb (or no driver) leaves it to the host: `gh issue comment` / `glab issue note`, labels and assignee through `issue edit` / `issue update`, and `--status` as close or reopen, the only two states an issue has.
On GitHub a `--set` key names an issue Field of the repository, matched ignoring case.
Its value is converted by the field's type.
Text is taken as given, a number must be one, and a date is written `YYYY-MM-DD`.
A single select takes an option's name, and a multi select takes several joined by commas.
A key that names no field is dropped with the warning and the issue is still created or updated.
A value the field cannot take is refused before anything is created or written, a select's as `--set "Area=Pier" is not an option of "Area"`, followed by its options.
An empty value clears the field on `update`.
A GitHub issue also takes the milestone, and the assignee at `create`, and the `After:` base becomes a blocked-by link.
On GitLab the assignee and the milestone are written, and the `After:` base becomes a linked issue.
`--set` takes GitLab's own keys there, which [`f10 task create`](cli.md#create) lists.
`--parent` there is a GitHub sub-issue link.
GitLab nests no issue under an issue, so `f10 task update --parent` exits 3.
A priority there is the label `tracker.priority` maps the level to, and a size the label `tracker.size` maps it to.

## Exit codes

| code | meaning |
|---|---|
| `0` | it worked; stdout is the answer |
| `3` | this driver does not implement that verb |
| `4` | `create` only: it failed before any write, so running it again is safe |
| anything else | it failed; stderr is shown to the user verbatim |

Code `3` is a normal answer, not an error.
A driver may implement `read` without `search`, and f10 falls back to the host's issues rather than failing; a driver without `branch` gets the default `<ID>/<slug>` branch name.
On a tracker that is not the host's issues (Notion, Jira), a declined `read`, `url`, `index`, `list` or `search` has no fallback: f10 fails, naming your driver, the verb and the command that needs it.
A declined `branch` there names the branch by the bare id, and a declined `children` or `parent` reads as no parent link.
A declined `changes` is never a failure: on the host's issues f10 asks the host what changed, and elsewhere it reads `list` in its place, less often.
A declined `create` falls back to the host's issues where the tracker is the host's; elsewhere `f10 task create` exits 3, and the capture step creates the task through the Create adapter in `project.md`, as it does for a project with no driver.
A declined `comment` or `update` falls back to the host's issues where the tracker is the host's; elsewhere `f10 task comment` and `f10 task update` exit 3, and a ship run puts its shipment in the final report alone.
Code `4` tells f10 that a failed `create` made no task.
So its error carries your stderr without the warning that the task may exist, and the caller fixes the input and runs it again.
On any other verb, `4` is an ordinary failure.
Exit `4` only on purpose, because f10 trusts it to mean nothing was written.
Once the create request was sent, never let a subcommand's exit code pass through (`jq -e` exits 4 on an empty result): map any failure from then on to `1`.
Every other non-zero exit is a real failure, and f10 surfaces your stderr rather than paraphrasing a tracker error it cannot interpret.

## Rules worth knowing

**Read verbs change nothing; write verbs change only the tracker.**
Neither kind acts on the local machine.
A driver prints a url; f10 opens it.
A driver prints a branch name; f10 creates the branch.
That separation is what lets `open` mean the same thing for a task as it does for a pull request, where no driver is involved at all - and it keeps `f10 task open --link` pipeable.
Creating a task is a side effect only the tracker can perform, so it belongs to the driver; opening and branching are the machine's, so they stay with f10.

**Write verbs are not all safe to retry.**
A read can be retried after a 5xx; a `create` or `comment` retried after a 5xx or a timeout can make the task, or the comment, twice.
Retry those only after a failure the tracker reports as rejected before acting, such as a 429.
Treat any other failure as an unknown outcome and say so on stderr, so the user checks the tracker before running it again.
`update` sets absolute values, so a driver may retry it after a transient 5xx.
f10 itself never retries a write verb.
Its own error after a failed `create` or `comment` says the task or comment may exist, except after a `create` that exited `4`.

**Answer within the limit.**
f10 kills a verb that has not exited within `driver_timeout` (30 seconds unless project.md declares otherwise) and fails the command with `<driver> <verb>: no answer within <limit>`; after a write verb the error adds that the write may still have reached the tracker.
A child the driver leaves running (a `curl` in the background) gets two more seconds to release stdout before f10 stops reading it.
Keep your own HTTP timeouts and retries inside that limit, so a slow tracker fails with your message rather than f10's.

**Print the whole task.**
`read` includes the task's comments after its body, as the host path does: an agent reads the task through this verb alone, and a decision made in a comment is part of what it asks.
Put the task's labels or type (a Jira issue type, a Notion select) near the top, as the host path puts them beside the state: fetch reads a bug, a refactor or a spike from them.

**Print markdown, not a rendering.**
`read` writes plain markdown and stops. f10 decides presentation from whether it is writing to a terminal, so the same command serves a person at a prompt and an agent capturing stdout.
A driver that pipes through `glow` or a pager itself breaks both.

**Link images, never inline them.**
Print each image as a link (markdown image syntax, an HTML `<img>`, or the bare url), signed urls included.
f10 downloads every linked image itself and names the local paths after the document, so a driver that downloads or inlines image data duplicates that work and hides the images from it.

## A driver in full

```sh
#!/usr/bin/env bash
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"

case "${1:-}" in
  read)   exec bash "$here/scripts/notion-read.sh" "${2:-}" ;;
  url)    exec bash "$here/scripts/notion-url.sh" "${2:-}" ;;
  api-url) exec bash "$here/scripts/notion-page-url.sh" "${2:-}" ;;
  search) exec bash "$here/scripts/notion-search.sh" "${2:-}" ;;
  branch) echo "ABC-${2:-}/$(bash "$here/scripts/notion-slug.sh" "${2:-}")" ;;
  create) shift; exec bash "$here/scripts/notion-create.sh" "$@" ;;  # stdin passes through
  comment) exec bash "$here/scripts/notion-comment.sh" "${2:-}" ;;   # stdin passes through
  update) shift; exec bash "$here/scripts/notion-update.sh" "$@" ;;
  *)      exit 3 ;;
esac
```

The `*)` arm is the contract's whole growth story: every verb you have not written yet, read or write, declines correctly, so a driver is useful from its first line.
