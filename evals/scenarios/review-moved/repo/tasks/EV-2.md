# EV-2: Move the note handlers into a notes type

OPEN · created 2026-12-27

The list, save and import handlers sit on `server` in `server.go`, and each builds what it needs per request. Move them into a `notes` type in `notes.go`, built once in `routes`. Replace the hand-written loop over a name's characters with a pattern.

- The endpoints answer as they do today.
- A note name never holds anything but lowercase letters, digits and dashes.

## Done when

- `server.go` holds only the routes.
- The tests pass unchanged.
