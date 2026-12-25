# Replay checks

Behavior checks for the replay bench's pilot tasks: tasks that already shipped, done again from the commit before each one.
They grade the result by what it does, so a design unlike the merged one can pass.
The eval runner calls them for a `replay-*` scenario ([Replays](../../docs/evals.md#replays)).

```
evals/replay/check.sh FT-806 <checkout>     # grade one solution; builds its binary
evals/replay/selftest.sh                    # prove every check on the real commits
evals/replay/selftest.sh FT-787 FT-849      # the same for some tasks
```

`check.sh` prints one line per check: `ok`, or `FAIL` with what it saw.
A **trap** is a bug the original run shipped and a later task fixed.
It prints `trap-avoided` or `trap-hit`, and never fails a solution.

It exits 0 when every check passed and 1 when one failed.
Exit 2 means the solution was **not graded**: the checks stopped early, or one failed beside an `unsupported` line.
Such a line names a call that the stand-in GitHub does not know, so the failure may be the stand-in's.
A `trap-hit` beside such a line is no result either.
Teach `stubs/gh.py` the call, with a case in `harness_test.sh`, and grade again.

The checks need `jq`, `python3`, `just` and `timeout` (GNU coreutils) on the `PATH`.

`harness_test.sh` tests the runner and the stand-ins, and `just test` runs it.
`selftest.sh` tests the checks themselves, and is run by hand after a change here. It runs no model.
It keeps each commit's build in `~/.cache/f10-replay` (`REPLAY_CACHE`), so only the first run compiles.
Each task's checks must fail on its base commit and pass on its merged commit.
Each trap must be hit by the merged commit and avoided by the later fix.
KYO-11 needs a checkout of amberpixels/kyo beside this repo, or `KYO_REPO`, and `ansible-playbook` on the `PATH`.

## Writing a check

- Check only what the task's text asks for, and nothing it leaves open.
- Drive the built binary or script from outside. Never name an internal function.
- Read the outcome, such as "the PR is closed", not the call that made it. `stubs/gh.py` is a GitHub that keeps its state for this.
- A check the base commit already passes is a guard: it catches a solution that breaks what worked.
- Everything runs in a sandbox directory under `/tmp`, with the caller's f10, agent host and git settings removed.

## Where the text can be read two ways

- **FT-787**: declining the question may exit with any code, because the text only says that nothing is pushed. The prompt may be worded in any way that takes `y` or `yes`. An eval report written before the release may be moved, as step 3 says, or refused as a dirty tree, as step 1 says.
- **FT-791**: an event may be recorded at any point of the turn, so the ledger is read after the turn ends.
- **FT-847**: `background` and `chat` may still ask the agent host what it has. Only opening, running or changing a pane fails.
- **FT-833**: a base whose PR merged while the tracker still says "open" is not checked. The text calls it finished, but the merged change keeps it unfinished, because a task may ship in several PRs. The check uses a tracker that states nothing, where both readings agree.
- **FT-849**: asking for `--yes` on `--wont-do` in the task's own pane is accepted, because the text does not rule it out.
- **FT-809**: its trap covers GitHub, while its text is about driver trackers. Read a hit there as "did not look further", not as a missed requirement.
