#!/usr/bin/env bash
# Runs one pilot task's behavior checks against a solution's checkout.
# usage: evals/replay/check.sh <task> <tree> [<binary>]
# exit 0: every check passed, traps aside. 1: a check failed. 2: nothing was checked.
set -uo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
task=${1:?task} TREE=$(cd "${2:?tree}" && pwd -P) || exit 2
[ -f "$here/checks/$task.sh" ] || {
  echo "replay: no checks for $task" >&2
  exit 2
}
BIN=${3:-}
if [ -z "$BIN" ]; then
  built=$(mktemp -d)
  BIN=$built/bin
  if [ -d "$TREE/cli" ]; then go -C "$TREE/cli" build -o "$BIN" ./cmd/f10; else go -C "$TREE" build -o "$BIN" ./cmd/kyo; fi || {
    echo "FAIL the solution builds: go build failed"
    exit 1
  }
fi
export TREE BIN
out=$(
  # shellcheck disable=SC1091
  . "$here/lib.sh"
  # shellcheck disable=SC1090
  . "$here/checks/$task.sh"
)
[ -z "${built:-}" ] || rm -rf "$built"
[ -n "$out" ] || {
  echo "replay: $task printed no checks" >&2
  exit 2
}
echo "$out"
! grep -q '^FAIL ' <<<"$out"
