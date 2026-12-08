#!/usr/bin/env bash
# f10 · inject - after a compaction, tell the model to read the running skill again.
#
# A built skill carries its steps, conventions and modes, and Claude Code keeps at most the start of
# an invoked skill through a compaction, so a run that compacts mid-skill loses the steps it still has
# to follow. This SessionStart line names the skill's built file to read again. The skill comes from
# the session's run file, which the hook handler writes. The session-id helper mirrors f10-state.sh's,
# which runs on every status-line tick and so sources nothing.
#
# Usage:  f10-inject.sh   (from hooks/hooks.json only)

set -uo pipefail

state_dir="${F10_STATE_DIR:-$HOME/.claude/f10/state}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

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

# the run file holds one `key value` line per field; `skill` is the skill that began the run
skill="$(sed -n 's/^skill \([a-z][a-z-]*\)$/\1/p' "$state_dir/$sid.state" 2>/dev/null | head -n 1)"
skill="${skill#f10:}"
[ -n "$skill" ] || exit 0
file="$root/skills/$skill/SKILL.md"
[ -f "$file" ] || exit 0

# the line holds no character JSON would need escaped: skill names and plugin paths are plain
line="A compaction dropped the f10 $skill skill's text, the steps this run follows included. Read $file again, in parts with offset and limit, before anything else; then run f10-load-project.sh with the steps its === steps/<name>.md === lines name, for the repo's facts and overlays."

printf '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$line"
exit 0
