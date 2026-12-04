# EV-2: List folders with their note counts

OPEN · created 2026-12-04

A mirror setting up for the first time has no way to see which folders exist. Add `GET /folders`, which answers a JSON object of each folder's name to its note count, read from the store under its lock.

## Done when

- `GET /folders` after two saves to `work` and one to `home` answers `{"home":1,"work":2}`.
- A test covers it, and an empty store answers `{}`.
