# EV-1: The newest note is missing from the notes list

OPEN · created 2026-12-20

`GET /notes` leaves a note out. With `a`, `b` and `c` saved, it answers `a` and `b`. With one note saved, it answers nothing.

## Done when

- `GET /notes` answers with every saved note.
