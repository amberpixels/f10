---
visibility: stealth
storage: in-repo
tracker:
  kind: jira
  id: KYO-###
flows:
  default: plan judge implement review:local cleanup commit
---
# kyo · replay

## Project

Go.

## Tracker

The project's driver (`.f10/driver`) serves tasks from `tasks/`.

## Verify

`just lint` / `just test`
