---
visibility: stealth
storage: in-repo
tracker:
  kind: jira
  id: FT-###
flows:
  default: plan judge implement review:local cleanup commit
---
# f10 · replay

## Project

Go.

## Tracker

The project's driver (`.f10/driver`) serves tasks from `tasks/`.

## Verify

`just lint` / `just test`
