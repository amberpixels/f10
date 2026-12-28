# EV-5: Count the notes

OPEN · created 2026-12-20

A dashboard shows how many notes the server holds, and today it pages through `GET /notes` to find out.

- `GET /count` answers with the number of notes, as a plain number.
- `GET /count?prefix=<text>` counts only the notes whose name starts with the text, so the dashboard can show one project's notes.

## Done when

- A test saves three notes and reads the count back as 3.
- A test counts the notes under a prefix and gets only those.
