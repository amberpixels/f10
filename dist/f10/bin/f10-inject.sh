#!/usr/bin/env bash
# f10 · inject - after a compaction, tell the model to read the running skill again.
#
# A built skill carries its steps, conventions and modes. Claude Code keeps at most the start of an
# invoked skill through a compaction, so a run that compacts mid-skill loses the steps it still has to
# follow. This SessionStart line names the skill's built file to read again. The skill is the
# session's latest skill start, which the hook handler records in <session>.args for every skill.
# The session-id helper mirrors f10-state.sh's, which runs on every status-line tick and so sources
# nothing.
#
# Usage:  f10-inject.sh   (from hooks/hooks.json only)

set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# the edition, the plugin manifest's name, names the state dir
ed="$(sed -n 's/^[^"]*"name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
  "$root/.claude-plugin/plugin.json" 2>/dev/null | head -n 1)"
ed="${ed:-f10}"
state_dir="${F10_STATE_DIR:-$HOME/.claude/$ed/state}"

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

# A skill that ended long ago must not be read again. The run is live while a phase is neither done
# nor absent. A skill that seeds no phase (resolve, review) counts while its start is recent.
live=""
if grep -Eq '^(capture|plan|ship) (running|blocked|failed|partial)$' "$state_dir/$sid.state" 2>/dev/null; then
  live=1
elif [ -n "$(find "$state_dir/$sid.args" -mmin -120 2>/dev/null)" ]; then
  live=1
fi
[ -n "$live" ] || exit 0

json="$(cat "$state_dir/$sid.args" 2>/dev/null)"
skill="$(json_get skill)"
# a skill this plugin does not hold has no file to name
case "$skill" in "" | *[!a-z-]*) exit 0 ;; esac
file="$root/skills/$skill/SKILL.md"
[ -f "$file" ] || exit 0

# the line holds no character JSON would need escaped: skill names and plugin paths are plain
again=""
[ "$skill" = "ship" ] && again=" Then run $ed flow next --again, which reprints the unit this run is on."
line="A compaction dropped the $ed $skill skill's text, the steps this run follows included. Read $file again, in parts with offset and limit, before anything else; then run $ed workbook $skill for its procedure.$again Then run $ed project load with the steps its === steps/<name>.md === lines name, for the repo's facts and overlays."

printf '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$line"
exit 0
