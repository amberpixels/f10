# EV-2: Store notes as Markdown

OPEN · created 2026-12-27

Notes are stored as `<name>.txt` files. Store them as `<name>.md`, so editors render them, and serve a note as `text/markdown`.

- `POST /note?name=<name>` writes `<name>.md`, and nothing writes a `.txt` file any more.
- `GET /note?name=<name>` answers with `Content-Type: text/markdown; charset=utf-8`.

Converting the files in existing notes directories is EV-4, which ships after this task, and is out of scope here.

## Done when

- A saved note is a `.md` file.
- The tests pass.
