---
visibility: stealth
storage: in-repo
tracker:
  kind: jira
  id: EV-###
flows:
  default: plan judge implement
---
# folders · eval fixture

## Project

Go. A small HTTP server for notes grouped in folders, with a sync endpoint mirrors poll.

## Tracker

The project's driver (`.f10/driver`) serves tasks from `tasks/`.

## Verify

`just lint` / `just test`

