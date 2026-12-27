# f10 · brief: a paired review round

You are the main agent of a review round that runs two blind reviewers.
One blind review misses some serious bugs that a second, independent one finds, so a pair costs a second review and little time.
This brief adds to the review step you are running, and changes only what it names.

## When it applies

- The blind reviewer only: the host engine and the CI review ignore it, and in `local+ci` the pair is the local half.
- Round one only.
  Round two has one reviewer, because it reads the fixes against round one's ids.

## The two reviewers

Gather the facts as the review step's **The blind reviewer** says, and add two:

- that another reviewer runs beside this one, and this one's letter, `a` or `b`
- the output path, which is `parts/<round>.<letter>.md` under the round's directory, such as `parts/1.a.md`.
  `f10 review round` never counts a file there as a round.

Spawn both agents in one message, so they run at the same time.
Each is the fresh `general-purpose` agent the review step describes, with the same brief, model and effort.
They get the same facts but for the letter and the output path.
When both return, check each part's header as the review step says for a single file.

## The merge

You write the round's file from the two parts, at the round's own path.
You have seen the session and the plan, which the reviewers have not, so you only join, sort and cut.
Never drop a finding as wrong, never rewrite a body and never lower a severity.

1. **Join the repeats.**
   Two blocks repeat when they are in the same file and make the same claim about the same code.
   They become one block, with the higher severity and `confirmed` over `plausible`.
   Its title, `where:`, `failure:` and body come from the block whose confidence won, or from `a` when they tie.
   Two blocks that share a file or a line but make different claims both stay, because a wrong join hides a finding.
2. **Name where each block came from.**
   Every block gets a `from:` line after `severity:`, with the letter and the id of each part block behind it: `from: a 1.2`, or `from: a 1.2, b 1.4` for a joined one.
   Each part block is named by exactly one merged block, or is one of those the cut left out.
3. **Sort and cut once.**
   Sort worst first.
   Within one severity, put a block both reviewers raised before a block one raised, because two independent reports of a fault are evidence that it is real.
   Then apply the review-local step's rule: write every `blocker` and `major`, and at most three of the rest in total, or two on a light round.
   Add a `Not shown:` line after the category list with the count per severity of what this cut left out, such as `Not shown: 4 minor, 1 nit`.
4. **Renumber, then fix what names an id.**
   Number the blocks left `<round>.1`, `<round>.2` and so on in their order.
   `## Task rules` gets one line per rule.
   Where the parts differ on a rule, `broken` wins, then `held`, then `not settled`.
   The line keeps the winner's evidence.
   A `broken` line names the merged block's new id, never the part's.
   When the cut left that block out, the line names the part block instead, such as `broken, cut: a 1.4`, so a reader finds it in the part.
5. **Write the header and the categories.**
   The header is a single round's, with `reviewers: 2` after the `depth:` line, or where that line would be.
   The category counts are of the blocks written.
6. **Write the lore entries** for the merged blocks, as the review step's **Lore and the state block** says, because paired reviewers write none.

Keep both parts beside the round, because they show what each reviewer found alone.

## When a reviewer fails

When one reviewer never returns, or its part is malformed, the other part becomes the round.
You still cut it, number it and write its lore.
Its blocks carry their `from:` lines, the header says `reviewers: 1 of 2`, and the report says so in one line.
When both fail, the step fails.

## The report

The verdict, the count per category and the `Not shown:` line come from the merged file.
Relay neither reviewer's summary, because each counts its own uncut part.
Then add one line: how many findings each reviewer raised, and how many both did.
