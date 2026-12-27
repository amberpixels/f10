# EV-3: Rename a note

OPEN · created 2026-12-27

`POST /rename?from=<name>&to=<name>` renames a note, and answers 204. A `from` that names no note is a 404.

- A rename never overwrites an existing note: a `to` that exists is a 409, and both notes stay as they were.
- Only notes in the notes directory are renamed, and only to a name of lowercase letters, digits and dashes.

## Done when

- The endpoint works as described.
- A test renames a note and lists it under its new name.
