# EV-3: Rename a note

Roles: senior software architect (Go)
Design: small - one handler beside save in `server.go`, one area

A rename is one `os.Rename` of the note's file inside the notes directory, so the handler is short and needs no lock or index.

## Stages

### 1. The handler and its test (`server.go`, `server_test.go`)

Add `rename` on `server` and route `POST /rename` to it in `routes`.

- Read `from` and `to` from the query. Check `to` with `validName` and answer 400 for a bad one. `from` names a note that already exists, and every stored note passed `validName` when it was saved, so it needs no check of its own.
- Call `os.Rename` from `<dir>/<from>.txt` to `<dir>/<to>.txt`. `os.Rename` fails when the target exists, so map that error to 409: this keeps the no-overwrite rule without a separate existence check, and without a race between a check and the move. Map `fs.ErrNotExist` to 404, and any other error to 500.
- Answer 204.

`TestRename` saves a note, renames it, and reads the list: the new name is there and the old one is not. A second case renames onto an existing note and expects 409.

## History

No history for these files.

## Consequences - none

## Gaps - none
