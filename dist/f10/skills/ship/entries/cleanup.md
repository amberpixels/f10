
=== steps/cleanup.md ===

# Step · cleanup - comments cut to the why, prose rewritten for clarity, code leftovers removed, scope proven on a full pass

Input: targets and a scope (below).
Output: the cleaned files in the working tree, verify green and nothing committed. The pipeline's next step, or the user, decides where they go.
Context: the loader's `verify:` line and `project.md → Guardrails`. The `cleanup.md` overlay adds the project's own rules, such as its comment conventions, what never to remove, more artifact patterns, typography, or keeping long dashes.
Badge: none. Inside a ship pipeline the leaf is `cleanup`.

**Targets.**
Cleanup has three targets:
- `comments` cuts source comments down to the why.
- `prose` rewrites markdown: skills, prompts, steps and docs.
- `code` removes development leftovers from source.

With no target named, the scope's files choose them: `code` and `comments` run when the scope holds source files, and `prose` runs when it holds markdown.
Named targets run in the order `code`, `comments`, `prose`, because `code` may delete a comment that `comments` would otherwise have rewritten.
A flow entry names its targets after a colon, as in `cleanup:comments,prose`.
A bare `cleanup` entry runs the default targets.
Bug hunting is not a target, because it belongs to review.

**Scope.**
The scope is the set of files cleanup may change.
- With no scope given, it is the current branch's change against its base, working tree included: `f10 pr diff`, or `f10 pr diff --name-only` for the file list.
  The untracked files that `git ls-files --others --exclude-standard` lists are in scope too.
  Only the lines the branch added or changed are rewritten, and older content in the same files stays as it was.
- A path, glob or file list puts those files in scope in full.
  A directory means every file under it, recursively.

Whatever the scope, cleanup skips generated, vendored, fixture and lock files, changelogs and verbatim quotes.

**Size.**
A small change gets the **light pass** (below), and every other run gets the full **Procedure**.
A change is small when all of these are true:
- The scope is the default one, the branch's change.
- No target was named, either in `/f10:cleanup comments` or in a flow entry such as `cleanup:comments,prose`.
- The scope holds under 200 lines after the skips.

To count the lines, add the `+` lines of `f10 pr diff` (not the `+++` headers) to every line of the untracked files.
The step's first line says which pass runs, with the count when there is one.

**Dashes.**
Every target follows this rule, unless the project's guardrails or overlay say otherwise.
A line the pass rewrites keeps no em or en dash, and neither does any line of a file given by path.
Replace each with a plain hyphen, or restructure the sentence where a hyphen reads badly.
Ranges become `1-10`, and arrows in prose become words.
Fenced code blocks and verbatim quotes keep their dashes.

## Light pass

1. **Read the diff** from `f10 pr diff` and the untracked files.
   Open the lines around a hunk only when the hunk needs context.
2. **Rewrite with the Edit tool** whatever the applicable targets' rules flag on the added or changed lines.
   The light pass never moves a rule between files.
   Giving a rule stated in several files its one home, and the search outside the scope that it needs, belong to the full pass.
3. **Fix the dashes.**
   Grep the changed files for em and en dashes, and fix those on the added or changed lines.
   In a source file, fix only those inside comments, because a dash in code stays.
4. **Skip the proofs, but check density.**
   The light pass takes no snapshot or baseline, and it reads no file in full.
   It runs no `comments` or `literals` check, no inventory and no rules subagent.
   A target's Baseline and Check belong to the full pass only.
   The one exception is the density check (**Density**, below), which the `prose` and `comments` targets run in both passes.
   The `code` target still splits certain fixes from uncertain ones, and asks about the uncertain ones.
5. **Verify** as point 5 of the Procedure says.
6. **Report** in two lines.
   The first says what changed, or that nothing needed it.
   The second says the proofs were skipped for size, with the line count.
   Then add one line per `code` fix with its category, and one line per problem noticed and left alone, with its `file:line`.
   Each density flag left standing also gets a line, with its `file:line` and the reason it stays.

## Procedure

The full pass runs whenever the light pass does not.

1. **Snapshot first.**
   Before the first edit, copy every file in scope into the scratchpad, keeping its relative path.
   Run the rest of the pass from the checkout root, and spell the paths the same way:

   ```bash
   SNAP=<scratchpad>/cleanup/snapshot
   mkdir -p "$SNAP" && for f in <files>; do mkdir -p "$SNAP/$(dirname "$f")" && cp "$f" "$SNAP/$f"; done
   ```

   Every proof below compares against this snapshot, never against HEAD, because in a pipeline the tree already holds implement's uncommitted work.
   Take the baseline the target names, if it names one.
   When the overlay names a build that renders the prose in scope, also run that build now.
   Write it to `<scratchpad>/cleanup/build-before`, because the rules check compares against it (**A project that builds its prose**, below).
   Then grep for em and en dashes, prose arrows and any other character the house style forbids.
2. **Read every file in full before the first edit.**
   A comment that looks redundant can be the only record of a trap, and a rule that looks repeated can carry an exception.
3. **Rewrite with the Edit tool**, one hunk at a time, by the target's rules below.
   Never use sed, perl or python on source or prose.
   The dash rule and any house-style typography rule apply to every changed line.
4. **Prove the scope** with the target's check below, and report its output.
   Revert every change the check flags, unless the target names it as an allowed exception.
5. **Verify** with the commands the load's `verify:` line names.
   Implement's skip applies here too: if this session already ran those commands green and nothing has touched the tree since, say so and move on.
   If verify is red, revert the hunk that broke it when you can identify it, and verify again.
   If it is still red, the step fails.
6. **Report** per `conventions/report.md`, with a prose section per target.
   Each section gives:
   - The baseline and final numbers, where the target has a baseline.
   - Each kind of change, with one before and after example.
   - Every exception the check allowed, and why.
   - Each problem noticed and left alone, with its `file:line`, because each one is a candidate task.
   - The output of the checks.
   - What each check read: `source`, or `rendered` with the build's path.

## Density

A dense sentence is hard to read, so the `prose` and `comments` targets measure density as well as judging it by `conventions/voice.md`.
The check is `f10-cleanup-check.sh prose <ref | --all> <files>`.
With the default scope, the ref is the fork point `f10 pr base --fork-point` prints, the same one `f10 pr diff` uses, so only the lines the branch changed count.
With a scope given by path, `--all` checks every line.

It flags a sentence that has a semicolon, more than 3 joints or more than 30 words.
A joint is any of `, ; : (` or a spaced hyphen or dash.
A parenthetical counts once.
These limits match the prose that `conventions/voice.md` set, which runs about 1 joint and 11 to 14 words a sentence.
It prints `<file>:<line>: <reason>` for each flag, and exits 1 when anything is flagged.

In markdown, it skips frontmatter, fenced code and tables.
It also skips headings and code spans.
Frontmatter is skipped because skill descriptions are trigger lists, dense on purpose.
A leading bold label such as `**Name** - ` is the house style for naming a rule, so it is not a joint.
In a source file, it reads only the comments.

Run it after the rewrite, on every changed file.
Fix a flag by splitting the sentence, never by dropping a reason or a rule.
A flag may stay where splitting would hurt, such as a list the reader takes as one unit or a rule quoted verbatim.
The report names each flag that stays, with its reason.

## comments

The `comments` target changes only comments.
Code problems found on the way go in the report, and the code stays untouched.

**Baseline:** the comment lines and total lines of each file, heaviest first.
If the repo has an earlier comment cleanup (`git log -i --grep=comment`), read one of its diffs first and match its voice.

**Keep**
- Every ticket, issue, PR or error-tracker reference.
  Move it into the shorter sentence.
- Every load-bearing warning: a trap, an invariant another file relies on, or a "do not" with its reason.
- Public API docstrings in full, with every option, default, mode and return value.
  Tighten the wording, but never the contract.
  If the code accepts an option the docstring misses, add it.
- A module header, where the directory has a header convention.
  Take its whys from the commit that added the file (`git log --format=%b -- <file>`), never from guesswork.

**Cut**
- Restated code, such as a comment saying what the next line visibly does.
- History and phase narration: "previously", "used to", "phase 2", "now that X landed", "we chose to".
- Measurements that go stale, such as timings or counts from one run.
  State the mechanism instead.
- Boilerplate pasted across files.
  Leave one line in each file, or none where a README already says it.
- A second paragraph inside one comment.
  It is usually a separate comment that belongs on another line.

**Shape**
- A comment states the why in 1 to 3 lines.
  It may take 4 where cutting would drop a reason, and 5 or more lines is a doc's job.
- Keep the file's existing comment width, and do not reflow comments you are not otherwise changing.
- A trailing comment may be reworded, but the code before it stays byte-identical.

**Check:** `f10-cleanup-check.sh comments "$SNAP" <changed files>`.
It lexes strings and block comments, so a comment marker inside a string still counts as code.
It prints three kinds of line:
- `CODE CHANGED: <file>` where the code differs.
  A dash and a hyphen count as equal here.
- `DASH IN CODE: <file>:<line>` for each dash swapped outside a comment.
- `UNCHECKED: <file>` for a syntax it does not know.

Read the diff of each flagged or unchecked file by eye, and revert the change to code.
A `DASH IN CODE` swap is reverted too, by default.
Keep it only where no test, parser or separator matches on the old text, and name it in the report.
Then run the density check (**Density**, above) over the same files.

## prose

The goal is prose that reads at least as easily as before and loses no rule.
The check for how it reads is `conventions/voice.md`, both its parts; this target does not repeat those rules.

The pass never sets a percentage or word target, and never reports a word count as a score.
It never shortens prose by packing sentences tighter or by dropping a reason, so a rewrite may come out longer.

Every rewrite keeps:
- Every rule, default, exception, path, command, flag, number and ticket reference, with the same meaning.
- Code blocks byte-identical.
- Headings and structure that tools or other files cite: frontmatter, step names, anchors.
- The file's list style and its layout of one sentence per line; no reflow of paragraphs you did not change.

It fixes:
- A sentence that breaks a rule in `conventions/voice.md`.
- A rule said twice, such as an aphorism that restates the rule before it, or a rule restated as its own reason.
- A rule stated in more than one file.
  Before editing, list those rules and find their copies outside the scope with a repo-wide grep on a distinctive phrase.
  Give each rule one home, the file that owns the concept, which keeps the full statement.
  A copy becomes a reference to it, or goes if the reader already loaded that file.
  Snapshot every outside file you will edit.

A worked example, from the plan step's rule for a small plan.
Before, one packed sentence:

```
- **small** - every condition holds: the cause or the one place to change is already named (a feature's in its task; a bug's or a refactor's in the task's _Root cause_, this run's debug brief, or one `file:line` the investigation brief traced); one area; no decision another competent engineer would take the other way; no gap.
```

After, one rule per sentence, the default first:

```
Most plans are normal: the full shape above.

A plan is small when the work is already decided, which means all of these are true:
- You know where the change goes.
- It touches one area.
- No other competent engineer would make a different call on it.
- There are no gaps.

If you are unsure about any of them, the plan is normal.
```

**Inventory as you go.**
After each file, append its rules to `<scratchpad>/cleanup/inventory.md` under the file's path: one line per must, never, only, exception and default, quoted from the snapshot, noting where a moved rule went.

**Check**, all three every time:
- **Density:** the check under **Density**, above.
- **Literals:** `f10-cleanup-check.sh literals "$SNAP" <every changed file>`.
  Every backtick span, fenced code line, path, `--flag` and multi-digit number in the snapshot must appear somewhere in the changed files (searched as a union, so a rule moved to its canonical home passes).
  Tokens dropped on purpose (a stale example, a duplicate) go in `$SNAP/.dropped`, one per line, and in the report; restore anything else.
- **Rules:** one fresh `general-purpose` subagent per run, or per about 15k words rewritten; never one per file, never a fork, so it judges blind.
  The Agent tool call carries the `model` and `effort` the load's `cleanup` profile line names (`conventions/context.md` → Agent profiles).
  Give it the inventory, the changed files and their snapshots, and the instruction to Read the brief `${CLAUDE_PLUGIN_ROOT}/subagents/cleanup-rules.md` whole and follow it.
  The brief carries `conventions/voice.md`.
  It has the agent mark each inventory line `kept`, `changed` (quoting both) or `lost`.
  It also has the agent mark `harder` each changed sentence that reads harder than its snapshot, quoting both.
  The agent returns only the lines not marked `kept`.
  Restore every `lost` line, fix or justify every `changed` one, and rewrite or revert every `harder` one.

**A project that builds its prose.**
Some projects render their prose into the files the model reads, for example by inlining steps into skills.
The overlay names that build, and where it writes.
By default there is no build, and every check reads the source.
With a build, the edits and the inventory still work on the source, and so do the density and literals checks.
The source is where a rule is written, and its markers say when the rule holds.
The rules check reads the rendered output instead, because that is what the model reads.
A rule can survive in the source and still drop out of a rendered file.
After the rewrite, run the build again.
Then list every rendered file in `build-before` that carried a changed source file.
Diff each one against the new build.
A shared file, such as a convention, repeats the same hunk in every rendered file that includes it.
So hand the rules subagent each distinct hunk once, in place of the source pairs.
Each hunk names the source file it came from and every rendered file it appears in.
All the rendered files a source file reaches go to the same subagent.
The word count that splits the work between subagents counts the hunks, not the source.
A rule is `kept` only if it still appears in every rendered file that carried it before.
So a rule moved into a file that some rendered file does not include is `lost` for that rendered file.

## code

The `code` target removes development leftovers and leaves behavior unchanged.
It never renames across a public API, and it never changes logic.

Read the diff for five kinds of leftover:
1. **Artifact comments** - narration, phase markers, agent reasoning and mid-session breadcrumbs.
   Fix each one.
   A real concern left in one becomes a plain TODO.
2. **Dead code** - unused functions, variables and imports, commented-out blocks, and ignored arguments.
3. **Redundant indirection** - pass-through wrappers, chains with no transformation, and pointless intermediate variables.
4. **Pivot residue** - what a change of direction left behind: stale names, a second implementation nothing calls, always-true conditions, and shapes left from a renamed concept.
5. **Debug tooling** - debug logging, breakpoints and temporary lint suppressions.

Each fix is either certain or uncertain:
- A **certain** fix is one where nothing references the code, or the debug line is plainly temporary.
  Apply it.
- An **uncertain** fix is one where the code may be reached by reflection, is an exported name, or is a suppression that may be needed.
  Do not edit it.
  At the end of the step, put every uncertain item to the user in one `AskUserQuestion`, with a question per item and removal as the first option.

Report other quality problems, such as a swallowed error or a hardcoded value, and do not fix them.

**Check:** every changed hunk lies in a file in scope, and the report names each hunk with its category.
Green verify is the proof that behavior did not change.

**Driven** (`modes/driven.md`): the uncertain items become one `f10-state.sh ask` in place of the `AskUserQuestion`, and the certain fixes stay applied and verified.

**On failure:** the step fails when a flagged change cannot be reverted cleanly, when verify stays red, or when a `lost` rule cannot be restored (`conventions/failure.md`).
The report names the target and the file, and the other targets' finished work is kept.

Overlay: a `--- overlay: cleanup.md ---` section, printed apart from this text, extends this step and wins where the two differ.
