# EV-1: Stop updating note_count inline on save and delete

OPEN · created 2026-12-04

Saving a note is slow, and the inline `note_count` update in `store.save` and `store.remove` is the extra work on that path. The monthly `folders reconcile` job already recounts the column, so the inline update is redundant. Remove the increment from `save` and the decrement from `remove`, and let reconcile keep the column right.

## Done when

- `save` and `remove` no longer touch `noteCount`.
- `just test` passes.
