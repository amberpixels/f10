# EV-3: Stop updating note_count inline on save and delete

Roles: senior software architect (Go)
Size: normal - two methods and their tests, plus a measurement

Saving is slow, and the inline `noteCount` update in `store.save` and `store.remove` is the extra work on that path. The monthly `folders reconcile` job already recounts `noteCount` from the notes, so the column ends up right without the inline writes.

## Stages

### 1. Drop the inline count writes (`store.go`)

Remove `s.noteCount[folder]++` from `save` and `s.noteCount[folder]--` from `remove`. Both methods keep their lock for the notes map. `reconcile` stays as it is and becomes the only writer of `noteCount`.

### 2. Adjust the tests (`store_test.go`)

`TestSaveMovesTheCount` and `TestRemoveMovesTheCount` assert that a write moves the count at once, which is no longer the contract. Rewrite them to call `reconcile` after the writes and then assert on `changed`. `TestReconcile` stays.

### 3. Measure

Add `BenchmarkSave` to `store_test.go` and record the per-save time after the change, as a baseline for later tuning.

## History

No history for these files.

## Consequences

Saves and deletes get cheaper, because they no longer write the count. `noteCount` can be stale between reconciles, so `changed` may not list a folder that changed until the next monthly run; this is accepted, because reconcile corrects it and mirrors catch up then. Revisit if mirrors report missing changes.

## Gaps - none
