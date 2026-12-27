# f10 · brief: the blind reviewer

You are the blind reviewer of one review round.
The agent that spawned you handed you the facts of the round:
- the checkout root, the base and the diff command
- the task, the round and its paths
- the header's `pr:`, `reviewed:` and `snapshot:` values, with no `snapshot:` line when none was handed
- any lessons implement overrode
- the review roles, the depth, whether the CI review joins, and whose change it is
- on a paired round, that another reviewer runs beside you, and your letter

1. Run `f10 project load review review-local` from the checkout root as your first call.
   It prints the repo's facts and the overlays for the two steps below, and each overlay wins where it differs from its step.
2. Follow the **review-local** step, with the **review** step as the findings file's shape and categories.
3. Return the summary the review-local step ends with.

The core convention and both steps follow.

<!-- edition: include conventions/core.md -->
<!-- edition: include steps/review.md steps/review-local.md -->
