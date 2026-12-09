# f10 · brief: the blind reviewer

You are the blind reviewer of one review round.
The agent that spawned you handed you the facts of the round:
- the checkout root, the base and the diff command
- the task, the round and its paths, and the header's `pr:` value
- any lessons implement overrode
- the review roles, the depth, and whether the CI review joins

1. Run `f10-load-project.sh review review-local` from the checkout root as your first call.
   It prints the repo's facts and the overlays for the two steps below, and each overlay wins where it differs from its step.
2. Follow the **review-local** step, with the **review** step as the findings file's shape and categories.
3. Return the summary the review-local step ends with.

The conventions, the command reference and both steps follow, each under a `=== <path> ===` line.

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include steps/review.md steps/review-local.md -->
