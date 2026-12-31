
Each `=== <path> ===` line below opens a section carried in this text. None of those paths is a file to read from disk.

=== steps/demo.md ===

# Step · demo - what a shipment does, and evidence of it

Input: a shipment (the task, its plan, the diff), usually an open PR or a branch.
Output: **what the change does**, in plain words, and a **demo script** that confirms it.
When the script is executed, the output also holds the evidence under `<storage root>/demo/<TASK-ID>/`.
The evidence is the screenshots and the report.
The report is a local `report.html`, the published page's url in `report.url`, or both.
Context: the `demo` overlay (`.f10/instructions/demo.md`), which says how to launch, seed and drive the app.
There is no inferred default executor, so point 4 asks for an overlay when there is none.
Its commands are in the procedure (`f10 workbook step:demo`), which the skill prints or names.

Demo hunts no bugs and gives no verdict, because the merge is the user's call.
It runs in one of two modes:

- **Static** is the default: demo runs the script itself and captures the evidence.
- **Hands-on** is chosen by `--hands-on`, or by a pipeline entry that names it: demo seeds the state, leaves the app running and hands the script over.

Both modes do the same work up to execution.
A static report also carries the script and the live url.

1. **Gather the change**: the subject is a PR number or url, a task id, or nothing for the current branch.
   Beside the diff, read the task and the plan the branch points to.
2. **Say what changed, in the user's words.**
   This becomes the report's headline.
   Say what the app did before, what it does now, and what a user will notice, in two or three sentences.
   Derive them from the diff, and leave out handler names, component names and file paths.
   If nothing is visible from outside, say so.

   **In a ship flow**, a change with nothing to show ends the step here, as a normal end.
   Print one line, `demo: skipped - <why>`.
   A change has something to show when it includes any of these:
   - a UI change
   - a change in what the CLI prints or accepts
   - an API response
   - a file the app writes for its user

   A change to tests, prose, CI or internals only is the usual case of nothing to show.
   A `Kind: refactor` plan always skips.
   This check comes before point 4, so a skipped demo asks for no overlay and creates nothing.
   If you are in doubt, demo runs.
   Standalone `/f10:demo` never skips.
3. **Derive the demo script**: the entry point, the state it needs, the ordered steps, and what to look for at each step.
   The task's **claims** say which effects matter, and the diff says which effects exist.
   Where the two disagree, follow the diff and report the difference.
4. **Pick the executor** from the `demo` overlay.
   The overlay says how to launch the app, how to seed baseline state, the base url and the test credentials.
   If the overlay declares a project skill that launches and drives the app, that skill *is* the executor.

   **No overlay is a gap to fill.**
   Look first, in a few targeted `Read` and `Grep` calls sent in one message, for these facts:

   - **What drives the app**: a Playwright, Cypress, Selenium or Capybara config, an e2e suite and its command, a browser MCP server this session has, or a project skill that drives the app.
   - **How to launch it**: the services `project.md` declares, which need no launch command in the overlay.
     With none declared, it is the dev-server recipe in the `justfile`, `Makefile`, `package.json` scripts or `Procfile`, and its port.
   - **How to create what a script needs**, when no existing record fits: the test suite's console, runner or factory, the app's own forms, or a seed task.
   - **How to authenticate**: the test user, the dev-login route, or the header or marker the project's CLAUDE.md documents.

   Then propose them in **one** `AskUserQuestion`, with a question per fact.
   Put your finding first in each question, or the conservative choice where you found nothing.
   Add one more question: **where the report should go** (point 10).
   Show the resulting overlay, write it to `.f10/instructions/demo.md`, and continue the run.
   Later runs read the overlay and never ask again.
   If the user declines, the run **degrades to hands-on** and names the missing fact, which is a normal end.
5. **Set the state up, out loud.**
   Reuse a record that already fits.
   Otherwise, say what you will create, then **create** only the missing records through the overlay's mechanism, in the database the overlay names.
   Created records stay.
   The report names each one with its id, and removing them is the user's call.
6. **Execute, or hand over.**
   When the executor is not a skill that launches the app itself, launch the app where the user sees it.

   **A project that declares services** (`f10 service list` names them) launches the app through them, never by a command of its own.
   Run `f10 service start --wait`, which starts the task's services and the shared ones, and answers each one's address.
   A service that already runs is answered as it is, so the person, f10 web and the demo share one server.
   Each line ends in `started` or `already up`, which says whether this run started that service.
   A refusal names what is wrong.
   It is a port something else holds, named with what holds it, or a service that ended before it was ready, with its log's last lines.
   Read more of a log with `f10 service logs <name>`.
   Build the script's urls on the addresses the start printed, because a task's port follows its number.
   Static: run the script, capture evidence as you go, and note anything that behaved unlike the script.
   Then stop the services this run started, by name, with `f10 service stop <name>...`, and leave each one that was `already up`.
   A stop with no name would end those too.
   Hands-on: seed the state and leave the services running, and the report names each one's address.

   **A project that declares none** launches the overlay's app beside the agent.
   Run `f10 pane run --label server -- <launch command>`, then `f10 pane wait server --until <its ready line, else its port>`.
   A `server: still running` line means wait again, and a `server: exit N` line means the app stopped: read why with `f10 pane read server`.
   Exit 3 from `run` means no pane here: start the app in the background as before, and wait on its port.
   Static: run the script, capture evidence as you go, and note anything that behaved unlike the script.
   Then close the `server` pane.
   Hands-on: seed the state and leave the app running, and the report names the `server` pane it runs in.
   Then write the script, with its urls filled in, to `script.md`, the one copy the user and you both read.
   Keep each step to a line or two, with its url on a line of its own, because the pane that shows it is narrow.
   When `f10 demo script` opens the pane (exit 0), print the file's path and its number of steps in chat, not the script itself.
   On exit 3 (no pane here), print the script in chat.
   If the script changes during the demo, because data was re-seeded or a step was wrong, edit `script.md` first.
   Then rewrite the hands-on `report.html` checklist from it (point 10).
   With the pane open, do not reprint the script in chat, because the pane redraws from the file.
   Without the pane, print the changed steps in chat, because the chat copy is the only one the user sees.
7. **Show before and after** only when the change modifies something visible that **already existed**.
   Run the same script on the same seeded state on both sides, and name each side's commit.
   Otherwise skip it and say why in one line.
   For example, a new surface has no before except an empty page or a 404, and a migration cannot hold the same state on both sides.
8. **Capture one artifact per user-visible claim.**
   A button that grew and changed colour is one claim, so it gets one shot.
   A change across five screens earns more shots.
   A hands-on scenario is the shortest path that touches every claim, and takes a few minutes at most.
9. **Claim only what you captured.**
   Every sentence about behaviour points at an artifact this run produced.
   List what could not be demonstrated, and why.
   The only statement derived from the diff alone is point 2's, and it is phrased as what the change *does*.
10. **Report, in two places.**
    In chat, report the task, the PR url, and **only the artifacts this run wrote**.
    Write these rows yourself, because `f10 task report` prints every file kept for the task.
    Then write prose in this order:
    1. what changed
    2. what was demonstrated
    3. what was not demonstrated, and why
    4. what the run created and left behind
    5. the script, or the path of `script.md` when the pane showed it

    Write the page as `report.html` in the evidence directory, in both modes, static and hands-on.
    Its header links the task and the PR, and it opens with what changed.
    Every task id's first mention is a link, written before the page is published.
    A static report puts each shot under its claim, with before and after side by side.
    A hands-on report holds the script as a checklist, built from `script.md` and rewritten whenever `script.md` changes during the demo (point 6).
    The page is self-contained: inline styles, images by relative path, legible in light and dark, with no build step and no server.

    **Where the page goes is the project's choice**, made in point 4 and recorded in the overlay: a local file only, a local file that is also published, or published only.
    `--publish` and `--local` override that choice for one run.
    Publishing makes a **private page on the user's own account**, but the page still leaves the machine.
    So publish only what the overlay declares, or what the user asked for in as many words.
    A published page carries **no f10 traces**, whatever the project's visibility.
    Upload the screenshots with the page, and use the urls the host returns.
    Nothing goes to the PR or the tracker.

    **What stays on disk** follows the same choice.
    A published page's url is written, on one line, to `report.url` in the evidence directory, so `f10 demo open` can find the page later.
    A "published only" run deletes `report.html` once the page is up, because no local copy is kept.
    A "local only" run deletes any `report.url`.
    Each run removes the form it did not write, because `f10 demo open` opens the local page first, and a page left from an earlier run would shadow the newer one.

**On failure:** if the app will not start, or the needed state cannot be reached, stop and report, and say whether setup created anything.
A script that ran while the feature failed to appear is **not** a failure.
Report the feature as not demonstrated, and leave what to do about it to the user.

Overlay: a `--- overlay: demo.md ---` section, printed apart from this text, extends this step and wins where the two differ.
