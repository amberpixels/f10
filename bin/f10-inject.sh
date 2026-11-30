#!/usr/bin/env bash
# f10 · inject - after a compaction, tell the model to load the conventions again.
#
# A hook, JSON on stdin: SessionStart with source `compact`, in a session whose `<session>.conventions`
# marker says it held them, gets one line of context, because compaction drops the text and the summary
# remembers only the load. A skill's preamble (`f10 preamble`) loads them the first time and writes the
# marker; a skill run after a compaction finds the marker and loads nothing, so this line covers it.
#
# The session-id helper mirrors f10-state.sh's, which runs on every status-line tick and so sources nothing.
#
# Usage:  f10-inject.sh   (from hooks/hooks.json only)

set -uo pipefail

state_dir="${F10_STATE_DIR:-$HOME/.claude/f10/state}"

# shellcheck disable=SC2016 # the backticks are markdown for the model, not a command
line='This context does not hold the f10 conventions: run `f10-load-conventions.sh`, then `f10 help --agent` in a call of its own, before anything else.'

json=""
json_get() { # json_get <key>, jq where it exists, sed otherwise
  if command -v jq >/dev/null 2>&1; then
    printf '%s' "$json" | jq -r --arg k "$1" '.[$k] // empty' 2>/dev/null
    return 0
  fi
  printf '%s' "$json" | tr -d '\n' |
    sed -n "s/.*\"$1\"[[:space:]]*:[[:space:]]*\"\([^\"]*\)\".*/\1/p"
}

[ -t 0 ] && exit 0
json="$(cat)"
[ -n "$json" ] || exit 0

sid="$(json_get session_id)"
sid="${sid:-${F10_SESSION_ID:-${CLAUDE_CODE_SESSION_ID:-}}}"
[ -n "$sid" ] || exit 0
sid="${sid//[^A-Za-z0-9._-]/_}"

[ "$(json_get hook_event_name)" = "SessionStart" ] || exit 0
[ "$(json_get source)" = "compact" ] || exit 0
[ -f "$state_dir/$sid.conventions" ] || exit 0

# the line holds no character JSON would need escaped
printf '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$line"
exit 0
