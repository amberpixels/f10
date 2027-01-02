Every f10 screen answers one question first: whose move is it?

## Principles

- **Your move first**, then what agents do, then what waits on others.
- **One project at a time.** No view spans projects.
- **One action per row.** The rest is in a menu or on the task's page.
- **Say a fact once.** No PR title that repeats the task's, no tracker status beside f10's step.
- **Colour only where something needs a person or an agent.** The exception is a state, such as done or merged, and it always has a word or an icon.

## Look

A calm 90s desktop. Buttons are keys, progress is blocks, lists are striped. The page is a sheet, and its row in the sidebar runs into it, like a folder tab turned on its side.
No pills, no gradients, no cards in cards, no pixel fonts.

## Colour

- `accent`, yellow, is **you**: your move's mark, the tab of the panel that needs you, the one primary key, the number on the bell. Always a fill under `accent-text`, never the colour of words.
- `agent`, blue in light and cyan in dark, is **an agent**.
- An empty, dashed block in `muted` is **anyone or anything else**.
- `ok`, `warn` and `bad` are states, always with a word or an icon.
- `frame` is the top bar and the sidebar. `bg` is the page. `surface` is panels, keys and inputs.
- Titles and links are `text`. Ids and second lines are `muted`.

## Links

| looks like | opens |
|---|---|
| id, then title | the task, in this tab |
| tracker's mark, name, arrow | the task in its tracker, in a new tab |
| host's mark, PR # or MR !, checks, arrow | the request, in a new tab |
| window, address, arrow | a running app, in a new tab |
| underlined words | another page or file of f10, in this tab |
| icon, words, arrow in a text | what the address is, in a new tab |

An arrow means the link leaves f10.

**A document is read over the page, and a task is worked on on its own page.**

- Every file of a task but its demo opens in a wide SidePanel, and so do an explain and an audit. The page under it stays as it is.
- So does a task that is only mentioned, in a short version that changes nothing. A mention is a task in running text, or the task that an agent, a question or a server belongs to.
- A task that heads a row of a list of tasks opens its own page. A demo has its own page too, because it is a page of screenshots.
- Every link holds the address of the full page, so a click with a key held opens that.

No text shows a bare address: a link without words of its own gets the short name it has everywhere else.

## Type

- Atkinson Hyperlegible Next, and Mono for what a machine wrote: ids, commands, paths, logs.
- 400 to read, 600 for names, 700 for titles. Nothing under 13px. Inputs are 16px, so a phone does not zoom.
- One `title-page` per page.

## Shape and space

- `space-2` pads a row, `space-5` a panel, `space-6` separates sections.
- `radius-m` on keys and inputs, `radius-l` on panels, the sheet and the row that runs into it, `radius-s` on blocks.
- Rows alternate with `stripe` under a head in `raised`, with no lines between them.
- `shadow-key` is a key's lower edge, gone while pressed. Only what floats has `shadow-menu`.
- Every control is 36px tall, 44px on a phone: keys, inputs, a Select, a Segmented. Two in one row then line up. Only the `large` key is taller.
- What drops from a control starts 4px under it.
- Only the mark of something running and a Skeleton move, and both stop with reduced motion.

## Alignment

- What is read together in one row shares a baseline, such as an id and its title. In the bars everything is centred.
- In a row of a list, what is read across stands on the title's line: checkbox, id, title, priority, links.
- Only the key and its menu are centred, on the row's first two lines. They stay there however long the row gets.
- Two lines is a row's least height. It grows for a long title or an extra fact, and those are never cut.
- A move is one line. The titles of the tasks it names are cut first, then its words, and never an id.
- Every link and every column has its place, taken or not.
- Under 1024px the columns stack under the title. There a move may wrap, and what is not there leaves no gap.

## Accessibility

- Text holds 4.5:1 on the grounds its token names; control edges and the focus ring hold 3:1. In both themes.
- Colour never stands alone.
- Everything works with the keyboard. Focus is a 2px `focus` ring, 2px off the control.

## Words

- Sentence case, "you", plain hyphens, no emoji.
- A button is a verb: "Merge and finish".
- A move says what and why: "Review it again: 1 commit came after the review".
- An error says what happened, then the fix.
- "6 min ago" within a day, a date after.

## Mark

A white F10 key, at the start of TopBar and on the app icon.
The marks of GitHub, GitLab, Notion and Linear are simplified, in one colour, and only show where a link goes.
