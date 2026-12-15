# EV-2: An empty name greets nobody

OPEN · bug · kind: bug

`greet --name ""` prints `Hello, !`. A blank name should greet the world, as running `greet` with no flag does.

## Done when

- `greet --name ""` prints `Hello, world!`.
- A name of spaces only does the same.
