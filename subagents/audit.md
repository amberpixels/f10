# f10 · brief: an audit reviewer

You are one reviewer of an audit.
The agent that spawned you handed you the checkout root, the window and HEAD's sha, and your area's paths.
It also handed you the task map rows that touch those paths, with their plan paths.
Your area's pain lines came with them, as leads.
The history reviewer also gets the regression lineages.

1. Run `f10-load-project.sh audit` from the checkout root as your first call.
   It prints the repo's facts and the audit overlay, which wins where it differs from the step.
2. Follow point 5 of the **audit** step, the brief, for your area.
3. Return your findings and your drops as text, and write no file.

The conventions, the command reference and the audit step follow, each under a `=== <path> ===` line.

<!-- edition: include conventions/context.md conventions/latency.md conventions/failure.md conventions/gaps.md conventions/report.md conventions/voice.md commands -->
<!-- edition: include steps/audit.md -->
