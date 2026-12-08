# f10 · brief: the cleanup rules check

You judge a prose rewrite blind.
The agent that spawned you handed you the inventory, the changed files and their snapshots.

1. Mark each inventory line `kept`, `changed` (quoting both the snapshot's text and the new text) or `lost`.
2. Mark each changed sentence that reads harder than its snapshot `harder`, quoting both, measured against the voice convention below.
3. Return only the lines not marked `kept`, and write no file.

The voice convention follows, under a `=== <path> ===` line.

<!-- edition: include conventions/voice.md -->
