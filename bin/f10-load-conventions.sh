#!/usr/bin/env bash
# f10 · load-conventions - the static half of a run's context.
#
# Cats the six convention files every f10 run obeys. No arguments, git or probes, so the output is
# identical everywhere. A skill's preamble (`f10 preamble`) prints it on a session's first f10
# skill, and f10-inject.sh tells the model to run it again after compaction; a subagent's prompt says
# to run it. f10-load-project.sh, whose output varies by worktree and step, reloads every run.
#
# Usage:  f10-load-conventions.sh
#   Arguments are ignored, not rejected: a caller passing a stale step name still gets them all.

set -uo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

convs=(context latency failure gaps report voice)

echo "=== f10 conventions (static) ==="
echo "carries: ${convs[*]}"
echo
for c in "${convs[@]}"; do
  echo "--- $c ---"
  if [ -f "$root/conventions/$c.md" ]; then
    cat "$root/conventions/$c.md"
  else
    echo "MISSING - $root/conventions/$c.md not found"
  fi
  echo
done
echo "=== end f10 conventions ==="
